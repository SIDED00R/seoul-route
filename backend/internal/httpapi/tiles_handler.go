package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
)

// vworldBaseURL 은 VWorld API 주소.
const vworldBaseURL = "https://api.vworld.kr"

// tileAttempts: 상류 요청 상한(처음 1회 + 재시도 1회). 타일 GET 은 같은 요청을 다시 보내도 결과가 같다.
const tileAttempts = 2

// tileAttemptTimeout: 시도 하나에 주는 시간. 요청 전체 데드라인(server.go 의 defaultTimeout)을 그대로 쓰면
// 첫 시도가 그 데드라인으로 끝났을 때 남은 시간이 없어 재시도가 상류에 닿지 못한다. 두 번을 시도하고도 남게 잡는다.
const tileAttemptTimeout = 10 * time.Second

func (s *Server) vworldBase() string {
	if s.VWorldBase != "" {
		return s.VWorldBase
	}
	return vworldBaseURL
}

// tileBody 는 본문을 다 읽고 닫을 때 그 시도의 컨텍스트를 거둔다.
type tileBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b tileBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// handleTile 은 VWorld WMTS Base 타일을 대신 받아 앱에 넘긴다. VWorld 키는 서버에만 둔다.
// 경로: /tiles/{z}/{x}/{y}.png (XYZ 순서). VWorld 는 {z}/{y}/{x} 순서라 여기서 바꿔 끼운다.
func (s *Server) handleTile(w http.ResponseWriter, r *http.Request) {
	if s.VWorldKey == "" {
		writeError(w, http.StatusServiceUnavailable, "지도 타일 미설정")
		return
	}
	zoom, errZ := strconv.Atoi(chi.URLParam(r, "z"))
	x, errX := strconv.Atoi(chi.URLParam(r, "x"))
	y, errY := strconv.Atoi(chi.URLParam(r, "y"))
	if errZ != nil || errX != nil || errY != nil || zoom < 6 || zoom > 19 || x < 0 || y < 0 || x >= 1<<zoom ||
		y >= 1<<zoom {
		writeError(w, http.StatusBadRequest, "타일 좌표 오류")
		return
	}
	endpoint := fmt.Sprintf("%s/req/wmts/1.0.0/%s/Base/%d/%d/%d.png", s.vworldBase(), s.VWorldKey, zoom, y, x)
	response, kind, attempts := s.fetchTile(r.Context(), endpoint)
	if response == nil {
		// url.Error 에 키가 든 URL 이 실리므로 오류 원문 대신 종류만 남긴다. 앱이 요청을 거둔 것(지도를 넘김)은 실패가 아니다.
		if kind != "canceled" {
			s.Log.Warn("vworld tile", "z", zoom, "err", kind, "attempts", attempts)
		}
		writeError(w, http.StatusBadGateway, "지도 타일 실패")
		return
	}
	defer response.Body.Close()
	w.Header().Set("Content-Type", "image/png")
	// 인증한 사용자에게만 주는 응답이고 연장 토큰(requireAuth 의 Renewed-Token)이 실릴 수 있어 공유 캐시는 저장하지 못하게 한다.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	io.Copy(w, io.LimitReader(response.Body, 2<<20))
}

// fetchTile 은 타일을 받아 200 응답과 실제 상류 요청 횟수를 돌려준다. 연결 오류·시간 초과·상류 5xx 면 한 번 더
// 보내고, 끝내 실패하면 nil 과 실패 종류("timeout"·"transport"·"canceled"·"status 404" …)를 돌려준다. 4xx 는 다시
// 보내지 않는다. 시도마다 tileAttemptTimeout 을 따로 주되, 요청 전체가 끝났으면(앱이 거뒀거나 라우트 데드라인) 그만둔다.
func (s *Server) fetchTile(ctx context.Context, endpoint string) (*http.Response, string, int) {
	kind := ""
	attempts := 0
	for attempts < tileAttempts {
		if attempts > 0 {
			s.Log.Warn("vworld tile retry", "attempts", attempts, "err", kind)
		}
		attempts++
		try, cancel := context.WithTimeout(ctx, tileAttemptTimeout)
		request, err := http.NewRequestWithContext(try, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			return nil, "request", attempts
		}
		response, err := s.HTTP.Do(request)
		if err != nil {
			cancel()
			kind = tileErrorKind(err)
			if ctx.Err() != nil {
				return nil, kind, attempts
			}
			continue
		}
		if response.StatusCode == http.StatusOK {
			response.Body = tileBody{response.Body, cancel}
			return response, "", attempts
		}
		response.Body.Close()
		cancel()
		kind = "status " + strconv.Itoa(response.StatusCode)
		if response.StatusCode < 500 {
			return nil, kind, attempts
		}
	}
	return nil, kind, attempts
}

func tileErrorKind(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	default:
		return "transport"
	}
}

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
)

// kakaoBaseURL 은 카카오 로컬 API 주소.
const kakaoBaseURL = "https://dapi.kakao.com"

// kakaoFail 은 카카오 호출이 어디서 실패했는지다. 문구는 경로마다 다르므로 호출자가 정한다.
type kakaoFail int

const (
	kakaoOK         kakaoFail = iota
	kakaoBadRequest           // 요청을 만들지 못했다
	kakaoCallFailed           // 호출이 실패했거나 200 이 아니다
	kakaoBadBody              // 응답을 JSON 으로 읽지 못했다
)

func (s *Server) kakaoBase() string {
	if s.KakaoBase != "" {
		return s.KakaoBase
	}
	return kakaoBaseURL
}

// fetchKakao 는 카카오 로컬 API 를 호출해 JSON 을 out 에 담는다. operation 은 로그에 남길 이름이다.
// url.Error 에는 검색어·좌표가 든 요청 URL 이 실리므로 껍질을 벗기고 원인만 남긴다.
func (s *Server) fetchKakao(ctx context.Context, operation, path string, parameters url.Values, out any) kakaoFail {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.kakaoBase()+path+"?"+parameters.Encode(), nil)
	if err != nil {
		s.Log.Warn(operation, "err", "요청 생성 실패") // 원문에는 검색어·좌표가 든 URL 이 실린다
		return kakaoBadRequest
	}
	request.Header.Set("Authorization", "KakaoAK "+s.KakaoKey)
	response, err := s.HTTP.Do(request)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		s.Log.Warn(operation, "err", err)
		return kakaoCallFailed
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		s.Log.Warn(operation, "status", response.StatusCode)
		return kakaoCallFailed
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(out); err != nil {
		s.Log.Warn(operation, "err", err)
		return kakaoBadBody
	}
	return kakaoOK
}

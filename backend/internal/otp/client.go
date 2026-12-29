// Package otp 는 OpenTripPlanner 2.10 GTFS GraphQL API 의 planConnection 클라이언트다.
package otp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/SIDED00R/seoul-route/backend/internal/geo"
)

const stationsQuery = `{ stations { gtfsId name lat lon stops { lat lon } } }`

// noConnectionMessage 는 경유지 탐색에서 이어 탈 차가 없을 때 OTP 가 빈 결과 대신 돌려주는 오류 문구다(OTP 2.10 실측).
const noConnectionMessage = "At least one connection must exist!"

// ErrNoRoute 는 조건에 맞는 경로가 없다는 오류다.
var ErrNoRoute = errors.New("경로 없음")

type Client struct {
	URL  string // 예: http://localhost:8080
	HTTP *http.Client
	// MinTransferSeconds 는 LoadMinTransferSeconds 가 읽은 표다. 표에 없는 환승(nil 이면 모두)은 OTP 가 준 통로 시간을 쓴다.
	MinTransferSeconds map[[2]string]float64
}

// Plan 은 planConnection 을 호출해 itinerary 목록을 돌려준다. 경로가 없으면 ErrNoRoute(원인 포함).
func (c *Client) Plan(ctx context.Context, request Request) ([]Itinerary, error) {
	var out response
	body := map[string]any{"query": query, "variables": queryVariables(request)}
	if err := c.query(ctx, body, 16<<20, &out); err != nil {
		return nil, err
	}
	connection := out.Data.PlanConnection
	if len(connection.Edges) == 0 {
		if len(connection.RoutingErrors) > 0 {
			return nil, fmt.Errorf("%w: %s", ErrNoRoute, connection.RoutingErrors[0].Code)
		}
		return nil, ErrNoRoute
	}
	itineraries := make([]Itinerary, 0, len(connection.Edges))
	for _, edge := range connection.Edges {
		itinerary := edge.Node.itinerary()
		for i := range itinerary.Legs {
			c.setTransferTime(&itinerary.Legs[i])
		}
		itineraries = append(itineraries, itinerary)
	}
	return itineraries, nil
}

// Station 은 GTFS 부모역(location_type=1). Name 은 괄호 없는 기준명("서울"). 좌표는 승강장들의 평균이라 신촌처럼 두 역이 한
// 부모역이면 어느 승강장과도 멀다.
type Station struct {
	ID        string // gtfsId, 예 "seoul:ST_서울"
	Name      string
	Latitude  float64
	Longitude float64
	Platforms []geo.Point
}

// Stations 는 그래프의 부모역 전부를 돌려준다. 기동 시 한 번 불러 앵커링에 쓴다.
func (c *Client) Stations(ctx context.Context) ([]Station, error) {
	var out struct {
		graphQLErrors
		Data struct {
			Stations []struct {
				GtfsID    string `json:"gtfsId"`
				Name      string
				Latitude  float64 `json:"lat"`
				Longitude float64 `json:"lon"`
				Stops     []struct {
					Latitude  float64 `json:"lat"`
					Longitude float64 `json:"lon"`
				}
			}
		} `json:"data"`
	}
	if err := c.query(ctx, map[string]any{"query": stationsQuery}, 4<<20, &out); err != nil {
		return nil, err
	}
	stations := make([]Station, 0, len(out.Data.Stations))
	for _, station := range out.Data.Stations {
		platforms := make([]geo.Point, 0, len(station.Stops))
		for _, stop := range station.Stops {
			platforms = append(platforms, geo.Point{Latitude: stop.Latitude, Longitude: stop.Longitude})
		}
		stations = append(stations, Station{
			ID: station.GtfsID, Name: station.Name,
			Latitude: station.Latitude, Longitude: station.Longitude, Platforms: platforms,
		})
	}
	return stations, nil
}

// graphQLErrors 는 GraphQL 응답의 errors 부분. 응답 구조체마다 묻어 둔다.
type graphQLErrors struct {
	Errors []struct{ Message string } `json:"errors"`
}

func (g graphQLErrors) asError() error {
	if len(g.Errors) == 0 {
		return nil
	}
	message := g.Errors[0].Message
	if strings.Contains(message, noConnectionMessage) {
		return fmt.Errorf("%w: %s", ErrNoRoute, message)
	}
	return fmt.Errorf("otp: %s", message)
}

// query 는 GraphQL 한 번을 보내고 응답을 out 에 담는다. 응답 본문은 limitBytes 까지만 읽는다.
func (c *Client) query(
	ctx context.Context, body map[string]any, limitBytes int64, out interface{ asError() error },
) error {
	// body 는 문자열과 유한한 수뿐이라 인코딩 오류가 나지 않는다. 좌표는 route 가 범위를 확인한 요청 값이거나 OTP 와 대여소
	// 응답에서 읽은 값이고, 속도는 speed 가 범위 안의 표본으로 낸 값이나 기본값에서 나온다.
	raw, _ := json.Marshal(body)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/otp/gtfs/v1", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return fmt.Errorf("otp: %w", err)
	}
	defer response.Body.Close()
	if err := json.NewDecoder(io.LimitReader(response.Body, limitBytes)).Decode(out); err != nil {
		return fmt.Errorf("otp: 응답 파싱 실패 (HTTP %d): %w", response.StatusCode, err)
	}
	return out.asError()
}

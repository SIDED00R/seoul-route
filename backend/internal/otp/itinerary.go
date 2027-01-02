package otp

import (
	"github.com/SIDED00R/seoul-route/backend/internal/fastexit"
	"github.com/SIDED00R/seoul-route/backend/internal/subwaynotice"
)

type Leg struct {
	Mode            string  `json:"mode"`
	Start           string  `json:"start"` // RFC3339
	End             string  `json:"end"`
	DurationSeconds float64 `json:"duration_seconds"`
	DistanceMeters  float64 `json:"distance_meters"`
	FromName        string  `json:"from_name"`
	FromLatitude    float64 `json:"from_latitude"`
	FromLongitude   float64 `json:"from_longitude"`
	ToName          string  `json:"to_name"`
	ToLatitude      float64 `json:"to_latitude"`
	ToLongitude     float64 `json:"to_longitude"`
	Route           string  `json:"route,omitempty"`
	RouteID         string  `json:"route_id,omitempty"`     // gtfsId, 예 "seoul:B_100100063" / "seoul:RR_…"
	FromStopID      string  `json:"from_stop_id,omitempty"` // 탑승 정류장 gtfsId, 예 "seoul:BS_123000354"
	NextStop        string  `json:"next_stop,omitempty"`    // 탑승 후 첫 정차역 이름(지하철 방면 판별용)
	InStation       bool    `json:"in_station,omitempty"`   // 양끝이 같은 부모역의 정류장이고 역 출입구를 지나지 않는 도보(역 안 환승 통로)
	RentedBike      bool    `json:"rented_bike,omitempty"`
	// 따릉이 대여 구간에서 빌릴 대여소의 남은 자전거 대수. 대여소를 못 찾거나 실시간 값이 오래됐으면 안 싣는다.
	BikesAvailable int    `json:"bikes_available,omitempty"`
	HasBikeCount   bool   `json:"has_bike_count,omitempty"` // 0대와 "모름" 을 구분한다
	TransitLeg     bool   `json:"transit_leg"`
	Polyline       string `json:"polyline,omitempty"` // Google encoded polyline
	// 시간표 기반 대중교통의 앞뒤 출발 시각. 버스는 HeadwaySeconds 를 사용한다.
	PreviousDepartures []string `json:"previous_departures,omitempty"`
	NextDepartures     []string `json:"next_departures,omitempty"`
	HeadwaySeconds     int      `json:"headway_seconds,omitempty"` // 생성 GTFS frequencies 의 배차간격(버스)
	// 첫 탑승 정류장의 실시간 다음 차(초, 지금 기준)
	RealtimeArrivalsSeconds []int `json:"realtime_arrivals_seconds,omitempty"`
	// 도보·따릉이 leg 가 건너는 횡단보도 수와 그중 신호가 있는 곳의 기대 대기(초). 대기는 DurationSeconds 에 이미 더해져
	// 있다(route/crossing_hook.go).
	Crossings           int     `json:"crossings,omitempty"`
	CrossingWaitSeconds float64 `json:"crossing_wait_seconds,omitempty"`
	// 탑승 차량이 정류장에 내거는 행선지(대중교통 leg). 2호선 본선은 순환 방향 + 주요역("내선순환 잠실·강남") 또는
	// 성수행이 아니면 종착역("내선순환 서울대입구")(line2_direction.go).
	Headsign string `json:"headsign,omitempty"`
	// 노선 색(생성 GTFS routes.txt, # 없는 6자리 16진수). 앱이 구간 칩·경로선을 이 색으로 칠한다.
	Color     string `json:"color,omitempty"`
	TextColor string `json:"text_color,omitempty"`
	Steps     []Step `json:"steps,omitempty"` // 도보·자전거 leg 의 안내 단계
	Stops     []Stop `json:"stops,omitempty"` // 대중교통 leg 의 중간 정차(탑승·하차 제외)
	// 지하철·철도 leg 를 타는 승강장 번호. 번호를 아는 역만 채운다.
	Platform string `json:"platform,omitempty"`
	// 지하철·철도 leg 의 하차역 뒤에 그 열차가 서는 역(가까운 순). 내릴 역을 지나쳤을 때 앱이 다음에 내릴 역을 찾는다.
	LaterStops []Stop `json:"later_stops,omitempty"`
	// 이 leg 의 GTFS trip(gtfsId). 두 열차를 이어 탄 leg 는 TripID 가 탄 열차, LastTripID 가 내리는 열차다.
	TripID     string `json:"-"`
	LastTripID string `json:"-"`
	ToStopID   string `json:"-"` // 하차 정류장 gtfsId
	// 하차역에서 설비(계단·상행 에스컬레이터)나 갈아타는 통로와 가까운 칸-문. 설비는 1~8호선, 갈아타는 통로는 자료가 있는
	// 모든 노선에서 채운다.
	FastExit []fastexit.Facility `json:"fast_exit,omitempty"`
	// 이 leg 를 타는 동안 볼 지하철 공지(지연, 무정차 통과 등). 서울교통공사가 알리는 노선에만 있다.
	Notices []subwaynotice.Notice `json:"notices,omitempty"`
	// 이 leg 끝이 체류하는 경유지면 그 경유지 번호(1부터)와 체류 초. 구간별 탐색이 경유지 이음에서 붙인다
	// (route/segmented_search.go). 앱 안내가 이 leg 를 마치면 체류 상태로 들어간다.
	StayVia     int     `json:"stay_via,omitempty"`
	StaySeconds float64 `json:"stay_seconds,omitempty"`
	// 이 leg 끝이 역 ID 로 앵커링된 경유지(체류 0)면 다음 구간 출발 전에 둔 환승 여유 초(route 의 viaTransferSeconds).
	// 역 안 통로 leg 가 이어지면 그 소요에 들어 있어 비운다. 실시간 보정이 탑승 가능 시각에 더한다. 응답에는 싣지 않는다.
	ViaTransferSeconds float64 `json:"-"`
}

// Step 은 도보·자전거 leg 의 안내 단계. Direction 은 이 단계 시작점에서의 회전(OTP relativeDirection),
// DistanceMeters 는 그 뒤로 가는 거리. Street 는 OTP 가 bogusName 으로 표시한 생성 이름(path·sidewalk 등)이면 비운다.
type Step struct {
	Direction      string  `json:"direction"`
	Street         string  `json:"street,omitempty"`
	DistanceMeters float64 `json:"distance_meters"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	Exit           string  `json:"exit,omitempty"`      // 회전교차로 출구 번호
	Entrance       string  `json:"entrance,omitempty"`  // 역 출입구 이름(ENTER_STATION·EXIT_STATION), 예 "강남 8번 출구"
	Crosswalk      bool    `json:"crosswalk,omitempty"` // 이 단계 시작점에서 횡단보도를 건넌다(crosswalk_steps.go)
}

// Stop 은 대중교통 leg 의 중간 정차. OffsetSeconds 는 leg 출발(Start) 기준 도착까지의 초 — 상대값이라
// 실시간 보정이 Start·End 를 함께 옮겨도 그대로 쓴다(realtime/corrector.go).
type Stop struct {
	Name          string  `json:"name"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	OffsetSeconds int     `json:"offset_seconds,omitempty"`
}

type Itinerary struct {
	Start              string  `json:"start"`
	End                string  `json:"end"`
	DurationSeconds    float64 `json:"duration_seconds"`
	Transfers          int     `json:"transfers"`
	WalkDistanceMeters float64 `json:"walk_distance_meters"`
	Legs               []Leg   `json:"legs"`
	// DepartInSeconds: 요청 시각부터 이 여정의 출발(Start)까지 기다리는 초. "지금 출발" 요청에서만 채우고, 순위와 앱의
	// 총 소요 표시는 DurationSeconds+DepartInSeconds 를 쓴다(OTP 의 duration 은 Start 부터라 출발 전 대기가 빠져 있다).
	DepartInSeconds float64 `json:"depart_in_seconds,omitempty"`
	// Realtime: 첫 탑승을 실시간 도착정보로 보정했을 때 true. RealtimeDeltaSeconds 는 보정 뒤 도착(End) 이동량(초, 음수
	// 가능). 첫 차가 시간표보다 일러도 뒤에 대중교통 탑승이 더 있으면 도착은 그대로라 0 이다. 첫 차가 늦을 때 지하철끼리
	// 환승은 여유 안이면 0, 넘으면 다음 열차 기준이라 지연보다 클 수 있다(realtime/transfer_connect.go).
	Realtime             bool    `json:"realtime,omitempty"`
	RealtimeDeltaSeconds float64 `json:"realtime_delta_seconds,omitempty"`
	// CrossingWaitSeconds: 도보·따릉이 구간의 신호 횡단보도 기대 대기 합(초, DurationSeconds 에 포함). Replanned: 그
	// 대기로 다음 탑승을 놓치게 돼 그 지점부터 다시 탐색해 뒤 구간을 갈아 끼웠다.
	CrossingWaitSeconds float64 `json:"crossing_wait_seconds,omitempty"`
	Replanned           bool    `json:"replanned,omitempty"`
	// Labels: 이 여정을 목록에 고른 기준(route/labels.go). 이름표로 후보를 고르지 않는 요청에서는 비운다.
	Labels []string `json:"labels,omitempty"`
}

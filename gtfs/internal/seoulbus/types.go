// Package seoulbus 는 서울시 버스 노선정보조회 API(ws.bus.go.kr/api/rest/busRouteInfo)의 클라이언트다.
package seoulbus

// Route 는 getBusRouteList 의 한 행이다.
type Route struct {
	ID               string `json:"busRouteId"`
	Name             string `json:"busRouteNm"`
	Abbreviation     string `json:"busRouteAbrv"`
	Type             string `json:"routeType"` // 1 공항 2 마을 3 간선 4 지선 5 순환 6 광역 7 인천 8 경기 (API 코드)
	StartName        string `json:"stStationNm"`
	EndName          string `json:"edStationNm"`
	FirstBus         string `json:"firstBusTm"` // yyyyMMddHHmmss
	LastBus          string `json:"lastBusTm"`
	TermMinutes      string `json:"term"` // 배차간격(분)
	LengthKilometers string `json:"length"`
	Corp             string `json:"corpNm"`
}

// Stop 은 getStaionByRoute 의 한 행이다.
type Stop struct {
	Sequence        string `json:"seq"`
	StationID       string `json:"station"` // 정류소 고유 ID
	ARSID           string `json:"arsId"`
	Name            string `json:"stationNm"`
	Longitude       string `json:"gpsX"`
	Latitude        string `json:"gpsY"`
	SectionDistance string `json:"fullSectDist"` // 직전 정류장부터 거리(m). 첫 정류장은 0
	SectionSpeed    string `json:"sectSpd"`      // 구간 평균속도(km/h). 0 이면 결측
	BeginTime       string `json:"beginTm"`      // 정류장별 첫차 통과시각 HH:MM. 첫 정류장은 ":"
	LastTime        string `json:"lastTm"`
	Direction       string `json:"direction"`
	TurnaroundFlag  string `json:"transYn"` // Y = 회차 지점
}

type messageHeader struct {
	HeaderCode    string `json:"headerCd"`
	HeaderMessage string `json:"headerMsg"`
}

type routeListResponse struct {
	MessageHeader messageHeader `json:"msgHeader"`
	MessageBody   struct {
		ItemList []Route `json:"itemList"`
	} `json:"msgBody"`
}

type stopListResponse struct {
	MessageHeader messageHeader `json:"msgHeader"`
	MessageBody   struct {
		ItemList []Stop `json:"itemList"`
	} `json:"msgBody"`
}

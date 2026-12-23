package build

type RouteReport struct {
	RouteID, Name     string
	TravelSeconds     int // 구간거리÷속도(+정차) 합, 왕복 전체
	Skipped           string
	DroppedDirections int // bbox 안 정류장이 2개 미만이라 뺀 방향 수
	// NoServiceDirections: 정류장별 첫차·막차로 좁힌 운행 시간대가 남지 않아 trip·shape·정류장 없이 뺀 방향 수
	NoServiceDirections int
	Shapes              int // 경로선(shape)을 만든 방향 수
	NoShapeDirections   int // 노선 경로가 없거나 정류장과 맞지 않아 shape 없이 둔 방향 수
	NoBoardingStops     int // 가상·미정차라 승하차 불가로 둔 정차(방향마다 셈)
	// NarrowedDirections: 정류장별 실제 첫차·막차에 맞춰 배차 운행 시간대를 좁힌 방향 수(busWindow)
	NarrowedDirections int
	// SlowSections: 구간속도가 0 초과 minSectionSpeedKilometersPerHour 미만이라(결측 0 제외)
	// fallbackSpeedKilometersPerHour 로 계산한 구간
	SlowSections   int
	CappedSections int // 구간속도가 노선 종류별 상한(bus_speed.go)을 넘어 상한으로 계산한 구간
}

type Report struct {
	Routes          []RouteReport
	BusRouteCount   int
	BusStopCount    int
	SubwayTripCount int
	SubwayStopCount int
	PathwayCount    int // 역 구내 통로(pathways.txt): 출입구↔승강장 + 승강장 간 환승
	EntranceCount   int // 출입구(location_type=2) 행 수: OSM 출입구 + 승강장 좌표 출입구(폴백)
	// transfers.txt 행인데 부모역이 달라 통로가 안 생긴 수(행 단위, 양방향이면 2). 0 이 아니면 그 환승은 지상 도보로 계산된다
	UnpairedTransferCount        int
	FarPairCount                 int // transfers 값 없이 pathwayFallbackMaxMeters 를 넘어 통로를 안 만든 승강장 쌍
	RealEntranceStationCount     int // OSM 출입구가 붙은 부모역
	FallbackEntranceStationCount int // OSM 출입구가 없어 승강장 좌표 출입구로 대신한 부모역(자식 2개 이상)
	NoEntrancePlatformCount      int // OSM 출입구 역인데 pathwayFallbackMaxMeters 안 출입구가 없어 통로 없이 고립되는 승강장. 0 이어야 한다
	StationCenterCount           int // 출입구 통로 거리를 OSM 역 노드 중심으로 잰 승강장(나머지는 승강장 좌표)
	MetroTripCount               int // 서울교통공사 시각표로 만든 1~9호선 trip
	MetroSkippedStopCount        int // 시각표 역 코드가 파일럿에 없어 뺀 정차
	MetroSkippedTripCount        int // 정차 2개 미만이라 뺀 시각표 열차
	PilotTripsReplacedCount      int // 시각표로 대체돼 버린 파일럿 trip
	MetroNameMatchedCount        int // 역 코드 대신 이름으로 찾은 정차
	MetroNonMonotonicCount       int // 시각이 역행해 뺀 열차
	MetroPassingCount            int // 급행 통과역 행으로 뺀 정차
	MetroNoTimeCount             int // 도착·출발 모두 결측이라 뺀 정차
	KRICLineCount                int // 레일포털 시각표로 대체한 노선 수(경의중앙·수인분당·경춘·공항철도·신분당 …)
	KRICTripCount                int // 레일포털 시각표로 만든 trip
	KRICSkippedStopCount         int // 파일럿 정차역에 붙이지 못해 뺀 정차
	KRICSkippedTripCount         int // 정차 2개 미만이라 뺀 열차
	KRICNearestMatchedCount      int // 이름이 달라 좌표(kricNearestMeters 안)로 붙인 역
	KRICNonMonotonicCount        int // 시각이 역행해 뺀 열차
	KRICDuplicateRowCount        int // 같은 운행·같은 역 중복 행(뒤 것을 버림)
	KRICPassingCount             int // 급행 통과역 행으로 뺀 정차
	BusShapeCount                int // 버스 shape 수(방향당 하나)
	BusNoShapeDirectionCount     int // shape 없이 둔 버스 방향 수
	BusNoBoardingStopCount       int // 가상·미정차라 승하차 불가로 둔 버스 정차(방향마다 셈)
	BusNarrowedDirectionCount    int // 정류장별 실제 첫차·막차로 배차 운행 시간대를 좁힌 버스 방향 수
	BusNoServiceDirectionCount   int // 좁힌 운행 시간대가 남지 않아 뺀 버스 방향 수
	RailShapeCount               int // 도시철도 shape 수(노선·정차 순서당 하나)
	RailStraightHopCount         int // 선로를 못 찾아 직선으로 이은 역 간 구간(노선·역 쌍 단위)
	RailNoShapeTripCount         int // shape 없이 둔 도시철도 trip
	LoopLinkCount                int // 순환 회차역(2호선 성수·6호선 응암)에서 이어 붙인 trip 쌍(block_id)
	LoopBlockCount               int // 그 block_id 수
	LoopUnpairedCount            int // 본선으로 회차역에 도착했지만 이어지는 출발이 없는 trip
	// 구간속도가 0 초과 minSectionSpeedKilometersPerHour 미만이라(결측 0 제외) fallbackSpeedKilometersPerHour 로 계산한 버스 구간
	BusSlowSectionCount   int
	BusCappedSectionCount int // 구간속도가 노선 종류별 상한을 넘어 상한으로 계산한 버스 구간(bus_speed.go)

	NewStations      []string // 파일럿에 없어 시각표에서 새로 넣은 역 "아라(인천1호선)"
	UnplacedStations []string // 시각표에 있지만 위치를 몰라 넣지 못한 역. 그 정차는 빠진다
	RenamedStations  []string // 시각표 이름으로 고친 역 "당고개→불암산"
	KeptStationNames []string // 환승역의 일부 승강장만 이름이 바뀌어 그대로 둔 역 "총신대입구→이수"

	EntranceStraightMeanMeters float64 // 출입구↔승강장 쌍 평균 직선거리(승강장 좌표까지, m)
	EntranceWalkMeanMeters     float64 // 같은 쌍 평균 통로 거리(m). 직선 평균과 어긋나면 평균 걷기 상수를 다시 맞춘다
}

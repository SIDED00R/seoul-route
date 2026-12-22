// odcompare는 대표 구간의 Planner와 ODsay 결과를 docs/eval에 기록한다.
// -ref를 주면 ODsay를 호출하지 않고 기존 기준값을 재사용한다.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/config"
	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

// od 는 대표 구간. 이름은 앱과 같은 카카오 장소명 형식("…역")이라 역 앵커링이 걸린다. 좌표는 역 출입구 근처.
// 층화: 지하철 직행 / 환승 / 버스 우세 / 한강 횡단 / 외곽 / 대형역.
type od struct {
	Name                                      string
	OriginLatitude, OriginLongitude           float64
	DestinationLatitude, DestinationLongitude float64
	OriginName, DestinationName               string
}

var ods = []od{
	{"서울역→강남역", 37.55406888733184, 126.97070335253385, 37.49808633653005, 127.02800140627488, "서울역", "강남역 2호선"},
	{"홍대입구→잠실", 37.5574, 126.9245, 37.5133, 127.1001, "홍대입구역 2호선", "잠실역 2호선"},
	{"여의도→수서", 37.5216, 126.9243, 37.4873, 127.1017, "여의도역 5호선", "수서역 3호선"},
	{"신촌→성수", 37.5551, 126.9368, 37.5445, 127.0559, "신촌역 2호선", "성수역 2호선"},
	{"종로3가→건대입구", 37.5713, 126.9915, 37.5403, 127.0700, "종로3가역 1호선", "건대입구역 2호선"},
	{"노원→왕십리", 37.6553, 127.0613, 37.5613, 127.0371, "노원역 4호선", "왕십리역 2호선"},
	{"사당→강남", 37.4766, 126.9816, 37.4979, 127.0276, "사당역 2호선", "강남역 2호선"},
	{"김포공항→여의도", 37.5623, 126.8010, 37.5216, 126.9243, "김포공항역 5호선", "여의도역 5호선"},
	{"용산→고속터미널", 37.5298, 126.9648, 37.5049, 127.0049, "용산역 1호선", "고속터미널역 3호선"},
	{"수유→종로3가", 37.6380, 127.0250, 37.5713, 126.9915, "수유역 4호선", "종로3가역 1호선"},
	{"구로디지털단지→신논현", 37.4852, 126.9015, 37.5045, 127.0250, "구로디지털단지역 2호선", "신논현역 9호선"},
	{"천호→시청", 37.5386, 127.1237, 37.5657, 126.9769, "천호역 5호선", "시청역 2호선"},
	{"상암→광화문", 37.5788, 126.8930, 37.5710, 126.9769, "디지털미디어시티역 6호선", "광화문역 5호선"},
	{"목동→압구정", 37.5262, 126.8646, 37.5271, 127.0284, "목동역 5호선", "압구정역 3호선"},
	{"석계→왕십리", 37.6146, 127.0657, 37.5613, 127.0371, "석계역 1호선", "왕십리역 2호선"},
	{"마포→이태원", 37.5395, 126.9457, 37.5345, 126.9944, "마포역 5호선", "이태원역 6호선"},
	{"잠실→강남", 37.5133, 127.1001, 37.4979, 127.0276, "잠실역 2호선", "강남역 2호선"},
	{"성북구청→동대문", 37.5934, 127.0173, 37.5714, 127.0094, "성신여대입구역 4호선", "동대문역 1호선"},
	{"염창→여의도", 37.5471, 126.8745, 37.5216, 126.9243, "염창역 9호선", "여의도역 5호선"},
	{"불광→신도림", 37.6103, 126.9296, 37.5088, 126.8912, "불광역 3호선", "신도림역 2호선"},
}

type row struct {
	Name            string   `json:"name"`
	OursMinutes     float64  `json:"ours_min"`      // 1순위 소요(출발부터 도착, 출발 대기 제외 — ODsay totalTime 과 같은 기준)
	OursWaitMinutes float64  `json:"ours_wait_min"` // 1순위 출발 대기
	OursSignature   string   `json:"ours_sig"`
	OursTop3        []string `json:"ours_top3"`
	OdsayMinutes    float64  `json:"odsay_min"`
	OdsaySignature  string   `json:"odsay_sig"`
	DeltaMinutes    float64  `json:"delta_min"` // ours − odsay
	Top3Match       bool     `json:"top3_match"`
	Err             string   `json:"err,omitempty"`
}

func main() {
	count := flag.Int("n", len(ods), "대조할 OD 수")
	at := flag.String("at", "", "출발 시각 HH:MM(오늘). 비우면 지금 출발")
	on := flag.String("on", "", "출발 날짜 YYYY-MM-DD(-at 과 함께). 비우면 오늘. 지하철 시간표가 요일별이라 평일 비교는 평일 날짜로")
	reference := flag.String("ref", "", "이전 결과 json. 주면 ODsay 를 호출하지 않고 그 파일의 ODsay 값을 재사용한다(0콜)")
	flag.Parse()
	referenceRows := loadReferenceRows(*reference, *count)
	depart := parseDeparture(*at, *on)
	settings, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if settings.ODsayKey == "" && *reference == "" {
		fmt.Fprintln(os.Stderr, "ODSAY_API_KEY 가 없다. lab.odsay.com 에서 키를 받아 .env 에 넣는다(개인 무료 30콜/일).")
		os.Exit(2)
	}
	ctx := context.Background()
	planner := newPlanner(ctx, settings)
	started := time.Now()
	var rows []row
	for i, pair := range ods {
		if i >= *count {
			break
		}
		row := compare(ctx, planner, settings.ODsayKey, pair, depart, referenceRows)
		fmt.Printf("%-16s ours %5.1f분(+대기 %4.1f) %-32s | odsay %5.1f분 %-32s | Δ %+5.1f %s %s\n",
			row.Name, row.OursMinutes, row.OursWaitMinutes, row.OursSignature,
			row.OdsayMinutes, row.OdsaySignature, row.DeltaMinutes, mark(row.Top3Match), row.Err)
		rows = append(rows, row)
		time.Sleep(300 * time.Millisecond)
	}
	if err := write(rows, started, depart, *reference); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// loadReferenceRows 는 -ref 파일에서 오류 없는 행을 OD 이름으로 모은다. 파일이 없거나 선택한 OD 가 빠져 있으면 종료한다.
func loadReferenceRows(path string, count int) map[string]row {
	referenceRows := map[string]row{}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		var rows []row
		if err := json.Unmarshal(data, &rows); err != nil {
			fmt.Fprintln(os.Stderr, "-ref 파싱 실패:", err)
			os.Exit(2)
		}
		for _, row := range rows {
			if row.Err == "" {
				referenceRows[row.Name] = row
			}
		}
		// 참조 모드는 0콜이 약속이다. 선택한 OD 가 하나라도 빠져 있으면(-n 5 산출물, 오류 행) 호출로 폴백하지 않고 끝낸다.
		var missing []string
		for i, pair := range ods {
			if i < count {
				if _, ok := referenceRows[pair.Name]; !ok {
					missing = append(missing, pair.Name)
				}
			}
		}
		if len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "-ref 에 ODsay 값이 없는 OD %d개(호출하지 않고 종료): %s\n", len(missing), strings.Join(missing, ", "))
			os.Exit(2)
		}
	}
	return referenceRows
}

// parseDeparture 는 -at·-on 을 출발 시각으로 바꾼다. -at 이 비면 nil(지금 출발)이다.
func parseDeparture(at, on string) *time.Time {
	var depart *time.Time
	if at != "" {
		clock, err := time.Parse("15:04", at)
		if err != nil {
			fmt.Fprintln(os.Stderr, "-at 은 HH:MM 형식이다:", at)
			os.Exit(2)
		}
		y, month, dayOfMonth := time.Now().Date()
		if on != "" {
			day, err := time.ParseInLocation("2006-01-02", on, time.Local)
			if err != nil {
				fmt.Fprintln(os.Stderr, "-on 은 YYYY-MM-DD 형식이다:", on)
				os.Exit(2)
			}
			y, month, dayOfMonth = day.Date()
		}
		departure := time.Date(y, month, dayOfMonth, clock.Hour(), clock.Minute(), 0, 0, time.Local)
		depart = &departure
	}
	return depart
}

// newPlanner 는 서버(cmd/api)와 같은 조건(횡단보도 대기, 역 앵커링, 실시간 보정)의 Planner 를 만든다.
func newPlanner(ctx context.Context, settings config.Config) *route.Planner {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	otpClient := &otp.Client{URL: settings.OTPURL, HTTP: &http.Client{Timeout: 90 * time.Second}}
	planner := &route.Planner{OTP: otpClient, CrossingSeconds: crossing.ExpectedWaitSeconds}
	if index, err := crossing.Load(settings.CrossingsCSV); err != nil { // 서버(cmd/api)와 같은 조건으로 비교한다
		log.Warn("crossing wait disabled", "path", settings.CrossingsCSV, "err", err)
	} else {
		planner.Crossings = index
	}
	if stations, err := otpClient.Stations(ctx); err == nil {
		planner.SetStations(stations)
	} else {
		log.Warn("stations", "err", err)
	}
	corrector := &realtime.Corrector{Log: log}
	realtimeHTTP := &http.Client{Timeout: 5 * time.Second}
	if settings.BusArrivalKey != "" {
		key := settings.BusArrivalKey
		if decoded, err := url.QueryUnescape(key); err == nil {
			key = decoded
		}
		corrector.Bus = &realtime.BusClient{Key: key, HTTP: realtimeHTTP}
	}
	if settings.SubwayRealtimeKey != "" {
		corrector.Subway = &realtime.SubwayClient{Key: settings.SubwayRealtimeKey, HTTP: realtimeHTTP}
	}
	if corrector.Bus != nil || corrector.Subway != nil {
		planner.Realtime = corrector
	}
	return planner
}

// compare 는 OD 하나를 Planner 와 ODsay(또는 -ref 값)로 구해 한 행으로 만든다.
func compare(
	ctx context.Context, planner *route.Planner, odsayKey string, pair od, depart *time.Time, referenceRows map[string]row,
) row {
	row := row{Name: pair.Name}
	itineraries, err := planner.Plan(ctx, route.PlanRequest{
		Origin: route.Point{Latitude: pair.OriginLatitude, Longitude: pair.OriginLongitude, Name: pair.OriginName},
		Destination: route.Point{
			Latitude: pair.DestinationLatitude, Longitude: pair.DestinationLongitude, Name: pair.DestinationName,
		},
		Depart: depart,
	})
	if err != nil {
		row.Err = "ours: " + err.Error()
	} else if len(itineraries) > 0 {
		row.OursMinutes = itineraries[0].DurationSeconds / 60
		row.OursWaitMinutes = itineraries[0].DepartInSeconds / 60
		row.OursSignature = oursSignature(itineraries[0])
		for _, itinerary := range itineraries[:min(3, len(itineraries))] {
			row.OursTop3 = append(row.OursTop3, oursSignature(itinerary))
		}
	}
	var odsayMinutes float64
	var odsaySignature string
	if referenceRow, ok := referenceRows[pair.Name]; ok {
		odsayMinutes, odsaySignature, err = referenceRow.OdsayMinutes, referenceRow.OdsaySignature, nil
	} else {
		odsayMinutes, odsaySignature, err = queryODsay(ctx, odsayKey, pair)
	}
	if err != nil {
		row.Err += " odsay: " + err.Error()
	} else {
		row.OdsayMinutes, row.OdsaySignature = odsayMinutes, odsaySignature
		row.DeltaMinutes = row.OursMinutes - odsayMinutes
		for _, summary := range row.OursTop3 {
			if summary == odsaySignature {
				row.Top3Match = true
			}
		}
	}
	return row
}

func mark(matched bool) string {
	if matched {
		return "top3✓"
	}
	return "top3✗"
}

// oursSignature 는 우리 itinerary 의 대중교통 수단열("4호선>2호선", "402").
func oursSignature(itinerary otp.Itinerary) string {
	var parts []string
	for _, leg := range itinerary.Legs {
		if leg.TransitLeg {
			parts = append(parts, normalizeLine(leg.Route))
		}
	}
	if len(parts) == 0 {
		return "도보/따릉이"
	}
	return strings.Join(parts, ">")
}

var lineRe = regexp.MustCompile(`([0-9]+호선|신분당선|공항철도|수인분당선|분당선|경의중앙선|경춘선|경강선|우이신설선|서해선|GTX-A|김포골드라인|신림선)`)

// normalizeLine 은 "서울4호선"·"수도권 4호선"·"9호선(급행)" → "4호선"/"9호선". 버스 번호는 그대로.
func normalizeLine(text string) string {
	if matched := lineRe.FindString(text); matched != "" {
		if matched == "분당선" {
			return "수인분당선"
		}
		return matched
	}
	return strings.TrimSpace(text)
}

// odsayHTTP 는 ODsay 전용 클라이언트. 응답이 멈추면 그 행만 오류로 남기고 다음 OD 로 넘어가도록 상한을 둔다.
var odsayHTTP = &http.Client{Timeout: 20 * time.Second}

type odsayResponse struct {
	Error  json.RawMessage `json:"error"`
	Result struct {
		Path []struct {
			Info    struct{ TotalTime float64 } `json:"info"`
			SubPath []struct {
				TrafficType int `json:"trafficType"` // 1 지하철 2 버스 3 도보
				Lane        []struct {
					Name      string `json:"name"`
					BusNumber string `json:"busNo"`
				} `json:"lane"`
			} `json:"subPath"`
		} `json:"path"`
	} `json:"result"`
}

// queryODsay 는 searchPubTransPathT 의 1순위 totalTime(분)과 수단열을 돌려준다.
func queryODsay(ctx context.Context, key string, pair od) (float64, string, error) {
	query := url.Values{
		"SX": {fmt.Sprint(pair.OriginLongitude)}, "SY": {fmt.Sprint(pair.OriginLatitude)},
		"EX": {fmt.Sprint(pair.DestinationLongitude)}, "EY": {fmt.Sprint(pair.DestinationLatitude)},
		"apiKey": {key},
	}
	endpoint := "https://api.odsay.com/v1/api/searchPubTransPathT?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, "", err
	}
	response, err := odsayHTTP.Do(request)
	if err != nil {
		return 0, "", fmt.Errorf("요청 실패") // URL 에 키가 있어 원문은 남기지 않는다(타임아웃 오류도 URL 을 담는다)
	}
	defer response.Body.Close()
	var out odsayResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&out); err != nil {
		return 0, "", fmt.Errorf("응답 파싱 실패 (HTTP %d)", response.StatusCode)
	}
	if len(out.Error) > 0 && string(out.Error) != "null" {
		return 0, "", fmt.Errorf("ODsay 오류 %s", truncate(string(out.Error), 120))
	}
	if len(out.Result.Path) == 0 {
		return 0, "", fmt.Errorf("경로 없음")
	}
	path := out.Result.Path[0]
	var parts []string
	for _, subPath := range path.SubPath {
		if len(subPath.Lane) == 0 {
			continue
		}
		switch subPath.TrafficType {
		case 1:
			parts = append(parts, normalizeLine(subPath.Lane[0].Name))
		case 2:
			parts = append(parts, subPath.Lane[0].BusNumber)
		}
	}
	return path.Info.TotalTime, strings.Join(parts, ">"), nil
}

func truncate(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}

// write 는 docs/eval/<시각>.md·.json 을 쓴다(레포 루트는 .env.example 로 찾는다).
func write(rows []row, started time.Time, depart *time.Time, reference string) error {
	root, err := findRepositoryRoot()
	if err != nil {
		return err
	}
	directory := filepath.Join(root, "docs", "eval")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	base := filepath.Join(directory, started.Format("2006-01-02-150405"))
	encoded, _ := json.MarshalIndent(rows, "", "  ")
	if err := os.WriteFile(base+".json", encoded, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(base+".md", []byte(renderReport(rows, started, depart, reference)), 0o644); err != nil {
		return err
	}
	fmt.Println("→", base+".md")
	return nil
}

// renderReport 는 대조 결과의 요약과 OD 별 표를 마크다운으로 만든다.
func renderReport(rows []row, started time.Time, depart *time.Time, reference string) string {
	var deltas []float64
	match, ok := 0, 0
	for _, row := range rows {
		if row.Err != "" {
			continue
		}
		ok++
		deltas = append(deltas, row.DeltaMinutes)
		if row.Top3Match {
			match++
		}
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "# ODsay 대조 %s\n\n", started.Format("2006-01-02 15:04"))
	when := "지금 출발(실시간 보정 포함)"
	if depart != nil {
		when = depart.Format("2006-01-02 Mon 15:04") + " 출발(시간표만)"
	}
	source := "ODsay 는 출발 시각 파라미터가 없어 시각 무관 대표값"
	if reference != "" {
		source = "ODsay 값은 " + filepath.Base(reference) + " 재사용(호출 없음)"
	}
	fmt.Fprintf(&builder, "OD %d쌍, 유효 %d. 우리 쪽은 %s. %s. "+
		"소요 = 출발부터 도착(출발 대기 제외, ODsay totalTime 과 같은 기준). Δ = 우리 − ODsay(분).\n\n", len(rows), ok, when, source)
	if ok > 0 {
		writeDeltaSummary(&builder, deltas, match)
	}
	builder.WriteString("| OD | 우리 1순위 | 대기 | ODsay 1순위 | Δ | top3 |\n|---|---|---|---|---|---|\n")
	for _, row := range rows {
		if row.Err != "" {
			fmt.Fprintf(&builder, "| %s | 오류: %s | | | | |\n", row.Name, row.Err)
			continue
		}
		fmt.Fprintf(&builder, "| %s | %.1f분 %s | %.1f분 | %.1f분 %s | %+.1f | %s |\n",
			row.Name, row.OursMinutes, row.OursSignature, row.OursWaitMinutes,
			row.OdsayMinutes, row.OdsaySignature, row.DeltaMinutes, mark(row.Top3Match))
	}
	return builder.String()
}

// writeDeltaSummary 는 유효 행의 Δ 중앙값·사분위와 top3 일치율 두 줄을 쓴다. deltas 를 정렬한다.
func writeDeltaSummary(builder *strings.Builder, deltas []float64, match int) {
	sort.Float64s(deltas)
	abs := append([]float64(nil), deltas...)
	for i := range abs {
		if abs[i] < 0 {
			abs[i] = -abs[i]
		}
	}
	sort.Float64s(abs)
	fmt.Fprintf(builder, "- Δ 중앙값 %+.1f분 (사분위 %+.1f ~ %+.1f), |Δ| 중앙값 %.1f분\n", deltas[len(deltas)/2],
		deltas[len(deltas)/4], deltas[len(deltas)*3/4], abs[len(abs)/2])
	valid := len(deltas)
	fmt.Fprintf(builder, "- ODsay 1순위 수단열이 우리 상위 3개 안: %d/%d (%.0f%%)\n\n",
		match, valid, 100*float64(match)/float64(valid))
}

func findRepositoryRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, ".env.example")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("레포 루트 없음")
		}
		directory = parent
	}
}

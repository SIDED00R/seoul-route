// odcompare는 대표 구간의 Planner와 ODsay 결과를 docs/eval이나 -output 폴더에 기록한다.
// -ref를 주면 ODsay를 호출하지 않고 기존 기준값을 재사용한다.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/config"
	"github.com/SIDED00R/seoul-route/backend/internal/crossing"
	"github.com/SIDED00R/seoul-route/backend/internal/otp"
	"github.com/SIDED00R/seoul-route/backend/internal/railpattern"
	"github.com/SIDED00R/seoul-route/backend/internal/realtime"
	"github.com/SIDED00R/seoul-route/backend/internal/route"
)

var linePattern = regexp.MustCompile(`([0-9]+호선|신분당선|공항철도|수인분당선|분당선|경의중앙선|경춘선|경강선|우이신설선|서해선|GTX-A|김포골드라인|신림선)`)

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
	output := flag.String("output", "", "결과를 쓸 폴더. 비우면 레포의 docs/eval")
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
	if err := write(rows, *output, started, depart, *reference); err != nil {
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
		year, month, dayOfMonth := time.Now().Date()
		if on != "" {
			day, err := time.ParseInLocation("2006-01-02", on, time.Local)
			if err != nil {
				fmt.Fprintln(os.Stderr, "-on 은 YYYY-MM-DD 형식이다:", on)
				os.Exit(2)
			}
			year, month, dayOfMonth = day.Date()
		}
		departure := time.Date(year, month, dayOfMonth, clock.Hour(), clock.Minute(), 0, 0, time.Local)
		depart = &departure
	}
	return depart
}

// newPlanner 는 서버(cmd/api)와 같은 조건(역 안 환승 시간, 횡단보도 대기, 역 앵커링, 실시간 보정)의 Planner 를 만든다.
func newPlanner(ctx context.Context, settings config.Config) *route.Planner {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	otpClient := &otp.Client{URL: settings.OTPURL, HTTP: &http.Client{Timeout: 90 * time.Second}}
	planner := &route.Planner{OTP: otpClient, CrossingSeconds: crossing.ExpectedWaitSeconds}
	if transfers, err := otp.LoadTransferTimes(settings.GTFSZip); err != nil {
		log.Warn("transfer times disabled", "path", settings.GTFSZip, "err", err)
	} else {
		otpClient.TransferTimes, planner.TransferTimes = transfers, transfers
	}
	if index, err := crossing.Load(settings.CrossingsCSV); err != nil {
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
		corrector.Bus = &realtime.BusClient{Key: settings.BusArrivalKey, HTTP: realtimeHTTP,
			Gyeonggi: &realtime.GyeonggiBusClient{Key: settings.BusArrivalKey, HTTP: realtimeHTTP}}
	}
	if settings.SubwayRealtimeKey != "" {
		corrector.Subway = &realtime.SubwayClient{Key: settings.SubwayRealtimeKey, HTTP: realtimeHTTP}
		patterns, err := railpattern.Load(settings.RailPatternsJSON)
		if err != nil {
			log.Warn("rail patterns disabled", "path", settings.RailPatternsJSON, "err", err)
			patterns = &railpattern.Index{}
		}
		corrector.Patterns = patterns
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
	} else if len(itineraries) == 0 { // 실시간 보정이 운행이 끝난 후보를 모두 뺐다
		row.Err = "ours: 탈 수 있는 후보 없음"
	} else {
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

// normalizeLine 은 "서울4호선"·"수도권 4호선"·"9호선(급행)" → "4호선"/"9호선". 버스 번호는 그대로.
func normalizeLine(text string) string {
	if matched := linePattern.FindString(text); matched != "" {
		if matched == "분당선" {
			return "수인분당선"
		}
		return matched
	}
	return strings.TrimSpace(text)
}

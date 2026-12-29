package ktdb

import (
	_ "embed"
	"encoding/csv"
	"math"
	"strconv"
	"strings"
)

// walkedTransfersCSV 는 노선을 갈아타는 데 걸리는 시간(분)이다. article 은 걸어서 잰 철도경제신문 기사 번호이고, 빈칸은 잰
// 기록이 없어 파일럿이 분 단위로 준 값을 옮긴 행이다. 역과 노선 이름은 사람이 찾아보기 위한 것이고 짝은 stop_id 로 찾는다.
//
//go:embed walked_transfers.csv
var walkedTransfersCSV string

const (
	surveyMetersPerSecond = 5.0 / 3.6 // 기사가 시간을 잰 걸음(시속 5km)
	walkMetersPerSecond   = 1.23      // 경로 탐색의 기본 걸음(otp/router-config.json walk.speed)
	// OTP 가 환승마다 통로 시간에 더하는 여유. backend/internal/otp 의 TransferSlackSeconds 와 같은 값이다.
	transferSlackSeconds = 120
)

type walkedTransfer struct {
	fromStopID, toStopID string
	passageSeconds       int // 걸리는 시간에서 transferSlackSeconds 를 뺀 값. GTFS 통로 시간은 양수라 최소 1이다.
}

var walkedTransfers = mustParseWalkedTransfers(walkedTransfersCSV)

func mustParseWalkedTransfers(data string) []walkedTransfer {
	records, err := csv.NewReader(strings.NewReader(data)).ReadAll()
	if err != nil {
		panic("ktdb: walked_transfers.csv 파싱 실패: " + err.Error())
	}
	var out []walkedTransfer
	for _, record := range records[1:] {
		least, leastErr := strconv.ParseFloat(record[5], 64)
		most, mostErr := strconv.ParseFloat(record[6], 64)
		if leastErr != nil || mostErr != nil {
			panic("ktdb: walked_transfers.csv 의 분이 숫자가 아니다: " + strings.Join(record, ","))
		}
		// 최소와 최대는 내린 칸에 따른 차이라 가운데를 쓴다.
		seconds := (least + most) / 2 * 60 * surveyMetersPerSecond / walkMetersPerSecond
		out = append(out, walkedTransfer{fromStopID: record[3], toStopID: record[4],
			passageSeconds: max(1, int(math.Round(seconds))-transferSlackSeconds)})
	}
	return out
}

// applyWalkedTransfers 는 transfers 행의 min_transfer_time 을 walked 의 값으로 양방향 모두 바꾼다. 반환: 어느 방향의 행도 없어
// 넣지 못한 짝(stop_id 두 개) — 파일럿이 바뀐 것이니 목록을 다시 본다.
func applyWalkedTransfers(transfers []Row, walked []walkedTransfer) (missed []string) {
	byStops := map[[2]string][]Row{}
	for _, row := range transfers {
		stops := [2]string{row["from_stop_id"], row["to_stop_id"]}
		byStops[stops] = append(byStops[stops], row)
	}
	for _, transfer := range walked {
		rows := append(byStops[[2]string{transfer.fromStopID, transfer.toStopID}],
			byStops[[2]string{transfer.toStopID, transfer.fromStopID}]...)
		if len(rows) == 0 {
			missed = append(missed, transfer.fromStopID+"↔"+transfer.toStopID)
		}
		for _, row := range rows {
			row["min_transfer_time"] = strconv.Itoa(transfer.passageSeconds)
		}
	}
	return missed
}

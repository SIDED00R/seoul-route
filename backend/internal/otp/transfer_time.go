package otp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/gtfszip"
)

// TransferSlackSeconds: OTP 가 환승마다 내린 뒤 다음 탑승까지 더 두는 여유(초). transfers.txt 에 행이 있는 승강장끼리
// 바로 잇는 통로의 시간에는 이미 들어 있고, 출입구를 거치는 통로와 그 밖의 leg 시간에는 들어 있지 않다.
// OTP 2.10 기본 transferSlack PT2M — router-config 에서 바꾸면 같이 바꾼다.
const TransferSlackSeconds = 120

// TransferTimes 는 역 안에서 (내린 승강장, 탈 승강장) stop_id 마다 갈아타는 데 걸리는 시간(초)이다.
type TransferTimes map[[2]string]float64

// LoadTransferTimes 는 생성 GTFS zip 의 transfers.txt 를 읽는다. 그 min_transfer_time 은 걸리는 시간에서
// TransferSlackSeconds 를 뺀 값이다(gtfs/internal/ktdb/walked_transfers.go).
func LoadTransferTimes(zipPath string) (TransferTimes, error) {
	zipReader, err := gtfszip.Open(zipPath)
	if err != nil {
		return nil, err
	}
	defer zipReader.Close()
	rows, found, err := zipReader.Rows("transfers.txt")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("transfers.txt 없음")
	}
	out := TransferTimes{}
	for _, row := range rows {
		seconds, err := strconv.ParseFloat(row["min_transfer_time"], 64)
		if err != nil {
			return nil, fmt.Errorf("transfers.txt min_transfer_time %q: %w", row["min_transfer_time"], err)
		}
		out[[2]string{row["from_stop_id"], row["to_stop_id"]}] = seconds + TransferSlackSeconds
	}
	return out, nil
}

// Seconds 는 승강장 fromStopID 에서 toStopID(gtfsId)로 갈아타는 데 걸리는 시간이다. 표에 없는 짝이면 false.
func (t TransferTimes) Seconds(fromStopID, toStopID string) (float64, bool) {
	_, from, _ := strings.Cut(fromStopID, ":")
	_, to, _ := strings.Cut(toStopID, ":")
	seconds, ok := t[[2]string{from, to}]
	return seconds, ok
}

// setTransferTimes 는 대중교통에서 내려 걷는 역 안 통로 leg 의 소요와 끝 시각을 갈아타는 데 걸리는 시간으로 바꾼다. OTP 는
// 다른 승강장이나 출입구를 거치는 가장 짧은 통로의 시간을 싣는다. 첫 leg 인 통로는 환승이 아니라 그대로 둔다.
// TransferTimes 가 nil 이면 바꾸지 않는다. 승강장끼리 바로 잇는 통로의 시간에는 여유가 들어 있어, 더하면 두 번 붙는다.
func (c *Client) setTransferTimes(legs []Leg) {
	if c.TransferTimes == nil {
		return
	}
	for i := 1; i < len(legs); i++ {
		leg := &legs[i]
		if !leg.InStation || !legs[i-1].TransitLeg {
			continue
		}
		seconds, ok := c.TransferTimes.Seconds(leg.FromStopID, leg.ToStopID)
		if !ok {
			seconds = leg.DurationSeconds + TransferSlackSeconds
		}
		leg.DurationSeconds = seconds
		if start, err := time.Parse(time.RFC3339, leg.Start); err == nil {
			leg.End = start.Add(time.Duration(seconds * float64(time.Second))).Format(time.RFC3339)
		}
	}
}

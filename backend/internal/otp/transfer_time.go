package otp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/gtfszip"
)

// TransferSlackSeconds: OTP 가 환승마다 내린 뒤 다음 탑승까지 더 두는 여유(초). leg 시간에는 들어 있지 않다.
// OTP 2.10 기본 transferSlack PT2M — router-config 에서 바꾸면 같이 바꾼다.
const TransferSlackSeconds = 120

// LoadMinTransferSeconds 는 생성 GTFS zip 의 transfers.txt 에서 (내린 승강장, 탈 승강장) stop_id → min_transfer_time(초)을
// 읽는다. 갈아타는 데 걸리는 시간에서 TransferSlackSeconds 를 뺀 값이다(gtfs/internal/ktdb/walked_transfers.go).
func LoadMinTransferSeconds(zipPath string) (map[[2]string]float64, error) {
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
	out := map[[2]string]float64{}
	for _, row := range rows {
		seconds, err := strconv.ParseFloat(row["min_transfer_time"], 64)
		if err != nil {
			return nil, fmt.Errorf("transfers.txt min_transfer_time %q: %w", row["min_transfer_time"], err)
		}
		out[[2]string{row["from_stop_id"], row["to_stop_id"]}] = seconds
	}
	return out, nil
}

// setTransferTime 은 역 안 환승 통로 leg 의 소요와 끝 시각을 갈아타는 데 걸리는 시간으로 바꾼다. OTP 는 탈 수 있는 열차를
// 이 시간으로 고르지만, leg 에는 다른 승강장이나 출입구를 거치는 가장 짧은 통로의 시간만 싣는다.
func (c *Client) setTransferTime(leg *Leg) {
	if !leg.InStation {
		return
	}
	seconds, ok := c.MinTransferSeconds[[2]string{stopID(leg.FromStopID), stopID(leg.ToStopID)}]
	if !ok {
		seconds = leg.DurationSeconds
	}
	leg.DurationSeconds = seconds + TransferSlackSeconds
	if start, err := time.Parse(time.RFC3339, leg.Start); err == nil {
		leg.End = start.Add(time.Duration(leg.DurationSeconds * float64(time.Second))).Format(time.RFC3339)
	}
}

// stopID 는 gtfsId 에서 feed 이름을 뗀 GTFS stop_id 다("seoul:RS_A" → "RS_A").
func stopID(gtfsID string) string {
	_, id, _ := strings.Cut(gtfsID, ":")
	return id
}

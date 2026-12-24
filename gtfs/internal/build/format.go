package build

import (
	"strconv"
	"strings"
)

func parseFloat(text string) float64 {
	value, _ := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return value
}

func formatCoordinate(degrees float64) string { return strconv.FormatFloat(degrees, 'f', 6, 64) }

// formatDistance: 좌표를 소수 6자리로 쓰므로 서로 다른 두 점은 약 0.08m 이상 떨어져 있다. 0.01m 단위면 이웃 점의 거리가 같아지지 않는다.
func formatDistance(meters float64) string { return strconv.FormatFloat(meters, 'f', 2, 64) }

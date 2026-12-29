package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SIDED00R/seoul-route/backend/internal/config"
)

func mark(matched bool) string {
	if matched {
		return "top3✓"
	}
	return "top3✗"
}

// write 는 directory 에 <시각>.md·.json 을 쓴다. directory 가 비면 레포의 docs/eval 이다.
func write(rows []row, directory string, started time.Time, depart *time.Time, reference string) error {
	if directory == "" {
		root, err := config.FindRepositoryRoot()
		if err != nil {
			return err
		}
		directory = filepath.Join(root, "docs", "eval")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	base := filepath.Join(directory, started.Format("2006-01-02-150405"))
	encoded, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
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
	matchCount, validCount := 0, 0
	for _, row := range rows {
		if row.Err != "" {
			continue
		}
		validCount++
		deltas = append(deltas, row.DeltaMinutes)
		if row.Top3Match {
			matchCount++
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
		"소요 = 출발부터 도착(출발 대기 제외, ODsay totalTime 과 같은 기준). Δ = 우리 − ODsay(분).\n\n", len(rows), validCount, when, source)
	if validCount > 0 {
		writeDeltaSummary(&builder, deltas, matchCount)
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
func writeDeltaSummary(builder *strings.Builder, deltas []float64, matchCount int) {
	sort.Float64s(deltas)
	absoluteDeltas := append([]float64(nil), deltas...)
	for i := range absoluteDeltas {
		if absoluteDeltas[i] < 0 {
			absoluteDeltas[i] = -absoluteDeltas[i]
		}
	}
	sort.Float64s(absoluteDeltas)
	fmt.Fprintf(builder, "- Δ 중앙값 %+.1f분 (사분위 %+.1f ~ %+.1f), |Δ| 중앙값 %.1f분\n", calculateMedian(deltas),
		deltas[len(deltas)/4], deltas[len(deltas)*3/4], calculateMedian(absoluteDeltas))
	validCount := len(deltas)
	fmt.Fprintf(builder, "- ODsay 1순위 수단열이 우리 상위 3개 안: %d/%d (%.0f%%)\n\n",
		matchCount, validCount, 100*float64(matchCount)/float64(validCount))
}

// calculateMedian 은 정렬된 값의 중앙값이다. 짝수 개면 가운데 두 값의 평균이다.
func calculateMedian(sorted []float64) float64 {
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

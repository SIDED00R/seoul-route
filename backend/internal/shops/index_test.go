package shops

import "testing"

// 서울 위도에서 경도 0.001° ≈ 88m.
var sample = New([]Shop{
	{ID: "1", Name: "무교동북어국집", Latitude: 37.5677, Longitude: 126.9798},
	{ID: "2", Name: "원조무교동북어", Latitude: 37.5000, Longitude: 127.0000},
	{ID: "3", Name: "스타벅스 먼점", Latitude: 37.5000, Longitude: 127.0100},
	{ID: "4", Name: "스타벅스 앞점", Latitude: 37.5000, Longitude: 127.0010},
	{ID: "5", Name: "GS25 가나점", Latitude: 37.5000, Longitude: 127.0000},
	{ID: "6", Name: "동북보험대리점", Latitude: 37.5677, Longitude: 126.9790},
})

func TestIndexSearch(t *testing.T) {
	t.Run("far_prefix_match_ranks_before_near_partial_match", checkIndexSearchFarPrefixMatchRanksBeforeNearPartialMatch)
	t.Run("located_prefix_matches_ranked_by_distance", checkIndexSearchLocatedPrefixMatchesRankedByDistance)
	t.Run("query_ignores_spaces_and_case", checkIndexSearchQueryIgnoresSpacesAndCase)
	t.Run("limit_keeps_nearest_with_distance", checkIndexSearchLimitKeepsNearestWithDistance)
}

func checkIndexSearchFarPrefixMatchRanksBeforeNearPartialMatch(t *testing.T) {
	got := sample.Search("무교동북", 37.5, 127.0, true, 10)
	if len(got) != 2 || got[0].Name != "무교동북어국집" || got[1].Name != "원조무교동북어" {
		t.Errorf("got %+v, want 무교동북어국집, 원조무교동북어", got)
	}
}

func checkIndexSearchLocatedPrefixMatchesRankedByDistance(t *testing.T) {
	got := sample.Search("스타벅", 37.5, 127.0, true, 10)
	if len(got) != 2 || got[0].Name != "스타벅스 앞점" || got[1].Name != "스타벅스 먼점" {
		t.Errorf("got %+v, want 스타벅스 앞점, 스타벅스 먼점", got)
	}
}

func checkIndexSearchQueryIgnoresSpacesAndCase(t *testing.T) {
	got := sample.Search("gs 25", 37.5, 127.0, false, 10)
	if len(got) != 1 || got[0].Name != "GS25 가나점" {
		t.Errorf("got %+v, want GS25 가나점", got)
	}
}

func checkIndexSearchLimitKeepsNearestWithDistance(t *testing.T) {
	got := sample.Search("스타벅", 37.5, 127.0, true, 1)
	if len(got) != 1 || got[0].Name != "스타벅스 앞점" || got[0].DistanceMeters < 80 || got[0].DistanceMeters > 95 {
		t.Errorf("got %+v, want 스타벅스 앞점 about 88m away", got)
	}
}

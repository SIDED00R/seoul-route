package shops

import (
	"os"
	"path/filepath"
	"testing"
)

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
	t.Run("unlocated_equal_length_names_keep_list_order", checkIndexSearchUnlocatedEqualLengthNamesKeepListOrder)
	t.Run("query_ignores_spaces_and_case", checkIndexSearchQueryIgnoresSpacesAndCase)
	t.Run("one_rune_query_returns_none", checkIndexSearchOneRuneQueryReturnsNone)
	t.Run("unmatched_query_returns_none", checkIndexSearchUnmatchedQueryReturnsNone)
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

func checkIndexSearchUnlocatedEqualLengthNamesKeepListOrder(t *testing.T) {
	got := sample.Search("스타벅", 37.5, 127.0, false, 10)
	if len(got) != 2 || got[0].Name != "스타벅스 먼점" || got[1].Name != "스타벅스 앞점" {
		t.Errorf("got %+v, want 스타벅스 먼점, 스타벅스 앞점", got)
	}
}

func checkIndexSearchQueryIgnoresSpacesAndCase(t *testing.T) {
	got := sample.Search("gs 25", 37.5, 127.0, false, 10)
	if len(got) != 1 || got[0].Name != "GS25 가나점" {
		t.Errorf("got %+v, want GS25 가나점", got)
	}
}

func checkIndexSearchOneRuneQueryReturnsNone(t *testing.T) {
	if got := sample.Search("스", 37.5, 127.0, false, 10); len(got) != 0 {
		t.Errorf("got %+v, want none", got)
	}
}

func checkIndexSearchUnmatchedQueryReturnsNone(t *testing.T) {
	if got := sample.Search("없는가게", 37.5, 127.0, false, 10); len(got) != 0 {
		t.Errorf("got %+v, want none", got)
	}
}

func checkIndexSearchLimitKeepsNearestWithDistance(t *testing.T) {
	got := sample.Search("스타벅", 37.5, 127.0, true, 1)
	if len(got) != 1 || got[0].Name != "스타벅스 앞점" || got[0].DistanceMeters < 80 || got[0].DistanceMeters > 95 {
		t.Errorf("got %+v, want 스타벅스 앞점 about 88m away", got)
	}
}

func TestLoad(t *testing.T) {
	directory := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := write("good.csv", "id,name,branch,category,address,lon,lat\n"+
		"A1,스타벅스,무교로점,카페,서울특별시 중구 무교로 15,126.9790000,37.5680000\n"+
		"A2,무교동북어국집,,백반/한정식,서울특별시 중구 을지로1길 38,126.9798518,37.5677434\n")

	t.Run("columns_mapped_to_shop_fields", func(t *testing.T) { checkLoadColumnsMappedToShopFields(t, good) })
	t.Run("branch_joined_to_name", func(t *testing.T) { checkLoadBranchJoinedToName(t, good) })
	t.Run("unexpected_header_returns_error", func(t *testing.T) { checkLoadUnexpectedHeaderReturnsError(t, write) })
	t.Run("broken_coordinate_returns_error", func(t *testing.T) { checkLoadBrokenCoordinateReturnsError(t, write) })
}

func checkLoadColumnsMappedToShopFields(t *testing.T, good string) {
	x, err := Load(good)
	if err != nil {
		t.Fatal(err)
	}
	got := x.Search("북어", 0, 0, false, 10)
	if len(got) != 1 || got[0].ID != "A2" || got[0].Name != "무교동북어국집" || got[0].Category != "백반/한정식" ||
		got[0].Address != "서울특별시 중구 을지로1길 38" || got[0].Latitude != 37.5677434 || got[0].Longitude != 126.9798518 {
		t.Fatalf("got %+v", got)
	}
}

func checkLoadBranchJoinedToName(t *testing.T, good string) {
	x, err := Load(good)
	if err != nil {
		t.Fatal(err)
	}
	if got := x.Search("스타벅스무교", 0, 0, false, 10); len(got) != 1 || got[0].Name != "스타벅스 무교로점" {
		t.Errorf("got %+v, want 스타벅스 무교로점", got)
	}
}

func checkLoadUnexpectedHeaderReturnsError(t *testing.T, write func(name, body string) string) {
	if _, err := Load(write("bad.csv", "id,name,lat,lon\nA1,가,37.5,127\n")); err == nil {
		t.Error("Load = nil error, want error")
	}
}

func checkLoadBrokenCoordinateReturnsError(t *testing.T, write func(name, body string) string) {
	if _, err := Load(write("coord.csv", "id,name,branch,category,address,lon,lat\nA1,가,,,,x,37.5\n")); err == nil {
		t.Error("Load = nil error, want error")
	}
}

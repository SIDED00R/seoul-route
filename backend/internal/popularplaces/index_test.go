package popularplaces

import (
	"reflect"
	"testing"
)

var sample = New([]Place{
	{Name: "타임스트림", Score: 5},
	{Name: "타임스퀘어", Score: 300},
	{Name: "타임", Score: 40},
	{Name: "타이베리아", Score: 7},
	{Name: "과천과학관", Score: 9},
	{Name: "N서울타워", Score: 100},
})

func TestIndexComplete(t *testing.T) {
	cases := []struct {
		name, query    string
		want           []Place
		wantExactScore int
	}{
		{"prefix_returns_best_known_first", "타임스", []Place{{"타임스퀘어", 300}, {"타임스트림", 5}}, 0},
		{"next_initial_shown_as_final_consonant_completes", "타임슼", []Place{{"타임스퀘어", 300}}, 0},
		{"half_typed_compound_vowel_completes", "고", []Place{{"과천과학관", 9}}, 0},
		{"name_itself_is_scored_but_not_returned", "타임", []Place{{"타임스퀘어", 300}, {"타임스트림", 5}}, 40},
		{"case_and_spaces_are_ignored", "n 서울", []Place{{"N서울타워", 100}}, 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, exactScore := sample.Complete(testCase.query, 2)
			if !reflect.DeepEqual(got, testCase.want) || exactScore != testCase.wantExactScore {
				t.Errorf("got %+v, %d, want %+v, %d", got, exactScore, testCase.want, testCase.wantExactScore)
			}
		})
	}
}

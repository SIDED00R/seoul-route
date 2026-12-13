package auth

import "testing"

func TestEmailAllowlist(t *testing.T) {
	cases := []struct {
		name     string
		list     string
		email    string
		verified bool
		want     bool
	}{
		{"blank_entries_only_allows_unverified_anyone", " , ,", "anyone@example.com", false, true},
		{"listed_email_ignoring_case_and_spaces_allowed", " Dev.Tester@Gmail.com , me@example.com",
			" DEV.TESTER@gmail.com ", true, true},
		{"listed_but_unverified_email_rejected", " Dev.Tester@Gmail.com , me@example.com", "me@example.com", false,
			false},
		{"unlisted_email_rejected", " Dev.Tester@Gmail.com , me@example.com", "other@example.com", true, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := ParseEmailAllowlist(testCase.list).Allows(testCase.email, testCase.verified); got != testCase.want {
				t.Errorf("Allows(%q, %v) = %v, want %v", testCase.email, testCase.verified, got, testCase.want)
			}
		})
	}
}

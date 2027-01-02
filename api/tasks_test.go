package api

import "testing"

func TestParseListPagination(t *testing.T) {
	limit, offset, invalid := parseListPagination(map[string][]string{
		"limit":  {"25"},
		"offset": {"50"},
	})
	if invalid != "" || limit != 25 || offset != 50 {
		t.Fatalf("parseListPagination() = (%d, %d, %q), want (25, 50, \"\")", limit, offset, invalid)
	}

	limit, offset, invalid = parseListPagination(map[string][]string{})
	if invalid != "" || limit != 0 || offset != 0 {
		t.Fatalf("parseListPagination(empty) = (%d, %d, %q), want (0, 0, \"\")", limit, offset, invalid)
	}

	for _, query := range []map[string][]string{
		{"limit": {"-1"}},
		{"limit": {"abc"}},
		{"offset": {"-2"}},
		{"offset": {"abc"}},
	} {
		if _, _, invalid := parseListPagination(query); invalid == "" {
			t.Fatalf("parseListPagination(%v) accepted invalid value", query)
		}
	}
}

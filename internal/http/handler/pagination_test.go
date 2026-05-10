package handler

import "testing"

func TestParseListPaginationDefaultsMissingValues(t *testing.T) {
	page, pageSize, err := parseListPagination("", "")
	if err != nil {
		t.Fatalf("parseListPagination() error = %v, want nil", err)
	}
	if page != 1 || pageSize != defaultListPageSize {
		t.Fatalf("parseListPagination() = (%d, %d), want (1, %d)", page, pageSize, defaultListPageSize)
	}
}

func TestParseListPaginationRejectsInvalidOrNegativeValues(t *testing.T) {
	tests := []struct {
		name        string
		pageRaw     string
		pageSizeRaw string
	}{
		{name: "negative page", pageRaw: "-1", pageSizeRaw: "10"},
		{name: "zero page size", pageRaw: "1", pageSizeRaw: "0"},
		{name: "negative page size", pageRaw: "1", pageSizeRaw: "-10"},
		{name: "non numeric page", pageRaw: "abc", pageSizeRaw: "10"},
		{name: "non numeric page size", pageRaw: "1", pageSizeRaw: "abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parseListPagination(tc.pageRaw, tc.pageSizeRaw); err == nil {
				t.Fatalf("parseListPagination(%q, %q) error = nil, want non-nil", tc.pageRaw, tc.pageSizeRaw)
			}
		})
	}
}

func TestParseListPaginationClampsPageSize(t *testing.T) {
	page, pageSize, err := parseListPagination("2", "200")
	if err != nil {
		t.Fatalf("parseListPagination() error = %v, want nil", err)
	}
	if page != 2 || pageSize != maxListPageSize {
		t.Fatalf("parseListPagination() = (%d, %d), want (2, %d)", page, pageSize, maxListPageSize)
	}
}

package handler

import (
	"errors"
	"strconv"
	"strings"
)

const defaultListPageSize = 10

func parseListPagination(pageRaw string, pageSizeRaw string) (int, int, error) {
	pageRaw = strings.TrimSpace(pageRaw)
	pageSizeRaw = strings.TrimSpace(pageSizeRaw)

	page := 1
	if pageRaw != "" {
		nextPage, err := strconv.Atoi(pageRaw)
		if err != nil || nextPage <= 0 {
			return 0, 0, errors.New("invalid pagination")
		}
		page = nextPage
	}

	pageSize := defaultListPageSize
	if pageSizeRaw != "" {
		nextPageSize, err := strconv.Atoi(pageSizeRaw)
		if err != nil || nextPageSize <= 0 {
			return 0, 0, errors.New("invalid pagination")
		}
		if nextPageSize > maxListPageSize {
			pageSize = maxListPageSize
		} else {
			pageSize = nextPageSize
		}
	}

	return page, pageSize, nil
}

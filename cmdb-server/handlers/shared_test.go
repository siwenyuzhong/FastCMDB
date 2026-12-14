package handlers

import (
	"net/http/httptest"
	"testing"
)

// per_page 超上限时钳到 MaxPerPage，而不是退回 DefaultPerPage：
// 前端「导出到模型」用 per_page=5000 分页取全量，退回 20 会导致命中 70 条只导出前 20 条。
func TestParsePaginationClampsOversizedPerPage(t *testing.T) {
	cases := []struct {
		query       string
		wantPage    int
		wantPerPage int
	}{
		{"", 1, DefaultPerPage},
		{"?per_page=5000", 1, MaxPerPage},
		{"?page=3&per_page=5000", 3, MaxPerPage},
		{"?per_page=200", 1, 200},
		{"?per_page=0", 1, DefaultPerPage},
		{"?per_page=-5", 1, DefaultPerPage},
		{"?per_page=abc", 1, DefaultPerPage},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/model-instances"+c.query, nil)
		page, perPage := ParsePagination(r)
		if page != c.wantPage || perPage != c.wantPerPage {
			t.Fatalf("%q: got page=%d perPage=%d, want page=%d perPage=%d",
				c.query, page, perPage, c.wantPage, c.wantPerPage)
		}
	}
}

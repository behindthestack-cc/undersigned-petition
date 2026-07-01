package web

import "testing"

func TestPaginate(t *testing.T) {
	tests := []struct {
		name    string
		total   int
		page    int
		perPage int
		want    Pagination
	}{
		{
			name:    "empty result set yields 1 total page",
			total:   0, page: 1, perPage: 20,
			want: Pagination{Page: 1, PrevPage: 0, NextPage: 0, TotalPages: 1, PerPage: 20},
		},
		{
			name:    "exact multiple of perPage",
			total:   20, page: 1, perPage: 10,
			want: Pagination{Page: 1, PrevPage: 0, NextPage: 2, TotalPages: 2, PerPage: 10},
		},
		{
			name:    "one over a page boundary",
			total:   21, page: 1, perPage: 10,
			want: Pagination{Page: 1, PrevPage: 0, NextPage: 2, TotalPages: 3, PerPage: 10},
		},
		{
			name:    "last page yields NextPage == 0",
			total:   21, page: 3, perPage: 10,
			want: Pagination{Page: 3, PrevPage: 2, NextPage: 0, TotalPages: 3, PerPage: 10},
		},
		{
			name:    "page below 1 is clamped to 1",
			total:   10, page: 0, perPage: 10,
			want: Pagination{Page: 1, PrevPage: 0, NextPage: 0, TotalPages: 1, PerPage: 10},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := paginate(tc.total, tc.page, tc.perPage)
			if got != tc.want {
				t.Errorf("paginate(%d, %d, %d) = %+v, want %+v",
					tc.total, tc.page, tc.perPage, got, tc.want)
			}
		})
	}
}

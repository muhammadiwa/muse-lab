package domain

import "testing"

func TestPageRequestNormalized(t *testing.T) {
	cases := []struct {
		in   PageRequest
		want PageRequest
	}{
		{PageRequest{}, PageRequest{Page: 1, PerPage: DefaultPerPage}},
		{PageRequest{Page: 0, PerPage: 0}, PageRequest{Page: 1, PerPage: DefaultPerPage}},
		{PageRequest{Page: -3, PerPage: -1}, PageRequest{Page: 1, PerPage: DefaultPerPage}},
		{PageRequest{Page: 2, PerPage: 6}, PageRequest{Page: 2, PerPage: 6}},
		{PageRequest{Page: 1, PerPage: MaxPerPage + 50}, PageRequest{Page: 1, PerPage: MaxPerPage}},
	}
	for _, c := range cases {
		if got := c.in.Normalized(); got != c.want {
			t.Fatalf("Normalized(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestPageMetaAndOffset(t *testing.T) {
	meta := NewPageMeta(PageRequest{Page: 2, PerPage: 6}, 13)
	if meta != (PageMeta{Page: 2, PerPage: 6, TotalItems: 13, TotalPages: 3}) {
		t.Fatalf("meta = %+v", meta)
	}
	if got := (PageRequest{Page: 2, PerPage: 6}).Offset(); got != 6 {
		t.Fatalf("offset = %d, want 6", got)
	}
	empty := NewPageMeta(PageRequest{Page: 1, PerPage: 20}, 0)
	if empty.TotalPages != 0 {
		t.Fatalf("empty total pages = %d, want 0", empty.TotalPages)
	}
	res := NewPageResult[int](nil, PageRequest{Page: 1, PerPage: 5}, 3)
	if res.Items == nil || len(res.Items) != 0 {
		t.Fatalf("empty result items = %v", res.Items)
	}
}

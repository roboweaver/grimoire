package content

import (
	"context"
	"reflect"
	"testing"

	"github.com/roboweaver/grimoire/internal/domain"
)

func TestSearchPage(t *testing.T) {
	ctx := context.Background()
	fake := &fakePostSearcher{rows: []domain.Post{{ID: 11}}, total: 23}
	s := NewSearchService(fake, fakeSearchTerms{}, nil)

	rows, pg, err := s.SearchPage(ctx, PostSearchInput{Search: "red"}, 2, 10)
	if err != nil {
		t.Fatalf("SearchPage: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != 11 {
		t.Fatalf("rows = %v", rows)
	}
	if want := (Page{Page: 2, PerPage: 10, Total: 23, TotalPages: 3}); pg != want {
		t.Errorf("Page = %+v, want %+v", pg, want)
	}
	if fake.got.Limit != 10 || fake.got.Offset != 10 {
		t.Errorf("Limit=%d Offset=%d, want 10 and 10", fake.got.Limit, fake.got.Offset)
	}
	if !fake.got.ExcludeProtected {
		t.Error("anonymous page must exclude protected rows")
	}

	if _, _, err := s.SearchPage(ctx, PostSearchInput{Search: "red", Authenticated: true}, 1, 10); err != nil {
		t.Fatal(err)
	}
	if fake.got.ExcludeProtected {
		t.Error("authenticated page must not exclude protected rows")
	}

	// A clamped perPage and page below 1.
	_, pg, err = s.SearchPage(ctx, PostSearchInput{Search: "red"}, 0, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if pg.Page != 1 || pg.PerPage != MaxPerPage || fake.got.Limit != MaxPerPage || fake.got.Offset != 0 {
		t.Errorf("clamp: pg=%+v got=%+v", pg, fake.got)
	}

	empty := NewSearchService(&fakePostSearcher{total: 0}, fakeSearchTerms{}, nil)
	rows, pg, err = empty.SearchPage(ctx, PostSearchInput{Search: "none"}, 3, 10)
	if err != nil {
		t.Fatal(err)
	}
	if rows == nil || len(rows) != 0 || !reflect.DeepEqual(pg, Page{}) {
		t.Errorf("empty: rows=%v pg=%+v, want empty slice and zero Page", rows, pg)
	}
}

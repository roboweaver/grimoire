package content

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/routing"
)

// M24 task 13.1: SearchService over fake PostSearcher and TermReader ports.

type fakePostSearcher struct {
	got   domain.PostSearchFilter
	rows  []domain.Post
	total int
}

func (f *fakePostSearcher) SearchPublished(_ context.Context, flt domain.PostSearchFilter) ([]domain.Post, error) {
	f.got = flt
	return f.rows, nil
}

func (f *fakePostSearcher) CountSearchPublished(_ context.Context, flt domain.PostSearchFilter) (int, error) {
	f.got = flt
	return f.total, nil
}

type fakeSearchTerms struct {
	byTax map[string][]domain.Term
}

func (f fakeSearchTerms) ListByTaxonomy(_ context.Context, tax string) ([]domain.Term, error) {
	return f.byTax[tax], nil
}

func (f fakeSearchTerms) TermsByIDs(context.Context, []int64) ([]domain.Term, error) {
	return nil, nil
}

func searchRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	yes, no := true, false
	reg, err := registry.Build(config.ContentConfig{
		PostTypes: []config.PostTypeConfig{
			{Name: "handbook", Public: &yes, Slug: "handbook", WithFront: &yes, CapabilityType: "handbook"},
			{Name: "secret", Public: &no, CapabilityType: "secret"},
			{Name: "guide", Public: &yes, Slug: "guide", WithFront: &yes, CapabilityType: "guide"},
		},
		Taxonomies: []config.TaxonomyConfig{
			{Name: "topic", Public: &yes, Slug: "topic", WithFront: &yes, ObjectTypes: []string{"post"}},
			{Name: "hidden", Public: &no, ObjectTypes: []string{"post"}},
		},
	}, st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	return reg
}

func TestSearchServiceSubtypes(t *testing.T) {
	s := NewSearchService(&fakePostSearcher{}, fakeSearchTerms{}, searchRegistry(t))
	if got, want := s.PostSubtypes(), []string{"post", "page", "handbook", "guide"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("PostSubtypes = %v, want %v", got, want)
	}
	if got, want := s.TermSubtypes(), []string{"category", "post_tag", "topic"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("TermSubtypes = %v, want %v", got, want)
	}
	nilReg := NewSearchService(&fakePostSearcher{}, fakeSearchTerms{}, nil)
	if got, want := nilReg.PostSubtypes(), []string{"post", "page"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("PostSubtypes (no registry) = %v, want %v", got, want)
	}
}

func TestSearchServiceSearchPosts(t *testing.T) {
	ctx := context.Background()
	fake := &fakePostSearcher{rows: []domain.Post{{ID: 7}}, total: 31}
	s := NewSearchService(fake, fakeSearchTerms{}, searchRegistry(t))

	rows, total, err := s.SearchPosts(ctx, PostSearchInput{
		Search: "red -apple", Subtypes: []string{"any"}, Include: []int64{1}, Exclude: []int64{2},
		Limit: 10, Offset: 20,
	})
	if err != nil {
		t.Fatalf("SearchPosts: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != 7 || total != 31 {
		t.Fatalf("rows=%v total=%d", rows, total)
	}
	f := fake.got
	if !reflect.DeepEqual(f.Types, []string{"post", "page", "handbook", "guide"}) {
		t.Errorf("Types = %v, want any expanded", f.Types)
	}
	if want := []domain.SearchTerm{{Text: "red"}, {Text: "apple", Exclude: true}}; !reflect.DeepEqual(f.Terms, want) {
		t.Errorf("Terms = %v, want %v", f.Terms, want)
	}
	if f.Sentence != "red -apple" || f.QueryTermCount != 2 {
		t.Errorf("Sentence=%q QueryTermCount=%d", f.Sentence, f.QueryTermCount)
	}
	if !f.ExcludeProtected {
		t.Error("anonymous input must set ExcludeProtected")
	}
	if f.Limit != 10 || f.Offset != 20 || !reflect.DeepEqual(f.Include, []int64{1}) || !reflect.DeepEqual(f.Exclude, []int64{2}) {
		t.Errorf("paging or id filters not forwarded: %+v", f)
	}

	if _, _, err := s.SearchPosts(ctx, PostSearchInput{Subtypes: []string{"page"}, Authenticated: true}); err != nil {
		t.Fatalf("SearchPosts: %v", err)
	}
	if fake.got.ExcludeProtected {
		t.Error("authenticated input must not set ExcludeProtected")
	}
	if !reflect.DeepEqual(fake.got.Types, []string{"page"}) {
		t.Errorf("Types = %v, want [page]", fake.got.Types)
	}
	if fake.got.Sentence != "" || len(fake.got.Terms) != 0 {
		t.Errorf("empty search must carry no terms or sentence: %+v", fake.got)
	}
}

func TestSearchServiceSearchTerms(t *testing.T) {
	ctx := context.Background()
	terms := fakeSearchTerms{byTax: map[string][]domain.Term{
		"category": {{ID: 1, Name: "Zebra News", Slug: "zebra-news", Taxonomy: "category"}, {ID: 2, Name: "100% Pure", Slug: "pure", Taxonomy: "category"}},
		"post_tag": {{ID: 3, Name: "alpha", Slug: "zebra-tag", Taxonomy: "post_tag"}, {ID: 4, Name: "Empty", Slug: "empty", Taxonomy: "post_tag"}},
		"topic":    {{ID: 5, Name: "Alpha", Slug: "a", Taxonomy: "topic"}},
		"hidden":   {{ID: 9, Name: "Zebra hidden", Slug: "zebra-hidden", Taxonomy: "hidden"}},
	}}
	s := NewSearchService(&fakePostSearcher{}, terms, searchRegistry(t))
	ids := func(ts []domain.Term) []int64 {
		out := make([]int64, 0, len(ts))
		for _, x := range ts {
			out = append(out, x.ID)
		}
		return out
	}

	t.Run("name or slug, case-insensitive, any expands, sorted name then id", func(t *testing.T) {
		got, total, err := s.SearchTerms(ctx, TermSearchInput{Search: "ZEBRA", Subtypes: []string{"any"}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if want := []int64{3, 1}; !reflect.DeepEqual(ids(got), want) || total != 2 {
			t.Fatalf("ids=%v total=%d, want %v 2 (non-public taxonomy excluded)", ids(got), total, want)
		}
	})
	t.Run("percent is literal", func(t *testing.T) {
		got, total, _ := s.SearchTerms(ctx, TermSearchInput{Search: "100%", Subtypes: []string{"category"}, Limit: 10})
		if !reflect.DeepEqual(ids(got), []int64{2}) || total != 1 {
			t.Fatalf("ids=%v total=%d", ids(got), total)
		}
		got, _, _ = s.SearchTerms(ctx, TermSearchInput{Search: "%", Subtypes: []string{"post_tag"}, Limit: 10})
		if len(got) != 0 {
			t.Fatalf("%% matched %v", ids(got))
		}
	})
	t.Run("empty search returns every term of the chosen taxonomies, zero count included", func(t *testing.T) {
		got, total, _ := s.SearchTerms(ctx, TermSearchInput{Subtypes: []string{"post_tag", "topic"}, Limit: 10})
		if want := []int64{3, 5, 4}; !reflect.DeepEqual(ids(got), want) || total != 3 {
			t.Fatalf("ids=%v total=%d, want %v", ids(got), total, want)
		}
	})
	t.Run("include exclude and in-memory paging", func(t *testing.T) {
		got, total, _ := s.SearchTerms(ctx, TermSearchInput{Subtypes: []string{"any"}, Include: []int64{1, 2, 3, 4}, Exclude: []int64{2}, Limit: 2, Offset: 2})
		if want := []int64{1}; !reflect.DeepEqual(ids(got), want) || total != 3 {
			t.Fatalf("ids=%v total=%d, want %v 3", ids(got), total, want)
		}
		got, _, _ = s.SearchTerms(ctx, TermSearchInput{Subtypes: []string{"any"}, Limit: 5, Offset: 500})
		if len(got) != 0 {
			t.Fatalf("offset beyond total returned %v", ids(got))
		}
	})
	t.Run("the search text is trimmed of nothing but matched as typed", func(t *testing.T) {
		got, _, _ := s.SearchTerms(ctx, TermSearchInput{Search: strings.ToUpper("pure"), Subtypes: []string{"category"}, Limit: 10})
		if !reflect.DeepEqual(ids(got), []int64{2}) {
			t.Fatalf("ids=%v", ids(got))
		}
	})
}

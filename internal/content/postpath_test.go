package content

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/routing"
)

type fakePathTerms struct {
	ids   map[int64][]int64
	err   error
	calls int
}

func (f *fakePathTerms) TermsForPost(_ context.Context, postID int64, _ string) ([]int64, error) {
	f.calls++
	return f.ids[postID], f.err
}

type countingTermReader struct {
	*fakeTermWriter
	lists int
}

func (c *countingTermReader) ListByTaxonomy(ctx context.Context, tax string) ([]domain.Term, error) {
	c.lists++
	return c.fakeTermWriter.ListByTaxonomy(ctx, tax)
}

type fakePathUsers struct {
	byID  map[int64]domain.User
	err   error
	calls int
}

func (f *fakePathUsers) ByID(_ context.Context, id int64) (domain.User, error) {
	f.calls++
	if f.err != nil {
		return domain.User{}, f.err
	}
	u, ok := f.byID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

type pathFixture struct {
	terms *fakePathTerms
	graph *countingTermReader
	users *fakePathUsers
	opts  *fakeOptionRepo
	enr   *PostPathEnricher
}

func newPathFixture(assigned map[int64][]int64, graph ...domain.Term) *pathFixture {
	f := &pathFixture{
		terms: &fakePathTerms{ids: assigned},
		graph: &countingTermReader{fakeTermWriter: categoryGraph(graph...)},
		users: &fakePathUsers{byID: map[int64]domain.User{7: {ID: 7, Nicename: "rob-w"}}},
		opts:  &fakeOptionRepo{values: map[string]string{}},
	}
	f.enr = NewPostPathEnricher(f.terms, f.graph, f.users, NewOptionService(f.opts))
	return f
}

func mustParse(t *testing.T, structure string) routing.Structure {
	t.Helper()
	s, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatalf("Parse(%q): %v", structure, err)
	}
	return s
}

func TestEnrichLowestTermIDWins(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	// Name order puts "alpha" (id 9) first; the lowest term_id is "zeta" (id 3).
	orders := [][]int64{{9, 3}, {3, 9}}
	for _, ids := range orders {
		f := newPathFixture(map[int64][]int64{1: ids}, catTerm(9, 0, "alpha"), catTerm(3, 0, "zeta"))
		p := domain.Post{ID: 1, Type: "post"}
		if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
			t.Fatal(err)
		}
		assertSlugs(t, p.CategoryAncestry, []string{"zeta"})
	}
}

func TestEnrichNestedCategory(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	f := newPathFixture(map[int64][]int64{1: {2}}, catTerm(1, 0, "news"), catTerm(2, 1, "local"))
	p := domain.Post{ID: 1, Type: "post"}
	if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
		t.Fatal(err)
	}
	assertSlugs(t, p.CategoryAncestry, []string{"news", "local"})
}

func TestEnrichDefaultCategory(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	f := newPathFixture(nil, catTerm(1, 0, "uncategorized"))
	f.opts.values["default_category"] = "1"
	p := domain.Post{ID: 5, Type: "post"}
	if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
		t.Fatal(err)
	}
	assertSlugs(t, p.CategoryAncestry, []string{"uncategorized"})
}

func TestEnrichNoCategoryNoDefault(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	for _, def := range []string{"", "0", "-3", "abc"} {
		f := newPathFixture(nil, catTerm(1, 0, "uncategorized"))
		if def != "" {
			f.opts.values["default_category"] = def
		}
		p := domain.Post{ID: 5, Type: "post"}
		if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
			t.Fatalf("default %q: %v", def, err)
		}
		if len(p.CategoryAncestry) != 0 {
			t.Errorf("default %q: ancestry %v, want empty", def, p.CategoryAncestry)
		}
		if got := st.Canonical(domain.Post{Slug: "x", CategoryAncestry: p.CategoryAncestry}); got != "/x/" {
			t.Errorf("default %q: canonical %q, want /x/", def, got)
		}
	}
}

func TestEnrichUnknownTermID(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	f := newPathFixture(map[int64][]int64{1: {99}}, catTerm(1, 0, "news"))
	p := domain.Post{ID: 1, Type: "post"}
	if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.CategoryAncestry) != 0 {
		t.Errorf("ancestry %v, want empty for an id the graph lacks", p.CategoryAncestry)
	}
}

func TestEnrichAuthor(t *testing.T) {
	st := mustParse(t, "/%author%/%postname%/")
	f := newPathFixture(nil)
	p := domain.Post{ID: 1, Type: "post", Author: 7}
	if err := f.enr.Enrich(context.Background(), st, &p); err != nil || p.AuthorNicename != "rob-w" {
		t.Fatalf("Enrich = %v, nicename %q", err, p.AuthorNicename)
	}
	missing := domain.Post{ID: 2, Type: "post", Author: 404}
	if err := f.enr.Enrich(context.Background(), st, &missing); err != nil || missing.AuthorNicename != "" {
		t.Errorf("missing author: err %v nicename %q, want nil and empty", err, missing.AuthorNicename)
	}
	f.users.err = errors.New("db down")
	if err := f.enr.Enrich(context.Background(), st, &domain.Post{ID: 3, Type: "post", Author: 7}); err == nil {
		t.Error("a non-NotFound user error was swallowed")
	}
	if f.graph.lists != 0 || f.terms.calls != 0 {
		t.Errorf("an author-only structure read categories: lists %d terms %d", f.graph.lists, f.terms.calls)
	}
}

func TestEnrichNoQueryWhenNotWide(t *testing.T) {
	f := newPathFixture(map[int64][]int64{1: {1}}, catTerm(1, 0, "news"))
	p := domain.Post{ID: 1, Type: "post", Author: 7}
	for _, structure := range []string{"/%postname%/", "/%year%/%monthnum%/%day%/%postname%/", "/archives/%post_id%"} {
		if err := f.enr.Enrich(context.Background(), mustParse(t, structure), &p); err != nil {
			t.Fatal(err)
		}
	}
	if f.terms.calls+f.graph.lists+f.users.calls != 0 || len(p.CategoryAncestry) != 0 || p.AuthorNicename != "" {
		t.Errorf("queries ran for a non-wide structure: terms %d lists %d users %d", f.terms.calls, f.graph.lists, f.users.calls)
	}
}

func TestEnrichSkipsPages(t *testing.T) {
	st := mustParse(t, "/%category%/%author%/%postname%/")
	f := newPathFixture(map[int64][]int64{1: {1}}, catTerm(1, 0, "news"))
	p := domain.Post{ID: 1, Type: "page", Author: 7}
	if err := f.enr.Enrich(context.Background(), st, &p); err != nil {
		t.Fatal(err)
	}
	if f.terms.calls+f.graph.lists+f.users.calls != 0 {
		t.Errorf("queries ran for a page: terms %d lists %d users %d", f.terms.calls, f.graph.lists, f.users.calls)
	}
}

func TestEnrichMemoReadsOnce(t *testing.T) {
	st := mustParse(t, "/%category%/%author%/%postname%/")
	assigned := map[int64][]int64{}
	for i := int64(1); i <= 50; i++ {
		assigned[i] = []int64{1}
	}
	f := newPathFixture(assigned, catTerm(1, 0, "news"))
	ctx := WithPostPathMemo(context.Background())
	for i := int64(1); i <= 50; i++ {
		p := domain.Post{ID: i, Type: "post", Author: 7}
		if err := f.enr.Enrich(ctx, st, &p); err != nil {
			t.Fatal(err)
		}
		assertSlugs(t, p.CategoryAncestry, []string{"news"})
	}
	if f.graph.lists != 1 || f.users.calls != 1 {
		t.Errorf("with memo: ListByTaxonomy %d, ByID %d, want 1 and 1", f.graph.lists, f.users.calls)
	}
	f2 := newPathFixture(assigned, catTerm(1, 0, "news"))
	for i := int64(1); i <= 50; i++ {
		p := domain.Post{ID: i, Type: "post", Author: 7}
		if err := f2.enr.Enrich(context.Background(), st, &p); err != nil {
			t.Fatal(err)
		}
	}
	if f2.graph.lists != 50 {
		t.Errorf("without memo: ListByTaxonomy %d, want 50", f2.graph.lists)
	}
}

func TestEnrichErrorPropagates(t *testing.T) {
	st := mustParse(t, "/%category%/%postname%/")
	f := newPathFixture(map[int64][]int64{1: {1}}, catTerm(1, 0, "news"))
	f.terms.err = fmt.Errorf("boom")
	if err := f.enr.Enrich(context.Background(), st, &domain.Post{ID: 1, Type: "post"}); err == nil {
		t.Fatal("TermsForPost error was swallowed")
	}
}

func TestEnrichUnsortedInputUnchanged(t *testing.T) {
	// The repository's slice must not be reordered in place.
	st := mustParse(t, "/%category%/%postname%/")
	ids := []int64{9, 3}
	f := newPathFixture(map[int64][]int64{1: ids}, catTerm(9, 0, "a"), catTerm(3, 0, "b"))
	if err := f.enr.Enrich(context.Background(), st, &domain.Post{ID: 1, Type: "post"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []int64{9, 3}) {
		t.Errorf("input reordered: %v", ids)
	}
}

package routing_test

import (
	"slices"
	"testing"

	"github.com/roboweaver/grimoire/internal/routing"
)

func searchStructure(t *testing.T, structure, catBase string) routing.Structure {
	t.Helper()
	s, err := routing.Parse(structure, catBase, "")
	if err != nil {
		t.Fatalf("Parse(%q): %v", structure, err)
	}
	return s
}

func TestClassifySearch(t *testing.T) {
	structures := []string{"", "/%postname%/", "/%year%/%monthnum%/%postname%/", "/blog/%postname%/", "/archives/%post_id%"}
	cases := []struct {
		path     string
		segments []string
		page     int
		slash    bool
	}{
		{"/search/a", []string{"a"}, 0, false},
		{"/search/a/", []string{"a"}, 0, true},
		{"/search/a/b", []string{"a", "b"}, 0, false},
		{"/search/a/page/2/", []string{"a"}, 2, true},
		{"/search/a/page/2", []string{"a"}, 2, false},
	}
	for _, st := range structures {
		s := searchStructure(t, st, "")
		for _, c := range cases {
			got := s.Classify(c.path)
			if got.Kind != routing.KindSearch || !slices.Equal(got.Segments, c.segments) || got.Page != c.page || got.TrailingSlash != c.slash {
				t.Errorf("structure %q: Classify(%q) = %+v, want search %v page %d slash %v", st, c.path, got, c.segments, c.page, c.slash)
			}
		}
	}
}

func TestClassifySearchBareStaysFlatPost(t *testing.T) {
	for _, st := range []string{"", "/%postname%/", "/blog/%postname%/"} {
		s := searchStructure(t, st, "")
		for _, p := range []string{"/search", "/search/"} {
			got := s.Classify(p)
			if got.Kind != routing.KindPost || got.Post.Slug != "search" {
				t.Errorf("structure %q: Classify(%q) = %+v, want flat post search", st, p, got)
			}
		}
	}
}

func TestClassifySearchExistingBasesWin(t *testing.T) {
	s := searchStructure(t, "/%postname%/", "search")
	if got := s.Classify("/search/news"); got.Kind != routing.KindCategory {
		t.Errorf("category_base=search: Classify = %+v, want KindCategory", got)
	}
	c := searchStructure(t, "/%postname%/", "").WithCustomTypes(
		[]routing.TypeRoute{{Name: "search", Slug: "search"}}, nil)
	if got := c.Classify("/search/x"); got.Kind != routing.KindCustomPost {
		t.Errorf("custom type search: Classify = %+v, want KindCustomPost", got)
	}
}

func TestSearchPath(t *testing.T) {
	flat := searchStructure(t, "", "")
	slashed := searchStructure(t, "/%postname%/", "")
	if got := flat.SearchPath("a b"); got != "/search/a%20b" {
		t.Errorf("SearchPath(a b) = %q", got)
	}
	if got := slashed.SearchPath("a b"); got != "/search/a%20b/" {
		t.Errorf("SearchPath(a b) slashed = %q", got)
	}
	if got := flat.SearchPath("a/b"); got != "/search/a%2Fb" {
		t.Errorf("SearchPath(a/b) = %q", got)
	}
}

package routing_test

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/routing"
)

const (
	structCatName    = "/%category%/%postname%/"
	structAuthorName = "/%author%/%postname%/"
	structBlogCat    = "/blog/%year%/%category%/%postname%/"
)

func TestParseCategoryToken(t *testing.T) {
	for _, structure := range []string{
		structCatName, structBlogCat, "/%postname%/%category%/", "/%year%/%category%/%postname%",
	} {
		s, err := routing.Parse(structure, "", "")
		if err != nil || s.Flat {
			t.Fatalf("Parse(%q) = flat %v, err %v; want a served structure", structure, s.Flat, err)
		}
		if !s.UsesCategory() || !s.Wide() {
			t.Errorf("Parse(%q): UsesCategory %v Wide %v, want both true", structure, s.UsesCategory(), s.Wide())
		}
	}
	s, err := routing.Parse(structAuthorName, "", "")
	if err != nil || !s.UsesAuthor() || s.UsesCategory() || !s.Wide() {
		t.Errorf("author structure: err %v UsesAuthor %v UsesCategory %v Wide %v", err, s.UsesAuthor(), s.UsesCategory(), s.Wide())
	}
	for _, structure := range []string{presetDayAndName, presetPostName, presetNumeric, presetFullTime} {
		s, err := routing.Parse(structure, "", "")
		if err != nil || s.Wide() {
			t.Errorf("Parse(%q): err %v Wide %v, want not wide", structure, err, s.Wide())
		}
	}
	s, err = routing.Parse("/%category%/%category%/%postname%/", "", "")
	if err == nil || !s.Flat {
		t.Fatalf("two %%category%% tokens: err %v flat %v, want ErrUnsupported and flat", err, s.Flat)
	}
	if !contains(err.Error(), "only once") {
		t.Errorf("error %q does not say the token may appear only once", err)
	}
	if got := len(routing.SupportedTokens()); got != 10 {
		t.Errorf("SupportedTokens has %d entries, want 10", got)
	}
}

func TestChiPatternsCategory(t *testing.T) {
	cases := []struct {
		structure string
		want      []string
	}{
		{structCatName, []string{"/{category}/*"}},
		{structBlogCat, []string{"/blog/{year}/{category}/*"}},
	}
	for _, tc := range cases {
		s, err := routing.Parse(tc.structure, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if got := s.ChiPatterns(); !slices.Equal(got, tc.want) {
			t.Errorf("ChiPatterns(%q) = %q, want %q", tc.structure, got, tc.want)
		}
	}
	// A structure without the token is byte-identical to before.
	s, _ := routing.Parse(structAuthorName, "", "")
	if got, want := s.ChiPatterns(), []string{"/{author}/{postname}", "/{author}/{postname}/"}; !slices.Equal(got, want) {
		t.Errorf("author ChiPatterns = %q, want %q", got, want)
	}
}

func TestParamsFromPathCategory(t *testing.T) {
	s, _ := routing.Parse(structCatName, "", "")
	cases := []struct {
		path     string
		category string
		slug     string
		ok       bool
	}{
		{"/news/hello/", "news", "hello", true},
		{"/news/hello", "news", "hello", true},
		{"/a/b/hello/", "a/b", "hello", true},
		{"/a/b/c/d/e/hello/", "a/b/c/d/e", "hello", true},
		// The canonical path of a post with no category omits the segment.
		{"/hello/", "", "hello", true},
	}
	for _, tc := range cases {
		params, ok := s.ParamsFromPath(tc.path)
		if ok != tc.ok {
			t.Errorf("ParamsFromPath(%q) ok = %v, want %v", tc.path, ok, tc.ok)
			continue
		}
		if ok && (params["category"] != tc.category || params["postname"] != tc.slug) {
			t.Errorf("ParamsFromPath(%q) = %v, want category %q postname %q", tc.path, params, tc.category, tc.slug)
		}
	}
}

func TestOmittedCategoryAndAuthorMatch(t *testing.T) {
	s, _ := routing.Parse("/%author%/%category%/%postname%/", "", "")
	cases := []struct {
		path             string
		author, category string
		slug             string
	}{
		{"/rob/news/x/", "rob", "news", "x"},
		{"/rob/a/b/x/", "rob", "a/b", "x"},
		{"/rob/x/", "rob", "", "x"}, // no category
		{"/x/", "", "", "x"},        // neither
	}
	for _, tc := range cases {
		got := s.Classify(tc.path)
		if got.Kind != routing.KindPost || got.Post.Author != tc.author || got.Post.Category != tc.category || got.Post.Slug != tc.slug {
			t.Errorf("Classify(%q) = %+v, want author %q category %q slug %q", tc.path, got, tc.author, tc.category, tc.slug)
		}
	}
	// And the builder agrees: omitted fields give exactly these paths.
	p := domain.Post{Slug: "x", Type: "post", AuthorNicename: "rob", Date: post0()}
	if got := s.Canonical(p); got != "/rob/x/" {
		t.Errorf("Canonical without category = %q", got)
	}
}

func TestMatchCategory(t *testing.T) {
	s, _ := routing.Parse(structCatName, "", "")
	ref, ok := s.Match(map[string]string{"category": "a/b", "postname": "x"})
	if !ok || ref.Slug != "x" || ref.Category != "a/b" {
		t.Errorf("Match = %+v, %v", ref, ok)
	}
	for _, bad := range []string{"", "a//b", "/a", "a/"} {
		if _, ok := s.Match(map[string]string{"category": bad, "postname": "x"}); ok {
			t.Errorf("Match accepted category %q", bad)
		}
	}
	// A doubled slash in the path is not a one-segment-longer category.
	if tgt := s.Classify("/a//b/hello/"); tgt.Kind == routing.KindPost {
		t.Errorf("Classify with a double slash = %+v, want not KindPost", tgt)
	}
}

func TestCanonicalCategory(t *testing.T) {
	cases := []struct {
		structure string
		cat       []string
		want      string
	}{
		{structCatName, []string{"news"}, "/news/hello/"},
		{structCatName, []string{"news", "local"}, "/news/local/hello/"},
		{structCatName, nil, "/hello/"},
		{"/%category%/%postname%", []string{"a", "b"}, "/a/b/hello"},
		{structBlogCat, nil, "/blog/2026/hello/"},
	}
	for _, tc := range cases {
		s, err := routing.Parse(tc.structure, "", "")
		if err != nil {
			t.Fatal(err)
		}
		p := domain.Post{Slug: "hello", Type: "post", Date: post0(), CategoryAncestry: tc.cat}
		if got := s.Canonical(p); got != tc.want {
			t.Errorf("Canonical(%q, %v) = %q, want %q", tc.structure, tc.cat, got, tc.want)
		}
	}
}

func TestClassifyWideOrder(t *testing.T) {
	custom := []routing.TypeRoute{{Name: "book", Slug: "book", ArchiveSlug: "books"}}
	for _, structure := range []string{structCatName, structAuthorName} {
		s, err := routing.Parse(structure, "", "")
		if err != nil {
			t.Fatal(err)
		}
		s = s.WithCustomTypes(custom, nil)
		cases := []struct {
			path string
			want routing.Kind
		}{
			{"/category/x/", routing.KindCategory},
			{"/tag/x/", routing.KindTag},
			{"/author/x/", routing.KindAuthor},
			{"/2024/05/", routing.KindDate},
			{"/books/", routing.KindCustomArchive},
			{"/book/foo/", routing.KindCustomPost},
			{"/search/foo/", routing.KindSearch},
			{"/handbook/onboarding/", routing.KindPost},
		}
		for _, tc := range cases {
			if got := s.Classify(tc.path).Kind; got != tc.want {
				t.Errorf("%s: Classify(%q) = %v, want %v", structure, tc.path, got, tc.want)
			}
		}
	}
	s, _ := routing.Parse(structCatName, "", "")
	tgt := s.Classify("/handbook/onboarding/")
	if tgt.Post.Slug != "onboarding" || tgt.Post.Category != "handbook" {
		t.Errorf("nested path Post = %+v", tgt.Post)
	}
	// A structure that is not wide keeps today's order: the shape row first, so
	// a nested page path under /%year%/%monthnum%/%postname%/ is still a page.
	m, _ := routing.Parse(presetMonthAndName, "", "")
	m = m.WithCustomTypes(custom, nil)
	for path, want := range map[string]routing.Kind{
		"/handbook/onboarding/": routing.KindPage,
		"/book/foo/":            routing.KindCustomPost,
		"/search/foo/":          routing.KindSearch,
		"/2024/05/hello/":       routing.KindPost,
	} {
		if got := m.Classify(path).Kind; got != want {
			t.Errorf("month-and-name: Classify(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestCanonicalCategoryClassifyRoundTrip(t *testing.T) {
	s, err := routing.Parse(structBlogCat, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	word := func(r *rand.Rand) string {
		b := make([]byte, 3+r.Intn(8))
		for i := range b {
			b[i] = chars[r.Intn(len(chars))]
		}
		return string(b)
	}
	prop := func(seed int64) bool {
		r := rand.New(rand.NewSource(seed))
		anc := make([]string, 1+r.Intn(4))
		for i := range anc {
			anc[i] = word(r)
		}
		p := domain.Post{Slug: word(r), Type: "post", Date: post0(), CategoryAncestry: anc}
		path := s.Canonical(p)
		c := s.Classify(path)
		return c.Kind == routing.KindPost && c.Post.Slug == p.Slug &&
			c.Post.Category == strings.Join(anc, "/") && c.Post.Year == 2026 &&
			strings.HasPrefix(path, "/blog/2026/")
	}
	cfg := &quick.Config{MaxCount: 300, Rand: rand.New(rand.NewSource(27))}
	if err := quick.Check(prop, cfg); err != nil {
		t.Error(err)
	}
}

func TestPathSegmentsExported(t *testing.T) {
	if got := routing.PathSegments("//a/b//c/"); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("PathSegments = %q", got)
	}
}

func post0() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC) }

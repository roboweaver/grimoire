package render

import (
	"reflect"
	"strings"
	"testing"
	"testing/quick"
)

func TestCandidatesSingular(t *testing.T) {
	cases := []struct {
		name     string
		kind     string
		postType string
		slug     string
		id       int64
		value    string
		want     []string
	}{
		{"single with template", "single", "product", "widget", 7, "templates/wide.php", []string{"wide", "single-product-widget", "single-product"}},
		{"single without template", "single", "post", "hello", 3, "", []string{"single-post-hello", "single-post"}},
		{"single default template ignored", "single", "post", "hello", 3, "default", []string{"single-post-hello", "single-post"}},
		{"single empty slug", "single", "post", "", 3, "", []string{"single-post"}},
		{"single slash slug", "single", "post", "a/b", 3, "", []string{"single-post"}},
		{"single empty type", "single", "", "hello", 3, "", nil},
		{"page", "page", "page", "about", 9, "", []string{"page-about", "page-9"}},
		{"page with template", "page", "page", "about", 9, "page-templates/wide.php", []string{"page-templates/wide", "page-about", "page-9"}},
		{"page empty slug", "page", "page", "", 9, "", []string{"page-9"}},
		{"page zero id", "page", "page", "about", 0, "", []string{"page-about"}},
		{"page slash slug", "page", "page", "a/b", 0, "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SingularCandidates(tc.kind, tc.postType, tc.slug, tc.id, tc.value)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCandidatesTermAuthorCustom(t *testing.T) {
	check := func(name string, got, want []string) {
		t.Helper()
		if len(got) == 0 && len(want) == 0 {
			return
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	check("category", TermCandidates("category", "news", 4), []string{"category-news", "category-4"})
	check("tag empty slug", TermCandidates("tag", "", 4), []string{"tag-4"})
	check("tag slash slug", TermCandidates("tag", "a/b", 4), []string{"tag-4"})
	check("tag zero id", TermCandidates("tag", "x", 0), []string{"tag-x"})
	check("tag none", TermCandidates("tag", "", 0), nil)
	check("author", AuthorCandidates("rob", 2), []string{"author-rob", "author-2"})
	check("author empty", AuthorCandidates("", 0), nil)
	check("author slash", AuthorCandidates("a/b", 2), []string{"author-2"})
	check("custom archive", CustomArchiveCandidates("product"), []string{"archive-product"})
	check("custom archive empty", CustomArchiveCandidates(""), nil)
	check("custom archive slash", CustomArchiveCandidates("a/b"), nil)
	check("custom term", CustomTermCandidates("genre", "noir"), []string{"taxonomy-genre-noir", "taxonomy-genre", "taxonomy"})
	check("custom term empty slug", CustomTermCandidates("genre", ""), []string{"taxonomy-genre", "taxonomy"})
	check("custom term slash tax", CustomTermCandidates("a/b", "noir"), []string{"taxonomy"})
}

func TestPageTemplateName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", false},
		{"default", "", false},
		{"templates/wide.php", "wide", true},
		{"wide.tmpl", "wide", true},
		{" wide.php ", "wide", true},
		{"page-templates/wide.php", "page-templates/wide", true},
		{"../x.php", "", false},
		{"/etc/x.php", "", false},
		{"a:b.php", "", false},
		{`a\b.php`, "", false},
		{"templates/", "", false},
		{"templates//x.php", "", false},
	}
	for _, tc := range cases {
		got, ok := PageTemplateName(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("PageTemplateName(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPageTemplateNameProperty(t *testing.T) {
	f := func(s string) bool {
		got, ok := PageTemplateName(s)
		if !ok {
			return got == ""
		}
		return got != "" && !strings.Contains(got, "..") && !strings.HasPrefix(got, "/") &&
			!strings.Contains(got, ":") && !strings.Contains(got, `\`)
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 2000}); err != nil {
		t.Fatal(err)
	}
	// Bias toward the dangerous alphabet.
	alphabet := []string{"..", "/", "\\", ":", "a", ".php", ".tmpl", "templates/", " "}
	g := func(picks []uint8) bool {
		var b strings.Builder
		for _, p := range picks {
			b.WriteString(alphabet[int(p)%len(alphabet)])
		}
		return f(b.String())
	}
	if err := quick.Check(g, &quick.Config{MaxCount: 5000}); err != nil {
		t.Fatal(err)
	}
}

package render

import (
	"bytes"
	"strings"
	"testing"
)

// TestDefaultTheme covers the PR 2 templates the default theme ships. home and
// front-page are deliberately absent: front-page also renders a static front
// page with SingleData, so a list-shaped default would break it (design.md 11.1
// makes both optional).
func TestDefaultTheme(t *testing.T) {
	e := defaultEngine(t)
	post := PostView{Slug: "hello", Title: "Hello", Content: "<p>Body</p>", Date: fixedDate}
	cases := []struct {
		kind string
		data any
		want string
	}{
		{"404", NotFoundData{SiteTitle: "grimoire", Tagline: "tag"}, "The page you were looking for does not exist."},
		{"singular", SingleData{SiteTitle: "grimoire", Post: post}, "<p>Body</p>"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			if !e.Has(tc.kind) {
				t.Fatalf("default theme has no %q template", tc.kind)
			}
			var buf bytes.Buffer
			if err := e.RenderFirst(&buf, tc.kind, []string{tc.kind}, tc.data); err != nil {
				t.Fatalf("render %s: %v", tc.kind, err)
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("%s output missing %q:\n%s", tc.kind, tc.want, buf.String())
			}
		})
	}
}

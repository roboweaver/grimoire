package render

import (
	"bytes"
	"strings"
	"testing"
)

func TestLoadDiscoversNestedAndNamedTemplates(t *testing.T) {
	root, theme := writeTheme(t, map[string]string{
		"base.tmpl":                    miniBase,
		"index.tmpl":                   kindMarker("index"),
		"page-about.tmpl":              kindMarker("page-about"),
		"page-templates/wide.tmpl":     kindMarker("wide"),
		"partials/comments.tmpl":       `{{define "comments"}}c{{end}}`,
		"partials/nested/ignored.tmpl": `{{define "x"}}x{{end}}`,
	})
	e, err := Load(root, theme)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, name := range []string{"index", "page-about", "page-templates/wide"} {
		if !e.Has(name) {
			t.Errorf("Has(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"base", "partials/comments", "comments", "missing"} {
		if e.Has(name) {
			t.Errorf("Has(%q) = true, want false", name)
		}
	}
}

func TestLoadDiscoversReportsBasenameCollision(t *testing.T) {
	for _, collide := range []string{"extra/base.tmpl", "extra/comments.tmpl"} {
		root, theme := writeTheme(t, map[string]string{
			"base.tmpl":              miniBase,
			"index.tmpl":             kindMarker("index"),
			"partials/comments.tmpl": `{{define "comments"}}c{{end}}`,
			collide:                  kindMarker("x"),
		})
		_, err := Load(root, theme)
		if err == nil || !strings.Contains(err.Error(), collide) {
			t.Errorf("%s: want error naming the file, got %v", collide, err)
		}
	}
}

func TestLoadDiscoversNamesParseErrorFile(t *testing.T) {
	root, theme := writeTheme(t, map[string]string{
		"base.tmpl":       miniBase,
		"index.tmpl":      kindMarker("index"),
		"sub/broken.tmpl": `{{define "content"}}{{if}}{{end}}`,
	})
	_, err := Load(root, theme)
	if err == nil || !strings.Contains(err.Error(), "sub/broken") {
		t.Fatalf("want error naming sub/broken, got %v", err)
	}
}

func TestRenderFirst(t *testing.T) {
	root, theme := writeTheme(t, map[string]string{
		"base.tmpl":   miniBase,
		"index.tmpl":  kindMarker("index"),
		"single.tmpl": kindMarker("single"),
		"page-x.tmpl": kindMarker("page-x"),
	})
	e, err := Load(root, theme)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	data := IndexData{SiteTitle: "g"}
	render := func(kind string, cands []string) (string, error) {
		var buf bytes.Buffer
		err := e.RenderFirst(&buf, kind, cands, data)
		return buf.String(), err
	}
	if got, err := render("page", []string{"missing", "page-x"}); err != nil || !strings.Contains(got, "resolved:page-x") {
		t.Fatalf("first loaded candidate: %q, %v", got, err)
	}
	if got, err := render("page", []string{"missing"}); err != nil || !strings.Contains(got, "resolved:single") {
		t.Fatalf("kind fallback: %q, %v", got, err)
	}
	if _, err := render("404", nil); err == nil || !strings.Contains(err.Error(), "no template available") {
		t.Fatalf("want no template available, got %v", err)
	}
	var a, b bytes.Buffer
	if err := e.Render(&a, "single", data); err != nil {
		t.Fatal(err)
	}
	if err := e.RenderFirst(&b, "single", nil, data); err != nil || a.String() != b.String() {
		t.Fatalf("Render differs from RenderFirst(nil): %q vs %q (%v)", a.String(), b.String(), err)
	}
}

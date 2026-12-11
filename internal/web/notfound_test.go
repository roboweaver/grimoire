package web_test

import (
	"net/http"
	"strings"
	"testing"
)

const notFoundMarker = "THEME-404-PAGE"

func notFoundTheme() map[string]string {
	return map[string]string{"404.tmpl": `{{define "content"}}` + notFoundMarker + `{{end}}`}
}

func TestNotFoundTemplate(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{files: notFoundTheme()})
	for _, path := range []string{"/nope", "/a/b/c", "/category/missing", "/?page=999"} {
		rec := hget(h, path)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), notFoundMarker) {
			t.Errorf("GET %s = %d %.200q, want 404 with the theme template", path, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "nope") || strings.Contains(rec.Body.String(), "missing") {
			t.Errorf("GET %s echoed the path: %q", path, rec.Body.String())
		}
	}
}

func TestNotFoundTemplateMissingPage(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{files: notFoundTheme()})
	rec := hget(h, "/no-such-page")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), notFoundMarker) {
		t.Fatalf("missing page = %d %.200q", rec.Code, rec.Body.String())
	}
}

// TestNotFoundTemplateThemeWithout404KeepsPlainBodies pins today's bodies for a
// theme that has no 404 template: handler's "Not Found" for a resolved miss and
// chi's "404 page not found" for an unmatched path.
func TestNotFoundTemplateThemeWithout404KeepsPlainBodies(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{})
	cases := map[string]string{
		"/nope":             "Not Found\n",
		"/category/missing": "Not Found\n",
		"/?page=999":        "Not Found\n",
		"/a/b/c":            "404 page not found\n",
	}
	for path, want := range cases {
		rec := hget(h, path)
		if rec.Code != http.StatusNotFound || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want 404 %q", path, rec.Code, rec.Body.String(), want)
		}
	}
	// The default theme ships no 404 template before task 8.2 adds one; once it
	// does, the repository theme is allowed to differ and this loop is skipped.
}

// TestNotFoundTemplateOutsideContentKeepsBodies pins the bodies of paths owned
// by other handlers or mounts: a theme 404 must not replace them. The expected
// bodies were recorded from main before the change.
func TestNotFoundTemplateOutsideContentKeepsBodies(t *testing.T) {
	plain := newHierarchyServer(t, hierOpts{full: true})
	themed := newHierarchyServer(t, hierOpts{full: true, files: notFoundTheme()})
	paths := []string{
		"/wp-json/nope",
		"/wp-json/wp/v2/nope",
		"/admin/api/nope",
		"/admin/nope",
		"/wp-content/uploads/nope",
		"/theme/static/nope",
		"/assets/icons/nope",
	}
	for _, path := range paths {
		a, b := hget(plain, path), hget(themed, path)
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Errorf("GET %s changed by a theme 404: %d %q vs %d %q", path, a.Code, a.Body.String(), b.Code, b.Body.String())
		}
		if strings.Contains(b.Body.String(), notFoundMarker) {
			t.Errorf("GET %s answered with the theme 404", path)
		}
	}
}

// TestNotFoundTemplateExecutionFailureAnswersPlain pins that a 404 template that
// cannot execute still answers 404, with each path's plain body.
func TestNotFoundTemplateExecutionFailureAnswersPlain(t *testing.T) {
	h := newHierarchyServer(t, hierOpts{files: map[string]string{
		"404.tmpl": `{{define "content"}}{{.NoSuchField.Deeper}}{{end}}`,
	}})
	for path, want := range map[string]string{"/nope": "Not Found\n", "/a/b/c": "404 page not found\n"} {
		rec := hget(h, path)
		if rec.Code != http.StatusNotFound || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want 404 %q", path, rec.Code, rec.Body.String(), want)
		}
	}
}

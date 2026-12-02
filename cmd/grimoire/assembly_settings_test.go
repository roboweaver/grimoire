package main

import (
	"net/http"
	"testing"
)

// M24 task 9.3: buildHandler wires content.SettingsService into the REST
// router. Removing WithRESTSettings from assembly.go makes the route answer
// 404 rest_no_route and this test fail.
func TestBuildHandlerSettings(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	rec := doJSON(t, env.Handler, &env.Admin, http.MethodPatch, "/wp-json/wp/v2/settings",
		`{"title":"A & B","posts_per_page":7}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH settings status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if got, ok := tmcGetOption(t, env, "blogname"); !ok || got != "A &amp; B" {
		t.Errorf("blogname = %q (exists=%v), want %q", got, ok, "A &amp; B")
	}
	if got, ok := tmcGetOption(t, env, "posts_per_page"); !ok || got != "7" {
		t.Errorf("posts_per_page = %q (exists=%v), want 7", got, ok)
	}
}

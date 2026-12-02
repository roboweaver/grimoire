package web_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/roboweaver/grimoire/pkg/extensions"
)

// siteHookCtxKey scopes this file's hooks to the requests it issues, because
// the pkg/extensions registry is process-global and append-only (see
// rest_response_filter_test.go).
type siteHookCtxKey struct{}

var (
	siteHookOnce  sync.Once
	siteHookMu    sync.Mutex
	siteHookTypes = map[string]string{} // request-scoped path -> body Go type
	sitePreSeen   []string
)

func registerSiteHooks() {
	siteHookOnce.Do(func() {
		extensions.RegisterFilter("rest.response", func(ctx context.Context, v any) (any, error) {
			path, _ := ctx.Value(siteHookCtxKey{}).(string)
			if path == "" {
				return v, nil
			}
			siteHookMu.Lock()
			siteHookTypes[path] = fmt.Sprintf("%T", v)
			siteHookMu.Unlock()
			return v, nil
		})
		extensions.RegisterAction("rest.pre_dispatch", func(ctx context.Context, payload any) {
			path, _ := ctx.Value(siteHookCtxKey{}).(string)
			if path == "" {
				return
			}
			siteHookMu.Lock()
			sitePreSeen = append(sitePreSeen, fmt.Sprintf("%v", payload))
			siteHookMu.Unlock()
		})
	})
}

// TestRESTSiteResponseFilter asserts the rest.response filter observes the
// new routes with the body types Req 1.7 names, and that rest.pre_dispatch
// fires for /types.
func TestRESTSiteResponseFilter(t *testing.T) {
	registerSiteHooks()
	h := newSiteRouter(t, "editor")
	cases := map[string]string{
		"/wp-json/wp/v2/types":            "web.restOrderedMap",
		"/wp-json/wp/v2/taxonomies":       "web.restOrderedMap",
		"/wp-json/wp/v2/statuses":         "web.restOrderedMap",
		"/wp-json/wp/v2/types/post":       "map[string]interface {}",
		"/wp-json/wp/v2/taxonomies/topic": "map[string]interface {}",
		"/wp-json/wp/v2/statuses/draft":   "map[string]interface {}",
	}
	for path, want := range cases {
		req := newSiteRequest(http.MethodGet, path)
		req = req.WithContext(context.WithValue(req.Context(), siteHookCtxKey{}, path))
		if rec := serve(h, req); rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		siteHookMu.Lock()
		got := siteHookTypes[path]
		siteHookMu.Unlock()
		if got != want {
			t.Errorf("%s: rest.response saw %q, want %q", path, got, want)
		}
	}
	siteHookMu.Lock()
	defer siteHookMu.Unlock()
	found := false
	for _, s := range sitePreSeen {
		if strings.Contains(s, "/wp-json/wp/v2/types") {
			found = true
		}
	}
	if !found {
		t.Errorf("rest.pre_dispatch did not fire for /types; saw %v", sitePreSeen)
	}
}

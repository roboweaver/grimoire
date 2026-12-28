package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/web"
)

// M27 PR 3: Reloadable and Server.Rebuilt (Req 7.2, 7.9).

func bodyHandler(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Two writes, so a handler swapped mid-response would show as a mix.
		_, _ = w.Write([]byte(body[:len(body)/2]))
		_, _ = w.Write([]byte(body[len(body)/2:]))
	})
}

func TestReloadableServesInitial(t *testing.T) {
	rel := web.NewReloadable(bodyHandler("first-handler"))
	rec := httptest.NewRecorder()
	rel.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Body.String() != "first-handler" {
		t.Errorf("body = %q, want first-handler", rec.Body.String())
	}
	rel.Swap(bodyHandler("second-handler"))
	rec = httptest.NewRecorder()
	rel.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Body.String() != "second-handler" {
		t.Errorf("after Swap body = %q, want second-handler", rec.Body.String())
	}
}

func TestReloadableSwapRace(t *testing.T) {
	a, b := "AAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBB"
	rel := web.NewReloadable(bodyHandler(a))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				rec := httptest.NewRecorder()
				rel.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
				if got := rec.Body.String(); got != a && got != b {
					t.Errorf("body %q is neither handler's response in full", got)
					return
				}
			}
		}()
	}
	for i := 0; i < 500; i++ {
		if i%2 == 0 {
			rel.Swap(bodyHandler(b))
		} else {
			rel.Swap(bodyHandler(a))
		}
	}
	close(stop)
	wg.Wait()
}

const (
	structDatedR    = "/%year%/%monthnum%/%day%/%postname%/"
	structPostnameR = "/%postname%/"
)

func rebuildTo(t *testing.T, s *web.Server, structure string) *web.Server {
	t.Helper()
	st, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatalf("routing.Parse(%q): %v", structure, err)
	}
	return s.Rebuilt(st)
}

func TestRebuiltServesNewStructure(t *testing.T) {
	s := newTokenWebServer(t, structPostnameR, tokenOpts{})
	h := rebuildTo(t, s, structDatedR).Routes()
	if rec := tokenGet(h, "/2024/01/01/hello-1/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello One") {
		t.Fatalf("GET dated URL = %d, want 200 with the post", rec.Code)
	}
	rec := tokenGet(h, "/hello-1/")
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/2024/01/01/hello-1/" {
		t.Errorf("GET old URL = %d %q, want 301 to the dated URL", rec.Code, rec.Header().Get("Location"))
	}
}

func TestRebuiltDoesNotMutateReceiver(t *testing.T) {
	s := newTokenWebServer(t, structPostnameR, tokenOpts{})
	old := s.Routes()
	_ = rebuildTo(t, s, structDatedR).Routes()
	if rec := tokenGet(old, "/hello-1/"); rec.Code != http.StatusOK {
		t.Errorf("old handler GET /hello-1/ = %d, want 200", rec.Code)
	}
	if rec := tokenGet(s.Routes(), "/2024/01/01/hello-1/"); rec.Code == http.StatusOK {
		t.Errorf("receiver now serves the dated URL (%d); Rebuilt mutated it", rec.Code)
	}
}

func TestRebuiltRESTLinkFollowsStructure(t *testing.T) {
	s := newTokenWebServer(t, structPostnameR, tokenOpts{})
	old := s.Routes()
	next := rebuildTo(t, s, structDatedR).Routes()
	link := func(h http.Handler) string {
		l, _ := restJSONObject(t, h, "/wp-json/wp/v2/posts/1")["link"].(string)
		return l
	}
	if got := link(next); got != "http://example.test/2024/01/01/hello-1/" {
		t.Errorf("rebuilt link = %q", got)
	}
	if got := link(old); got != "http://example.test/hello-1/" {
		t.Errorf("old link = %q, want it unchanged", got)
	}
}

func TestServerCopyIsSafe(t *testing.T) {
	s := newTokenWebServer(t, structPostnameR, tokenOpts{})
	cp := *s //nolint:govet // the copy is the point: Server must hold no lock by value
	a, b := s.Routes(), (&cp).Routes()
	var wg sync.WaitGroup
	for _, h := range []http.Handler{a, b, a, b} {
		h := h
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if rec := tokenGet(h, "/hello-1/"); rec.Code != http.StatusOK {
					t.Errorf("GET = %d, want 200", rec.Code)
					return
				}
			}
		}()
	}
	wg.Wait()
}

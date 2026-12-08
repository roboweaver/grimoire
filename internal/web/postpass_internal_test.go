package web

import (
	"context"
	"math/rand"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
)

type mapOptions map[string]string

func (m mapOptions) Get(_ context.Context, name string) (string, error) {
	if v, ok := m[name]; ok {
		return v, nil
	}
	return "", domain.ErrNotFound
}

func ppTestServer(opts mapOptions) *Server {
	return NewServer(nil, nil, content.NewOptionService(opts), nil, nil)
}

func TestPostPassCookieName(t *testing.T) {
	// WordPress COOKIEHASH is md5(siteurl), lower-case hex.
	if got, want := postPassCookieName("https://example.test"), "wp-postpass_8bbaf43c73884aa6a7f86ea6ef6c645a"; got != want {
		t.Errorf("postPassCookieName = %q, want %q", got, want)
	}
	if got := postPassCookieName(""); got != "wp-postpass_" {
		t.Errorf("empty siteurl: %q, want the empty hash", got)
	}
	if postPassCookieName("https://a.test") == postPassCookieName("https://b.test") {
		t.Errorf("different site URLs share a cookie name")
	}
}

func TestSafeLocalRedirect(t *testing.T) {
	cases := map[string]string{
		"/a/b?c=d":               "/a/b?c=d",
		"/":                      "/",
		"":                       "/",
		"//evil.test":            "/",
		"http://evil.test":       "/",
		"https://evil.test/x":    "/",
		`/\evil.test`:            "/",
		"javascript:x":           "/",
		"/ok\r\nSet-Cookie: a=b": "/",
		"/ok\x00":                "/",
		"relative":               "/",
	}
	for in, want := range cases {
		if got := safeLocalRedirect(in); got != want {
			t.Errorf("safeLocalRedirect(%q) = %q, want %q", in, got, want)
		}
	}
	cfg := &quick.Config{MaxCount: 1000, Rand: rand.New(rand.NewSource(1))}
	prop := func(in string) bool {
		out := safeLocalRedirect(in)
		if !strings.HasPrefix(out, "/") || strings.HasPrefix(out, "//") || strings.HasPrefix(out, `/\`) {
			return false
		}
		for _, r := range out {
			if r < 0x20 || r == 0x7f {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Error(err)
	}
}

// TestPostViewUnprotectedUnchanged: an unprotected row's view equals what
// postView builds, field for field.
func TestPostViewUnprotectedUnchanged(t *testing.T) {
	s := ppTestServer(mapOptions{"siteurl": "https://example.test"})
	p := domain.Post{ID: 7, Slug: "s", Title: "T", Content: "<p>a https://example.test/x</p>", Excerpt: "", Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Author: 3}
	c := s.newPostPassChecker(nil)
	got := s.postViewFor(context.Background(), c, p)
	want := postView(context.Background(), p, s.options.BaseURLs(context.Background()), s.featured)
	if got != want {
		t.Errorf("postViewFor = %+v, want %+v", got, want)
	}
	if got.Protected || got.Locked {
		t.Errorf("unprotected row marked protected: %+v", got)
	}
}

func TestPostViewLockedBlanksBody(t *testing.T) {
	s := ppTestServer(mapOptions{"siteurl": "https://example.test"})
	p := domain.Post{ID: 7, Slug: "s", Title: "T", Content: "<p>SECRETBODY</p>", Excerpt: "SECRETEXCERPT", Password: "pw"}
	v := s.postViewsFor(context.Background(), s.newPostPassChecker(nil), []domain.Post{p})[0]
	if !v.Protected || !v.Locked {
		t.Errorf("view = %+v, want Protected and Locked", v)
	}
	if v.Content != "" || strings.Contains(string(v.Excerpt), "SECRET") {
		t.Errorf("locked view discloses: %+v", v)
	}
	if string(v.Excerpt) != content.ProtectedExcerpt {
		t.Errorf("Excerpt = %q, want the protected text", v.Excerpt)
	}
}

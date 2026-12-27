package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/config"
)

// M27 PR 2 (Requirement 4): ?p=ID and ?page_id=ID on the home route redirect to
// the canonical permalink. The fixture is seedTokenSite (posts, nested pages,
// custom type "book") plus seedPostPassSite (a password-protected post 401 and
// page 411) plus the rows below.
//
// WordPress 7.2 differences recorded in docs/compatibility.md and the plan's
// Notes (the plan's defaults are implemented, not WordPress's behavior): page_id
// beats p and the last repeated p wins in WordPress; here p beats page_id and
// the first repeated p wins. TestQueryPBeatsPageID and TestQueryRepeatedPFirstWins
// pin the plan's defaults.
const (
	qrDraftID      = 801
	qrPrivateID    = 802
	qrTrashID      = 803
	qrFutureID     = 804
	qrDraftPageID  = 805
	qrVolumeID     = 810
	qrVolumeKidID  = 811
	qrLedgerID     = 812 // registered, not public
	qrGadgetID     = 813 // type not registered at all
	qrFrontPageID  = 602 // "support", a seeded page
	qrNestedPageID = 601 // handbook > onboarding
)

func seedQueryRoutes(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	if err := seedTokenAndProtected(ctx, db, vendor, prefix); err != nil {
		return err
	}
	return seedRows(
		rowSpec{id: qrDraftID, slug: "qr-draft", typ: "post", status: "draft", title: "QR Draft", content: "<p>draft</p>"},
		rowSpec{id: qrPrivateID, slug: "qr-private", typ: "post", status: "private", title: "QR Private", content: "<p>private</p>"},
		rowSpec{id: qrTrashID, slug: "qr-trash", typ: "post", status: "trash", title: "QR Trash", content: "<p>trash</p>"},
		rowSpec{id: qrFutureID, slug: "qr-future", typ: "post", status: "future", date: "2099-01-01 00:00:00", title: "QR Future", content: "<p>future</p>"},
		rowSpec{id: qrDraftPageID, slug: "qr-draft-page", typ: "page", status: "draft", title: "QR Draft Page", content: "<p>draft</p>"},
		rowSpec{id: qrVolumeID, slug: "vol-1", typ: "volume", status: "publish", title: "Vol", content: "<p>vol</p>"},
		rowSpec{id: qrVolumeKidID, slug: "part-one", typ: "volume", status: "publish", parent: qrVolumeID, title: "Part", content: "<p>part</p>"},
		rowSpec{id: qrLedgerID, slug: "entry", typ: "ledger", status: "publish", title: "Ledger", content: "<p>ledger</p>"},
		rowSpec{id: qrGadgetID, slug: "gadget-1", typ: "gadget", status: "publish", title: "Gadget", content: "<p>gadget</p>"},
	)(ctx, db, vendor, prefix)
}

func qrTypes() []config.PostTypeConfig {
	yes, no := true, false
	return []config.PostTypeConfig{
		{Name: "volume", Public: &yes, Slug: "volume", WithFront: &yes, Hierarchical: true},
		{Name: "ledger", Public: &no, Slug: "ledger"},
	}
}

func newQueryServer(t *testing.T, structure string, seed seedFunc) http.Handler {
	t.Helper()
	if seed == nil {
		seed = seedQueryRoutes
	}
	return newTokenServer(t, structure, tokenOpts{seed: seed, extraTypes: qrTypes()})
}

// qrStructure is one structure under test with the canonical paths it implies.
type qrStructure struct {
	name, raw string
	slash     string // "" for flat, "/" otherwise
	hello     string // post 1
}

var qrStructures = []qrStructure{
	{"flat", "", "", "/hello-1"},
	{"postname", structPostName, "/", "/hello-1/"},
	{"day and name", structDayAndName, "/", helloCanonical},
	{"category", structCatNameT, "/", "/zeta/hello-1/"},
	{"author", structAuthorNameT, "/", "/admin/hello-1/"},
	{"full time", structFullTimeT, "/", "/2024/01/01/00/00/00/hello-1/"},
}

func eachQueryStructure(t *testing.T, fn func(t *testing.T, h http.Handler, sc qrStructure)) {
	t.Helper()
	for _, sc := range qrStructures {
		t.Run(sc.name, func(t *testing.T) {
			fn(t, newQueryServer(t, sc.raw, nil), sc)
		})
	}
}

func wantMoved(t *testing.T, rec *httptest.ResponseRecorder, from, to string) {
	t.Helper()
	if rec.Code != http.StatusMovedPermanently {
		t.Errorf("GET %s = %d, want 301 to %q (body %.120s)", from, rec.Code, to, rec.Body.String())
		return
	}
	if got := rec.Header().Get("Location"); got != to {
		t.Errorf("GET %s Location = %q, want %q", from, got, to)
	}
}

func TestQueryPRedirectsPost(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		wantMoved(t, tokenGet(h, "/?p=1"), "/?p=1", sc.hello)
		// The redirect target is canonical: no loop.
		if rec := tokenGet(h, sc.hello); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", sc.hello, rec.Code)
		}
		// /index.php?p=1 is served as /?p=1 (see restroute tests), so it redirects alike.
	})
}

func TestQueryPRedirectsPage(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		want := "/handbook/onboarding" + sc.slash
		wantMoved(t, tokenGet(h, "/?p=601"), "/?p=601", want)
		wantMoved(t, tokenGet(h, "/?page_id=601"), "/?page_id=601", want)
		if rec := tokenGet(h, want); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", want, rec.Code)
		}
		// A page_id that names a post redirects to the post (WordPress does too).
		wantMoved(t, tokenGet(h, "/?page_id=1"), "/?page_id=1", sc.hello)
	})
}

func TestQueryPageIDRedirectsFrontPage(t *testing.T) {
	seed := func(ctx context.Context, db *sql.DB, vendor, prefix string) error {
		if err := seedQueryRoutes(ctx, db, vendor, prefix); err != nil {
			return err
		}
		return staticFront("602", "")(ctx, db, vendor, prefix)
	}
	for _, sc := range qrStructures {
		t.Run(sc.name, func(t *testing.T) {
			h := newQueryServer(t, sc.raw, seed)
			wantMoved(t, tokenGet(h, "/?page_id=602"), "/?page_id=602", "/")
			wantMoved(t, tokenGet(h, "/?p=602&b=2"), "/?p=602&b=2", "/?b=2")
			if rec := tokenGet(h, "/"); rec.Code != http.StatusOK {
				t.Errorf("GET / = %d, want 200", rec.Code)
			}
		})
	}
}

// Without a static front page the same page redirects to its own path.
func TestQueryPRedirectsFrontPageToSlash(t *testing.T) {
	h := newQueryServer(t, structPostName, func(ctx context.Context, db *sql.DB, vendor, prefix string) error {
		if err := seedQueryRoutes(ctx, db, vendor, prefix); err != nil {
			return err
		}
		return staticFront("602", "")(ctx, db, vendor, prefix)
	})
	wantMoved(t, tokenGet(h, "/?p=602"), "/?p=602", "/")
	plain := newQueryServer(t, structPostName, nil)
	wantMoved(t, tokenGet(plain, "/?p=602"), "/?p=602", "/support/")
}

func TestQueryPRedirectsCustomType(t *testing.T) {
	for _, sc := range qrStructures {
		t.Run(sc.name, func(t *testing.T) {
			h := newQueryServer(t, sc.raw, nil)
			book := "/book/neuromancer" + sc.slash
			wantMoved(t, tokenGet(h, "/?p=700"), "/?p=700", book)
			wantMoved(t, tokenGet(h, "/?p=700&post_type=book&x=1"), "/?p=700&post_type=book&x=1", book+"?x=1")
			// A hierarchical type redirects to its ancestry path.
			wantMoved(t, tokenGet(h, "/?p=811"), "/?p=811", "/volume/vol-1/part-one"+sc.slash)
			for _, path := range []string{book, "/volume/vol-1/part-one" + sc.slash} {
				if rec := tokenGet(h, path); rec.Code != http.StatusOK {
					t.Errorf("GET %s = %d, want 200", path, rec.Code)
				}
			}
		})
	}
}

// The /?p={id}&post_type={name} link REST advertises for a type that has no
// public route is a 404, not a redirect to nowhere.
func TestQueryPUnroutedTypeIs404(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		for _, q := range []string{
			"/?p=812&post_type=ledger", // registered, not public
			"/?p=813&post_type=gadget", // not registered
			"/?p=812",
			"/?p=813",
		} {
			if rec := tokenGet(h, q); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", q, rec.Code)
			}
		}
	})
}

// A row that is not published answers 404 for everyone, with one body, so a
// draft's existence is never visible (Open question 5).
func TestQueryPUnpublishedIs404(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		var want string
		for i, q := range []string{
			"/?p=99999", "/?p=801", "/?p=802", "/?p=803", "/?p=804",
			"/?page_id=805", "/?p=805", "/?page_id=801", "/?page_id=99999",
		} {
			rec := tokenGet(h, q)
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", q, rec.Code)
				continue
			}
			if rec.Header().Get("Location") != "" {
				t.Errorf("GET %s sent Location %q", q, rec.Header().Get("Location"))
			}
			// The 404 page echoes the request path, so compare the status line and
			// the absence of any row text instead of whole bodies.
			for _, leak := range []string{"QR Draft", "QR Private", "QR Trash", "QR Future", "qr-draft"} {
				if strings.Contains(rec.Body.String(), leak) {
					t.Errorf("GET %s body names %q", q, leak)
				}
			}
			if i == 0 {
				want = rec.Body.String()
			} else if rec.Body.String() != want {
				t.Errorf("GET %s body differs from the missing-id 404, so existence is observable", q)
			}
			// A signed-in editor gets the same answer.
			req := authed(httptest.NewRequest(http.MethodGet, q, nil))
			req.Host = "example.test"
			arec := httptest.NewRecorder()
			h.ServeHTTP(arec, req)
			if arec.Code != http.StatusNotFound {
				t.Errorf("signed-in GET %s = %d, want 404", q, arec.Code)
			}
		}
	})
}

func TestQueryIDInvalidIgnored(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		home := tokenGet(h, "/")
		if home.Code != http.StatusOK {
			t.Fatalf("GET / = %d", home.Code)
		}
		for _, key := range []string{"p", "page_id"} {
			for _, v := range []string{"abc", "0", "-1", "%2B5", "+5", "1.5", "", "9999999999999999999", "0x1", "1%20", "00"} {
				q := "/?" + key + "=" + v
				rec := tokenGet(h, q)
				if rec.Code != http.StatusOK || rec.Body.String() != home.Body.String() {
					t.Errorf("GET %s = %d, want the home page (200, same body as /)", q, rec.Code)
				}
			}
		}
	})
}

// The plan's default: the first value of a repeated p is used.
func TestQueryRepeatedPFirstWins(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	wantMoved(t, tokenGet(h, "/?p=1&p=3"), "/?p=1&p=3", "/hello-1/")
	wantMoved(t, tokenGet(h, "/?p=3&p=1"), "/?p=3&p=1", "/hello-3/")
	// An invalid first value is ignored, not skipped past.
	home := tokenGet(h, "/")
	if rec := tokenGet(h, "/?p=x&p=1"); rec.Code != http.StatusOK || rec.Body.String() != home.Body.String() {
		t.Errorf("GET /?p=x&p=1 = %d, want the home page", rec.Code)
	}
}

// The plan's default: p wins over page_id, and page_id stays on the target.
func TestQueryPBeatsPageID(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	wantMoved(t, tokenGet(h, "/?page_id=601&p=1"), "/?page_id=601&p=1", "/hello-1/?page_id=601")
	wantMoved(t, tokenGet(h, "/?p=1&page_id=601"), "/?p=1&page_id=601", "/hello-1/?page_id=601")
	// An invalid p lets page_id through.
	wantMoved(t, tokenGet(h, "/?p=abc&page_id=601"), "/?p=abc&page_id=601", "/handbook/onboarding/?p=abc")
}

func TestQueryRedirectDropsConsumedKeys(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	cases := []struct{ req, want string }{
		{"/?b=2&p=1&a=%20x", "/hello-1/?b=2&a=%20x"},
		{"/?p=1&post_type=post&c=3", "/hello-1/?c=3"},
		{"/?page_id=601&x=%C3%A9&y", "/handbook/onboarding/?x=%C3%A9&y"},
		{"/?%70=1&z=1", "/hello-1/?z=1"}, // a percent-encoded key is the same key
		{"/?p=1&page_id=601", "/hello-1/?page_id=601"},
		{"/?s=caf%C3%A9%20au%20lait&p=1", "/hello-1/?s=caf%C3%A9%20au%20lait"},
	}
	for _, tc := range cases {
		wantMoved(t, tokenGet(h, tc.req), tc.req, tc.want)
	}
}

func TestQueryRedirectReadOnlyOnHome(t *testing.T) {
	h := newQueryServer(t, structPostName, nil)
	for _, p := range []string{"/page/2/?p=1", "/category/news/?p=1", "/hello-3/?p=1", "/hello-3/?page_id=1"} {
		rec := tokenGet(h, p)
		if rec.Code == http.StatusMovedPermanently && strings.Contains(rec.Header().Get("Location"), "hello-1") {
			t.Errorf("GET %s redirected to the post %q; ?p= is read on the home route only", p, rec.Header().Get("Location"))
		}
	}
	if rec := tokenGet(h, "/hello-3/?p=1"); rec.Code != http.StatusOK {
		t.Errorf("GET /hello-3/?p=1 = %d, want 200", rec.Code)
	}
}

// A protected published post redirects to its canonical URL, where the gate
// applies; the redirect response itself carries no body text.
func TestQueryPPasswordProtectedStaysGated(t *testing.T) {
	for _, sc := range qrStructures {
		t.Run(sc.name, func(t *testing.T) {
			h := newQueryServer(t, sc.raw, nil)
			for _, q := range []string{"/?p=401", "/?p=411", "/?page_id=411"} {
				rec := tokenGet(h, q)
				if rec.Code != http.StatusMovedPermanently {
					t.Fatalf("GET %s = %d, want 301", q, rec.Code)
				}
				if strings.Contains(rec.Body.String(), protectedMarker) || strings.Contains(rec.Body.String(), ppPageMark) {
					t.Errorf("GET %s redirect body leaks protected text", q)
				}
				final := tokenGet(h, rec.Header().Get("Location"))
				if final.Code != http.StatusOK {
					t.Fatalf("GET %s = %d, want the gate page", rec.Header().Get("Location"), final.Code)
				}
				for _, leak := range append([]string{protectedMarker, ppPageMark}, strings.Fields(protectedWords)...) {
					if strings.Contains(final.Body.String(), leak) {
						t.Errorf("GET %s discloses %q", rec.Header().Get("Location"), leak)
					}
				}
			}
		})
	}
}

// The advertised comment link /?p=1#comment-101 reaches the server as /?p=1.
func TestQueryRedirectCommentLink(t *testing.T) {
	eachQueryStructure(t, func(t *testing.T, h http.Handler, sc qrStructure) {
		wantMoved(t, tokenGet(h, "/?p=1"), "/?p=1", sc.hello)
	})
}

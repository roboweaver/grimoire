package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// Task 1.1 — REST half of the password-protection disclosure proof (M26 PR 1).
// Written RED first: content.rendered and excerpt.rendered of a protected row
// are served to an anonymous caller until the REST gate lands.

type restProtectedPost struct {
	ID      int64 `json:"id"`
	Content struct {
		Rendered  string `json:"rendered"`
		Protected bool   `json:"protected"`
	} `json:"content"`
	Excerpt struct {
		Rendered string `json:"rendered"`
	} `json:"excerpt"`
}

func assertRESTPostLocked(t *testing.T, p restProtectedPost) {
	t.Helper()
	all := append([]string{protectedMarker}, strings.Fields(protectedWords)...)
	for _, leak := range all {
		if strings.Contains(p.Content.Rendered, leak) {
			t.Errorf("content.rendered discloses %q to an anonymous caller", leak)
		}
		if strings.Contains(p.Excerpt.Rendered, leak) {
			t.Errorf("excerpt.rendered discloses %q to an anonymous caller", leak)
		}
	}
	if !p.Content.Protected {
		t.Errorf("content.protected = false, want true")
	}
}

func TestRESTPostPassLeak(t *testing.T) {
	h := newRESTRouterSeeded(t, &fakeSessions{}, "", seedProtectedPost)

	t.Run("item", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts/"+strconv.Itoa(protectedID), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET item = %d, want 200 (setup error, not the disclosure); body: %.300s", rec.Code, rec.Body.String())
		}
		var p restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("decode: %v", err)
		}
		assertRESTPostLocked(t, p)
	})

	t.Run("collection", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET collection = %d, want 200; body: %.300s", rec.Code, rec.Body.String())
		}
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
			t.Fatalf("decode: %v", err)
		}
		found := false
		for _, p := range ps {
			if p.ID == protectedID {
				found = true
				assertRESTPostLocked(t, p)
			}
		}
		if !found {
			t.Fatalf("protected post %d not in collection (setup error)", protectedID)
		}
	})
}

// restPassGet issues a GET against h as the given fake session principal
// (nil = anonymous) and returns the recorder.
func restPassGet(h http.Handler, path string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if signedIn {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func restPassSession(userID int64, role string) *fakeSessions {
	return &fakeSessions{
		authPrincipal: auth.Principal{UserID: userID, Login: "u", Roles: []string{role}, Caps: auth.CapabilitiesForRoles(role)},
		authSession:   domain.Session{ID: "s1", UserID: userID, CSRFToken: "tok"},
	}
}

func decodeRESTPassItem(t *testing.T, rec *httptest.ResponseRecorder) restProtectedPost {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %.300s", rec.Code, rec.Body.String())
	}
	var p restProtectedPost
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return p
}

func assertRESTPostRevealed(t *testing.T, p restProtectedPost) {
	t.Helper()
	if !strings.Contains(p.Content.Rendered, protectedMarker) {
		t.Errorf("content.rendered = %q, want the body", p.Content.Rendered)
	}
	if !strings.Contains(p.Excerpt.Rendered, protectedMarker) {
		t.Errorf("excerpt.rendered = %q, want the derived excerpt", p.Excerpt.Rendered)
	}
	if !p.Content.Protected {
		t.Errorf("content.protected = false, want true")
	}
}

func TestRESTPostPassMatrix(t *testing.T) {
	item := "/wp-json/wp/v2/posts/" + strconv.Itoa(protectedID)
	anon := newRESTRouterSeeded(t, &fakeSessions{authErr: auth.ErrInvalidCredentials}, "", seedProtectedPost)

	t.Run("anonymous item and collection are blank", func(t *testing.T) {
		assertRESTPostLocked(t, decodeRESTPassItem(t, restPassGet(anon, item, false)))
	})
	t.Run("right password on the item reveals", func(t *testing.T) {
		assertRESTPostRevealed(t, decodeRESTPassItem(t, restPassGet(anon, item+"?password=secret", false)))
	})
	t.Run("wrong password on the item is 403", func(t *testing.T) {
		rec := restPassGet(anon, item+"?password=wrong", false)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body: %.300s", rec.Code, rec.Body.String())
		}
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Code != "rest_post_incorrect_password" || e.Message != "Incorrect post password." {
			t.Errorf("error = %+v", e)
		}
		for _, leak := range append([]string{protectedMarker}, strings.Fields(protectedWords)...) {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("403 body discloses %q", leak)
			}
		}
	})
	t.Run("slug query follows the item rules", func(t *testing.T) {
		rec := restPassGet(anon, "/wp-json/wp/v2/posts?slug="+protectedSlug, false)
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil || len(ps) != 1 {
			t.Fatalf("slug collection = %d %q (%v)", rec.Code, rec.Body.String(), err)
		}
		assertRESTPostLocked(t, ps[0])
		rec = restPassGet(anon, "/wp-json/wp/v2/posts?slug="+protectedSlug+"&password=wrong", false)
		if rec.Code != http.StatusForbidden {
			t.Errorf("slug with wrong password = %d, want 403", rec.Code)
		}
		rec = restPassGet(anon, "/wp-json/wp/v2/posts?slug="+protectedSlug+"&password=secret", false)
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil || len(ps) != 1 {
			t.Fatalf("slug+password = %d %q", rec.Code, rec.Body.String())
		}
		assertRESTPostRevealed(t, ps[0])
	})
	t.Run("collection with a wrong password stays blank without an error", func(t *testing.T) {
		rec := restPassGet(anon, "/wp-json/wp/v2/posts?password=wrong", false)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.ID == protectedID {
				assertRESTPostLocked(t, p)
			}
		}
	})
	t.Run("collection with the right password reveals the matching row", func(t *testing.T) {
		rec := restPassGet(anon, "/wp-json/wp/v2/posts?password=secret", false)
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.ID == protectedID {
				assertRESTPostRevealed(t, p)
			}
		}
	})
	t.Run("an unprotected row is unchanged", func(t *testing.T) {
		rec := restPassGet(anon, "/wp-json/wp/v2/posts/1", false)
		var p restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("GET posts/1 = %d (%v)", rec.Code, err)
		}
		if p.Content.Rendered == "" || p.Content.Protected {
			t.Errorf("unprotected row: content = %+v", p.Content)
		}
		rec = restPassGet(anon, "/wp-json/wp/v2/posts/1?password=anything", false)
		if rec.Code != http.StatusOK {
			t.Errorf("unprotected row with a password = %d, want 200", rec.Code)
		}
	})

	t.Run("administrator reads the body without a password", func(t *testing.T) {
		h := newRESTRouterSeeded(t, restPassSession(1, auth.RoleAdministrator), "", seedProtectedPost)
		assertRESTPostRevealed(t, decodeRESTPassItem(t, restPassGet(h, item, true)))
	})
	t.Run("author reads own post but not another author's", func(t *testing.T) {
		own := newRESTRouterSeeded(t, restPassSession(1, auth.RoleAuthor), "", seedProtectedPost)
		assertRESTPostRevealed(t, decodeRESTPassItem(t, restPassGet(own, item, true)))
		other := newRESTRouterSeeded(t, restPassSession(2, auth.RoleAuthor), "", seedProtectedPost)
		assertRESTPostLocked(t, decodeRESTPassItem(t, restPassGet(other, item, true)))
	})
	t.Run("administrator sees bodies in the collection", func(t *testing.T) {
		h := newRESTRouterSeeded(t, restPassSession(1, auth.RoleAdministrator), "", seedProtectedPost)
		var ps []restProtectedPost
		if err := json.Unmarshal(restPassGet(h, "/wp-json/wp/v2/posts", true).Body.Bytes(), &ps); err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.ID == protectedID {
				assertRESTPostRevealed(t, p)
			}
		}
	})
}

const protectedPageID = 402

// seedProtectedPage inserts a published page with post_password 'secret'.
func seedProtectedPage(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status, post_password) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := db.ExecContext(ctx, rebind.Rebind(vendor, q),
		protectedPageID, 1, "2024-02-02 00:00:00",
		"<p>"+protectedMarker+" "+protectedWords+"</p>", "Locked Page", "",
		"publish", "protected-page", "page", "closed", "secret")
	return err
}

func TestRESTPostPassPage(t *testing.T) {
	h := newRESTRouterSeeded(t, &fakeSessions{authErr: auth.ErrInvalidCredentials}, "", seedProtectedPage)
	item := "/wp-json/wp/v2/pages/" + strconv.Itoa(protectedPageID)
	assertRESTPostLocked(t, decodeRESTPassItem(t, restPassGet(h, item, false)))
	assertRESTPostRevealed(t, decodeRESTPassItem(t, restPassGet(h, item+"?password=secret", false)))
	if rec := restPassGet(h, item+"?password=nope", false); rec.Code != http.StatusForbidden {
		t.Errorf("wrong password on a page = %d, want 403", rec.Code)
	}
	rec := restPassGet(h, "/wp-json/wp/v2/pages", false)
	var ps []restProtectedPost
	if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range ps {
		if p.ID == protectedPageID {
			found = true
			assertRESTPostLocked(t, p)
		}
	}
	if !found {
		t.Fatal("protected page not in the pages collection (setup error)")
	}
}

// TestRESTPostPassCustomType covers a registered custom post type, on the
// rcpEnv wiring used by the other custom-type REST tests.
func TestRESTPostPassCustomType(t *testing.T) {
	e := newRCPEnv(t)
	if _, err := e.repos.DB().ExecContext(context.Background(),
		"UPDATE "+e.cfg.TablePrefix+"posts SET post_password = 'secret', post_content = ?, post_excerpt = '' WHERE "+rebind.Ident("sqlite", "ID")+" = ?",
		"<p>"+protectedMarker+" "+protectedWords+"</p>", e.dune); err != nil {
		t.Fatal(err)
	}
	item := "/wp-json/wp/v2/library/" + strconv.FormatInt(e.dune, 10)
	anon := e.handler(t, true)
	assertRESTPostLocked(t, decodeRESTPassItem(t, rcpGet(anon, item, false)))
	assertRESTPostRevealed(t, decodeRESTPassItem(t, rcpGet(anon, item+"?password=secret", false)))
	if rec := rcpGet(anon, item+"?password=nope", false); rec.Code != http.StatusForbidden {
		t.Errorf("wrong password on a custom type item = %d, want 403", rec.Code)
	}
	for _, p := range func() []restProtectedPost {
		var ps []restProtectedPost
		if err := json.Unmarshal(rcpGet(anon, "/wp-json/wp/v2/library", false).Body.Bytes(), &ps); err != nil {
			t.Fatal(err)
		}
		return ps
	}() {
		if p.ID == e.dune {
			assertRESTPostLocked(t, p)
		}
	}
	// The author of the row (user 1, edit_posts and edit_published_posts) reads it.
	author := e.handler(t, true, "edit_posts", "edit_published_posts")
	assertRESTPostRevealed(t, decodeRESTPassItem(t, rcpGet(author, item, true)))
}

// TestRESTPostPassWriterResponse: the create/update response for a caller who
// passed the write check carries the body (writeRESTPostResult).
func TestRESTPostPassWriterResponse(t *testing.T) {
	fake := restPassSession(1, auth.RoleAdministrator)
	h, repos, _ := newAppPasswordWriteRESTRouterWithSessions(t, fake)
	if err := seedProtectedPost(context.Background(), repos.DB(), "sqlite", "wp_"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/wp-json/wp/v2/posts/"+strconv.Itoa(protectedID), strings.NewReader(`{"title":"Locked Post"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", "tok")
	req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assertRESTPostRevealed(t, decodeRESTPassItem(t, rec))
}

// TestRESTPostPassMediaUpEmbed: the _embedded.up of a media item whose parent
// is protected follows the same rule as the post itself.
func TestRESTPostPassMediaUpEmbed(t *testing.T) {
	up := func(t *testing.T, fake *fakeSessions, signedIn bool) map[string]any {
		t.Helper()
		h, repos, _ := newAppPasswordRESTRouter(t, fake, false, "")
		ctx := context.Background()
		if err := seedProtectedPost(ctx, repos.DB(), "sqlite", "wp_"); err != nil {
			t.Fatal(err)
		}
		if _, err := repos.DB().ExecContext(ctx, "UPDATE wp_posts SET post_parent = ? WHERE "+rebind.Ident("sqlite", "ID")+" = 201", protectedID); err != nil {
			t.Fatal(err)
		}
		rec := restPassGet(h, "/wp-json/wp/v2/media/201?_embed=1", signedIn)
		if rec.Code != http.StatusOK {
			t.Fatalf("media = %d; body %.300s", rec.Code, rec.Body.String())
		}
		var m struct {
			Embedded struct {
				Up []map[string]any `json:"up"`
			} `json:"_embedded"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || len(m.Embedded.Up) != 1 {
			t.Fatalf("no _embedded.up: %q (%v)", rec.Body.String(), err)
		}
		return m.Embedded.Up[0]
	}
	rendered := func(m map[string]any, key string) string {
		o, _ := m[key].(map[string]any)
		s, _ := o["rendered"].(string)
		return s
	}
	anon := up(t, &fakeSessions{authErr: auth.ErrInvalidCredentials}, false)
	if rendered(anon, "content") != "" || rendered(anon, "excerpt") != "" {
		t.Errorf("anonymous _embedded.up discloses the protected parent: %v", anon)
	}
	admin := up(t, restPassSession(1, auth.RoleAdministrator), true)
	if !strings.Contains(rendered(admin, "content"), protectedMarker) {
		t.Errorf("administrator _embedded.up has no body: %v", admin)
	}
}

// TestRESTPostPassSearchExcluded: an anonymous ?search= on the posts
// collection must not match protected rows (Open question 8), or the search
// becomes an oracle for the withheld body. A signed-in caller still finds them.
func TestRESTPostPassSearchExcluded(t *testing.T) {
	list := func(h http.Handler, query string, signedIn bool) ([]restProtectedPost, string) {
		t.Helper()
		rec := restPassGet(h, "/wp-json/wp/v2/posts?"+query, signedIn)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ?%s = %d", query, rec.Code)
		}
		var ps []restProtectedPost
		if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
			t.Fatal(err)
		}
		return ps, rec.Header().Get("X-WP-Total")
	}
	anon := newRESTRouterSeeded(t, &fakeSessions{authErr: auth.ErrInvalidCredentials}, "", seedProtectedPost)
	for _, q := range []string{"search=zanzibar", "search=Locked"} {
		ps, total := list(anon, q, false)
		if len(ps) != 0 || total != "0" {
			t.Errorf("anonymous ?%s = %d rows, X-WP-Total %q; want none", q, len(ps), total)
		}
	}
	admin := newRESTRouterSeeded(t, restPassSession(1, auth.RoleAdministrator), "", seedProtectedPost)
	ps, total := list(admin, "search=zanzibar", true)
	if len(ps) != 1 || ps[0].ID != protectedID || total != "1" {
		t.Errorf("administrator ?search=zanzibar = %+v, X-WP-Total %q; want the protected row", ps, total)
	}
	// Without a search term the anonymous collection still lists the row, blank.
	ps, _ = list(anon, "", false)
	found := false
	for _, p := range ps {
		found = found || p.ID == protectedID
	}
	if !found {
		t.Errorf("anonymous collection without search no longer lists the protected row")
	}
}

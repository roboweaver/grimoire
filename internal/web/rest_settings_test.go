package web_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/admin"
	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// M24 task 9.1: GET and POST/PUT/PATCH /wp/v2/settings.

const settingsCSRF = "settings-token"

var settingsKeys = []string{
	"title", "description", "url", "email", "timezone", "date_format", "time_format",
	"start_of_week", "language", "use_smilies", "default_category", "default_post_format",
	"posts_per_page", "show_on_front", "page_on_front", "page_for_posts",
	"default_ping_status", "default_comment_status", "site_logo", "site_icon",
}

// newSettingsRouter is newRESTRouter plus WithRESTSettings and Application
// Password auth (newRESTRouter itself is left alone so the index tests do not
// change). role "" is anonymous; otherwise a session principal with the given
// role and CSRF token settingsCSRF. wire false leaves the settings service
// off to check the index and the 404.
func newSettingsRouter(t *testing.T, role string, wire bool) (http.Handler, *storage.Repositories, *auth.ApplicationPasswords) {
	t.Helper()
	ctx := context.Background()
	cfg := config.DatabaseConfig{Vendor: "sqlite", DSN: filepath.Join(t.TempDir(), "grimoire.db"), TablePrefix: "wp_"}
	repos, err := storage.New(cfg)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { repos.Close() })
	migFS, err := storage.MigrationsFS(cfg.Vendor)
	if err != nil {
		t.Fatalf("MigrationsFS: %v", err)
	}
	if _, err := migrate.Apply(ctx, repos.DB(), migFS, cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("migrate.Apply: %v", err)
	}
	if err := storagetest.SeedFixtures(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("SeedFixtures: %v", err)
	}
	// The seeded user 1 has no role; make it an administrator so an
	// Application Password authenticates with manage_options.
	if _, err := repos.DB().ExecContext(ctx,
		"INSERT INTO wp_usermeta (user_id, meta_key, meta_value) VALUES (1, 'wp_capabilities', 'a:1:{s:13:\"administrator\";b:1;}')"); err != nil {
		t.Fatalf("seed capabilities: %v", err)
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	fake := &fakeSessions{}
	if role != "" {
		fake.authPrincipal = auth.NewPrincipal(1, "u", []string{role})
		fake.authSession = domain.Session{ID: "s1", UserID: 1, CSRFToken: settingsCSRF}
	} else {
		fake.authErr = auth.ErrInvalidCredentials
	}
	adminSvc := content.NewAdminService(repos.AdminPosts, repos.PostWriter, repos.PostCounter, repos.UserCounter, repos.TermCounter, repos.Users)
	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, "wp_")
	ap := &auth.ApplicationPasswords{Users: repos.Users, Meta: repos.UserMeta, Prefix: "wp_"}
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng,
		nil,
	).WithAuth(fake, web.AuthConfig{}).
		WithAdmin(admin.Handler("/admin"), adminSvc).
		WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, 0).
		WithApplicationPasswords(ap, false, "")
	if wire {
		srv = srv.WithRESTSettings(content.NewSettingsService(repos.Options, repos.OptionWriter))
	}
	return srv.Routes(), repos, ap
}

// settingsReq builds a request; session callers carry the cookie and, when
// csrf is true, the CSRF header.
func settingsReq(method, body string, signedIn, csrf bool) *http.Request {
	req := httptest.NewRequest(method, "/wp-json/wp/v2/settings", strings.NewReader(body))
	req.Host = "example.test"
	req.Header.Set("Content-Type", "application/json")
	if signedIn {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	}
	if csrf {
		req.Header.Set("X-CSRF-Token", settingsCSRF)
	}
	return req
}

func settingsOption(t *testing.T, repos *storage.Repositories, name string) (string, bool) {
	t.Helper()
	var v string
	err := repos.DB().QueryRowContext(context.Background(), "SELECT option_value FROM wp_options WHERE option_name = ?", name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false
	}
	if err != nil {
		t.Fatalf("read option %s: %v", name, err)
	}
	return v, true
}

// seededBlogname is the blogname row storagetest.SeedFixtures inserts.
const seededBlogname = "grimoire test"

func requireBlognameUnchanged(t *testing.T, repos *storage.Repositories, what string) {
	t.Helper()
	if v, _ := settingsOption(t, repos, "blogname"); v != seededBlogname {
		t.Errorf("%s: blogname = %q, want unchanged %q", what, v, seededBlogname)
	}
}

func TestRESTSettingsGetCapability(t *testing.T) {
	for _, tc := range []struct {
		role   string
		signed bool
		status int
	}{{"", false, 401}, {"subscriber", true, 403}, {"editor", true, 403}, {"administrator", true, 200}} {
		h, _, _ := newSettingsRouter(t, tc.role, true)
		rec := serve(h, settingsReq(http.MethodGet, "", tc.signed, false))
		if tc.status == 200 {
			obj := siteObject(t, rec, 200)
			if missing := siteHas(obj, settingsKeys...); len(missing) != 0 {
				t.Errorf("missing keys %v", missing)
			}
			if len(obj) != 20 {
				t.Errorf("got %d keys, want 20: %v", len(obj), siteKeys(obj))
			}
			if _, has := obj["_links"]; has {
				t.Error("settings must carry no _links")
			}
			continue
		}
		if code := siteErrCode(t, rec, tc.status); code != "rest_forbidden" {
			t.Errorf("role %q: code = %q, want rest_forbidden", tc.role, code)
		}
	}
}

func TestRESTSettingsGetDefaultsAndContextIgnored(t *testing.T) {
	h, _, _ := newSettingsRouter(t, "administrator", true)
	obj := siteObject(t, serve(h, newSettingsGet("?context=edit")), 200)
	if obj["language"] != "en_US" || obj["use_smilies"] != true || obj["posts_per_page"] != float64(10) {
		t.Errorf("defaults wrong: %v", obj)
	}
}

func newSettingsGet(query string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/settings"+query, nil)
	req.Host = "example.test"
	req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	return req
}

func TestRESTSettingsWriteMethods(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		h, repos, _ := newSettingsRouter(t, "administrator", true)
		rec := serve(h, settingsReq(method, `{"title":"A & B"}`, true, true))
		obj := siteObject(t, rec, 200)
		if obj["title"] != "A &amp; B" || len(obj) != 20 {
			t.Errorf("%s: body = %v", method, obj)
		}
		if v, ok := settingsOption(t, repos, "blogname"); !ok || v != "A &amp; B" {
			t.Errorf("%s: blogname = %q (exists %v)", method, v, ok)
		}
		// The response equals the next GET.
		next := siteObject(t, serve(h, newSettingsGet("")), 200)
		if next["title"] != obj["title"] {
			t.Errorf("%s: GET title = %v, want %v", method, next["title"], obj["title"])
		}
	}
}

func TestRESTSettingsWriteCapability(t *testing.T) {
	for _, tc := range []struct {
		role   string
		signed bool
		status int
	}{{"", false, 401}, {"subscriber", true, 403}, {"editor", true, 403}} {
		h, repos, _ := newSettingsRouter(t, tc.role, true)
		rec := serve(h, settingsReq(http.MethodPost, `{"title":"x"}`, tc.signed, true))
		if code := siteErrCode(t, rec, tc.status); code != "rest_forbidden" {
			t.Errorf("role %q: code = %q", tc.role, code)
		}
		requireBlognameUnchanged(t, repos, "role "+tc.role)
	}
}

func TestRESTSettingsCSRF(t *testing.T) {
	h, repos, ap := newSettingsRouter(t, "administrator", true)
	// Session write without the token is refused.
	rec := serve(h, settingsReq(http.MethodPost, `{"title":"nope"}`, true, false))
	if code := siteErrCode(t, rec, 403); code != "rest_forbidden" {
		t.Errorf("code = %q, want rest_forbidden", code)
	}
	requireBlognameUnchanged(t, repos, "no CSRF token")
	// With the token it succeeds.
	siteObject(t, serve(h, settingsReq(http.MethodPost, `{"title":"yes"}`, true, true)), 200)
	// An Application Password write needs no token and no session cookie.
	secret := mintAppPassword(t, context.Background(), ap)
	req := settingsReq(http.MethodPatch, `{"description":"via app"}`, false, false)
	req.SetBasicAuth("admin", secret)
	req.RemoteAddr = "203.0.113.9:4242"
	obj := siteObject(t, serve(h, req), 200)
	if obj["description"] != "via app" {
		t.Errorf("description = %v", obj["description"])
	}
}

func TestRESTSettingsSchemaFailureWritesNothing(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	rec := serve(h, settingsReq(http.MethodPost, `{"title":"ok","posts_per_page":"abc","default_ping_status":"maybe"}`, true, true))
	if code := siteErrCode(t, rec, 400); code != "rest_invalid_param" {
		t.Errorf("code = %q, want rest_invalid_param", code)
	}
	if !strings.Contains(rec.Body.String(), "posts_per_page") || !strings.Contains(rec.Body.String(), "default_ping_status") {
		t.Errorf("message should name the failing keys: %s", rec.Body.String())
	}
	requireBlognameUnchanged(t, repos, "schema failure")
	for _, name := range []string{"posts_per_page", "default_ping_status"} {
		if _, ok := settingsOption(t, repos, name); ok {
			t.Errorf("option %s was written", name)
		}
	}
}

func TestRESTSettingsEmailSchemaAndSanitize(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	// An address that is not an email fails the schema (Req 6.3).
	rec := serve(h, settingsReq(http.MethodPost, `{"email":"nope"}`, true, true))
	if code := siteErrCode(t, rec, 400); code != "rest_invalid_param" {
		t.Errorf("code = %q", code)
	}
	// A sanitize rejection (timezone not known) is a silent keep (Req 6.6).
	siteObject(t, serve(h, settingsReq(http.MethodPost, `{"timezone":"Europe/Paris"}`, true, true)), 200)
	obj := siteObject(t, serve(h, settingsReq(http.MethodPost, `{"timezone":"Mars/Base"}`, true, true)), 200)
	if obj["timezone"] != "Europe/Paris" {
		t.Errorf("timezone = %v, want unchanged Europe/Paris", obj["timezone"])
	}
	if v, _ := settingsOption(t, repos, "timezone_string"); v != "Europe/Paris" {
		t.Errorf("stored timezone_string = %q", v)
	}
}

func TestRESTSettingsURLWritesSiteurlOnly(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	if _, err := repos.DB().Exec("INSERT INTO wp_options (option_name, option_value, autoload) VALUES ('home', 'https://home.test', 'yes')"); err != nil {
		t.Fatal(err)
	}
	obj := siteObject(t, serve(h, settingsReq(http.MethodPost, `{"url":"https://x.test"}`, true, true)), 200)
	if obj["url"] != "https://x.test" {
		t.Errorf("url = %v", obj["url"])
	}
	if v, _ := settingsOption(t, repos, "siteurl"); v != "https://x.test" {
		t.Errorf("siteurl = %q", v)
	}
	if v, _ := settingsOption(t, repos, "home"); v != "https://home.test" {
		t.Errorf("home = %q, want unchanged", v)
	}
}

func TestRESTSettingsNullDeletes(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	siteObject(t, serve(h, settingsReq(http.MethodPost, `{"title":"x"}`, true, true)), 200)
	obj := siteObject(t, serve(h, settingsReq(http.MethodPost, `{"title":null}`, true, true)), 200)
	if v, has := obj["title"]; !has || v != nil {
		t.Errorf("title = %v (present %v), want null", v, has)
	}
	if _, ok := settingsOption(t, repos, "blogname"); ok {
		t.Error("blogname row still exists")
	}
	if next := siteObject(t, serve(h, newSettingsGet("")), 200); next["title"] != nil {
		t.Errorf("GET title = %v, want null", next["title"])
	}
}

func TestRESTSettingsNullOverInvalidStored(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	if _, err := repos.DB().Exec("INSERT INTO wp_options (option_name, option_value, autoload) VALUES ('posts_per_page', 'abc', 'yes')"); err != nil {
		t.Fatal(err)
	}
	rec := serve(h, settingsReq(http.MethodPost, `{"title":"x","posts_per_page":null}`, true, true))
	if code := siteErrCode(t, rec, 500); code != "rest_invalid_stored_value" {
		t.Errorf("code = %q, want rest_invalid_stored_value", code)
	}
	requireBlognameUnchanged(t, repos, "null over invalid stored")
	if v, _ := settingsOption(t, repos, "posts_per_page"); v != "abc" {
		t.Errorf("posts_per_page = %q, want unchanged", v)
	}
}

func TestRESTSettingsBadBodyAndUnknownKey(t *testing.T) {
	h, repos, _ := newSettingsRouter(t, "administrator", true)
	for _, body := range []string{"not json", "", "[1]"} {
		rec := serve(h, settingsReq(http.MethodPost, body, true, true))
		if code := siteErrCode(t, rec, 400); code != "rest_invalid_param" {
			t.Errorf("body %q: code = %q", body, code)
		}
	}
	obj := siteObject(t, serve(h, settingsReq(http.MethodPost, `{"foo":1,"siteurl":"https://evil.test"}`, true, true)), 200)
	if len(obj) != 20 {
		t.Errorf("response has %d keys", len(obj))
	}
	for _, name := range []string{"foo", "siteurl"} {
		if _, ok := settingsOption(t, repos, name); ok {
			t.Errorf("option %s written from an unknown key", name)
		}
	}
	// context is ignored on a write.
	req := settingsReq(http.MethodPost, `{"title":"c"}`, true, true)
	req.URL.RawQuery = "context=edit"
	siteObject(t, serve(h, req), 200)
}

func TestRESTSettingsIndexOnlyWhenWired(t *testing.T) {
	for _, wire := range []bool{true, false} {
		h, _, _ := newSettingsRouter(t, "administrator", wire)
		req := httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/", nil)
		req.Host = "example.test"
		obj := siteObject(t, serve(h, req), 200)
		routes := obj["routes"].(map[string]any)
		entry, has := routes["/wp/v2/settings"]
		if has != wire {
			t.Fatalf("wired=%v: settings in index = %v", wire, has)
		}
		if wire {
			methods := entry.(map[string]any)["methods"].([]any)
			var got []string
			for _, m := range methods {
				got = append(got, m.(string))
			}
			if strings.Join(got, ",") != "GET,POST,PUT,PATCH,OPTIONS" {
				t.Errorf("methods = %v", got)
			}
		} else if code := siteErrCode(t, serve(h, settingsReq(http.MethodGet, "", true, false)), 404); code != "rest_no_route" {
			t.Errorf("unwired code = %q", code)
		}
	}
}

// TestRESTSettingsMatchesWordPressCapture compares the key set and JSON types
// of GET /settings with a response captured from WordPress 6.9.4 (M24 task
// 9.5; provenance in testdata/wp/provenance.json). A null on either side is
// not compared, because an empty database has no stored values.
func TestRESTSettingsMatchesWordPressCapture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "wp", "settings.json"))
	if err != nil {
		t.Fatalf("read capture: %v", err)
	}
	var wp map[string]any
	if err := json.Unmarshal(raw, &wp); err != nil {
		t.Fatalf("decode capture: %v", err)
	}
	h, _, _ := newSettingsRouter(t, "administrator", true)
	ours := siteObject(t, serve(h, newSettingsGet("")), 200)
	for k, wv := range wp {
		ov, ok := ours[k]
		if !ok {
			t.Errorf("key %q is in the WordPress capture but not in the response", k)
			continue
		}
		if wv == nil || ov == nil {
			continue
		}
		if reflect.TypeOf(wv) != reflect.TypeOf(ov) {
			t.Errorf("%s: WordPress type %T, response type %T", k, wv, ov)
		}
	}
	for k := range ours {
		if _, ok := wp[k]; !ok {
			t.Errorf("key %q is in the response but not in the WordPress capture", k)
		}
	}
}

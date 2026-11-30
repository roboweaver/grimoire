package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/admin"
	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/web"
)

// M24 PR 1 test wiring for the site descriptor routes (types, taxonomies,
// statuses). The registry holds one public hierarchical type (handbook), one
// non-public type (secret) and a taxonomy (topic) attached to handbook.

func siteConfig() config.ContentConfig {
	yes, no := true, false
	return config.ContentConfig{
		PostTypes: []config.PostTypeConfig{
			{Name: "handbook", Public: &yes, Slug: "handbook", RESTBase: "handbook", Hierarchical: true, CapabilityType: "handbook", Taxonomies: []string{"topic"}},
			{Name: "secret", Public: &no, Slug: "secret", RESTBase: "secrets", CapabilityType: "secret"},
		},
		Taxonomies: []config.TaxonomyConfig{
			{Name: "topic", Public: &yes, Slug: "topic", RESTBase: "topics", ObjectTypes: []string{"handbook"}},
		},
	}
}

// newSiteRouter builds the live router with the site registry. role "" is an
// anonymous caller; otherwise the caller is a session principal. role is a
// "+"-separated list: default role names expand to their capability sets and
// any other entry is an explicit capability (for example
// "editor+edit_handbooks"). Registered types use their own capability_type,
// so no default role can edit them without such a grant.
func newSiteRouter(t *testing.T, role string) http.Handler {
	t.Helper()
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
	if _, err := migrate.Apply(t.Context(), repos.DB(), migFS, cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("migrate.Apply: %v", err)
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse("/%postname%/", "", "")
	if err != nil {
		t.Fatalf("routing.Parse: %v", err)
	}
	reg, err := registry.Build(siteConfig(), st)
	if err != nil {
		t.Fatalf("registry.Build: %v", err)
	}
	types, taxes := reg.Routes()
	st = st.WithCustomTypes(types, taxes)
	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, "wp_").WithPermalinks(st).WithRegistry(reg)
	fake := &fakeSessions{}
	if role != "" {
		fake.authPrincipal = auth.NewPrincipal(1, "u", strings.Split(role, "+"))
		fake.authSession = domain.Session{ID: "s1", UserID: 1, CSRFToken: "tok"}
	} else {
		fake.authErr = auth.ErrInvalidCredentials
	}
	adminSvc := content.NewAdminService(repos.AdminPosts, repos.PostWriter, repos.PostCounter, repos.UserCounter, repos.TermCounter, repos.Users)
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		content.NewOptionService(repos.Options),
		eng,
		nil,
	).WithPermalinks(st).
		WithAuth(fake, web.AuthConfig{}).
		WithAdmin(admin.Handler("/admin"), adminSvc).
		WithREST(mapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users, 0).
		WithRegistry(reg, content.NewCustomPostService(repos.PostNodeReader, repos.Posts))
	return srv.Routes()
}

// siteGet issues GET path, with a session cookie when role is not anonymous.
func siteGet(h http.Handler, path string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "example.test"
	if signedIn {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// siteObject decodes a JSON object body, failing when the status differs.
func siteObject(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) map[string]any {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return m
}

// siteKeyOrder returns the top-level keys of a JSON object in document order.
func siteKeyOrder(t *testing.T, body []byte) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(body)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("body is not an object: %q (%v)", body, err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatalf("skip value: %v", err)
		}
	}
	return keys
}

func siteKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func siteHas(m map[string]any, keys ...string) []string {
	var missing []string
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}

func siteErrCode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) string {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
	}
	var e struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return e.Code
}

func newSiteRequest(method, path string) *http.Request {
	req := httptest.NewRequest(method, path, nil)
	req.Host = "example.test"
	req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

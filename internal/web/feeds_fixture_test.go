package web_test

import (
	"context"
	"database/sql"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/storage/migrate"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
	"github.com/roboweaver/grimoire/internal/storage/storagetest"
	"github.com/roboweaver/grimoire/internal/web"
)

// M28 PR 1 fixture: the hostile site. Every row below that must not reach a
// feed carries a SECRET- marker, so a test asserts the absence of the marker
// instead of listing what is present. storagetest.SeedFixtures adds the
// published posts 1-3 ("Hello One" to "Hello Three"), the draft 4, the page 5
// and the attachments; this file adds the rest.
const (
	feedHome = "https://example.test"

	feedSecretDraft   = "SECRET-DRAFT-TITLE"
	feedSecretPrivate = "SECRET-PRIVATE-TITLE"
	feedSecretFuture  = "SECRET-FUTURE-TITLE"
	feedSecretTrash   = "SECRET-TRASH-TITLE"
	feedSecretPage    = "SECRET-PAGE-TITLE"
	feedSecretRev     = "SECRET-REVISION-TITLE"
	feedSecretAttach  = "SECRET-ATTACHMENT-TITLE"
	feedSecretBody    = "SECRETBODY-IN-PROTECTED"
	feedSecretExcerpt = "SECRET-MANUAL-EXCERPT"
	feedSecretEnc     = "https://example.test/secret.mp3"
	feedSecretLogin   = "secretlogin"
	feedSecretEmail   = "secretlogin@example.test"
	feedSecretCommEm  = "commenter-leak@example.test"
	feedSecretIP      = "203.0.113.77"
	feedSecretCommDr  = "SECRET-COMMENT-ON-DRAFT"
	feedSecretCommPr  = "SECRET-COMMENT-ON-PROTECTED"
	feedCommentBody   = "SECRET-COMMENT-ON-PUBLIC"
)

// feedSecrets are the strings no feed may contain.
var feedSecrets = []string{
	feedSecretDraft, feedSecretPrivate, feedSecretFuture, feedSecretTrash,
	feedSecretPage, feedSecretRev, feedSecretAttach, feedSecretBody,
	"[secret-body]", feedSecretExcerpt, feedSecretEnc, feedSecretLogin,
	feedSecretEmail, feedSecretCommEm, feedSecretIP, feedSecretCommDr,
	feedSecretCommPr, feedCommentBody,
}

type feedPost struct {
	id                  int64
	author              int64
	slug, title, typ    string
	status, password    string
	content, excerpt    string
	date, modifiedGMT   string
	commentStatus, guid string
}

func feedInsertPost(ctx context.Context, db *sql.DB, vendor, prefix string, p feedPost) error {
	q := `INSERT INTO ` + prefix + `posts (` + rebind.Ident(vendor, "ID") +
		`, post_author, post_date, post_date_gmt, post_modified, post_modified_gmt, post_content, post_title, post_excerpt, ` +
		`post_status, post_name, post_type, comment_status, post_password, guid) ` +
		`VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	return execSeed(ctx, db, vendor, q, p.id, p.author, p.date, p.date, p.modifiedGMT, p.modifiedGMT,
		p.content, p.title, p.excerpt, p.status, p.slug, p.typ, p.commentStatus, p.password, p.guid)
}

func feedInsertComment(ctx context.Context, db *sql.DB, vendor, prefix string, id, postID int64, approved, text string) error {
	cols := []string{
		"comment_ID", "comment_post_ID", "comment_author", "comment_author_email",
		"comment_author_url", "comment_author_IP", "comment_date", "comment_date_gmt",
		"comment_content", "comment_approved", "comment_agent", "comment_parent", "user_id",
	}
	q := `INSERT INTO ` + prefix + `comments (` + rebind.IdentList(vendor, cols) + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	return execSeed(ctx, db, vendor, q, id, postID, "Commenter", feedSecretCommEm, "", feedSecretIP,
		"2024-06-07 09:00:00", "2024-06-07 09:00:00", text, approved, "agent", 0, 0)
}

// seedFeedSite adds the hostile rows. Newest to oldest by post_date:
//
//	802 Public Two (published, markup in the title, manual excerpt)
//	807 Locked Feed (protected: SECRET body, excerpt and enclosure)
//	801 Public One (published, one approved comment, categories and a tag)
//
// plus a draft, private, future, trashed, page, revision and attachment row, a
// comment on the draft and on the protected post, and a user whose login and
// email must never appear.
func seedFeedSite(ctx context.Context, db *sql.DB, vendor, prefix string) error {
	steps := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO ` + prefix + `users (` + rebind.Ident(vendor, "ID") + `, user_login, user_nicename, display_name, user_email, user_pass, user_url) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			[]any{3, feedSecretLogin, "pub-author", "Public Author", feedSecretEmail, "$P$Bhashhashhash", "https://author.example/"}},
		{`INSERT INTO ` + prefix + `options (option_name, option_value, autoload) VALUES (?, ?, ?)`, []any{"blogname", "Feed &amp; Test", "yes"}},
		{`INSERT INTO ` + prefix + `options (option_name, option_value, autoload) VALUES (?, ?, ?)`, []any{"blogdescription", "Just a feed", "yes"}},
		{`INSERT INTO ` + prefix + `options (option_name, option_value, autoload) VALUES (?, ?, ?)`, []any{"home", feedHome, "yes"}},
		{`INSERT INTO ` + prefix + `options (option_name, option_value, autoload) VALUES (?, ?, ?)`, []any{"siteurl", feedHome, "yes"}},
	}
	for _, s := range steps {
		if strings.Contains(s.q, "options") {
			// SeedFixtures already sets some options; replace, do not collide.
			if err := execSeed(ctx, db, vendor, `DELETE FROM `+prefix+`options WHERE option_name = ?`, s.args[0]); err != nil {
				return err
			}
		}
		if err := execSeed(ctx, db, vendor, s.q, s.args...); err != nil {
			return err
		}
	}
	posts := []feedPost{
		{id: 801, author: 3, slug: "public-one", title: "Public One", typ: "post", status: "publish", commentStatus: "open",
			content: "<!-- wp:paragraph --><p>public body PUBLICBODY [bracket] text</p><!-- /wp:paragraph -->",
			date:    "2024-06-01 10:00:00", modifiedGMT: "2024-06-02 11:00:00", guid: "https://example.test/?p=801"},
		{id: 802, author: 3, slug: "public-two", title: "Tom &amp; Jerry <b>bold</b>", typ: "post", status: "publish", commentStatus: "closed",
			content: "<p>two body ]]> end</p>", excerpt: "<p>Manual excerpt MANUALEX</p>",
			date: "2024-06-05 10:00:00", modifiedGMT: "2024-06-06 12:00:00"},
		{id: 803, author: 3, slug: "draft-row", title: feedSecretDraft, typ: "post", status: "draft", commentStatus: "open",
			content: "<p>" + feedSecretDraft + "</p>", date: "2024-06-08 10:00:00", modifiedGMT: "2024-06-09 10:00:00"},
		{id: 804, author: 3, slug: "private-row", title: feedSecretPrivate, typ: "post", status: "private", commentStatus: "open",
			content: "<p>" + feedSecretPrivate + "</p>", date: "2024-06-08 11:00:00", modifiedGMT: "2024-06-09 11:00:00"},
		{id: 805, author: 3, slug: "future-row", title: feedSecretFuture, typ: "post", status: "future", commentStatus: "open",
			content: "<p>" + feedSecretFuture + "</p>", date: "2099-01-01 00:00:00", modifiedGMT: "2024-06-09 12:00:00"},
		{id: 806, author: 3, slug: "trash-row", title: feedSecretTrash, typ: "post", status: "trash", commentStatus: "open",
			content: "<p>" + feedSecretTrash + "</p>", date: "2024-06-08 13:00:00", modifiedGMT: "2024-06-09 13:00:00"},
		{id: 807, author: 3, slug: "locked-feed", title: "Locked Feed", typ: "post", status: "publish", password: "pw", commentStatus: "open",
			content: "<p>[secret-body] " + feedSecretBody + "</p>", excerpt: feedSecretExcerpt,
			date: "2024-06-03 10:00:00", modifiedGMT: "2024-06-04 10:00:00"},
		{id: 808, author: 3, slug: "page-row", title: feedSecretPage, typ: "page", status: "publish", commentStatus: "closed",
			content: "<p>" + feedSecretPage + "</p>", date: "2024-06-09 10:00:00", modifiedGMT: "2024-06-09 14:00:00"},
		{id: 809, author: 3, slug: "801-revision-v1", title: feedSecretRev, typ: "revision", status: "inherit", commentStatus: "closed",
			content: "<p>" + feedSecretRev + "</p>", date: "2024-06-09 11:00:00", modifiedGMT: "2024-06-09 15:00:00"},
		{id: 810, author: 3, slug: "attach-row", title: feedSecretAttach, typ: "attachment", status: "inherit", commentStatus: "closed",
			content: "", date: "2024-06-09 12:00:00", modifiedGMT: "2024-06-09 16:00:00"},
	}
	for _, p := range posts {
		if err := feedInsertPost(ctx, db, vendor, prefix, p); err != nil {
			return err
		}
	}
	rels := []struct{ obj, tt int64 }{{801, 20}, {801, 23}, {802, 20}, {802, 23}, {807, 20}}
	for _, r := range rels {
		if err := execSeed(ctx, db, vendor,
			`INSERT INTO `+prefix+`term_relationships (object_id, term_taxonomy_id, term_order) VALUES (?, ?, ?)`, r.obj, r.tt, 0); err != nil {
			return err
		}
	}
	if err := execSeed(ctx, db, vendor, `INSERT INTO `+prefix+`postmeta (post_id, meta_key, meta_value) VALUES (?, ?, ?)`,
		807, "enclosure", feedSecretEnc+"\n12345\naudio/mpeg\n"); err != nil {
		return err
	}
	comments := []struct {
		id, post int64
		approved string
		text     string
	}{
		{901, 801, "1", feedCommentBody},
		{902, 803, "1", feedSecretCommDr},
		{903, 807, "1", feedSecretCommPr},
	}
	for _, c := range comments {
		if err := feedInsertComment(ctx, db, vendor, prefix, c.id, c.post, c.approved, c.text); err != nil {
			return err
		}
	}
	return nil
}

// feedEnv is a feed-serving Server over a SQLite site.
type feedEnv struct {
	Srv    *web.Server
	H      http.Handler
	DB     *sql.DB
	Vendor string
	Prefix string
	Repos  *storage.Repositories
}

type feedOpts struct {
	structure string
	seed      seedFunc
	pipeline  *content.ContentPipeline
	terms     domain.TermReader // overrides the real reader (failure injection)
	noFeeds   bool
	adminPath string
}

var feedNow = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func newFeedEnv(t *testing.T, o feedOpts) *feedEnv {
	t.Helper()
	ctx := context.Background()
	cfg := config.DatabaseConfig{Vendor: "sqlite", DSN: filepath.Join(t.TempDir(), "grimoire.db"), TablePrefix: "wp_"}
	repos, err := storage.New(cfg)
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { _ = repos.Close() })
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
	seed := o.seed
	if seed == nil {
		seed = seedFeedSite
	}
	if err := seed(ctx, repos.DB(), cfg.Vendor, cfg.TablePrefix); err != nil {
		t.Fatalf("seed: %v", err)
	}
	eng, err := render.Load(filepath.Join("..", "..", "themes"), "default")
	if err != nil {
		t.Fatalf("render.Load: %v", err)
	}
	st, err := routing.Parse(o.structure, "", "")
	if err != nil {
		t.Fatalf("routing.Parse(%q): %v", o.structure, err)
	}
	options := content.NewOptionService(repos.Options)
	enricher := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)
	var termReader domain.TermReader = repos.TermReader
	if o.terms != nil {
		termReader = o.terms
	}
	fake := &fakeSessions{authPrincipal: auth.NewPrincipal(1, "admin", []string{"administrator"})}
	srv := web.NewServer(
		content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users),
		content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader),
		options, eng, nil,
	).WithThemeStatic(filepath.Join("..", "..", "themes"), "default").
		WithPermalinks(st).
		WithPostPaths(enricher).
		WithPages(content.NewPageService(repos.PageReader, repos.Posts)).
		WithAuth(fake, web.AuthConfig{}).
		WithFeedClock(func() time.Time { return feedNow })
	if o.adminPath != "" {
		srv = srv.WithAdminPath(o.adminPath, false)
	}
	if o.pipeline != nil {
		srv = srv.WithContentPipeline(o.pipeline)
	}
	if !o.noFeeds {
		srv = srv.WithFeeds(web.FeedDeps{Users: repos.Users, PostTerms: repos.PostTerms, Terms: termReader, Comments: repos.Comments})
	}
	return &feedEnv{Srv: srv, H: srv.Routes(), DB: repos.DB(), Vendor: cfg.Vendor, Prefix: cfg.TablePrefix, Repos: repos}
}

// exec runs a statement against the fixture database.
func (e *feedEnv) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if err := execSeed(context.Background(), e.DB, e.Vendor, q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

// setOption replaces an option value.
func (e *feedEnv) setOption(t *testing.T, name, value string) {
	t.Helper()
	e.exec(t, `DELETE FROM `+e.Prefix+`options WHERE option_name = ?`, name)
	e.exec(t, `INSERT INTO `+e.Prefix+`options (option_name, option_value, autoload) VALUES (?, ?, ?)`, name, value, "yes")
}

// feedDo issues one request with headers given as name, value pairs.
func feedDo(h http.Handler, method, target string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Host = "example.test"
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func feedGet(h http.Handler, target string, hdr ...string) *httptest.ResponseRecorder {
	return feedDo(h, http.MethodGet, target, hdr...)
}

// mustWellFormed fails unless body is one well-formed XML document.
func mustWellFormed(t *testing.T, body string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(body))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("not well-formed XML: %v\n%.400s", err, body)
		}
	}
}

// rssItem is the slice of an RSS item the tests read. Tags without a
// namespace match any namespace. SlashComment is declared before Comments so
// the namespaced slash:comments is not swallowed by the any-namespace field.
type rssItem struct {
	Title        string   `xml:"title"`
	Link         string   `xml:"link"`
	SlashComment *int     `xml:"http://purl.org/rss/1.0/modules/slash/ comments"`
	Comments     []string `xml:"comments"` // the RSS comments element
	Creator      string   `xml:"creator"`
	PubDate      string   `xml:"pubDate"`
	Categories   []string `xml:"category"`
	GUID         struct {
		Value       string `xml:",chardata"`
		IsPermaLink string `xml:"isPermaLink,attr"`
	} `xml:"guid"`
	Description string `xml:"description"`
	Encoded     string `xml:"encoded"`
	CommentRSS  string `xml:"commentRss"`
	Enclosures  []struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
}

type rssDoc struct {
	Channel struct {
		Title         string    `xml:"title"`
		Link          string    `xml:"link"`
		Description   string    `xml:"description"`
		LastBuildDate string    `xml:"lastBuildDate"`
		Language      string    `xml:"language"`
		Items         []rssItem `xml:"item"`
	} `xml:"channel"`
}

func decodeRSS(t *testing.T, body string) rssDoc {
	t.Helper()
	mustWellFormed(t, body)
	var d rssDoc
	if err := xml.Unmarshal([]byte(body), &d); err != nil {
		t.Fatalf("decode rss: %v", err)
	}
	return d
}

type atomEntry struct {
	Title   string `xml:"title"`
	ID      string `xml:"id"`
	Summary string `xml:"summary"`
	Content string `xml:"content"`
	Link    []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
	Author struct {
		Name string `xml:"name"`
		URI  string `xml:"uri"`
	} `xml:"author"`
}

type atomDoc struct {
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Entries []atomEntry `xml:"entry"`
}

func decodeAtom(t *testing.T, body string) atomDoc {
	t.Helper()
	mustWellFormed(t, body)
	var d atomDoc
	if err := xml.Unmarshal([]byte(body), &d); err != nil {
		t.Fatalf("decode atom: %v", err)
	}
	return d
}

func rssTitles(d rssDoc) []string {
	var out []string
	for _, it := range d.Channel.Items {
		out = append(out, it.Title)
	}
	return out
}

// assertNoSecrets fails when any feedSecrets string is in body.
func assertNoSecrets(t *testing.T, label, body string) {
	t.Helper()
	for _, s := range feedSecrets {
		if strings.Contains(body, s) {
			t.Errorf("%s leaks %q", label, s)
		}
	}
}

func bodyOf(rec *httptest.ResponseRecorder) string { return rec.Body.String() }

func mustStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body %.300s", rec.Code, want, rec.Body.String())
	}
}

// errTermReader fails every read, to prove a feed is built before any header
// is written.
type errTermReader struct{ domain.TermReader }

func (errTermReader) TermsByIDs(context.Context, []int64) ([]domain.Term, error) {
	return nil, fmt.Errorf("terms unavailable")
}

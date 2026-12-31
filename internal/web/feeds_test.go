package web_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/web"
)

// M28 PR 1, task 4.1: the site feeds through the real handler over SQLite.

const (
	wantRSSType  = "application/rss+xml; charset=UTF-8"
	wantAtomType = "application/atom+xml; charset=UTF-8"
	// feedLastMod is the newest post_modified_gmt of the listed rows (post 802).
	feedLastMod = "Thu, 06 Jun 2024 12:00:00 GMT"
)

var wantSiteTitles = []string{"Tom & Jerry bold", "Protected: Locked Feed", "Public One", "Hello Three", "Hello Two", "Hello One"}

func TestSiteFeedRSS2(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	first := feedGet(e.H, "/feed/")
	mustStatus(t, first, http.StatusOK)
	if got := first.Header().Get("Content-Type"); got != wantRSSType {
		t.Errorf("Content-Type = %q, want %q", got, wantRSSType)
	}
	for _, p := range []string{"/feed/rss2/", "/?feed=rss2", "/?feed=feed"} {
		rec := feedGet(e.H, p)
		mustStatus(t, rec, http.StatusOK)
		if bodyOf(rec) != bodyOf(first) {
			t.Errorf("GET %s differs from /feed/", p)
		}
	}
	d := decodeRSS(t, bodyOf(first))
	if got := rssTitles(d); !slices.Equal(got, wantSiteTitles) {
		t.Errorf("titles = %q, want %q", got, wantSiteTitles)
	}
	if d.Channel.Title != "Feed & Test" || d.Channel.Description != "Just a feed" || d.Channel.Link != feedHome {
		t.Errorf("channel = %+v, want blogname decoded, description and home link", d.Channel)
	}
	if d.Channel.LastBuildDate != feedLastMod[:len(feedLastMod)-3]+"+0000" {
		t.Errorf("lastBuildDate = %q", d.Channel.LastBuildDate)
	}
	if d.Channel.Language != "en-US" {
		t.Errorf("language = %q, want en-US", d.Channel.Language)
	}
	assertNoSecrets(t, "RSS feed", bodyOf(first))
}

func TestSiteFeedAtom(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	first := feedGet(e.H, "/feed/atom/")
	mustStatus(t, first, http.StatusOK)
	if got := first.Header().Get("Content-Type"); got != wantAtomType {
		t.Errorf("Content-Type = %q, want %q", got, wantAtomType)
	}
	if bodyOf(feedGet(e.H, "/?feed=atom")) != bodyOf(first) {
		t.Error("/?feed=atom differs from /feed/atom/")
	}
	d := decodeAtom(t, bodyOf(first))
	var titles []string
	for _, en := range d.Entries {
		titles = append(titles, en.Title)
	}
	if !slices.Equal(titles, wantSiteTitles) {
		t.Errorf("titles = %q, want %q", titles, wantSiteTitles)
	}
	if d.ID != feedHome+"/feed/atom/" {
		t.Errorf("feed id = %q", d.ID)
	}
	assertNoSecrets(t, "Atom feed", bodyOf(first))
}

func TestFeedListsOnlyPublishedPosts(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, p := range []string{"/feed/", "/feed/atom/"} {
		body := bodyOf(feedGet(e.H, p))
		for _, s := range []string{feedSecretDraft, feedSecretPrivate, feedSecretFuture, feedSecretTrash, feedSecretPage, feedSecretRev, feedSecretAttach} {
			if strings.Contains(body, s) {
				t.Errorf("GET %s lists %q", p, s)
			}
		}
	}
}

func TestFeedProtectedRow(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	plain := feedGet(e.H, "/feed/")
	withCookie := feedDo(e.H, http.MethodGet, "/feed/", "Cookie", ppCookie(t, "pw").String())
	if bodyOf(plain) != bodyOf(withCookie) {
		t.Error("a valid wp-postpass_ cookie changed the feed; a feed must never unlock a row")
	}
	d := decodeRSS(t, bodyOf(plain))
	var locked *rssItem
	for i := range d.Channel.Items {
		if strings.HasPrefix(d.Channel.Items[i].Title, "Protected: ") {
			locked = &d.Channel.Items[i]
		}
	}
	if locked == nil {
		t.Fatalf("no protected item in %q", rssTitles(d))
	}
	if locked.Title != "Protected: Locked Feed" {
		t.Errorf("title = %q", locked.Title)
	}
	if locked.Description != content.ProtectedExcerpt || locked.Encoded != content.ProtectedExcerpt {
		t.Errorf("description %q, encoded %q; want only %q", locked.Description, locked.Encoded, content.ProtectedExcerpt)
	}
	if len(locked.Enclosures) != 0 {
		t.Errorf("protected item carries enclosures %v", locked.Enclosures)
	}
	for _, p := range []string{"/feed/", "/feed/atom/"} {
		assertNoSecrets(t, p, bodyOf(feedDo(e.H, http.MethodGet, p, "Cookie", ppCookie(t, "pw").String())))
	}
}

func TestFeedFullVersusSummary(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	full := decodeRSS(t, bodyOf(feedGet(e.H, "/feed/")))
	if full.Channel.Items[2].Encoded == "" {
		t.Fatal("full-text mode has no content:encoded")
	}
	e.setOption(t, "rss_use_excerpt", "1")
	sum := feedGet(e.H, "/feed/")
	if strings.Contains(bodyOf(sum), "encoded") {
		t.Error("summary mode still writes content:encoded")
	}
	for _, it := range decodeRSS(t, bodyOf(sum)).Channel.Items {
		if it.Description == "" {
			t.Errorf("summary item %q has no description", it.Title)
		}
	}
	atom := bodyOf(feedGet(e.H, "/feed/atom/"))
	if strings.Contains(atom, "<content") {
		t.Error("summary mode still writes Atom content")
	}
}

func TestFeedLimit(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for i := 0; i < 120; i++ {
		id := 2000 + i
		e.exec(t, `INSERT INTO `+e.Prefix+`posts (`+`"ID"`+`, post_author, post_date, post_date_gmt, post_modified, post_modified_gmt, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status) VALUES (?, 1, '2023-01-01 00:00:00', '2023-01-01 00:00:00', '2023-01-01 00:00:00', '2023-01-01 00:00:00', '<p>x</p>', ?, '', 'publish', ?, 'post', 'closed')`,
			id, "Bulk "+strconv.Itoa(i), "bulk-"+strconv.Itoa(i))
	}
	count := func() int { return len(decodeRSS(t, bodyOf(feedGet(e.H, "/feed/"))).Channel.Items) }
	if got := count(); got != 10 {
		t.Errorf("default lists %d items, want 10", got)
	}
	e.setOption(t, "posts_per_rss", "3")
	if got := count(); got != 3 {
		t.Errorf("posts_per_rss=3 lists %d items", got)
	}
	e.setOption(t, "posts_per_rss", "1000000")
	if got := count(); got != 100 {
		t.Errorf("posts_per_rss=1000000 lists %d items, want 100", got)
	}
}

func TestFeedSlashRedirect(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, c := range []struct{ from, to string }{
		{"/feed", "/feed/"},
		{"/feed?x=1&y=2", "/feed/?x=1&y=2"},
		{"/feed/atom", "/feed/atom/"},
	} {
		rec := feedGet(e.H, c.from)
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != c.to {
			t.Errorf("GET %s = %d %q, want 301 %q", c.from, rec.Code, rec.Header().Get("Location"), c.to)
		}
	}
}

func TestFeedUnknownType(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	home := bodyOf(feedGet(e.H, "/no-such-page-xyz"))
	for _, p := range []string{"/feed/rss/", "/feed/rdf/", "/feed/foo/", "/feed/atom/extra/", "/?feed=foo", "/?feed=rss", "/?feed=rdf", "/atom/", "/rss2/", "/rss/", "/rdf/"} {
		rec := feedGet(e.H, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
			continue
		}
		if strings.Contains(rec.Header().Get("Content-Type"), "xml") {
			t.Errorf("GET %s answered XML", p)
		}
		if bodyOf(rec) != home {
			t.Errorf("GET %s is not the theme 404 page", p)
		}
	}
}

func TestFeedNonSiteKindsAreNotFound(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, p := range []string{
		"/category/news/feed/", "/tag/golang/feed/atom/", "/author/pub-author/feed/", "/search/word/feed/",
		"/public-one/feed/", "/comments/feed/", "/?feed=comments-rss2", "/?feed=comments-atom", "/?s=word&feed=rss2",
	} {
		if rec := feedGet(e.H, p); rec.Code != http.StatusNotFound || strings.Contains(rec.Header().Get("Content-Type"), "xml") {
			t.Errorf("GET %s = %d %q, want a theme 404 (PR 2 serves it)", p, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}

func TestFeedMethods(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := feedDo(e.H, m, "/feed/")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /feed/ = %d Allow %q, want 405 GET, HEAD", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
	get := feedGet(e.H, "/feed/")
	head := feedDo(e.H, http.MethodHead, "/feed/")
	mustStatus(t, head, http.StatusOK)
	if head.Body.Len() != 0 {
		t.Errorf("HEAD wrote %d body bytes", head.Body.Len())
	}
	for _, h := range []string{"Content-Type", "ETag", "Last-Modified", "Content-Length"} {
		if get.Header().Get(h) == "" || head.Header().Get(h) != get.Header().Get(h) {
			t.Errorf("HEAD %s = %q, GET %s = %q", h, head.Header().Get(h), h, get.Header().Get(h))
		}
	}
	if get.Header().Get("Content-Length") != strconv.Itoa(get.Body.Len()) {
		t.Errorf("Content-Length = %q, body is %d bytes", get.Header().Get("Content-Length"), get.Body.Len())
	}
}

func TestFeedETagAndLastModified(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	rec := feedGet(e.H, "/feed/")
	sum := sha256.Sum256(rec.Body.Bytes())
	if want := `"` + hex.EncodeToString(sum[:16]) + `"`; rec.Header().Get("ETag") != want {
		t.Errorf("ETag = %q, want %q", rec.Header().Get("ETag"), want)
	}
	if got := rec.Header().Get("Last-Modified"); got != feedLastMod {
		t.Errorf("Last-Modified = %q, want %q", got, feedLastMod)
	}
}

func TestFeedConditionalGET(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	full := feedGet(e.H, "/feed/")
	etag, lm := full.Header().Get("ETag"), full.Header().Get("Last-Modified")
	const old = "Mon, 01 Jan 2001 00:00:00 GMT"
	cases := []struct {
		name string
		hdr  []string
		want int
	}{
		{"none", nil, 200},
		{"etag matches", []string{"If-None-Match", etag}, 304},
		{"etag differs", []string{"If-None-Match", `"nope"`}, 200},
		{"star", []string{"If-None-Match", "*"}, 304},
		{"weak validator", []string{"If-None-Match", "W/" + etag}, 304},
		{"list with match", []string{"If-None-Match", `"a", ` + etag}, 304},
		{"date current", []string{"If-Modified-Since", lm}, 304},
		{"date old", []string{"If-Modified-Since", old}, 200},
		{"both match", []string{"If-None-Match", etag, "If-Modified-Since", lm}, 304},
		{"etag matches date old", []string{"If-None-Match", etag, "If-Modified-Since", old}, 200},
		{"etag differs date current", []string{"If-None-Match", `"nope"`, "If-Modified-Since", lm}, 200},
		{"garbage date", []string{"If-Modified-Since", "yesterday"}, 200},
	}
	for _, c := range cases {
		rec := feedGet(e.H, "/feed/", c.hdr...)
		if rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.want)
			continue
		}
		if c.want == 304 {
			if rec.Body.Len() != 0 {
				t.Errorf("%s: 304 has a body", c.name)
			}
			if rec.Header().Get("ETag") != etag || rec.Header().Get("Last-Modified") != lm {
				t.Errorf("%s: 304 lost a validator: %v", c.name, rec.Header())
			}
		}
	}
	if rec := feedDo(e.H, http.MethodHead, "/feed/", "If-None-Match", etag); rec.Code != http.StatusNotModified {
		t.Errorf("HEAD with matching ETag = %d, want 304", rec.Code)
	}
}

func TestFeedETagChangesWhenRowRemoved(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	before := feedGet(e.H, "/feed/")
	e.exec(t, `UPDATE `+e.Prefix+`posts SET post_status = 'trash' WHERE `+`"ID"`+` = 802`)
	after := feedGet(e.H, "/feed/")
	if before.Header().Get("ETag") == after.Header().Get("ETag") {
		t.Error("trashing the newest row did not change the ETag")
	}
	if rec := feedGet(e.H, "/feed/", "If-None-Match", before.Header().Get("ETag")); rec.Code != http.StatusOK {
		t.Errorf("stale ETag after trash = %d, want 200", rec.Code)
	}
}

func TestFeedNeverSetsCookie(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, p := range []string{"/feed/", "/feed/atom/", "/?feed=rss2"} {
		rec := feedGet(e.H, p)
		if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
			t.Errorf("GET %s sets cookies %v", p, c)
		}
		if strings.Contains(strings.ToLower(rec.Header().Get("Vary")), "cookie") {
			t.Errorf("GET %s varies on Cookie", p)
		}
	}
}

func TestFeedSignedInEqualsAnonymous(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	anon := feedGet(e.H, "/feed/")
	in := feedGet(e.H, "/feed/", "Cookie", "grimoire_session=whatever")
	if anon.Code != http.StatusOK || bodyOf(anon) != bodyOf(in) || anon.Header().Get("ETag") != in.Header().Get("ETag") {
		t.Error("a signed-in request got a different feed")
	}
}

func TestFeedItemFields(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	d := decodeRSS(t, bodyOf(feedGet(e.H, "/feed/")))
	byTitle := map[string]rssItem{}
	for _, it := range d.Channel.Items {
		byTitle[it.Title] = it
	}
	one := byTitle["Public One"]
	if one.Creator != "Public Author" {
		t.Errorf("creator = %q, want the display name", one.Creator)
	}
	if one.GUID.Value != "https://example.test/?p=801" || one.GUID.IsPermaLink != "false" {
		t.Errorf("guid = %+v", one.GUID)
	}
	if one.Link != feedHome+"/public-one" && one.Link != feedHome+"/public-one/" {
		t.Errorf("link = %q", one.Link)
	}
	if len(one.Comments) == 0 || one.Comments[0] != one.Link+"#comments" {
		t.Errorf("comments = %q, want link#comments first", one.Comments)
	}
	if one.CommentRSS == "" || one.SlashComment == nil || *one.SlashComment != 1 {
		t.Errorf("commentRss %q slash:comments %v; want the feed link and 1", one.CommentRSS, one.SlashComment)
	}
	if !slices.Equal(one.Categories, []string{"News", "Golang"}) {
		t.Errorf("categories = %q, want News then Golang", one.Categories)
	}
	two := byTitle["Tom & Jerry bold"]
	if two.GUID.Value != "https://example.test/?p=802" {
		t.Errorf("empty guid fell back to %q, want {home}/?p=802", two.GUID.Value)
	}
	if two.CommentRSS != "" || len(two.Comments) != 0 || two.SlashComment != nil {
		t.Errorf("closed post without comments carries comment elements: %+v", two)
	}
	if strings.Contains(two.Description, "SECRET") || !strings.Contains(two.Description, "MANUALEX") {
		t.Errorf("manual excerpt = %q", two.Description)
	}
	if !strings.Contains(two.Encoded, "two body ]]&gt; end") {
		t.Errorf("content:encoded = %q, want ]]> written as ]]&gt;", two.Encoded)
	}
	e.setOption(t, "blogname", "x") // keeps the fixture honest: SiteInfo is read per request
	if d2 := decodeRSS(t, bodyOf(feedGet(e.H, "/feed/"))); d2.Channel.Title != "x" {
		t.Errorf("blogname not re-read: %q", d2.Channel.Title)
	}
	a := decodeAtom(t, bodyOf(feedGet(e.H, "/feed/atom/")))
	for _, en := range a.Entries {
		if en.Title == "Public One" && (en.Author.Name != "Public Author" || en.Author.URI != "https://author.example/") {
			t.Errorf("atom author = %+v", en.Author)
		}
		if en.Title == "Hello One" && en.Author.URI != "" {
			t.Errorf("author without user_url has uri %q", en.Author.URI)
		}
	}
}

func TestFeedItemFieldsOmitLoginAndEmail(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, p := range []string{"/feed/", "/feed/atom/"} {
		body := bodyOf(feedGet(e.H, p))
		for _, s := range []string{feedSecretLogin, feedSecretEmail, "$P$B", feedSecretCommEm, feedSecretIP, feedCommentBody} {
			if strings.Contains(body, s) {
				t.Errorf("GET %s contains %q", p, s)
			}
		}
	}
}

func TestFeedUsesCanonicalLinks(t *testing.T) {
	for _, st := range []string{"", "/%postname%/", "/%year%/%monthnum%/%day%/%postname%/", "/%category%/%postname%/", "/%author%/%postname%/"} {
		t.Run(st, func(t *testing.T) {
			e := newFeedEnv(t, feedOpts{structure: st})
			d := decodeRSS(t, bodyOf(feedGet(e.H, "/feed/")))
			if len(d.Channel.Items) == 0 {
				t.Fatal("empty feed")
			}
			for _, it := range d.Channel.Items {
				if strings.HasPrefix(it.Title, "Protected:") {
					continue
				}
				path, ok := strings.CutPrefix(it.Link, feedHome)
				if !ok {
					t.Fatalf("link %q is not under %s", it.Link, feedHome)
				}
				if rec := feedGet(e.H, path); rec.Code != http.StatusOK {
					t.Errorf("link %q (%s) = %d, want the canonical 200 (no redirect)", it.Link, it.Title, rec.Code)
				}
			}
		})
	}
}

func TestFeedAbsoluteURLs(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	link := func() string { return decodeRSS(t, bodyOf(feedGet(e.H, "/feed/"))).Channel.Items[0].Link }
	e.setOption(t, "home", "https://home.example/blog/")
	if got := link(); !strings.HasPrefix(got, "https://home.example/blog/public-two") {
		t.Errorf("home option ignored: %q", got)
	}
	e.exec(t, `DELETE FROM `+e.Prefix+`options WHERE option_name = 'home'`)
	e.setOption(t, "siteurl", "https://site.example/")
	if got := link(); !strings.HasPrefix(got, "https://site.example/public-two") {
		t.Errorf("siteurl fallback ignored: %q", got)
	}
	e.exec(t, `DELETE FROM `+e.Prefix+`options WHERE option_name = 'siteurl'`)
	if got := link(); !strings.HasPrefix(got, "http://example.test/public-two") {
		t.Errorf("request fallback ignored: %q", got)
	}
}

func TestFeedIgnoresReservedPrefixes(t *testing.T) {
	e := newFeedEnv(t, feedOpts{adminPath: "/grimoire-admin"})
	for _, p := range []string{"/grimoire-admin/feed/", "/wp-json/feed/", "/wp-content/uploads/feed/", "/assets/feed/", "/theme/feed/", "/grimoire-admin/feed/atom/"} {
		rec := feedGet(e.H, p)
		if strings.Contains(rec.Header().Get("Content-Type"), "xml") || strings.Contains(bodyOf(rec), "<rss") {
			t.Errorf("GET %s answered a feed", p)
		}
	}
	for _, p := range []string{"/grimoire-admin/feed", "/wp-json/feed"} {
		if rec := feedGet(e.H, p); rec.Code == http.StatusMovedPermanently && rec.Header().Get("Location") == p+"/" && strings.HasPrefix(p, "/wp-json") {
			t.Errorf("GET %s was redirected as a feed", p)
		}
	}
}

func TestFeedBeatsQueryRoutes(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	for _, p := range []string{"/?feed=rss2&p=801", "/?feed=rss2&page_id=808", "/?feed=rss2&m=202406", "/?feed=atom&p=801"} {
		rec := feedGet(e.H, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404 (no redirect, no page); PR 2 serves the comment feed", p, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := feedGet(e.H, "/?feed=rss2&paged=2&foo=bar"); rec.Code != http.StatusOK || !strings.Contains(bodyOf(rec), "<rss") {
		t.Errorf("?feed=rss2 with unrelated keys = %d, want the site feed", rec.Code)
	}
	// An empty feed key is not a feed request: the home page answers.
	if rec := feedGet(e.H, "/?feed="); rec.Code != http.StatusOK || strings.Contains(bodyOf(rec), "<rss") {
		t.Errorf("GET /?feed= = %d, want the home page", rec.Code)
	}
	// ?feed= off the front page is not a feed request.
	if rec := feedGet(e.H, "/public-one?feed=rss2"); strings.Contains(bodyOf(rec), "<rss") {
		t.Error("?feed= on a post path answered a feed")
	}
}

func TestFeedBeatsPostSlug(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	e.exec(t, `INSERT INTO `+e.Prefix+`posts (`+`"ID"`+`, post_author, post_date, post_date_gmt, post_modified, post_modified_gmt, post_content, post_title, post_excerpt, post_status, post_name, post_type, comment_status) VALUES (3001, 1, '2024-07-01 00:00:00', '2024-07-01 00:00:00', '2024-07-01 00:00:00', '2024-07-01 00:00:00', '<p>x</p>', 'A post named feed', '', 'publish', 'feed', 'post', 'closed')`)
	rec := feedGet(e.H, "/feed/")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != wantRSSType {
		t.Fatalf("/feed/ with a post slugged feed = %d %q, want the feed", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(bodyOf(rec), "A post named feed") {
		t.Error("the post slugged feed is not listed in the feed")
	}
}

func TestFeedExcerptStripsBracketedText(t *testing.T) {
	// Pins today's content.Excerpt: every bracketed span is stripped from an
	// auto excerpt. M29 replaces shortcodeRE and updates this test.
	e := newFeedEnv(t, feedOpts{})
	for _, it := range decodeRSS(t, bodyOf(feedGet(e.H, "/feed/"))).Channel.Items {
		if it.Title == "Public One" {
			if want := "<p>public body PUBLICBODY text</p>"; it.Description != want {
				t.Errorf("description = %q, want %q", it.Description, want)
			}
			return
		}
	}
	t.Fatal("Public One not listed")
}

func TestFeedContentUsesPipeline(t *testing.T) {
	var mu sync.Mutex
	var sawFeed, sawPlain bool
	stage := content.ContentStage{Name: "m28-test", Priority: content.StagePriorityShortcodes, Run: func(ctx context.Context, s string) string {
		mu.Lock()
		defer mu.Unlock()
		if content.IsFeed(ctx) {
			sawFeed = true
		} else {
			sawPlain = true
		}
		return strings.ReplaceAll(s, "PUBLICBODY", "PIPELINE-RAN")
	}}
	e := newFeedEnv(t, feedOpts{pipeline: content.NewContentPipeline().With(stage)})
	body := bodyOf(feedGet(e.H, "/feed/"))
	var encoded string
	for _, it := range decodeRSS(t, body).Channel.Items {
		if it.Title == "Public One" {
			encoded = it.Encoded
		}
	}
	if !strings.Contains(encoded, "PIPELINE-RAN") || strings.Contains(encoded, "<!--") {
		t.Errorf("content:encoded = %q, want the stage applied after block stripping", encoded)
	}
	if !sawFeed || sawPlain {
		t.Errorf("stage saw IsFeed true=%v, false=%v; want only true", sawFeed, sawPlain)
	}
	assertNoSecrets(t, "pipeline feed", body)
}

func TestFeedBodyBuiltBeforeHeaders(t *testing.T) {
	e := newFeedEnv(t, feedOpts{terms: nil})
	e2 := newFeedEnv(t, feedOpts{terms: errTermReader{e.Repos.TermReader}})
	rec := feedGet(e2.H, "/feed/")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(bodyOf(rec), "<rss") || strings.Contains(rec.Header().Get("Content-Type"), "xml") || rec.Header().Get("ETag") != "" {
		t.Errorf("a failed feed leaked a partial document: %q %v", bodyOf(rec), rec.Header())
	}
}

func TestFeedNotServedWithoutFeeds(t *testing.T) {
	e := newFeedEnv(t, feedOpts{noFeeds: true})
	if rec := feedGet(e.H, "/feed/"); rec.Code != http.StatusNotFound {
		t.Errorf("a Server without WithFeeds answered /feed/ with %d, want the pre-M28 404", rec.Code)
	}
}

func TestFeedEmptySiteUsesClock(t *testing.T) {
	e := newFeedEnv(t, feedOpts{})
	e.exec(t, `UPDATE `+e.Prefix+`posts SET post_status = 'draft' WHERE post_type = 'post'`)
	rec := feedGet(e.H, "/feed/")
	mustStatus(t, rec, http.StatusOK)
	d := decodeRSS(t, bodyOf(rec))
	if len(d.Channel.Items) != 0 {
		t.Fatalf("items = %d", len(d.Channel.Items))
	}
	if d.Channel.LastBuildDate != "Wed, 02 Jan 2030 03:04:05 +0000" || rec.Header().Get("Last-Modified") != "Wed, 02 Jan 2030 03:04:05 GMT" {
		t.Errorf("empty feed dates = %q / %q, want the injected clock", d.Channel.LastBuildDate, rec.Header().Get("Last-Modified"))
	}
}

func TestFeedSurvivesReload(t *testing.T) {
	e := newFeedEnv(t, feedOpts{structure: "/%postname%/"})
	rel := web.NewReloadable(e.H)
	link := func() string {
		rec := feedGet(rel, "/feed/")
		mustStatus(t, rec, http.StatusOK)
		for _, it := range decodeRSS(t, bodyOf(rec)).Channel.Items {
			if it.Title == "Public One" {
				return it.Link
			}
		}
		t.Fatal("Public One not listed")
		return ""
	}
	if got := link(); got != feedHome+"/public-one/" {
		t.Fatalf("before reload link = %q", got)
	}
	next := rebuildTo(t, e.Srv, "/%year%/%monthnum%/%day%/%postname%/").Routes()
	rel.Swap(next)
	if got := link(); got != feedHome+"/2024/06/01/public-one/" {
		t.Errorf("after reload link = %q, want the new structure", got)
	}
	if rec := feedGet(rel, "/feed/atom/"); rec.Code != http.StatusOK {
		t.Errorf("/feed/atom/ after reload = %d", rec.Code)
	}
	// The old handler still serves the old structure to a request that began on it.
	if rec := feedGet(e.H, "/feed/"); !strings.Contains(bodyOf(rec), feedHome+"/public-one/") {
		t.Error("the receiver handler was changed by Rebuilt")
	}
}

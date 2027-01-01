package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/feed"
	"github.com/roboweaver/grimoire/internal/routing"
)

const (
	feedRSSContentType  = "application/rss+xml; charset=UTF-8"
	feedAtomContentType = "application/atom+xml; charset=UTF-8"
	feedProtectedPrefix = "Protected: "
)

// serveFeed renders the site feed: the newest posts_per_rss published posts of
// type post, as RSS 2.0 or Atom. The body is built in a buffer before any
// header is written, so a failure is a 500 and never a partial document.
func (s *Server) serveFeed(w http.ResponseWriter, r *http.Request, ftype string) error {
	ctx := r.Context()
	settings := s.options.Feed(ctx)
	base := s.feedBase(r)
	title, tagline := s.options.SiteInfo(ctx)
	posts, err := s.posts.Recent(ctx, 1, settings.PerFeed)
	if err != nil {
		return err
	}
	memo := &feedMemo{users: map[int64]feedAuthor{}}
	ch := feed.Channel{
		Title:       title,
		Link:        base,
		Description: tagline,
		Language:    settings.Language,
		SelfURL:     base + routing.FeedPath("", ftype),
	}
	var lastMod time.Time
	for _, p := range posts {
		it, mod, err := s.itemFor(ctx, memo, base, p)
		if err != nil {
			return err
		}
		if mod.After(lastMod) {
			lastMod = mod
		}
		ch.Items = append(ch.Items, it)
	}
	if lastMod.IsZero() {
		lastMod = s.feedClock()
	}
	ch.Updated = lastMod

	var buf bytes.Buffer
	ctype := feedRSSContentType
	if ftype == routing.FeedAtom {
		ctype = feedAtomContentType
		err = feed.WriteAtom(&buf, ch, !settings.UseExcerpt)
	} else {
		err = feed.WriteRSS2(&buf, ch, !settings.UseExcerpt)
	}
	if err != nil {
		return err
	}

	sum := sha256.Sum256(buf.Bytes())
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	lastModified := lastMod.UTC().Format(http.TimeFormat)
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Last-Modified", lastModified)
	if feedNotModified(r.Header.Get("If-None-Match"), r.Header.Get("If-Modified-Since"), etag, lastMod) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
	return nil
}

func (s *Server) feedClock() time.Time {
	if s.feedNow != nil {
		return s.feedNow()
	}
	return time.Now()
}

// feedAuthor is the part of a user a feed shows.
type feedAuthor struct{ name, url string }

// feedMemo caches per-request reads shared by the items of one feed.
type feedMemo struct{ users map[int64]feedAuthor }

// itemFor maps one post to a feed item and returns its modification time. It
// is the only place that branches on Post.Password: a locked row gets the
// "Protected: " title and content.ProtectedExcerpt as both summary and
// content, and never reaches Excerpt, the content pipeline, the manual
// excerpt or an enclosure read. A feed never reads the wp-postpass_ cookie, so
// it never unlocks a row and a shared cache cannot hold a protected body.
func (s *Server) itemFor(ctx context.Context, memo *feedMemo, base string, p domain.Post) (feed.Item, time.Time, error) {
	link := base + s.itemPath(ctx, p)
	title := feed.PlainText(p.Title)
	var summary, body string
	if p.Password != "" {
		title = feedProtectedPrefix + title
		summary, body = content.ProtectedExcerpt, content.ProtectedExcerpt
	} else {
		summary = content.Excerpt(p)
		body = s.pipeline.Render(content.FeedContext(ctx), p.Content)
	}
	cats, err := s.feedCategories(ctx, p.ID)
	if err != nil {
		return feed.Item{}, time.Time{}, err
	}
	n, err := s.feeds.Comments.Count(ctx, domain.CommentFilter{PostID: p.ID, Statuses: []string{"1"}})
	if err != nil {
		return feed.Item{}, time.Time{}, err
	}
	guid := p.GUID
	if guid == "" {
		guid = base + "/?p=" + strconv.FormatInt(p.ID, 10)
	}
	au := s.feedAuthorFor(ctx, memo, p)
	published := firstSetTime(p.DateGMT, p.Date)
	modified := firstSetTime(p.ModifiedGMT, p.Modified, published)
	feedURL := link + "feed/"
	if !strings.HasSuffix(link, "/") {
		feedURL = link + "/feed/"
	}
	return feed.Item{
		Title:          title,
		Link:           link,
		GUID:           guid,
		Creator:        au.name,
		AuthorURL:      au.url,
		Published:      published,
		Updated:        modified,
		Categories:     cats,
		Summary:        summary,
		Content:        body,
		CommentsURL:    link + "#comments",
		CommentFeedURL: feedURL,
		CommentCount:   n,
		HasReplies:     n > 0 || p.CommentStatus == "open",
	}, modified, nil
}

// firstSetTime returns the first time that is a real value. WordPress stores
// 0000-00-00 for an unset *_gmt column, which reads as the zero time or the
// Unix epoch.
func firstSetTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if t.Unix() > 0 {
			return t.UTC()
		}
	}
	return time.Time{}
}

// itemPath is the canonical path of a post. A wide structure (%category%,
// %author%) needs the enricher first; a failure degrades this one item to the
// flat /{slug} path and is logged, as RESTMapper.postLink does.
func (s *Server) itemPath(ctx context.Context, p domain.Post) string {
	if s.permalinks.Wide() && p.Type != "page" && s.postPaths != nil {
		if err := s.postPaths.Enrich(ctx, s.permalinks, &p); err != nil {
			s.log.Warn("feed item path", "post", p.ID, "err", err)
			return "/" + url.PathEscape(p.Slug)
		}
	}
	return s.permalinks.Canonical(p)
}

// feedCategories returns the category then tag names of a post, entity-decoded
// and de-duplicated.
func (s *Server) feedCategories(ctx context.Context, postID int64) ([]string, error) {
	var ids []int64
	for _, tax := range []string{content.TaxonomyCategory, "post_tag"} {
		got, err := s.feeds.PostTerms.TermsForPost(ctx, postID, tax)
		if err != nil {
			return nil, err
		}
		ids = append(ids, got...)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	terms, err := s.feeds.Terms.TermsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]string, len(terms))
	for _, t := range terms {
		byID[t.ID] = t.Name
	}
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		name := feed.PlainText(byID[id])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

// feedAuthorFor returns the author's display name (the nicename when that is
// empty) and an http(s) user_url. It never returns user_login or the email. An
// unknown author or a read failure degrades the one item to an empty creator.
func (s *Server) feedAuthorFor(ctx context.Context, memo *feedMemo, p domain.Post) feedAuthor {
	if a, ok := memo.users[p.Author]; ok {
		return a
	}
	var a feedAuthor
	u, err := s.feeds.Users.ByID(ctx, p.Author)
	switch {
	case err == nil:
		a.name = feed.PlainText(u.DisplayName)
		if a.name == "" {
			a.name = feed.PlainText(u.Nicename)
		}
		if pu, perr := url.Parse(strings.TrimSpace(u.URL)); perr == nil && (pu.Scheme == "http" || pu.Scheme == "https") && pu.Host != "" {
			a.url = pu.String()
		}
	case !errors.Is(err, domain.ErrNotFound):
		s.log.Warn("feed author", "post", p.ID, "err", err)
	}
	memo.users[p.Author] = a
	return a
}

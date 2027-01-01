package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/roboweaver/grimoire/internal/routing"
)

// feedSkipPrefixes are the surfaces feedRoute never claims, besides the admin
// mount: they are handed to chi (or its sub-routers) untouched, the same list
// frontNotFound hands back.
var feedSkipPrefixes = []string{"/wp-json", "/wp-content", "/assets", "/theme"}

// feedAction is what feedRoute decided for one request.
type feedAction int

const (
	feedPass     feedAction = iota // not a feed request
	feedSite                       // the site feed
	feedMissing                    // a feed URL this server does not serve: 404
	feedRedirect                   // a feed path missing its trailing slash: 301
)

// feedRequest classifies r. It is pure over the URL and the admin mount.
//
// Path form: SplitFeedSuffix peels "feed/" or "feed/{type}/"; an empty base is
// the site feed. Every other base is a kind PR 2 serves (category, tag,
// author, search, custom, comments), so it answers 404 here rather than
// falling through to a page lookup. Anything under /feed/ that is not a served
// type (rss, rdf, foo, extra segments) is a 404 for the same reason: the
// segment is reserved.
//
// Query form: ?feed= on "/" only. An unserved type is a 404. A p, page_id, m
// or non-blank s key beside it names a comment, date or search feed (PR 2), so
// it is a 404 too: ?feed= wins over the M27 query routes, it never falls
// through to a redirect or a page (Req 9.2).
func (s *Server) feedRequest(r *http.Request) (act feedAction, ftype, to string) {
	path := r.URL.Path
	if s.feedSkipped(path) {
		return feedPass, "", ""
	}
	if base, typ, ok := routing.SplitFeedSuffix(path); ok {
		switch {
		case base != "":
			return feedMissing, "", ""
		case !strings.HasSuffix(path, "/"):
			to = path + "/"
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			return feedRedirect, "", to
		}
		return feedSite, typ, ""
	}
	if strings.HasPrefix(path, "/feed/") {
		return feedMissing, "", ""
	}
	if path != "/" || r.URL.RawQuery == "" {
		return feedPass, "", ""
	}
	q := r.URL.Query()
	kind := q.Get("feed")
	if kind == "" {
		return feedPass, "", ""
	}
	switch kind {
	case "feed", routing.FeedRSS2:
		ftype = routing.FeedRSS2
	case routing.FeedAtom:
		ftype = routing.FeedAtom
	default:
		return feedMissing, "", ""
	}
	if q.Get("p") != "" || q.Get("page_id") != "" || q.Get("m") != "" || strings.TrimSpace(q.Get("s")) != "" {
		return feedMissing, "", ""
	}
	return feedSite, ftype, ""
}

// feedSkipped reports whether path is under the admin mount or another surface
// feedRoute leaves to chi.
func (s *Server) feedSkipped(path string) bool {
	for _, p := range append([]string{s.adminMount()}, feedSkipPrefixes...) {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// feedRoute serves the site feeds before routing and before the session
// middleware, so a feed never reads or sets a cookie and no chi pattern can
// shadow it (a feed suffix applies to paths of any depth, which chi cannot
// express). A Server without WithFeeds passes every request through.
func (s *Server) feedRoute(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.feeds == nil {
			next.ServeHTTP(w, r)
			return
		}
		act, ftype, to := s.feedRequest(r)
		if act == feedPass {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		switch act {
		case feedRedirect:
			http.Redirect(w, r, to, http.StatusMovedPermanently)
		case feedMissing:
			s.writeNotFound(w, r, func() { http.NotFound(w, r) })
		default:
			s.pageHandler(func(w http.ResponseWriter, r *http.Request) error {
				return s.serveFeed(w, r, ftype)
			}).ServeHTTP(w, r)
		}
	})
}

// feedBase is the absolute URL prefix of feed links: the home option, then
// siteurl, then the request's scheme and host. It has no trailing slash. The
// front end's rewriteSelfURLs is deliberately not applied: a feed needs
// absolute URLs.
func (s *Server) feedBase(r *http.Request) string {
	ctx := r.Context()
	for _, name := range []string{"home", "siteurl"} {
		v := strings.TrimRight(strings.TrimSpace(s.options.Get(ctx, name)), "/")
		if u, err := url.Parse(v); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return v
		}
	}
	return requestBaseURL(r)
}

// feedNotModified is core's 304 rule (WP::send_headers). With both validators
// present, the response is 304 only when the client's date is at or after
// lastMod and the ETag matches; with one, when that one matches; with neither,
// never. An unparsable If-Modified-Since is treated as absent. lastMod is
// compared at the one-second resolution Last-Modified has.
func feedNotModified(ifNoneMatch, ifModifiedSince, etag string, lastMod time.Time) bool {
	hasETag := strings.TrimSpace(ifNoneMatch) != ""
	etagOK := hasETag && etagListMatches(ifNoneMatch, etag)
	var hasDate, dateOK bool
	if t, err := http.ParseTime(strings.TrimSpace(ifModifiedSince)); err == nil {
		hasDate = true
		dateOK = !t.Before(lastMod.Truncate(time.Second))
	}
	switch {
	case hasETag && hasDate:
		return etagOK && dateOK
	case hasETag:
		return etagOK
	case hasDate:
		return dateOK
	}
	return false
}

// etagListMatches reports whether an If-None-Match value ("*" or a
// comma-separated list) matches etag, comparing weakly (a W/ prefix is
// ignored on both sides).
func etagListMatches(list, etag string) bool {
	want := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "*" || strings.TrimPrefix(part, "W/") == want {
			return true
		}
	}
	return false
}

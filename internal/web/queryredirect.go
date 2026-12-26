package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/roboweaver/grimoire/internal/domain"
)

// queryID returns the first value of key as a positive int64. It accepts only
// 1 to 18 ASCII digits with a value above zero, so "abc", "0", "-1", "+5",
// "1.5", "" and a value too long for an int64 are all "no id". A repeated key
// uses its first value, which is what url.Values.Get returns.
//
// WordPress 7.2 differs: it takes the last repeated p, lets page_id win over p
// and truncates "1.5" to a miss rather than reading it as 1. The plan's
// defaults are implemented here; the evidence is in docs/compatibility.md.
func queryID(q url.Values, key string) (int64, bool) {
	vals, ok := q[key]
	if !ok || len(vals) == 0 {
		return 0, false
	}
	v := vals[0]
	if v == "" || len(v) > 18 {
		return 0, false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// serveQueryRedirect handles GET /?p=ID and /?page_id=ID. It reports whether it
// wrote a response. A key that is not a valid id is ignored (the home page
// renders); a valid id whose row is not published, or has no public route, is
// domain.ErrNotFound for every caller, so a draft's existence is never visible.
//
// p wins over page_id; a p redirect leaves page_id on the target and a page_id
// redirect leaves p, because only the consumed keys are dropped.
func (s *Server) serveQueryRedirect(w http.ResponseWriter, r *http.Request) (bool, error) {
	q := r.URL.Query()
	var (
		id   int64
		drop []string
	)
	if v, ok := queryID(q, "p"); ok {
		id, drop = v, []string{"p", "post_type"}
	} else if v, ok := queryID(q, "page_id"); ok {
		id, drop = v, []string{"page_id"}
	} else {
		return false, nil
	}
	canonical, err := s.queryPostTarget(r.Context(), id)
	if err != nil {
		return true, err
	}
	return true, s.redirectDropping(w, r, canonical, drop...)
}

// queryPostTarget returns the canonical path of the published row id. The row's
// own type picks the branch; a request's post_type value never does.
func (s *Server) queryPostTarget(ctx context.Context, id int64) (string, error) {
	types := []string{"post", "page"}
	if s.registry != nil {
		for _, pt := range s.registry.PostTypes() {
			if pt.Public {
				types = append(types, pt.Name)
			}
		}
	}
	post, err := s.posts.PublishedByIDTypes(ctx, id, types...)
	if err != nil {
		return "", err
	}
	switch post.Type {
	case "post":
		if s.permalinks.Wide() {
			if err := s.postPaths.Enrich(ctx, s.permalinks, &post); err != nil {
				return "", err
			}
		}
		return s.permalinks.Canonical(post), nil
	case "page":
		if s.pages == nil {
			return s.permalinks.Canonical(post), nil
		}
		ancestry, err := s.pages.AncestryFor(ctx, post.ID)
		if err != nil {
			return "", err
		}
		return s.pageCanonicalPath(ctx, post, ancestry), nil
	}
	pt, ok := s.registry.PostType(post.Type)
	if !ok || !pt.Public || s.customPosts == nil {
		return "", domain.ErrNotFound
	}
	ancestry, err := s.customPosts.AncestryFor(ctx, post.Type, post.ID)
	if err != nil {
		return "", err
	}
	path := s.permalinks.CustomPostPath(post.Type, ancestry)
	if path == "" {
		return "", domain.ErrNotFound
	}
	return path, nil
}

// redirectDropping is redirectCanonical with the named keys removed from the
// raw query. Every other piece keeps its bytes and its order; see
// dropRawQueryKeys.
func (s *Server) redirectDropping(w http.ResponseWriter, r *http.Request, canonical string, keys ...string) error {
	target := canonical
	if rest := dropRawQueryKeys(r.URL.RawQuery, keys...); rest != "" {
		target += "?" + rest
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
	return nil
}

// dropRawQueryKeys removes from a raw query string every &-separated piece whose
// key (the part before the first "=", percent-decoded) is in keys, and joins
// the rest with "&". It does not re-encode, so a redirect or a rewrite never
// changes how a client's other parameters read. A key that does not decode is
// kept, and so is a piece with an empty key.
func dropRawQueryKeys(raw string, keys ...string) string {
	if raw == "" {
		return ""
	}
	var kept []string
	for _, piece := range strings.Split(raw, "&") {
		if piece == "" {
			continue
		}
		key, _, _ := strings.Cut(piece, "=")
		if dk, err := url.QueryUnescape(key); err == nil {
			key = dk
		}
		drop := false
		for _, k := range keys {
			if key == k {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, piece)
		}
	}
	return strings.Join(kept, "&")
}

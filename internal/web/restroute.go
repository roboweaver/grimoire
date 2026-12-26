package web

import (
	"net/http"
	"net/url"
	"strings"
)

// restRoutePath turns a rest_route value into the /wp-json path it names. It
// reports false for a value WordPress answers with rest_no_route: one without a
// leading slash, or with a ".." segment. A trailing slash is accepted, as in
// WordPress. The prefix is fixed, so the result cannot name /admin, /login or
// any other route.
func restRoutePath(route string) (string, bool) {
	route = strings.TrimRight(route, "/")
	if route == "" {
		return "/wp-json/", true
	}
	if !strings.HasPrefix(route, "/") {
		return "", false
	}
	for _, seg := range strings.Split(route, "/") {
		if seg == ".." {
			return "", false
		}
	}
	return "/wp-json" + route, true
}

// restRouteRewrite serves /index.php as / and GET /?rest_route=/... as the REST
// API, before routing, so the request takes the same /wp-json route, middleware
// and handlers as the pretty URL and its response is byte-identical.
//
//   - A GET or HEAD of the exact path /index.php that carries none of the keys
//     the query routes serve (p, page_id, m, rest_route) is a 301 to / with the
//     query kept byte for byte, as WordPress 7.2 does (owner decision, M27 Open
//     question 8). With one of those keys, or with another method, /index.php
//     is served as /, so /index.php?p=ID is the same one-hop redirect as /?p=ID
//     and /index.php?rest_route=/... is the REST API.
//   - On / (or the rewritten /index.php) a rest_route key is read only when a
//     REST server is wired. An array-shaped key (rest_route[]) is a 400
//     rest_path_invalid_type, an empty value is ignored, and a repeated key uses
//     its first value. Other query pieces reach the REST handler with their
//     bytes unchanged; the rest_route pieces are removed.
//
// It clones the request rather than editing it, so a later middleware that holds
// the original (the request logger) still sees the URL the client sent.
func (s *Server) restRouteRewrite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php" {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !hasQueryRouteKey(r.URL.Query()) {
				to := "/"
				if r.URL.RawQuery != "" {
					to += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, to, http.StatusMovedPermanently)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path, r.URL.RawPath = "/", ""
		}
		if r.URL.Path != "/" || s.restMapper == nil || r.URL.RawQuery == "" {
			next.ServeHTTP(w, r)
			return
		}
		q := r.URL.Query()
		for key := range q {
			if strings.HasPrefix(key, "rest_route[") {
				writeRESTError(w, http.StatusBadRequest, "rest_path_invalid_type", "The route must be a string.")
				return
			}
		}
		vals := q["rest_route"]
		if len(vals) == 0 || vals[0] == "" {
			next.ServeHTTP(w, r)
			return
		}
		path, ok := restRoutePath(vals[0])
		if !ok {
			writeRESTError(w, http.StatusNotFound, "rest_no_route", "No route was found matching the URL and request method.")
			return
		}
		r = r.Clone(r.Context())
		r.URL.Path, r.URL.RawPath = path, ""
		r.URL.RawQuery = dropRawQueryKeys(r.URL.RawQuery, "rest_route")
		next.ServeHTTP(w, r)
	})
}

// hasQueryRouteKey reports whether q carries a key the query routes serve.
func hasQueryRouteKey(q url.Values) bool {
	for key := range q {
		switch {
		case key == "p", key == "page_id", key == "m", key == "rest_route", strings.HasPrefix(key, "rest_route["):
			return true
		}
	}
	return false
}

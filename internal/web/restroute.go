package web

import (
	"net/http"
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
//   - /index.php is served as /, without a redirect (WordPress 7.2 answers 301
//     to /; the plan's default is to serve it). Only the exact path counts.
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

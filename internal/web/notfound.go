package web

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
)

// notFoundHandOffPrefixes are the path prefixes of surfaces that own their
// not-found body, besides the admin mount. chi copies the root NotFound into every mounted sub-router
// that sets none, so frontNotFound must give these paths back to chi's body.
var notFoundHandOffPrefixes = []string{"/wp-json", "/theme", "/wp-content", "/assets"}

// pageHandler is handler for the front-end content routes: a domain.ErrNotFound
// is answered with the theme's 404 template when it has one, and with the plain
// "Not Found" body handler writes otherwise.
func (s *Server) pageHandler(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			s.writeNotFound(w, r, func() { http.Error(w, "Not Found", http.StatusNotFound) })
			return
		}
		s.log.Error("handler error", "method", r.Method, "path", r.URL.Path, "err", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	})
}

// frontNotFound answers a path the root mux did not match.
func (s *Server) frontNotFound(w http.ResponseWriter, r *http.Request) {
	prefixes := append([]string{s.adminMount()}, notFoundHandOffPrefixes...)
	for _, prefix := range prefixes {
		if r.URL.Path == prefix || strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
	}
	s.writeNotFound(w, r, func() { http.NotFound(w, r) })
}

// writeNotFound renders the theme's 404 template into a buffer and writes it
// with status 404. When the theme has no 404 template, or it fails to render,
// plain writes the body this path answered with before the template existed.
func (s *Server) writeNotFound(w http.ResponseWriter, r *http.Request, plain func()) {
	if s.render == nil || !s.render.Has("404") {
		plain()
		return
	}
	title, tagline := s.options.SiteInfo(r.Context())
	var buf bytes.Buffer
	if err := s.render.RenderFirst(&buf, "404", nil, render.NotFoundData{SiteTitle: title, Tagline: tagline}); err != nil {
		s.log.Error("404 template", "path", r.URL.Path, "err", err)
		plain()
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(buf.Bytes())
}

package web

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/roboweaver/grimoire/internal/content"
)

// WithAdmin enables the read-only admin: the embedded React Spectrum SPA (spa)
// served under /admin and the JSON API backed by svc under /admin/api. It
// returns the same Server for chaining. When either argument is nil the admin
// routes are not registered.
func (s *Server) WithAdmin(spa http.Handler, svc *content.AdminService) *Server {
	s.spa = spa
	s.admin = svc
	return s
}

// legacyAdminPath is where the admin lived before it became configurable.
const legacyAdminPath = "/admin"

// WithAdminPath sets where the admin app and its /api are mounted (validated by
// the caller; see config.ValidateAdminPath) and whether the old /admin entry
// points redirect there. Without it the admin stays at /admin. Call before
// Routes.
func (s *Server) WithAdminPath(path string, legacyRedirect bool) *Server {
	s.adminPath = path
	s.adminLegacyRedirect = legacyRedirect
	return s
}

// adminMount is the path the admin is mounted at.
func (s *Server) adminMount() string {
	if s.adminPath == "" {
		return legacyAdminPath
	}
	return s.adminPath
}

// WithAdminWrites enables the M6 admin write routes: post create/update/delete
// and term create/update/delete under /admin/api, each gated by the same
// capability the read routes require plus a CSRF check. It returns the same
// Server for chaining. When any argument is nil the write routes are not
// registered (WithAdmin's read-only routes are unaffected either way).
func (s *Server) WithAdminWrites(postWrite postAdminWriter, termWrite termAdminService, postTermsWrite postTermsAdminWriter, postTermsRead postTermsAdminReader) *Server {
	s.postWrite = postWrite
	s.termWrite = termWrite
	s.postTermsWrite = postTermsWrite
	s.postTermsRead = postTermsRead
	return s
}

// WithAdminRevisions enables the M7 revision-history and autosave admin
// routes under /admin/api, each gated by the same edit_posts capability the
// post routes require, with the write routes (restore, autosave save) also
// requiring CSRF. It returns the same Server for chaining. When an argument
// is nil that pair of routes is not registered.
func (s *Server) WithAdminRevisions(revisions revisionAdminService, autosave autosaveAdminService) *Server {
	s.revisions = revisions
	s.autosave = autosave
	return s
}

// registerAdmin mounts the admin group (at adminMount()) onto r. It MUST be called before the
// public catch-all /{slug} route so admin paths are never shadowed by content
// resolution (Req 1.2). The JSON API is a nested subrouter registered ahead of
// the SPA fallback so /admin/api/* never falls through to index.html.
func (s *Server) registerAdmin(r chi.Router) {
	if s.spa == nil || s.admin == nil {
		return
	}
	mount := s.adminMount()
	if mount != legacyAdminPath && s.adminLegacyRedirect {
		s.registerLegacyAdminAlias(r, mount)
	}
	r.Route(mount, func(ar chi.Router) {
		// JSON API first: a static /api segment out-prioritizes the SPA wildcard.
		ar.Mount("/api", s.adminAPIRouter())

		// Page shell: capability-gated, SPA fallback for every other /admin path.
		ar.Group(func(pr chi.Router) {
			pr.Use(s.RequireLogin)
			pr.Use(s.RequireCapability("edit_posts"))
			pr.Handle("/", s.spa)
			pr.Handle("/*", s.spa)
		})
	})
}

// adminAPIRouter builds the /admin/api subrouter: JSON-only errors for unknown
// paths (404) and unsupported methods (405), a login gate on everything, and a
// capability gate on the content endpoints (session needs only a valid session,
// per Req 2.6).
func (s *Server) adminAPIRouter() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusNotFound, "not_found", "resource not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})
	r.Use(s.requireLoginJSON)

	r.Method(http.MethodGet, "/session", s.jsonHandler(s.adminSession))

	r.Group(func(gr chi.Router) {
		gr.Use(s.requireCapabilityJSON("edit_posts"))
		gr.Method(http.MethodGet, "/stats", s.jsonHandler(s.adminStats))
		gr.Method(http.MethodGet, "/authors", s.jsonHandler(s.adminAuthors))
		gr.Method(http.MethodGet, "/posts", s.jsonHandler(s.adminPosts))
		gr.Method(http.MethodGet, "/posts/{id}", s.jsonHandler(s.adminPost))
		gr.Method(http.MethodGet, "/menus", s.jsonHandler(s.adminMenus))
		gr.Method(http.MethodGet, "/menus/{id}", s.jsonHandler(s.adminMenu))
		gr.Method(http.MethodGet, "/terms", s.jsonHandler(s.adminTerms))
		if s.revisions != nil {
			gr.Method(http.MethodGet, "/posts/{id}/revisions", s.jsonHandler(s.adminRevisionList))
			gr.Method(http.MethodGet, "/posts/{id}/revisions/{revisionId}", s.jsonHandler(s.adminRevisionGet))
		}
		if s.autosave != nil {
			gr.Method(http.MethodGet, "/posts/{id}/autosave", s.jsonHandler(s.adminAutosaveGet))
		}
		if s.postWrite != nil {
			gr.Group(func(wgr chi.Router) {
				wgr.Use(s.csrfJSONMiddleware) // adapter around the existing M4 helper
				wgr.Method(http.MethodPost, "/posts", s.jsonHandler(s.adminPostCreate))
				wgr.Method(http.MethodPut, "/posts/{id}", s.jsonHandler(s.adminPostUpdate))
				wgr.Method(http.MethodDelete, "/posts/{id}", s.jsonHandler(s.adminPostDelete))
				if s.postTrash != nil {
					wgr.Method(http.MethodPost, "/posts/empty-trash", s.jsonHandler(s.adminPostEmptyTrash))
					wgr.Method(http.MethodPost, "/posts/{id}/restore", s.jsonHandler(s.adminPostRestore))
				}
			})
		}
		if s.revisions != nil {
			gr.Group(func(wgr chi.Router) {
				wgr.Use(s.csrfJSONMiddleware)
				wgr.Method(http.MethodPost, "/posts/{id}/revisions/{revisionId}/restore", s.jsonHandler(s.adminRevisionRestore))
			})
		}
		if s.autosave != nil {
			gr.Group(func(wgr chi.Router) {
				wgr.Use(s.csrfJSONMiddleware)
				wgr.Method(http.MethodPost, "/posts/{id}/autosave", s.jsonHandler(s.adminAutosaveSave))
			})
		}
	})
	if s.termWrite != nil {
		r.Group(func(gr chi.Router) {
			gr.Use(s.requireCapabilityJSON("manage_categories"))
			gr.Use(s.csrfJSONMiddleware)
			gr.Method(http.MethodPost, "/terms", s.jsonHandler(s.adminTermCreate))
			gr.Method(http.MethodPut, "/terms/{id}", s.jsonHandler(s.adminTermUpdate))
			gr.Method(http.MethodDelete, "/terms/{id}", s.jsonHandler(s.adminTermDelete))
		})
	}
	if s.navMenuWrite != nil {
		r.Group(func(gr chi.Router) {
			gr.Use(s.requireCapabilityJSON("edit_theme_options"))
			gr.Use(s.csrfJSONMiddleware)
			gr.Method(http.MethodPost, "/menus", s.jsonHandler(s.adminMenuCreate))
			gr.Method(http.MethodPut, "/menus/{id}", s.jsonHandler(s.adminMenuUpdate))
			gr.Method(http.MethodDelete, "/menus/{id}", s.jsonHandler(s.adminMenuDelete))
			gr.Method(http.MethodPost, "/menus/{id}/items", s.jsonHandler(s.adminMenuItemCreate))
			gr.Method(http.MethodPut, "/menus/{id}/items/{itemId}", s.jsonHandler(s.adminMenuItemUpdate))
			gr.Method(http.MethodDelete, "/menus/{id}/items/{itemId}", s.jsonHandler(s.adminMenuItemDelete))
		})
	}
	r.Group(func(gr chi.Router) {
		gr.Use(s.requireCapabilityJSON("moderate_comments"))
		gr.Method(http.MethodGet, "/comments", s.jsonHandler(s.adminComments))
		gr.Method(http.MethodPost, "/comments/{id}/{action}", s.jsonHandler(s.adminCommentAction))
		gr.Method(http.MethodPost, "/comments/{id}/status", s.jsonHandler(s.adminCommentStatus))
	})
	r.Group(func(gr chi.Router) {
		gr.Use(s.requireCapabilityJSON("upload_files"))
		gr.Method(http.MethodGet, "/media", s.jsonHandler(s.adminMedia))
		gr.Method(http.MethodPost, "/media", s.jsonHandler(s.adminMedia))
		gr.Method(http.MethodPost, "/media/{id}/attach", s.jsonHandler(s.adminMediaAttach))
	})
	return r
}

// registerLegacyAdminAlias redirects the URLs the SPA itself used under /admin to
// the configured mount: the root, its hashed assets and /api. It deliberately
// registers nothing else under /admin/, so with an %author% structure and an
// author whose nicename is "admin" every other /admin/... path reaches the
// content router and serves that author's posts. The redirect is a temporary 307
// so the method and body of an old API client's write survive the hop and the
// alias can be switched off later without a cached redirect outliving it.
func (s *Server) registerLegacyAdminAlias(r chi.Router, mount string) {
	redirect := func(w http.ResponseWriter, req *http.Request) {
		dest := mount + strings.TrimPrefix(req.URL.EscapedPath(), legacyAdminPath)
		if dest == mount {
			dest = mount + "/"
		}
		if req.URL.RawQuery != "" {
			dest += "?" + req.URL.RawQuery
		}
		http.Redirect(w, req, dest, http.StatusTemporaryRedirect)
	}
	for _, p := range []string{legacyAdminPath, legacyAdminPath + "/", legacyAdminPath + "/api", legacyAdminPath + "/api/*", legacyAdminPath + "/assets/*"} {
		r.HandleFunc(p, redirect)
	}
}

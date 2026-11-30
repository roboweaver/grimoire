package web

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// schemaStatus is the Statuses schema (class-wp-rest-post-statuses-controller.php).
var schemaStatus = restSchemaDef{Title: "status", Props: []restProp{
	{Name: "name", Type: "string", Description: "The title for the status.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "private", Type: "boolean", Description: "Whether posts with this status should be private.", Contexts: ctxE, ReadOnly: true},
	{Name: "protected", Type: "boolean", Description: "Whether posts with this status should be protected.", Contexts: ctxE, ReadOnly: true},
	{Name: "public", Type: "boolean", Description: "Whether posts of this status should be shown in the front end of the site.", Contexts: ctxEE, ReadOnly: true},
	{Name: "queryable", Type: "boolean", Description: "Whether posts with this status should be publicly-queryable.", Contexts: ctxEE, ReadOnly: true},
	{Name: "show_in_list", Type: "boolean", Description: "Whether to include posts in the edit listing for their post type.", Contexts: ctxE, ReadOnly: true},
	{Name: "slug", Type: "string", Description: "An alphanumeric identifier for the status.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "date_floating", Type: "boolean", Description: "Whether posts of this status may have floating published dates.", Contexts: ctxEE, ReadOnly: true},
}}

// canReadStatus reports whether the caller may read st: a public status is
// readable by anyone, any other needs an edit capability for some type.
func (s *Server) canReadStatus(r *http.Request, st restStatusDesc) bool {
	return st.Public || s.canEditAnyType(r)
}

func statusObject(st restStatusDesc) map[string]any {
	return map[string]any{
		"name":          st.Name,
		"private":       st.Private,
		"protected":     st.Protected,
		"public":        st.Public,
		"queryable":     st.Queryable,
		"show_in_list":  st.ShowInList,
		"slug":          st.Slug,
		"date_floating": st.DateFloating,
	}
}

// renderStatus applies context, _links and _fields to one status (Req 4.6).
func renderStatus(r *http.Request, ctx restCtx, st restStatusDesc) map[string]any {
	obj := filterRESTContext(schemaStatus, ctx, statusObject(st))
	archives := "/wp-json/wp/v2/posts"
	if st.Slug != "publish" {
		archives += "?status=" + st.Slug
	}
	obj["_links"] = newRESTLinks().add("archives", restAbs(r, archives)).links
	return filterRESTFields(r, obj)
}

// handleRESTStatuses serves GET .../statuses (Req 4.1-4.4, 4.6).
func (s *Server) handleRESTStatuses() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		if ctx == restCtxEdit && !s.canEditAnyType(r) {
			writeRESTDenied(w, r, "rest_cannot_view", "Sorry, you are not allowed to manage post statuses.")
			return
		}
		out := restOrderedMap{}
		for _, st := range restStatuses {
			if !s.canReadStatus(r, st) {
				continue
			}
			out.Set(st.Slug, renderStatus(r, ctx, st))
		}
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

// handleRESTStatus serves GET .../statuses/{status} (Req 4.5).
func (s *Server) handleRESTStatus() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		slug := chi.URLParam(r, "status")
		for _, st := range restStatuses {
			if st.Slug != slug {
				continue
			}
			if !s.canReadStatus(r, st) {
				writeRESTDenied(w, r, "rest_cannot_read_status", "Cannot view status.")
				return
			}
			if ctx == restCtxEdit && !s.canEditAnyType(r) {
				writeRESTDenied(w, r, "rest_forbidden_context", "Sorry, you are not allowed to manage post statuses.")
				return
			}
			_ = writeRESTResponse(w, r, http.StatusOK, renderStatus(r, ctx, st))
			return
		}
		writeRESTError(w, http.StatusNotFound, "rest_status_invalid", "Invalid status.")
	}
}

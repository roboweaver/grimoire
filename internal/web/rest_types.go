package web

import (
	"maps"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
)

// registerRESTSite mounts the read-only site descriptor routes: types,
// taxonomies and statuses (M24 PR 1; Req 2-4). They need no service beyond the
// optional registry (nil-safe), so they are mounted wherever the REST API is.
func (s *Server) registerRESTSite(r chi.Router) {
	r.Method(http.MethodGet, "/types", s.handleRESTTypes())
	r.Method(http.MethodGet, "/types/{type}", s.handleRESTType())
	r.Method(http.MethodGet, "/taxonomies", s.handleRESTTaxonomies())
	r.Method(http.MethodGet, "/taxonomies/{taxonomy}", s.handleRESTTaxonomy())
	r.Method(http.MethodGet, "/statuses", s.handleRESTStatuses())
	r.Method(http.MethodGet, "/statuses/{status}", s.handleRESTStatus())
	opts := restSiteOptions()
	for path, key := range map[string]string{
		"/types": "types", "/types/{type}": "type",
		"/taxonomies": "taxonomies", "/taxonomies/{taxonomy}": "taxonomy",
		"/statuses": "statuses", "/statuses/{status}": "status",
	} {
		r.Method(http.MethodOptions, path, s.restOptionsHandler(opts[key]))
	}
}

var allRESTContexts = []restCtx{restCtxView, restCtxEmbed, restCtxEdit}

var (
	ctxEE  = []restCtx{restCtxView, restCtxEdit}
	ctxEVE = []restCtx{restCtxEmbed, restCtxView, restCtxEdit}
	ctxE   = []restCtx{restCtxEdit}
)

// schemaType is the Types schema (class-wp-rest-post-types-controller.php).
var schemaType = restSchemaDef{Title: "type", Props: []restProp{
	{Name: "capabilities", Type: "object", Description: "All capabilities used by the post type.", Contexts: ctxE, ReadOnly: true},
	{Name: "description", Type: "string", Description: "A human-readable description of the post type.", Contexts: ctxEE, ReadOnly: true},
	{Name: "hierarchical", Type: "boolean", Description: "Whether or not the post type should have children.", Contexts: ctxEE, ReadOnly: true},
	{Name: "viewable", Type: "boolean", Description: "Whether or not the post type can be viewed.", Contexts: ctxE, ReadOnly: true},
	{Name: "labels", Type: "object", Description: "Human-readable labels for the post type for various contexts.", Contexts: ctxE, ReadOnly: true},
	{Name: "name", Type: "string", Description: "The title for the post type.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "slug", Type: "string", Description: "An alphanumeric identifier for the post type.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "supports", Type: "object", Description: "All features, supported by the post type.", Contexts: ctxE, ReadOnly: true},
	{Name: "has_archive", Type: []string{"string", "boolean"}, Description: "If the value is a string, the value will be used as the archive slug. If the value is false the post type has no archive.", Contexts: ctxEE, ReadOnly: true},
	{Name: "taxonomies", Type: "array", Description: "Taxonomies associated with post type.", Contexts: ctxEE, ReadOnly: true},
	{Name: "rest_base", Type: "string", Description: "REST base route for the post type.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "rest_namespace", Type: "string", Description: "REST route's namespace for the post type.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "visibility", Type: "object", Description: "The visibility settings for the post type.", Contexts: ctxE, ReadOnly: true},
	{Name: "icon", Type: []string{"string", "null"}, Description: "The icon for the post type.", Contexts: ctxEVE, ReadOnly: true},
}}

// schemaTaxonomy is the Taxonomies schema
// (class-wp-rest-taxonomies-controller.php).
var schemaTaxonomy = restSchemaDef{Title: "taxonomy", Props: []restProp{
	{Name: "capabilities", Type: "object", Description: "All capabilities used by the taxonomy.", Contexts: ctxE, ReadOnly: true},
	{Name: "description", Type: "string", Description: "A human-readable description of the taxonomy.", Contexts: ctxEE, ReadOnly: true},
	{Name: "hierarchical", Type: "boolean", Description: "Whether or not the taxonomy should have children.", Contexts: ctxEE, ReadOnly: true},
	{Name: "labels", Type: "object", Description: "Human-readable labels for the taxonomy for various contexts.", Contexts: ctxE, ReadOnly: true},
	{Name: "name", Type: "string", Description: "The title for the taxonomy.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "slug", Type: "string", Description: "An alphanumeric identifier for the taxonomy.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "show_cloud", Type: "boolean", Description: "Whether or not the term cloud should be displayed.", Contexts: ctxE, ReadOnly: true},
	{Name: "types", Type: "array", Description: "Types associated with the taxonomy.", Contexts: ctxEE, ReadOnly: true},
	{Name: "rest_base", Type: "string", Description: "REST base route for the taxonomy.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "rest_namespace", Type: "string", Description: "REST namespace route for the taxonomy.", Contexts: ctxEVE, ReadOnly: true},
	{Name: "visibility", Type: "object", Description: "The visibility settings for the taxonomy.", Contexts: ctxE, ReadOnly: true},
}}

// restTypeDescs is the full ordered list of post types: the built-ins, then
// each registered type in declaration order. Taxonomy attachment is completed
// from the registry for the built-in types.
func (s *Server) restTypeDescs() []restTypeDesc {
	taxes := s.registry.Taxonomies()
	out := make([]restTypeDesc, 0, len(restBuiltinTypes))
	for _, d := range restBuiltinTypes {
		d.Taxonomies = slices.Clone(d.Taxonomies)
		for _, t := range taxes {
			if slices.Contains(t.ObjectTypes, d.Name) && !slices.Contains(d.Taxonomies, t.Name) {
				d.Taxonomies = append(d.Taxonomies, t.Name)
			}
		}
		out = append(out, d)
	}
	for _, pt := range s.registry.PostTypes() {
		out = append(out, registeredTypeDesc(pt))
	}
	return out
}

// restTaxDescs is the full ordered list of taxonomies: category, post_tag,
// then each registered taxonomy in declaration order.
func (s *Server) restTaxDescs() []restTaxDesc {
	types := s.registry.PostTypes()
	out := make([]restTaxDesc, 0, len(restBuiltinTaxonomies))
	for _, d := range restBuiltinTaxonomies {
		d.Types = slices.Clone(d.Types)
		for _, pt := range types {
			if slices.Contains(pt.Taxonomies, d.Name) {
				d.Types = append(d.Types, pt.Name)
			}
		}
		out = append(out, d)
	}
	for _, t := range s.registry.Taxonomies() {
		out = append(out, registeredTaxDesc(t))
	}
	return out
}

// canEditType reports whether the caller holds the type's edit capability.
func canEditType(r *http.Request, d restTypeDesc) bool {
	p, ok := PrincipalFrom(r.Context())
	return ok && p.Can(d.EditCap)
}

// canAssignTerms reports whether the caller may assign terms; WordPress
// maps assign_terms to edit_posts for every built-in and registered taxonomy.
func canAssignTerms(r *http.Request) bool {
	p, ok := PrincipalFrom(r.Context())
	return ok && p.Can("edit_posts")
}

// canEditAnyType reports whether the caller holds an edit capability for any
// served post type (edit_posts, edit_pages, or edit_ plus the capability
// suffix of a registered type).
func (s *Server) canEditAnyType(r *http.Request) bool {
	for _, d := range s.restTypeDescs() {
		if canEditType(r, d) {
			return true
		}
	}
	return false
}

// typeObject builds every property of a post type; context filtering is the
// caller's.
func typeObject(d restTypeDesc) map[string]any {
	supports := make(map[string]any, len(d.Supports))
	for _, f := range d.Supports {
		supports[f] = true
	}
	return map[string]any{
		"capabilities":   maps.Clone(d.Caps),
		"description":    "",
		"hierarchical":   d.Hierarchical,
		"viewable":       d.Viewable,
		"labels":         maps.Clone(d.Labels),
		"name":           d.Label,
		"slug":           d.Name,
		"supports":       supports,
		"has_archive":    d.HasArchive,
		"taxonomies":     slices.Clone(d.Taxonomies),
		"rest_base":      d.RESTBase,
		"rest_namespace": "wp/v2",
		"visibility": map[string]any{
			"show_ui":           true,
			"show_in_nav_menus": d.ShowNavMenus,
		},
		"icon": d.Icon,
	}
}

// taxObject builds every property of a taxonomy.
func taxObject(d restTaxDesc) map[string]any {
	return map[string]any{
		"capabilities": map[string]any{
			"manage_terms": "manage_categories",
			"edit_terms":   "manage_categories",
			"delete_terms": "manage_categories",
			"assign_terms": "edit_posts",
		},
		"description":    "",
		"hierarchical":   d.Hierarchical,
		"labels":         maps.Clone(d.Labels),
		"name":           d.Label,
		"slug":           d.Name,
		"show_cloud":     d.ShowCloud,
		"types":          slices.Clone(d.Types),
		"rest_base":      d.RESTBase,
		"rest_namespace": "wp/v2",
		"visibility": map[string]any{
			"public":             d.Public,
			"publicly_queryable": d.Public,
			"show_admin_column":  d.ShowAdminCol,
			"show_in_nav_menus":  d.Public,
			"show_in_quick_edit": true,
			"show_ui":            true,
		},
	}
}

// renderType applies context, _links and _fields to one type.
func renderType(r *http.Request, ctx restCtx, d restTypeDesc) map[string]any {
	obj := filterRESTContext(schemaType, ctx, typeObject(d))
	obj["_links"] = newRESTLinks().
		add("collection", restAbs(r, "/wp-json/wp/v2/types")).
		add("wp:items", restAbs(r, "/wp-json/wp/v2/"+d.RESTBase)).links
	return filterRESTFields(r, obj)
}

// renderTax applies context, _links and _fields to one taxonomy.
func renderTax(r *http.Request, ctx restCtx, d restTaxDesc) map[string]any {
	obj := filterRESTContext(schemaTaxonomy, ctx, taxObject(d))
	obj["_links"] = newRESTLinks().
		add("collection", restAbs(r, "/wp-json/wp/v2/taxonomies")).
		add("wp:items", restAbs(r, "/wp-json/wp/v2/"+d.RESTBase)).links
	return filterRESTFields(r, obj)
}

// handleRESTTypes serves GET .../types (Req 2.1-2.3, 2.6, 2.7).
func (s *Server) handleRESTTypes() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		out := restOrderedMap{}
		for _, d := range s.restTypeDescs() {
			if ctx == restCtxEdit && !canEditType(r, d) {
				continue
			}
			out.Set(d.Name, renderType(r, ctx, d))
		}
		if ctx == restCtxEdit && len(out.Keys()) == 0 {
			writeRESTDenied(w, r, "rest_cannot_view", "Sorry, you are not allowed to edit posts in this post type.")
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

// handleRESTType serves GET .../types/{type} (Req 2.4, 2.5, 2.8).
func (s *Server) handleRESTType() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		name := chi.URLParam(r, "type")
		for _, d := range s.restTypeDescs() {
			if d.Name != name {
				continue
			}
			if ctx == restCtxEdit && !canEditType(r, d) {
				writeRESTDenied(w, r, "rest_forbidden_context", "Sorry, you are not allowed to edit posts in this post type.")
				return
			}
			_ = writeRESTResponse(w, r, http.StatusOK, renderType(r, ctx, d))
			return
		}
		writeRESTError(w, http.StatusNotFound, "rest_type_invalid", "Invalid post type.")
	}
}

// handleRESTTaxonomies serves GET .../taxonomies (Req 3.1-3.4, 3.6, 3.7).
func (s *Server) handleRESTTaxonomies() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		if ctx == restCtxEdit && !canAssignTerms(r) {
			writeRESTDenied(w, r, "rest_cannot_view", "Sorry, you are not allowed to manage terms in this taxonomy.")
			return
		}
		typ := r.URL.Query().Get("type")
		out := restOrderedMap{}
		for _, d := range s.restTaxDescs() {
			if typ != "" && !slices.Contains(d.Types, typ) {
				continue
			}
			out.Set(d.Name, renderTax(r, ctx, d))
		}
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

// handleRESTTaxonomy serves GET .../taxonomies/{taxonomy} (Req 3.5).
func (s *Server) handleRESTTaxonomy() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, ok := parseRESTContext(w, r, allRESTContexts...)
		if !ok {
			return
		}
		name := chi.URLParam(r, "taxonomy")
		for _, d := range s.restTaxDescs() {
			if d.Name != name {
				continue
			}
			if ctx == restCtxEdit && !canAssignTerms(r) {
				writeRESTDenied(w, r, "rest_forbidden_context", "Sorry, you are not allowed to manage terms in this taxonomy.")
				return
			}
			_ = writeRESTResponse(w, r, http.StatusOK, renderTax(r, ctx, d))
			return
		}
		writeRESTError(w, http.StatusNotFound, "rest_taxonomy_invalid", "Invalid taxonomy.")
	}
}

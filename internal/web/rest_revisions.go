package web

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
)

// restRevisionService is the revision service the REST routes use.
// *content.RevisionWriteService satisfies it.
type restRevisionService interface {
	ListPosts(ctx context.Context, actor auth.Principal, parentID int64, includeAutosaves bool) ([]domain.Post, error)
	Get(ctx context.Context, actor auth.Principal, parentID, revisionID int64) (domain.Post, error)
	Delete(ctx context.Context, actor auth.Principal, parentID, revisionID int64) error
}

// WithRESTRevisions enables GET /{base}/{parent}/revisions, GET and DELETE
// /{base}/{parent}/revisions/{id} for posts, pages and every registered post
// type (M25 Requirements 7-9). Without it the routes do not exist and are not
// indexed. auto enables the autosave routes (M25 PR 3, Requirements 10-11) and
// may be nil.
func (s *Server) WithRESTRevisions(rev restRevisionService, auto restAutosaveService) *Server {
	s.restRevisions = rev
	s.restAutosaves = auto
	return s
}

// restRevisionBases lists the (post type, collection path) pairs that get
// revision routes: posts, pages and each registered type's rest_base.
func (s *Server) restRevisionBases() [][2]string {
	bases := [][2]string{{"post", "/posts"}, {"page", "/pages"}}
	if s.registry != nil {
		for _, pt := range s.registry.PostTypes() {
			bases = append(bases, [2]string{pt.Name, "/" + pt.RESTBase})
		}
	}
	return bases
}

// registerRESTRevisions mounts the revision routes when the service is wired.
// POST, PUT and PATCH on the item and PUT, PATCH and DELETE on the collection
// answer 501, like the other routes, instead of chi's 405.
func (s *Server) registerRESTRevisions(r chi.Router) {
	if s.restRevisions == nil {
		return
	}
	for _, b := range s.restRevisionBases() {
		typ, base := b[0], b[1]
		coll := base + "/{parent}/revisions"
		item := coll + "/{id}"
		r.Method(http.MethodGet, coll, s.handleRESTRevisionList(typ))
		r.Method(http.MethodGet, item, s.handleRESTRevisionGet(typ))
		r.Method(http.MethodDelete, item, s.handleRESTRevisionDelete(typ))
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
			r.Method(m, item, restNotImplemented("rest_cannot_edit", "Writing a revision"))
		}
		for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			r.Method(m, coll, restNotImplemented("rest_cannot_edit", "Writing a revision"))
		}
	}
}

// addRESTRevisionRoutes adds the index entries of the revision routes.
func (s *Server) addRESTRevisionRoutes(routes map[string]restRouteEntry) {
	if s.restRevisions == nil {
		return
	}
	for _, b := range s.restRevisionBases() {
		coll := "/wp/v2" + b[1] + `/(?P<parent>[\d]+)/revisions`
		routes[coll] = restRouteEntry{Methods: []string{http.MethodGet}}
		routes[coll+`/(?P<id>[\d]+)`] = restRouteEntry{Methods: []string{http.MethodGet, http.MethodDelete}}
	}
}

// restRevisionParent is the shared first step: it parses {parent} and loads
// the row, answering 404 rest_post_invalid_parent for a non-positive, absent
// or wrong-type parent, before any authorization check (Req 7.2).
func (s *Server) restRevisionParent(w http.ResponseWriter, r *http.Request, typ string) (domain.Post, bool) {
	return s.restParentByParam(w, r, typ, "parent")
}

// restParentByParam is restRevisionParent for a route whose parent id sits in
// the chi parameter named param (the autosave collection uses "id").
func (s *Server) restParentByParam(w http.ResponseWriter, r *http.Request, typ, param string) (domain.Post, bool) {
	invalid := func() (domain.Post, bool) {
		writeRESTError(w, http.StatusNotFound, "rest_post_invalid_parent", "Invalid post parent ID.")
		return domain.Post{}, false
	}
	id, err := strconv.ParseInt(chi.URLParam(r, param), 10, 64)
	if err != nil || id <= 0 {
		return invalid()
	}
	p, err := s.restPostByID.ByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return invalid()
		}
		writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_parent", "Could not look up the parent post.")
		return domain.Post{}, false
	}
	if p.Type != typ {
		return invalid()
	}
	return p, true
}

// restRevisionRow finds revision {id} of parent. It answers 404
// rest_post_invalid_id for a non-positive id, an absent row or a row that is
// not a revision. When mismatch is true a revision of another parent answers
// 404 rest_revision_parent_id_mismatch; the delete handler checks that later.
func (s *Server) restRevisionRow(w http.ResponseWriter, r *http.Request, parent domain.Post, checkParent bool) (domain.Post, bool) {
	invalid := func() (domain.Post, bool) {
		writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid revision ID.")
		return domain.Post{}, false
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return invalid()
	}
	rev, err := s.restPostByID.ByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return invalid()
		}
		writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not look up the revision.")
		return domain.Post{}, false
	}
	if rev.Type != "revision" {
		return invalid()
	}
	if checkParent && rev.ParentID != parent.ID {
		writeRevisionMismatch(w, parent.ID)
		return domain.Post{}, false
	}
	return rev, true
}

func writeRevisionMismatch(w http.ResponseWriter, parentID int64) {
	writeRESTError(w, http.StatusNotFound, "rest_revision_parent_id_mismatch",
		`The revision does not belong to the specified parent with id of "`+strconv.FormatInt(parentID, 10)+`"`)
}

// writeRESTRevisionServiceError maps a revision-service error.
func writeRESTRevisionServiceError(w http.ResponseWriter, err error, forbiddenCode, forbiddenMsg string) {
	switch {
	case errors.Is(err, content.ErrForbidden):
		writeRESTError(w, http.StatusForbidden, forbiddenCode, forbiddenMsg)
	case errors.Is(err, content.ErrRevisionBrowserUnavailable):
		writeRESTError(w, http.StatusNotImplemented, "rest_not_implemented", "Revision browsing is not configured.")
	case errors.Is(err, domain.ErrNotFound):
		writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid revision ID.")
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
	}
}

const (
	restRevisionReadMsg   = "Sorry, you are not allowed to view revisions of this post."
	restRevisionDeleteMsg = "Sorry, you are not allowed to delete revisions of this post."
)

// restRevisionRead checks that the caller may read the parent's revisions
// (edit_post on the parent, Req 7.2) and returns the principal.
func (s *Server) restRevisionRead(w http.ResponseWriter, r *http.Request, parent domain.Post) (auth.Principal, bool) {
	p, ok := PrincipalFrom(r.Context())
	if !ok || !content.CanEditPostRow(s.registry, p, parent) {
		writeRESTDenied(w, r, "rest_cannot_read", restRevisionReadMsg)
		return auth.Principal{}, false
	}
	return p, true
}

func (s *Server) handleRESTRevisionList(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parent, ok := s.restRevisionParent(w, r, typ)
		if !ok {
			return
		}
		actor, ok := s.restRevisionRead(w, r, parent)
		if !ok {
			return
		}
		ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)
		if !ok {
			return
		}
		q, ok := parseRESTRevisionQuery(w, r, s.restPerPageMax)
		if !ok {
			return
		}
		rows, err := s.restRevisions.ListPosts(r.Context(), actor, parent.ID, false)
		if err != nil {
			writeRESTRevisionServiceError(w, err, "rest_cannot_read", restRevisionReadMsg)
			return
		}
		rows = q.apply(rows)
		total := len(rows)
		page := q.window(rows)
		out := make([]any, 0, len(page))
		for _, row := range page {
			item, err := s.mapRESTRevision(r, parent, row, ctx)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not encode revision.")
				return
			}
			out = append(out, filterRESTFields(r, item))
		}
		w.Header().Set("X-WP-Total", strconv.Itoa(total))
		pages := 0
		switch {
		case total == 0:
		case q.perPage > 0:
			pages = int(math.Ceil(float64(total) / float64(q.perPage)))
		default:
			pages = 1
		}
		w.Header().Set("X-WP-TotalPages", strconv.Itoa(pages))
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

func (s *Server) handleRESTRevisionGet(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parent, ok := s.restRevisionParent(w, r, typ)
		if !ok {
			return
		}
		actor, ok := s.restRevisionRead(w, r, parent)
		if !ok {
			return
		}
		ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)
		if !ok {
			return
		}
		row, ok := s.restRevisionRow(w, r, parent, true)
		if !ok {
			return
		}
		rev, err := s.restRevisions.Get(r.Context(), actor, parent.ID, row.ID)
		if err != nil {
			writeRESTRevisionServiceError(w, err, "rest_cannot_read", restRevisionReadMsg)
			return
		}
		item, err := s.mapRESTRevision(r, parent, rev, ctx)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not encode revision.")
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, filterRESTFields(r, item))
	}
}

func (s *Server) handleRESTRevisionDelete(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		parent, ok := s.restRevisionParent(w, r, typ)
		if !ok {
			return
		}
		actor, hasActor := PrincipalFrom(r.Context())
		if !hasActor || !content.CanDeletePostRow(s.registry, actor, parent) {
			writeRESTDenied(w, r, "rest_cannot_delete", restRevisionDeleteMsg)
			return
		}
		row, ok := s.restRevisionRow(w, r, parent, false)
		if !ok {
			return
		}
		if !content.CanEditPostRow(s.registry, actor, parent) {
			writeRESTDenied(w, r, "rest_cannot_read", restRevisionReadMsg)
			return
		}
		if row.ParentID != parent.ID {
			writeRevisionMismatch(w, parent.ID)
			return
		}
		if !restForceDelete(r) {
			writeRESTError(w, http.StatusNotImplemented, "rest_trash_not_supported", "Revisions do not support trashing. Set 'force=true' to delete.")
			return
		}
		previous, err := s.mapRESTRevision(r, parent, row, restCtxEdit)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_cannot_delete", "The post cannot be deleted.")
			return
		}
		if err := s.restRevisions.Delete(r.Context(), actor, parent.ID, row.ID); err != nil {
			writeRESTRevisionServiceError(w, err, "rest_cannot_delete", restRevisionDeleteMsg)
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, restDeleteEnvelope(filterRESTFields(r, previous)))
	}
}

// mapRESTRevision maps a revision row for ctx and attaches _links.parent,
// WordPress's only link on a revision (Req 9.1).
func (s *Server) mapRESTRevision(r *http.Request, parent, row domain.Post, ctx restCtx) (map[string]any, error) {
	view := s.restMapper.Revision(r.Context(), row, ctx == restCtxEdit)
	b := newRESTLinks()
	b.addEmbeddable("parent", restAbs(r, "/wp-json/wp/v2"+s.restPostRoute(parent.Type)+"/"+strconv.FormatInt(parent.ID, 10)))
	full, err := withEnvelope(view, b.links, nil)
	if err != nil {
		return nil, err
	}
	out := filterRESTContext(schemaRevision, ctx, full)
	out["_links"] = b.links
	return out, nil
}

// restRevisionQuery is the parsed list query (Req 7.3).
type restRevisionQuery struct {
	page, perPage, offset int // perPage 0: not given, return every revision
	hasOffset             bool
	orderBy               string
	asc                   bool
	include, exclude      []int64
	search                string
}

// parseRESTRevisionQuery reads the list parameters. A malformed value answers
// 400 rest_invalid_param; orderby=include without include and
// orderby=relevance without search answer WordPress's own codes. per_page is
// clamped to max, and a non-positive or non-numeric per_page counts as absent.
func parseRESTRevisionQuery(w http.ResponseWriter, r *http.Request, max int) (restRevisionQuery, bool) {
	q := restRevisionQuery{page: 1, orderBy: "date"}
	vals := r.URL.Query()
	bad := func(name string) (restRevisionQuery, bool) {
		writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+name)
		return q, false
	}
	if v := vals.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return bad("page")
		}
		q.page = n
	}
	if v := vals.Get("per_page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return bad("per_page")
		}
		if max > 0 && n > max {
			n = max
		}
		q.perPage = n
	}
	if v := vals.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return bad("offset")
		}
		q.offset, q.hasOffset = n, true
	}
	switch strings.ToLower(vals.Get("order")) {
	case "", "desc":
	case "asc":
		q.asc = true
	default:
		return bad("order")
	}
	if v := vals.Get("orderby"); v != "" {
		switch v {
		case "date", "id", "include", "slug", "title", "relevance":
			q.orderBy = v
		default:
			return bad("orderby")
		}
	}
	var ok bool
	if q.include, ok = restIDList(r, "include"); !ok {
		return bad("include")
	}
	if q.exclude, ok = restIDList(r, "exclude"); !ok {
		return bad("exclude")
	}
	q.search = vals.Get("search")
	if q.orderBy == "include" && len(q.include) == 0 {
		writeRESTError(w, http.StatusBadRequest, "rest_orderby_include_missing_include", "You need to define an include parameter to order by include.")
		return q, false
	}
	if q.orderBy == "relevance" {
		if q.search == "" {
			writeRESTError(w, http.StatusBadRequest, "rest_no_search_term_defined", "You need to define a search term to order by relevance.")
			return q, false
		}
		q.orderBy = "date"
	}
	return q, true
}

// apply filters and orders rows in memory. The base order is date descending
// then id descending; asc reverses it.
func (q restRevisionQuery) apply(rows []domain.Post) []domain.Post {
	set := func(ids []int64) map[int64]bool {
		m := make(map[int64]bool, len(ids))
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	inc, exc := set(q.include), set(q.exclude)
	needle := strings.ToLower(q.search)
	out := make([]domain.Post, 0, len(rows))
	for _, p := range rows {
		if len(inc) > 0 && !inc[p.ID] {
			continue
		}
		if exc[p.ID] {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(p.Title), needle) && !strings.Contains(strings.ToLower(p.Content), needle) {
			continue
		}
		out = append(out, p)
	}
	byDate := func(a, b domain.Post) bool { // a before b, descending
		if !a.Date.Equal(b.Date) {
			return a.Date.After(b.Date)
		}
		return a.ID > b.ID
	}
	pos := map[int64]int{}
	for i, id := range q.include {
		if _, seen := pos[id]; !seen {
			pos[id] = i
		}
	}
	less := func(a, b domain.Post) bool { return byDate(a, b) }
	switch q.orderBy {
	case "id":
		less = func(a, b domain.Post) bool { return a.ID > b.ID }
	case "include":
		less = func(a, b domain.Post) bool { return pos[a.ID] < pos[b.ID] }
	case "slug":
		less = func(a, b domain.Post) bool { return restRevisionStrLess(a.Slug, b.Slug, a, b) }
	case "title":
		less = func(a, b domain.Post) bool { return restRevisionStrLess(a.Title, b.Title, a, b) }
	}
	asc := q.asc // every key sorts descending by default, as in WordPress
	if q.orderBy == "include" {
		asc = false // the include list order is the order; "asc" is not meaningful
	}
	sort.SliceStable(out, func(i, j int) bool {
		if asc {
			return less(out[j], out[i])
		}
		return less(out[i], out[j])
	})
	return out
}

// restRevisionStrLess compares two strings case-insensitively, falling back to
// the date order so equal keys sort deterministically. It reports a before b
// in descending sense (z first), so the caller's direction flag applies.
func restRevisionStrLess(a, b string, pa, pb domain.Post) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la > lb
	}
	if !pa.Date.Equal(pb.Date) {
		return pa.Date.After(pb.Date)
	}
	return pa.ID > pb.ID
}

// window returns the requested page of rows: offset when given, else
// (page-1)*per_page; every row when per_page is absent and no offset is set.
func (q restRevisionQuery) window(rows []domain.Post) []domain.Post {
	start := 0
	switch {
	case q.hasOffset:
		start = q.offset
	case q.perPage > 0:
		start = (q.page - 1) * q.perPage
	}
	if start >= len(rows) {
		return []domain.Post{}
	}
	rows = rows[start:]
	if q.perPage > 0 && len(rows) > q.perPage {
		rows = rows[:q.perPage]
	}
	return rows
}

// schemaRevision is the property table of a revision, with the contexts of
// WordPress's WP_REST_Revisions_Controller (Req 9.1).
var schemaRevision = restSchemaDef{Title: "revision", Props: []restProp{
	{Name: "author", Type: "integer", Description: "The ID for the author of the revision.", Contexts: allRESTContexts},
	{Name: "date", Type: []string{"string", "null"}, Format: "date-time", Description: "The date the revision was published, in the site's timezone.", Contexts: allRESTContexts},
	{Name: "date_gmt", Type: []string{"string", "null"}, Format: "date-time", Description: "The date the revision was published, as GMT.", Contexts: ctxEE},
	{Name: "guid", Type: "object", Description: "GUID for the revision, as it exists in the database.", Contexts: ctxEE},
	{Name: "id", Type: "integer", Description: "Unique identifier for the revision.", Contexts: allRESTContexts},
	{Name: "modified", Type: []string{"string", "null"}, Format: "date-time", Description: "The date the revision was last modified, in the site's timezone.", Contexts: ctxEE},
	{Name: "modified_gmt", Type: []string{"string", "null"}, Format: "date-time", Description: "The date the revision was last modified, as GMT.", Contexts: ctxEE},
	{Name: "parent", Type: "integer", Description: "The ID for the parent of the revision.", Contexts: allRESTContexts},
	{Name: "slug", Type: "string", Description: "An alphanumeric identifier for the revision unique to its type.", Contexts: allRESTContexts},
	{Name: "title", Type: "object", Description: "Title for the revision.", Contexts: allRESTContexts},
	{Name: "content", Type: "object", Description: "Content for the revision.", Contexts: allRESTContexts},
	{Name: "excerpt", Type: "object", Description: "Excerpt for the revision.", Contexts: allRESTContexts},
	{Name: "meta", Type: "object", Description: "Meta fields.", Contexts: ctxEE},
}}

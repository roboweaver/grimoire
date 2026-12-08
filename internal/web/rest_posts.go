package web

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
)

// restWriteDateLayout mirrors content's unexported restDateFormat -- a
// naive, no-timezone ISO-8601 layout matching WordPress's own REST date
// rendering -- for parsing the "date" field on write request bodies (Req
// 6.1). It is redeclared here rather than exported from content because
// internal/web has no other dependency on that constant.
const restWriteDateLayout = "2006-01-02T15:04:05"

// registerRESTPosts registers the GET .../posts, .../pages endpoints (Req
// 2.1, 2.4), the create/update/delete endpoints (Req 6.1-6.4), and 501
// stubs for every write method/route combination Req 6 does not implement
// (POST on a single item, PUT/PATCH/DELETE on the bare collection -- Req
// 7.5's "never silently 404/405 a write planned for later" carries forward
// unchanged for these still-deferred combinations).
func (s *Server) registerRESTPosts(r chi.Router) {
	for _, typ := range []string{"post", "page"} {
		path, single := restPostBase(typ)
		r.Method(http.MethodGet, path, s.handleRESTPostsCollection(typ))
		r.Method(http.MethodGet, single, s.handleRESTPostSingle(typ))
		r.Method(http.MethodPost, path, s.handleRESTPostCreate(typ))
		r.Method(http.MethodPut, single, s.handleRESTPostUpdate(typ))
		r.Method(http.MethodPatch, single, s.handleRESTPostUpdate(typ))
		r.Method(http.MethodDelete, single, s.handleRESTPostDelete(typ))
		for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			r.Method(m, path, restNotImplemented("rest_cannot_edit", "Updating or deleting a "+typ))
		}
		r.Method(http.MethodPost, single, restNotImplemented("rest_cannot_edit", "Updating or deleting a "+typ))
	}
}

// restPostBase returns the collection and single-item route paths for a post
// type ("post" -> "/posts", "page" -> "/pages").
func restPostBase(typ string) (collection, single string) {
	base := "/" + typ + "s"
	return base, base + "/{id}"
}

// handleRESTPostsCollection serves GET .../posts and GET .../pages: a
// paginated, newest-first collection of items of the given type. It lists
// published items unless the status parameter widens it, which needs the
// edit capability (M22, parseRESTStatuses).
func (s *Server) handleRESTPostsCollection(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if slug := q.Get("slug"); slug != "" {
			s.writeRESTPostsBySlug(w, r, typ, slug)
			return
		}

		statuses, st, code, msg := s.parseRESTStatuses(r, typ)
		if code != "" {
			writeRESTError(w, st, code, msg)
			return
		}
		paging := parseRESTPaging(r, s.restPerPageMax)
		orderBy, order := restOrder(r)
		f := domain.AdminPostFilter{
			Types:    []string{typ},
			Statuses: statuses,
			Limit:    paging.PerPage,
			Offset:   paging.Offset,
			Search:   q.Get("search"),
			OrderBy:  orderBy,
			Order:    order,
		}
		hier, err := s.restHierarchy(r, typ)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not list "+typ+"s.")
			return
		}
		var posts []domain.Post
		var total int
		if _, signedIn := PrincipalFrom(r.Context()); !signedIn && f.Search != "" {
			// A protected row is excluded from an anonymous search (Open
			// question 8): matching its body would be an oracle for the text
			// the REST gate withholds. AdminPostFilter cannot express the
			// exclusion, so page the matches here.
			all := f
			all.Limit, all.Offset = 0, 0
			matches, err := s.restPosts.ListForAdmin(r.Context(), all)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not list "+typ+"s.")
				return
			}
			open := matches[:0]
			for _, p := range matches {
				if p.Password == "" {
					open = append(open, p)
				}
			}
			total = len(open)
			lo := min(f.Offset, total)
			hi := total
			if f.Limit > 0 {
				hi = min(lo+f.Limit, total)
			}
			posts = open[lo:hi]
		} else {
			var err error
			posts, err = s.restPosts.ListForAdmin(r.Context(), f)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not list "+typ+"s.")
				return
			}
			total, err = s.restPosts.CountForAdmin(r.Context(), domain.AdminPostFilter{Types: f.Types, Statuses: f.Statuses, Search: f.Search})
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not count "+typ+"s.")
				return
			}
		}

		items := make([]any, 0, len(posts))
		for _, p := range posts {
			item, links, embedded, err := s.mapRESTPost(r, typ, p, hier)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+" #"+strconv.FormatInt(p.ID, 10)+".")
				return
			}
			enveloped, err := withEnvelope(item, links, embedded)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not encode "+typ+" #"+strconv.FormatInt(p.ID, 10)+".")
				return
			}
			items = append(items, enveloped)
		}
		setRESTPaginationHeaders(w, total, paging.PerPage)
		_ = writeRESTResponse(w, r, http.StatusOK, items)
	}
}

// writeRESTPostsBySlug implements the "slug" collection query parameter
// (Req 2.3). AdminPostFilter has no slug field (only Search/OrderBy/Order
// were added for M5, Req 12 storage-ports), so this resolves the request
// through the existing published-only, type-scoped domain.PostRepository.BySlug
// port instead, returning a 0-or-1-item collection exactly like WordPress's
// own slug-filtered collection response.
func (s *Server) writeRESTPostsBySlug(w http.ResponseWriter, r *http.Request, typ, slug string) {
	hier, err := s.restHierarchy(r, typ)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not look up "+typ+" by slug.")
		return
	}
	p, err := s.restBySlug.BySlug(r.Context(), slug, typ)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			setRESTPaginationHeaders(w, 0, s.restPerPageMax)
			_ = writeRESTResponse(w, r, http.StatusOK, []any{})
			return
		}
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not look up "+typ+" by slug.")
		return
	}
	if s.rejectRESTIncorrectPassword(w, r, p) {
		return
	}
	item, links, embedded, err := s.mapRESTPost(r, typ, p, hier)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
		return
	}
	enveloped, err := withEnvelope(item, links, embedded)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not encode "+typ+".")
		return
	}
	setRESTPaginationHeaders(w, 1, s.restPerPageMax)
	_ = writeRESTResponse(w, r, http.StatusOK, []any{enveloped})
}

// handleRESTPostSingle serves GET .../posts/{id} and GET .../pages/{id}
// (Req 2.4). Published items are visible to everyone; draft/pending/private
// items (and a type mismatch, e.g. requesting a page's ID from /posts) are
// visible only to a caller with "edit_posts", returning
// 404 rest_post_invalid_id otherwise (matching real WordPress's own
// information-hiding behavior of never distinguishing "wrong type" from
// "does not exist" for an unprivileged caller).
func (s *Server) handleRESTPostSingle(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		p, err := s.restPostByID.ByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
				return
			}
			writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not look up "+typ+".")
			return
		}
		if p.Type != typ {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		if p.Status != "publish" && !s.canReadUnpublished(r, typ) {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		if s.rejectRESTIncorrectPassword(w, r, p) {
			return
		}
		hier, err := s.restHierarchy(r, typ)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
			return
		}
		item, links, embedded, err := s.mapRESTPost(r, typ, p, hier)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
			return
		}
		enveloped, err := withEnvelope(item, links, embedded)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not encode "+typ+".")
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, enveloped)
	}
}

// canEditPosts reports whether the request's resolved principal (if any) has
// the "edit_posts" capability.
func (s *Server) canEditPosts(r *http.Request) bool {
	p, ok := PrincipalFrom(r.Context())
	return ok && p.Can("edit_posts")
}

// canReadUnpublished reports whether the caller may read non-published items
// of typ: edit_ plus the type's capability suffix for a registered custom
// type, edit_posts otherwise.
func (s *Server) canReadUnpublished(r *http.Request, typ string) bool {
	if pt, ok := s.registry.PostType(typ); ok && typ != "post" && typ != "page" {
		p, has := PrincipalFrom(r.Context())
		return has && p.Can("edit_"+auth.CapabilitySuffix(pt.CapabilityType))
	}
	return s.canEditPosts(r)
}

// restPostRoute returns the REST collection route segment for a post type:
// "/posts", "/pages", or "/"+rest_base for a registered custom type.
func (s *Server) restPostRoute(typ string) string {
	switch typ {
	case "post", "page":
		return "/" + typ + "s"
	}
	if pt, ok := s.registry.PostType(typ); ok && pt.RESTBase != "" {
		return "/" + pt.RESTBase
	}
	return "/" + typ + "s"
}

// restHierarchy loads the node graph once for a hierarchical registered
// custom type; it returns nil for every other type.
func (s *Server) restHierarchy(r *http.Request, typ string) (*content.PageHierarchy, error) {
	if s.customPosts == nil {
		return nil, nil
	}
	pt, ok := s.registry.PostType(typ)
	if !ok || !pt.Hierarchical || typ == "post" || typ == "page" {
		return nil, nil
	}
	return s.customPosts.Hierarchy(r.Context(), typ)
}

// restPostWriteRequest is the JSON body shape POST/PUT/PATCH
// .../posts, .../pages accept (Req 6.1). Fields use WordPress's own
// snake_case REST vocabulary -- deliberately different from the admin API's
// camelCase postWriteRequest -- and there is no categories/tags field:
// term assignment stays admin-API-only (Req 6.1).
//
// Every field is a pointer so parseRESTPostWrite can distinguish "the
// request omitted this field" (nil -- leave the stored value untouched on
// an update) from "the request explicitly set this field to its zero value"
// (non-nil pointer to ""). This is what makes PATCH/PUT a real partial
// update rather than a full-value overwrite (Req 6's WP REST client
// compatibility goal): a sparse {"title":"New"} body must not wipe
// content/excerpt/slug/comment_status or silently demote the post's status.
// The admin API's postWriteRequest intentionally keeps plain (non-pointer)
// string fields instead -- its full-replacement contract is a deliberate,
// reviewer-endorsed design choice (Req 1.8), not a bug shared with REST.
type restPostWriteRequest struct {
	Title         *string `json:"title"`
	Content       *string `json:"content"`
	Excerpt       *string `json:"excerpt"`
	Slug          *string `json:"slug"`
	Status        *string `json:"status"`
	Date          *string `json:"date"`
	CommentStatus *string `json:"comment_status"`
	// Parent is honoured only for a page or a registered custom type; nil leaves the
	// stored parent untouched, 0 makes the item top-level.
	Parent *int64 `json:"parent"`
}

// parseRESTPostWrite validates body per Req 6.1, reusing the admin API's
// status vocabulary and title/date rules (Req 5.1/5.2, validPostStatuses is
// shared with adminapi_posts.go). current, when non-nil, is the post's
// existing stored record and is both the base a PATCH/PUT partial update
// merges onto (only fields the request actually set are overwritten -- see
// restPostWriteRequest's doc comment) and the source of the same
// unchanged-date exception parsePostWrite implements. current is nil only
// for a create, in which case the merge base is a zero domain.Post. typ
// comes from the route closure, not the body, since REST scopes type by URL
// (.../posts vs .../pages) rather than a body field.
func (s *Server) parseRESTPostWrite(body restPostWriteRequest, typ string, current *domain.Post) (domain.Post, string, error) {
	var p domain.Post
	if current != nil {
		p = *current
	}
	p.ID = 0 // caller sets ID explicitly after; never leak it from current here
	p.Type = typ

	if body.Title != nil {
		p.Title = *body.Title
	}
	if body.Content != nil {
		p.Content = *body.Content
	}
	if body.Excerpt != nil {
		p.Excerpt = *body.Excerpt
	}
	if body.Slug != nil {
		p.Slug = *body.Slug
	}
	if body.CommentStatus != nil {
		p.CommentStatus = *body.CommentStatus
	}
	if body.Parent != nil && (typ == "page" || (s.isRegisteredPostType(typ) && typ != "post")) {
		p.ParentID = *body.Parent
	}
	if body.Status != nil {
		p.Status = *body.Status
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	valid := validPostStatuses
	if current != nil {
		valid = validUpdateStatuses // updates may also move a row into the trash (M22)
	}
	if !valid[p.Status] {
		return domain.Post{}, "rest_invalid_param", errors.New("invalid status")
	}
	if p.Title == "" && p.Status != "draft" && p.Status != "trash" {
		return domain.Post{}, "rest_invalid_param", errors.New("title is required unless status is draft")
	}
	if body.Date != nil {
		if *body.Date == "" {
			p.Date = time.Time{}
		} else {
			d, err := time.Parse(restWriteDateLayout, *body.Date)
			if err != nil {
				return domain.Post{}, "rest_invalid_param", errors.New("invalid date")
			}
			p.Date = d
		}
	}
	if p.Status == "future" {
		// Same Req 5.2 exception the admin API applies: resubmitting (or,
		// for a PATCH, simply not touching) an ALREADY-future post's own
		// currently-stored date is allowed through even though that date is
		// no longer in the future. This exemption must never apply to a
		// post that is only NOW transitioning into "future" — otherwise a
		// draft/published post with a past date could flip to "future"
		// with no future date required, simply by omitting date (REST) or
		// resubmitting the stored date (admin), defeating the guarantee
		// this check exists to enforce. Omitting the date entirely on a
		// create (current == nil, p.Date left zero) never qualifies as
		// "unchanged", so a future-status post always needs an explicit
		// future date there.
		unchanged := current != nil && current.Status == "future" && !current.Date.IsZero() && current.Date.Equal(p.Date)
		if !unchanged && !p.Date.After(time.Now()) {
			return domain.Post{}, "rest_invalid_param", errors.New("future status requires a date in the future")
		}
	}
	return p, "", nil
}

// handleRESTPostCreate handles POST .../posts, .../pages (Req 6.1). Auth
// follows the same pattern as comment writes (Req 7.4/8.7): an Application
// Password skips the CSRF check entirely; a session-cookie-authenticated
// request enforces the M4 X-CSRF-Token contract.
func (s *Server) handleRESTPostCreate(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		principal, _ := PrincipalFrom(r.Context())
		var body restPostWriteRequest
		raw, err := io.ReadAll(r.Body)
		if err == nil {
			err = json.Unmarshal(raw, &body)
		}
		if err != nil {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid request body.")
			return
		}
		terms, ok := s.restTermAssignments(w, r, principal, typ, raw, "rest_cannot_create", "Sorry, you are not allowed to create "+typ+"s as this user.")
		if !ok {
			return
		}
		p, code, err := s.parseRESTPostWrite(body, typ, nil)
		if err != nil {
			writeRESTError(w, http.StatusBadRequest, code, err.Error())
			return
		}
		id, err := s.postWrite.Create(r.Context(), principal, p)
		if err != nil {
			if errors.Is(err, content.ErrForbidden) {
				writeRESTError(w, http.StatusForbidden, "rest_cannot_create", "Sorry, you are not allowed to create "+typ+"s as this user.")
				return
			}
			// A title that sanitizes to empty maps onto the same missing-title
			// 400 parseRESTPostWrite already returns (status 400,
			// "rest_invalid_param"), not a 500 (Req 4.2/4.4).
			if errors.Is(err, content.ErrTitleEmpty) {
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "title is required unless status is draft")
				return
			}
			if errors.Is(err, content.ErrSlugInvalid) {
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "slug is invalid")
				return
			}
			if errors.Is(err, content.ErrPostParentInvalid) || errors.Is(err, content.ErrPostParentCycle) {
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "parent is invalid")
				return
			}
			writeRESTError(w, http.StatusInternalServerError, "rest_create_failed", "Could not create "+typ+".")
			return
		}
		if !s.applyRESTTerms(w, r, principal, typ, id, terms) {
			return
		}
		s.writeRESTPostResult(w, r, typ, id, http.StatusCreated)
	}
}

// handleRESTPostUpdate handles PUT/PATCH .../posts/{id}, .../pages/{id}
// (Req 6.2/6.4/6.5/6.8). Existence and type are checked before
// authorization -- a deliberate REST/admin-API asymmetry documented at Req
// 6.8 -- and an optional If-Unmodified-Since header supplies the
// optimistic-concurrency check (Req 6.4); omitting it is last-write-wins
// (Req 6.5). A present-but-unparseable header is treated the same as an
// absent one rather than rejected, since Req 6.5 frames the header as
// strictly optional. Auth follows the same CSRF pattern as create/comment
// writes (Req 7.4/8.7).
func (s *Server) handleRESTPostUpdate(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		principal, _ := PrincipalFrom(r.Context())
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		current, err := s.restPostByID.ByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
				return
			}
			writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not look up "+typ+".")
			return
		}
		if current.Type != typ {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		var body restPostWriteRequest
		raw, err := io.ReadAll(r.Body)
		if err == nil {
			err = json.Unmarshal(raw, &body)
		}
		if err != nil {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid request body.")
			return
		}
		terms, ok := s.restTermAssignments(w, r, principal, typ, raw, "rest_cannot_edit", "Sorry, you are not allowed to update this "+typ+".")
		if !ok {
			return
		}
		p, code, err := s.parseRESTPostWrite(body, typ, &current)
		if err != nil {
			writeRESTError(w, http.StatusBadRequest, code, err.Error())
			return
		}
		p.ID = id
		var expectedModified time.Time
		if h := r.Header.Get("If-Unmodified-Since"); h != "" {
			if t, err := http.ParseTime(h); err == nil {
				expectedModified = t
			}
		}
		if err := s.postWrite.Update(r.Context(), principal, p, expectedModified); err != nil {
			var conflict *content.ConflictError
			switch {
			case errors.Is(err, content.ErrForbidden):
				writeRESTError(w, http.StatusForbidden, "rest_cannot_edit", "Sorry, you are not allowed to update this "+typ+".")
			case errors.As(err, &conflict):
				writeRESTError(w, http.StatusConflict, "rest_conflict", "The "+typ+" has been modified since it was last read.")
			case errors.Is(err, content.ErrTitleEmpty):
				// A title that sanitizes to empty maps onto the same
				// missing-title 400 parseRESTPostWrite already returns (status
				// 400, "rest_invalid_param"), not a 500 (Req 4.2/4.4).
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "title is required unless status is draft")
			case errors.Is(err, content.ErrSlugInvalid):
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "slug is invalid")
			case errors.Is(err, content.ErrPostParentInvalid), errors.Is(err, content.ErrPostParentCycle):
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "parent is invalid")
			default:
				writeRESTError(w, http.StatusInternalServerError, "rest_update_failed", "Could not update "+typ+".")
			}
			return
		}
		if !s.applyRESTTerms(w, r, principal, typ, id, terms) {
			return
		}
		s.writeRESTPostResult(w, r, typ, id, http.StatusOK)
	}
}

// handleRESTPostDelete handles DELETE .../posts/{id}, .../pages/{id} (Req
// 6.3/6.8). Existence and type are checked before authorization, same as
// update. Without ?force=true the row is trashed (M22) and the post object is
// answered; with force the row is deleted and, unlike the admin API's 204, WP
// REST parity requires 200 with the deleted item echoed back in "previous"
// (Req 6.3). A forbidden delete answers rest_cannot_delete.
// Auth follows the same CSRF pattern as create/update (Req 7.4/8.7).
func (s *Server) handleRESTPostDelete(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		principal, _ := PrincipalFrom(r.Context())
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		current, err := s.restPostByID.ByID(r.Context(), id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
				return
			}
			writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not look up "+typ+".")
			return
		}
		if current.Type != typ {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid "+typ+" ID.")
			return
		}
		hier, err := s.restHierarchy(r, typ)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
			return
		}
		item, links, embedded, err := s.mapRESTPost(r, typ, current, hier)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
			return
		}
		previous, err := withEnvelope(item, links, embedded)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not encode "+typ+".")
			return
		}
		if restForceDelete(r) {
			if err := s.postWrite.Delete(r.Context(), principal, domain.Post{ID: id}); err != nil {
				s.writeRESTDeleteError(w, typ, err)
				return
			}
			_ = writeRESTResponse(w, r, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
			return
		}
		if s.postTrash == nil {
			s.writeRESTDeleteError(w, typ, content.ErrTrashUnsupported)
			return
		}
		if err := s.postTrash.Trash(r.Context(), principal, id); err != nil {
			s.writeRESTDeleteError(w, typ, err)
			return
		}
		s.writeRESTPostResult(w, r, typ, id, http.StatusOK)
	}
}

// writeRESTDeleteError maps a Delete or Trash error to its REST response.
// content.ErrForbidden is checked first so a forbidden actor never learns
// whether the row is already trashed or trash is disabled.
func (s *Server) writeRESTDeleteError(w http.ResponseWriter, typ string, err error) {
	switch {
	case errors.Is(err, content.ErrForbidden):
		writeRESTError(w, http.StatusForbidden, "rest_cannot_delete", "Sorry, you are not allowed to delete this "+typ+".")
	case errors.Is(err, content.ErrTrashUnsupported):
		writeRESTError(w, http.StatusNotImplemented, "rest_trash_not_supported", "The post does not support trashing. Set 'force=true' to delete.")
	case errors.Is(err, domain.ErrAlreadyTrashed):
		writeRESTError(w, http.StatusGone, "rest_already_trashed", "The post has already been deleted.")
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_delete_failed", "Could not delete "+typ+".")
	}
}

// postTrashWriter is the trash surface of the post write service
// (*content.PostWriteService satisfies it). It is separate from
// postAdminWriter so existing fakes of that interface keep compiling.
type postTrashWriter interface {
	Trash(ctx context.Context, actor auth.Principal, id int64) error
	Restore(ctx context.Context, actor auth.Principal, id int64, status string) error
	TrashEnabled() bool
}

// WithPostTrash sets the trash service used by a non-force REST DELETE. With
// none set, a non-force DELETE answers 501 rest_trash_not_supported and
// deletes nothing.
func (s *Server) WithPostTrash(w postTrashWriter) *Server {
	s.postTrash = w
	return s
}

// validUpdateStatuses is validPostStatuses plus "trash"; only PUT/PATCH use it.
var validUpdateStatuses = map[string]bool{
	"draft": true, "pending": true, "publish": true, "private": true, "future": true, "trash": true,
}

// restLiveStatuses is what status=any expands to.
var restLiveStatuses = []string{"publish", "future", "draft", "pending", "private"}

// parseRESTStatuses reads the collection's status query parameter. It returns
// the statuses to list, or a non-empty code with the HTTP status and message
// of the error to answer.
func (s *Server) parseRESTStatuses(r *http.Request, typ string) (statuses []string, httpStatus int, code, msg string) {
	raw := r.URL.Query().Get("status")
	if raw == "" || raw == "publish" {
		return []string{"publish"}, 0, "", ""
	}
	seen := map[string]bool{}
	add := func(v string) {
		if !seen[v] {
			seen[v] = true
			statuses = append(statuses, v)
		}
	}
	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		switch {
		case tok == "":
		case tok == "any":
			for _, v := range restLiveStatuses {
				add(v)
			}
		case validUpdateStatuses[tok]:
			add(tok)
		default:
			return nil, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): status"
		}
	}
	if len(statuses) == 0 {
		return []string{"publish"}, 0, "", ""
	}
	if !s.canReadUnpublished(r, typ) && !(len(statuses) == 1 && statuses[0] == "publish") {
		return nil, http.StatusForbidden, "rest_forbidden_status", "Status is forbidden."
	}
	return statuses, 0, "", ""
}

// writeRESTPostResult fetches the just-written post/page by id and writes
// the create/update success response (Req 6.1/6.2), reusing the same
// mapRESTPost/withEnvelope pipeline GET responses use.
func (s *Server) writeRESTPostResult(w http.ResponseWriter, r *http.Request, typ string, id int64, status int) {
	p, err := s.restPostByID.ByID(r.Context(), id)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not look up "+typ+" after write.")
		return
	}
	hier, err := s.restHierarchy(r, typ)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
		return
	}
	item, links, embedded, err := s.mapRESTPost(r, typ, p, hier)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not map "+typ+".")
		return
	}
	enveloped, err := withEnvelope(item, links, embedded)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_list_failed", "Could not encode "+typ+".")
		return
	}
	_ = writeRESTResponse(w, r, status, enveloped)
}

// restPasswordResult is the outcome of restProtectedAccess.
type restPasswordResult int

const (
	// restPasswordNone: the row is unprotected, or no password was supplied.
	restPasswordNone restPasswordResult = iota
	// restPasswordGranted: the caller may read the body.
	restPasswordGranted
	// restPasswordIncorrect: a password was supplied and does not match.
	restPasswordIncorrect
)

// restProtectedAccess marks r's context when the caller may read p's body, and
// reports a wrong password. It returns the (possibly marked) request. Rules,
// in order: a principal who can edit the row reads it in every context (Open
// question 11); otherwise a "password" query value equal to p.Password under a
// constant-time comparison reveals it; a non-empty value that differs is
// incorrect.
func (s *Server) restProtectedAccess(r *http.Request, p domain.Post) (*http.Request, restPasswordResult) {
	if p.Password == "" {
		return r, restPasswordNone
	}
	if principal, ok := PrincipalFrom(r.Context()); ok && content.CanEditPostRow(s.registry, principal, p) {
		return r.WithContext(content.RevealProtected(r.Context())), restPasswordGranted
	}
	given := r.URL.Query().Get("password")
	if given == "" {
		return r, restPasswordNone
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(p.Password)) == 1 {
		return r.WithContext(content.RevealProtected(r.Context())), restPasswordGranted
	}
	return r, restPasswordIncorrect
}

// rejectRESTIncorrectPassword answers 403 rest_post_incorrect_password when the
// caller supplied a wrong password for the protected row p, and reports
// whether it wrote the response. Item handlers call it before mapping.
func (s *Server) rejectRESTIncorrectPassword(w http.ResponseWriter, r *http.Request, p domain.Post) bool {
	if _, res := s.restProtectedAccess(r, p); res == restPasswordIncorrect {
		writeRESTError(w, http.StatusForbidden, "rest_post_incorrect_password", "Incorrect post password.")
		return true
	}
	return false
}

// mapRESTPost maps a domain.Post through content.RESTMapper.Post/Page and
// builds its _links (+ _embedded, on ?_embed), applying restAbs to every
// relative link/URL the mapper produced (Req 6.6).
func (s *Server) mapRESTPost(r *http.Request, typ string, p domain.Post, hier *content.PageHierarchy) (any, restLinks, map[string]any, error) {
	// The REST gate (M26): the mapper blanks a protected row's body and
	// excerpt unless this marks the request's context.
	mr, _ := s.restProtectedAccess(r, p)
	base := "/wp-json/wp/v2" + s.restPostRoute(typ)
	b := newRESTLinks()
	b.add("self", restAbs(r, base+"/"+strconv.FormatInt(p.ID, 10)))
	b.add("collection", restAbs(r, base))

	var item any
	switch typ {
	case "page":
		mapped, err := s.restMapper.Page(mr.Context(), p)
		if err != nil {
			return nil, nil, nil, err
		}
		mapped.Link = restAbs(r, mapped.Link)
		mapped.GUID.Rendered = restAbs(r, mapped.GUID.Rendered)
		item = mapped
	case "post":
		mapped, err := s.restMapper.Post(mr.Context(), p)
		if err != nil {
			return nil, nil, nil, err
		}
		mapped.Link = restAbs(r, mapped.Link)
		mapped.GUID.Rendered = restAbs(r, mapped.GUID.Rendered)
		item = mapped
	default:
		pt, ok := s.registry.PostType(typ)
		if !ok {
			mapped, err := s.restMapper.Post(mr.Context(), p)
			if err != nil {
				return nil, nil, nil, err
			}
			mapped.Link = restAbs(r, mapped.Link)
			mapped.GUID.Rendered = restAbs(r, mapped.GUID.Rendered)
			item = mapped
			break
		}
		ancestry := []string{p.Slug}
		if hier != nil {
			if a := hier.Ancestry(p.ID); a != nil {
				ancestry = a
			}
		}
		mapped, err := s.restMapper.CustomPost(mr.Context(), p, pt, ancestry)
		if err != nil {
			return nil, nil, nil, err
		}
		mapped.Link = restAbs(r, mapped.Link)
		mapped.GUID.Rendered = restAbs(r, mapped.GUID.Rendered)
		item = mapped
	}

	embed := embedRequested(r)
	author, embeddedAuthor, err := s.authorEmbed(r, p.Author, embed)
	if err != nil {
		return nil, nil, nil, err
	}
	b.addEmbeddable("author", restAbs(r, "/wp-json/wp/v2/users/"+strconv.FormatInt(p.Author, 10)))
	embedded := map[string]any{}
	if embed && author != nil {
		embedded["author"] = []any{embeddedAuthor}
	}

	b.add("replies", restAbs(r, "/wp-json/wp/v2/comments?post="+strconv.FormatInt(p.ID, 10)))
	b.add("wp:attachment", restAbs(r, "/wp-json/wp/v2/media?parent="+strconv.FormatInt(p.ID, 10)))

	if featured := restCommonFeaturedMedia(item); featured != 0 {
		mediaHref := restAbs(r, "/wp-json/wp/v2/media/"+strconv.FormatInt(featured, 10))
		b.addEmbeddable("wp:featuredmedia", mediaHref)
		if embed {
			media, err := s.restMedia.ByID(r.Context(), featured)
			if err == nil {
				mediaItem, err := s.restMapper.Media(r.Context(), media)
				if err == nil {
					mediaItem.Link = restAbs(r, mediaItem.Link)
					mediaItem.SourceURL = restAbs(r, mediaItem.SourceURL)
					embedded["wp:featuredmedia"] = []any{mediaItem}
				}
			}
		}
	}

	if len(embedded) == 0 {
		return item, b.links, nil, nil
	}
	return item, b.links, embedded, nil
}

// restCommonFeaturedMedia extracts the featured_media field from whichever
// concrete REST view-model type item holds (RESTPost or RESTPage), so
// mapRESTPost can stay type-generic.
func restCommonFeaturedMedia(item any) int64 {
	switch v := item.(type) {
	case content.RESTPost:
		return v.FeaturedMedia
	case content.RESTPage:
		return v.FeaturedMedia
	case content.RESTCustomPost:
		return v.FeaturedMedia
	}
	return 0
}

// authorEmbed resolves a post/media author for the _links.author entry and,
// when embed is true, its embeddable view-context representation for
// _embedded.author.
func (s *Server) authorEmbed(r *http.Request, authorID int64, embed bool) (*domain.User, any, error) {
	if !embed || authorID == 0 {
		return nil, nil, nil
	}
	u, err := s.restUsers.ByID(r.Context(), authorID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	view, err := s.restMapper.User(r.Context(), u, content.RESTContextView)
	if err != nil {
		return nil, nil, err
	}
	return &u, view, nil
}

// restTermChecker is the optional pre-write guard of the post-terms service
// (content.PostTermsWriteService.CheckAssignable), asserted on
// s.postTermsWrite so the admin writer interface stays unchanged.
type restTermChecker interface {
	CheckAssignable(ctx context.Context, actor auth.Principal, typ, taxonomy string, termIDs []int64) error
}

// restTermAssignment is one taxonomy's requested term set.
type restTermAssignment struct {
	taxonomy string
	ids      []int64
}

// parseRESTTermIDs decodes a rest_base value as an array of positive integers.
// null, non-arrays, non-integers and non-positive ids are all rejected.
func parseRESTTermIDs(raw json.RawMessage) ([]int64, bool) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, false
	}
	var ids []int64
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, false
	}
	if ids == nil {
		ids = []int64{}
	}
	for _, id := range ids {
		if id <= 0 {
			return nil, false
		}
	}
	return ids, true
}

// restTermAssignments reads the rest_base keys of a registered custom type's
// attached taxonomies from the raw body and validates them before any write
// (Req 12.1-12.3, 12.5). Capability is checked first so a caller lacking it
// gets 403 whatever the value. On failure it writes the response and returns
// ok=false. Built-in types and unregistered keys yield no assignments.
func (s *Server) restTermAssignments(w http.ResponseWriter, r *http.Request, actor auth.Principal, typ string, raw []byte, forbiddenCode, forbiddenMsg string) ([]restTermAssignment, bool) {
	if s.registry == nil || typ == "post" || typ == "page" {
		return nil, true
	}
	pt, registered := s.registry.PostType(typ)
	checker, hasChecker := s.postTermsWrite.(restTermChecker)
	if !registered || !hasChecker {
		return nil, true
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, true
	}
	var out []restTermAssignment
	for _, taxonomy := range pt.Taxonomies {
		base, ok := s.registry.TaxonomyRESTBase(taxonomy)
		if !ok {
			continue
		}
		val, present := fields[base]
		if !present {
			continue
		}
		ids, valid := parseRESTTermIDs(val)
		if !valid {
			// Capability first, so the caller learns nothing about values.
			if err := checker.CheckAssignable(r.Context(), actor, typ, taxonomy, nil); err != nil {
				s.writeRESTTermError(w, typ, err, forbiddenCode, forbiddenMsg)
				return nil, false
			}
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", base+" must be an array of positive term ids")
			return nil, false
		}
		if err := checker.CheckAssignable(r.Context(), actor, typ, taxonomy, ids); err != nil {
			s.writeRESTTermError(w, typ, err, forbiddenCode, forbiddenMsg)
			return nil, false
		}
		out = append(out, restTermAssignment{taxonomy: taxonomy, ids: ids})
	}
	return out, true
}

// writeRESTTermError maps a CheckAssignable/SetPostTerms failure.
func (s *Server) writeRESTTermError(w http.ResponseWriter, typ string, err error, forbiddenCode, forbiddenMsg string) {
	switch {
	case errors.Is(err, content.ErrForbidden):
		writeRESTError(w, http.StatusForbidden, forbiddenCode, forbiddenMsg)
	case errors.Is(err, content.ErrTaxonomyNotAttached), errors.Is(err, content.ErrTermInvalid):
		writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "term ids are invalid for this taxonomy")
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_term_assign_failed", "Could not assign terms to "+typ+".")
	}
}

// applyRESTTerms assigns the validated sets after the post write succeeded. A
// failure here is a 500: the ids were already validated, so it is not the
// caller's fault (design D10).
func (s *Server) applyRESTTerms(w http.ResponseWriter, r *http.Request, actor auth.Principal, typ string, postID int64, terms []restTermAssignment) bool {
	for _, t := range terms {
		if err := s.postTermsWrite.SetPostTerms(r.Context(), actor, postID, t.taxonomy, t.ids); err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_term_assign_failed", "Could not assign terms to "+typ+".")
			return false
		}
	}
	return true
}

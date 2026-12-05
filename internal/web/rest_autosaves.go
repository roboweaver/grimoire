package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
)

// restAutosaveService is the autosave service the REST routes use.
// *content.AutosaveService satisfies it.
type restAutosaveService interface {
	Save(ctx context.Context, actor auth.Principal, parentID int64, fields content.AutosaveFields) (domain.Post, error)
	AutosavesOf(ctx context.Context, actor auth.Principal, parentID int64) ([]domain.Post, error)
}

const (
	restAutosaveReadMsg = "Sorry, you are not allowed to view autosaves of this post."
	restAutosaveEditMsg = "Sorry, you are not allowed to edit this post."
)

// registerRESTAutosaves mounts GET and POST /{base}/{id}/autosaves and
// GET /{base}/{parent}/autosaves/{aid} when the autosave service is wired.
// PUT, PATCH and DELETE answer 501 like the other write-shaped routes.
func (s *Server) registerRESTAutosaves(r chi.Router) {
	if s.restAutosaves == nil {
		return
	}
	for _, b := range s.restRevisionBases() {
		typ, base := b[0], b[1]
		coll := base + "/{id}/autosaves"
		item := base + "/{parent}/autosaves/{aid}"
		r.Method(http.MethodGet, coll, s.handleRESTAutosaveList(typ))
		r.Method(http.MethodPost, coll, s.handleRESTAutosaveCreate(typ))
		r.Method(http.MethodGet, item, s.handleRESTAutosaveGet(typ))
		for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			r.Method(m, coll, restNotImplemented("rest_cannot_edit", "Writing an autosave"))
			r.Method(m, item, restNotImplemented("rest_cannot_edit", "Writing an autosave"))
		}
	}
}

// addRESTAutosaveRoutes adds the index entries of the autosave routes.
func (s *Server) addRESTAutosaveRoutes(routes map[string]restRouteEntry) {
	if s.restAutosaves == nil {
		return
	}
	for _, b := range s.restRevisionBases() {
		base := "/wp/v2" + b[1]
		routes[base+`/(?P<id>[\d]+)/autosaves`] = restRouteEntry{Methods: []string{http.MethodGet, http.MethodPost}}
		routes[base+`/(?P<parent>[\d]+)/autosaves/(?P<id>[\d]+)`] = restRouteEntry{Methods: []string{http.MethodGet}}
	}
}

// restAutosaveRead resolves the parent from the chi parameter param and checks
// that the caller may read its autosaves (edit_post, Req 10.2).
func (s *Server) restAutosaveRead(w http.ResponseWriter, r *http.Request, typ, param string) (domain.Post, auth.Principal, bool) {
	parent, ok := s.restParentByParam(w, r, typ, param)
	if !ok {
		return domain.Post{}, auth.Principal{}, false
	}
	actor, ok := PrincipalFrom(r.Context())
	if !ok || !content.CanEditPostRow(s.registry, actor, parent) {
		writeRESTDenied(w, r, "rest_cannot_read", restAutosaveReadMsg)
		return domain.Post{}, auth.Principal{}, false
	}
	return parent, actor, true
}

func (s *Server) writeRESTAutosaveServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, content.ErrRevisionBrowserUnavailable):
		writeRESTError(w, http.StatusNotImplemented, "rest_not_implemented", "Autosave browsing is not configured.")
	case errors.Is(err, domain.ErrNotFound):
		writeRESTDenied(w, r, "rest_cannot_edit", restAutosaveEditMsg)
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_autosave_failed", "Saving the autosave failed.")
	}
}

func (s *Server) handleRESTAutosaveList(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parent, actor, ok := s.restAutosaveRead(w, r, typ, "id")
		if !ok {
			return
		}
		ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)
		if !ok {
			return
		}
		rows, err := s.restAutosaves.AutosavesOf(r.Context(), actor, parent.ID)
		if err != nil {
			s.writeRESTAutosaveServiceError(w, r, err)
			return
		}
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			item, err := s.mapRESTRevision(r, parent, row, ctx)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not encode autosave.")
				return
			}
			out = append(out, filterRESTFields(r, item))
		}
		_ = writeRESTResponse(w, r, http.StatusOK, out)
	}
}

func (s *Server) handleRESTAutosaveGet(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if id, err := strconv.ParseInt(chi.URLParam(r, "parent"), 10, 64); err != nil || id <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid post parent ID.")
			return
		}
		parent, actor, ok := s.restAutosaveRead(w, r, typ, "parent")
		if !ok {
			return
		}
		ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)
		if !ok {
			return
		}
		aid, err := strconv.ParseInt(chi.URLParam(r, "aid"), 10, 64)
		if err != nil || aid <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_no_autosave", "There is no autosave revision for this post.")
			return
		}
		rows, err := s.restAutosaves.AutosavesOf(r.Context(), actor, parent.ID)
		if err != nil {
			s.writeRESTAutosaveServiceError(w, r, err)
			return
		}
		for _, row := range rows {
			if row.ID != aid {
				continue
			}
			item, err := s.mapRESTRevision(r, parent, row, ctx)
			if err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_post_invalid_id", "Could not encode autosave.")
				return
			}
			_ = writeRESTResponse(w, r, http.StatusOK, filterRESTFields(r, item))
			return
		}
		writeRESTError(w, http.StatusNotFound, "rest_post_no_autosave", "There is no autosave revision for this post.")
	}
}

func (s *Server) handleRESTAutosaveCreate(typ string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isAppPasswordAuth(r.Context()) {
			if _, hasSession := sessionFrom(r.Context()); hasSession {
				if !s.requireSessionCSRFREST(w, r) {
					return
				}
			}
		}
		if id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64); err != nil || id <= 0 {
			writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid item ID.")
			return
		}
		parent, ok := s.restParentByParam(w, r, typ, "id")
		if !ok {
			return
		}
		actor, hasActor := PrincipalFrom(r.Context())
		if !hasActor || !content.CanEditPostRow(s.registry, actor, parent) {
			writeRESTDenied(w, r, "rest_cannot_edit", restAutosaveEditMsg)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Malformed request body.")
			return
		}
		var body map[string]json.RawMessage
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Malformed request body.")
				return
			}
		}
		// Fields the body omits keep the caller's existing autosave value, or
		// the parent's current value when the caller has no autosave yet.
		fields := content.AutosaveFields{Title: parent.Title, Content: parent.Content, Excerpt: parent.Excerpt}
		existing, err := s.restAutosaves.AutosavesOf(r.Context(), actor, parent.ID)
		if err != nil {
			s.writeRESTAutosaveServiceError(w, r, err)
			return
		}
		for _, row := range existing {
			if row.Author == actor.UserID {
				fields = content.AutosaveFields{Title: row.Title, Content: row.Content, Excerpt: row.Excerpt}
				break
			}
		}
		var bad []string
		for _, f := range []struct {
			name string
			dst  *string
		}{{"title", &fields.Title}, {"content", &fields.Content}, {"excerpt", &fields.Excerpt}} {
			v, present := body[f.name]
			if !present {
				continue
			}
			str, ok := restAutosaveText(v)
			if !ok {
				bad = append(bad, f.name)
				continue
			}
			*f.dst = str
		}
		if len(bad) > 0 {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+strings.Join(bad, ", "))
			return
		}
		saved, err := s.restAutosaves.Save(r.Context(), actor, parent.ID, fields)
		if err != nil {
			s.writeRESTAutosaveServiceError(w, r, err)
			return
		}
		row, err := s.restPostByID.ByID(r.Context(), saved.ID)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_autosave_failed", "Saving the autosave failed.")
			return
		}
		item, err := s.mapRESTRevision(r, parent, row, restCtxEdit)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_autosave_failed", "Saving the autosave failed.")
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, filterRESTFields(r, item))
	}
}

// restAutosaveText reads a title, content or excerpt value: a JSON string, or
// an object whose "raw" member is a string.
func restAutosaveText(v json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s, true
	}
	var obj struct {
		Raw *string `json:"raw"`
	}
	if err := json.Unmarshal(v, &obj); err == nil && obj.Raw != nil {
		return *obj.Raw, true
	}
	return "", false
}

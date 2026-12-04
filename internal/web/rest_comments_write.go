package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// registerRESTCommentWrites routes POST, PUT, PATCH and DELETE
// /comments/{id} (M25 Req 1, 4). It is called from registerRESTComments only
// when the comment service has the edit port; without it the 501 stubs stay.
func (s *Server) registerRESTCommentWrites(r chi.Router) {
	update := s.handleRESTCommentUpdate()
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		r.Method(m, "/comments/{id}", update)
	}
	r.Method(http.MethodDelete, "/comments/{id}", s.handleRESTCommentDelete())
}

// restCommentWriteFields lists the body keys that are validated, in the
// schema order WordPress reports them in a rest_invalid_param message.
var restCommentWriteFields = []string{
	"author", "author_email", "author_ip", "author_name", "author_url", "author_user_agent",
	"content", "date", "date_gmt", "parent", "post", "status", "type",
}

// restCommentWrite is a validated update body.
type restCommentWrite struct {
	patch      content.CommentPatch
	hasFields  bool    // a field other than status, type or an ignored key was supplied
	author     *int64  // requested author, before the comparison with the stored user
	post       *int64  // requested post
	status     *string // requested status
	commentTyp *string // requested type
}

// restSanitizeTextField mirrors sanitize_text_field: tags stripped, runs of
// whitespace collapsed, ends trimmed.
func restSanitizeTextField(v string) string {
	var b strings.Builder
	inTag := false
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '<':
			inTag = true
		case v[i] == '>' && inTag:
			inTag = false
		case !inTag:
			b.WriteByte(v[i])
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// parseRESTCommentWrite decodes and validates a body. ok is false when the
// response was written. Every field is validated before any write (Req 3.4).
func parseRESTCommentWrite(w http.ResponseWriter, r *http.Request) (restCommentWrite, bool) {
	var out restCommentWrite
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Malformed request body.")
		return out, false
	}
	fields := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &fields); err != nil {
			writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Malformed request body.")
			return out, false
		}
	}
	str := func(name string) (string, bool) {
		var v string
		return v, json.Unmarshal(fields[name], &v) == nil && !bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null"))
	}
	integer := func(name string) (int64, bool) {
		dec := json.NewDecoder(bytes.NewReader(fields[name]))
		dec.UseNumber()
		var v any
		if dec.Decode(&v) != nil {
			return 0, false
		}
		n, ok := v.(json.Number)
		if !ok {
			return 0, false
		}
		i, err := strconv.ParseInt(n.String(), 10, 64)
		return i, err == nil && i >= 0
	}
	date := func(name string) (time.Time, bool) {
		v, ok := str(name)
		if !ok {
			return time.Time{}, false
		}
		t, err := time.Parse(restWriteDateLayout, v)
		return t, err == nil
	}

	var bad []string
	for _, name := range restCommentWriteFields {
		if _, present := fields[name]; !present {
			continue
		}
		ok := true
		switch name {
		case "author":
			var v int64
			if v, ok = integer(name); ok {
				out.author = &v
			}
		case "author_email":
			var v string
			if v, ok = str(name); ok {
				if v != "" {
					a, perr := mail.ParseAddress(v)
					ok = perr == nil && a.Address == v
				}
				if ok {
					out.patch.AuthorEmail = &v
					out.hasFields = true
				}
			}
		case "author_ip":
			var v string
			if v, ok = str(name); ok {
				ok = v == "" || net.ParseIP(v) != nil
				if ok {
					out.patch.AuthorIP = &v
					out.hasFields = true
				}
			}
		case "author_name":
			var v string
			if v, ok = str(name); ok {
				v = restSanitizeTextField(v)
				out.patch.Author = &v
				out.hasFields = true
			}
		case "author_url":
			var v string
			if v, ok = str(name); ok {
				if v != "" {
					u, perr := url.Parse(v)
					ok = perr == nil && u.Scheme != "" && u.Host != ""
				}
				if ok {
					out.patch.AuthorURL = &v
					out.hasFields = true
				}
			}
		case "author_user_agent":
			var v string
			if v, ok = str(name); ok {
				v = restSanitizeTextField(v)
				out.patch.Agent = &v
				out.hasFields = true
			}
		case "content":
			ok = false
			if v, isStr := str(name); isStr {
				out.patch.Content, out.hasFields, ok = &v, true, true
			} else {
				var obj struct {
					Raw *string `json:"raw"`
				}
				if json.Unmarshal(fields[name], &obj) == nil && !bytes.HasPrefix(bytes.TrimSpace(fields[name]), []byte("null")) {
					ok = true
					if obj.Raw != nil {
						out.patch.Content, out.hasFields = obj.Raw, true
					}
				}
			}
		case "date", "date_gmt":
			var t time.Time
			// date is visited before date_gmt, so it wins when both are given.
			if t, ok = date(name); ok && (name == "date" || out.patch.Date == nil) {
				out.patch.Date, out.hasFields = &t, true
			}
		case "parent":
			var v int64
			if v, ok = integer(name); ok {
				out.patch.Parent, out.hasFields = &v, true
			}
		case "post":
			var v int64
			if v, ok = integer(name); ok {
				out.post = &v
			}
		case "status":
			var v string
			if v, ok = str(name); ok {
				out.status = &v
			}
		case "type":
			var v string
			if v, ok = str(name); ok {
				out.commentTyp = &v
			}
		}
		if !ok {
			bad = append(bad, name)
		}
	}
	if len(bad) > 0 {
		writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): "+strings.Join(bad, ", "))
		return out, false
	}
	return out, true
}

// restCommentWriteGate runs the shared front of the update and delete
// handlers: CSRF, the id, the comment and its post. It writes the response
// and returns ok=false when a step fails.
func (s *Server) restCommentWriteGate(w http.ResponseWriter, r *http.Request) (c domain.Comment, post domain.Post, postFound, ok bool) {
	if !isAppPasswordAuth(r.Context()) {
		if _, hasSession := sessionFrom(r.Context()); hasSession {
			if !s.requireSessionCSRFREST(w, r) {
				return
			}
		}
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeRESTError(w, http.StatusNotFound, "rest_comment_invalid_id", "Invalid comment ID.")
		return
	}
	c, err = s.comments.ByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeRESTError(w, http.StatusNotFound, "rest_comment_invalid_id", "Invalid comment ID.")
			return
		}
		writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed", "Could not look up comment.")
		return
	}
	if c.PostID != 0 {
		post, err = s.restPostByID.ByID(r.Context(), c.PostID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeRESTError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid post ID.")
				return
			}
			writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed", "Could not look up the comment's post.")
			return
		}
		postFound = true
	}
	return c, post, postFound, true
}

// canEditComment is WordPress's check_edit_permission: a principal that holds
// moderate_comments, or can edit the comment's parent post (Req 1.3).
func (s *Server) canEditComment(r *http.Request, c domain.Comment, post domain.Post, postFound bool) bool {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		return false
	}
	if p.Can("moderate_comments") {
		return true
	}
	return postFound && content.CanEditPostRow(s.registry, p, post)
}

// handleRESTCommentUpdate serves PUT, PATCH and POST /comments/{id}.
func (s *Server) handleRESTCommentUpdate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, post, postFound, ok := s.restCommentWriteGate(w, r)
		if !ok {
			return
		}
		if !s.canEditComment(r, c, post, postFound) {
			writeRESTDenied(w, r, "rest_cannot_edit", "Sorry, you are not allowed to edit this comment.")
			return
		}
		body, ok := parseRESTCommentWrite(w, r)
		if !ok {
			return
		}
		p, _ := PrincipalFrom(r.Context())
		if body.commentTyp != nil && *body.commentTyp != "comment" {
			writeRESTError(w, http.StatusNotFound, "rest_comment_invalid_type", "Sorry, you are not allowed to change the comment type.")
			return
		}
		if body.author != nil && *body.author != c.UserID {
			if *body.author != p.UserID && !p.Can("moderate_comments") {
				writeRESTDenied(w, r, "rest_comment_invalid_author", "Sorry, you are not allowed to edit 'author' for comments.")
				return
			}
			u, err := s.restUsers.ByID(r.Context(), *body.author)
			if err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					writeRESTError(w, http.StatusBadRequest, "rest_comment_author_invalid", "Invalid comment author ID.")
					return
				}
				writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed_edit", "Updating comment failed.")
				return
			}
			uid := u.ID
			body.patch.UserID, body.hasFields = &uid, true
			// An explicit name, email or URL in the same body wins.
			if body.patch.Author == nil {
				name := u.DisplayName
				body.patch.Author = &name
			}
			if body.patch.AuthorEmail == nil {
				email := u.Email
				body.patch.AuthorEmail = &email
			}
			if body.patch.AuthorURL == nil {
				link := u.URL
				body.patch.AuthorURL = &link
			}
		}
		if body.post != nil && *body.post != c.PostID {
			target, err := s.restPostByID.ByID(r.Context(), *body.post)
			if err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					writeRESTError(w, http.StatusForbidden, "rest_comment_invalid_post_id", "Invalid post ID.")
					return
				}
				writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed_edit", "Updating comment failed.")
				return
			}
			if !content.CanEditPostRow(s.registry, p, target) {
				writeRESTDenied(w, r, "rest_cannot_edit", "Sorry, you are not allowed to edit this comment.")
				return
			}
			pid := *body.post
			body.patch.PostID, body.hasFields = &pid, true
		}
		if !p.Can("moderate_comments") {
			body.patch.AuthorIP = nil
		}
		if body.hasFields {
			if _, err := s.comments.Update(r.Context(), sanitize.For(p), c.ID, body.patch); err != nil {
				s.writeRESTCommentUpdateError(w, err)
				return
			}
		}
		if body.status != nil {
			if _, err := s.comments.SetStatus(r.Context(), c.ID, *body.status); err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed_edit", "Updating comment status failed.")
				return
			}
		}
		s.writeRESTCommentEdit(w, r, c.ID, http.StatusOK)
	}
}

// writeRESTCommentUpdateError maps a CommentService.Update error to its
// WordPress code (design "Error Handling").
func (s *Server) writeRESTCommentUpdateError(w http.ResponseWriter, err error) {
	var lengthErr *content.CommentLengthError
	switch {
	case errors.Is(err, content.ErrCommentEmpty):
		writeRESTError(w, http.StatusBadRequest, "rest_comment_content_invalid", "Invalid comment content.")
	case errors.Is(err, content.ErrCommentParentInvalid):
		writeRESTError(w, http.StatusBadRequest, "rest_comment_invalid_parent", "Invalid comment parent ID.")
	case errors.Is(err, content.ErrCommentPostInvalid):
		writeRESTError(w, http.StatusForbidden, "rest_comment_invalid_post_id", "Invalid post ID.")
	case errors.As(err, &lengthErr):
		writeRESTError(w, http.StatusBadRequest, lengthErr.Code, "Comment field exceeds maximum length allowed.")
	case errors.Is(err, domain.ErrNotFound):
		writeRESTError(w, http.StatusNotFound, "rest_comment_invalid_id", "Invalid comment ID.")
	default:
		writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed_edit", "Updating comment failed.")
	}
}

// writeRESTCommentEdit reloads comment id and writes its edit-context body.
func (s *Server) writeRESTCommentEdit(w http.ResponseWriter, r *http.Request, id int64, status int) {
	stored, err := s.comments.ByID(r.Context(), id)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed", "Could not look up comment.")
		return
	}
	var post domain.Post
	found := false
	if stored.PostID != 0 {
		if p, err := s.restPostByID.ByID(r.Context(), stored.PostID); err == nil {
			post, found = p, true
		}
	}
	out, err := s.mapRESTCommentEdit(r, stored, post, found)
	if err != nil {
		writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed", "Could not encode comment.")
		return
	}
	_ = writeRESTResponse(w, r, status, filterRESTFields(r, out))
}

// handleRESTCommentDelete serves DELETE /comments/{id}: trash by default,
// permanent with ?force=true (Req 4).
func (s *Server) handleRESTCommentDelete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, post, postFound, ok := s.restCommentWriteGate(w, r)
		if !ok {
			return
		}
		if !s.canEditComment(r, c, post, postFound) {
			writeRESTDenied(w, r, "rest_cannot_delete", "Sorry, you are not allowed to delete this comment.")
			return
		}
		if !restForceDelete(r) {
			if c.Status == "trash" {
				writeRESTError(w, http.StatusGone, "rest_already_trashed", "The comment has already been trashed.")
				return
			}
			if err := s.comments.Trash(r.Context(), c.ID); err != nil {
				writeRESTError(w, http.StatusInternalServerError, "rest_cannot_delete", "The comment cannot be deleted.")
				return
			}
			s.writeRESTCommentEdit(w, r, c.ID, http.StatusOK)
			return
		}
		previous, err := s.mapRESTCommentEdit(r, c, post, postFound)
		if err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_comment_failed", "Could not encode comment.")
			return
		}
		if _, err := s.comments.Delete(r.Context(), c.ID); err != nil {
			writeRESTError(w, http.StatusInternalServerError, "rest_cannot_delete", "The comment cannot be deleted.")
			return
		}
		_ = writeRESTResponse(w, r, http.StatusOK, restDeleteEnvelope(filterRESTFields(r, previous)))
	}
}

// restPostPath is the REST collection path of a post row's type, used by the
// "up" link.
func (s *Server) restPostPath(p domain.Post) string {
	switch p.Type {
	case "post":
		return "/wp-json/wp/v2/posts/"
	case "page":
		return "/wp-json/wp/v2/pages/"
	}
	if s.registry != nil {
		if pt, ok := s.registry.PostType(p.Type); ok {
			return "/wp-json/wp/v2/" + pt.RESTBase + "/"
		}
	}
	return "/wp-json/wp/v2/posts/"
}

// mapRESTCommentEdit maps c to its edit-context body with _links: self,
// collection, author (a user comment), up (the post, with its type) and
// in-reply-to (a reply), all absolute (Req 5.1-5.3).
func (s *Server) mapRESTCommentEdit(r *http.Request, c domain.Comment, post domain.Post, postFound bool) (map[string]any, error) {
	mapped := content.CommentEdit(c)
	mapped.Link = restAbs(r, mapped.Link)
	id := strconv.FormatInt(c.ID, 10)
	base := "/wp-json/wp/v2/comments"
	b := newRESTLinks()
	b.add("self", restAbs(r, base+"/"+id))
	b.add("collection", restAbs(r, base))
	if c.UserID != 0 {
		b.addEmbeddable("author", restAbs(r, "/wp-json/wp/v2/users/"+strconv.FormatInt(c.UserID, 10)))
	}
	if postFound {
		b.links["up"] = append(b.links["up"], restLink{
			Href:       restAbs(r, s.restPostPath(post)+strconv.FormatInt(post.ID, 10)),
			Embeddable: true,
			PostType:   post.Type,
		})
	}
	if c.Parent != 0 {
		b.addEmbeddable("in-reply-to", restAbs(r, base+"/"+strconv.FormatInt(c.Parent, 10)))
	}
	return withEnvelope(mapped, b.links, nil)
}

package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
)

// M25 PR 1 (Req 1-5): PUT/PATCH/POST/DELETE /wp-json/wp/v2/comments/{id}.
// Every test drives the real router over a seeded SQLite store with the
// comment editor port attached (newAppPasswordRESTRouter).
//
// Fixture ids: 101 approved on post 1 (no user), 102 held on post 1, 103 spam
// on post 2, 104 trash on post 2 (seeded); 110 reply to 101, 111 by user 1
// with stored IP and agent, 112 on the deleted post 999, 113 on post 2 are
// added by seedCommentWriteRows. Posts 1-3 are published and authored by
// user 1.

type cwActor int

const (
	cwAnon        cwActor = iota
	cwSubscriber          // user 99, no edit caps
	cwAuthorOwner         // user 1, role author: owns posts 1-3
	cwAuthorOther         // user 98, role author: owns nothing
	cwEditor              // user 5, moderate_comments
	cwAdmin               // user 1, administrator
)

func (a cwActor) principal() (auth.Principal, bool) {
	switch a {
	case cwSubscriber:
		return auth.NewPrincipal(99, "sub", []string{auth.RoleSubscriber}), true
	case cwAuthorOwner:
		return auth.NewPrincipal(1, "author1", []string{auth.RoleAuthor}), true
	case cwAuthorOther:
		return auth.NewPrincipal(98, "author98", []string{auth.RoleAuthor}), true
	case cwEditor:
		return auth.NewPrincipal(5, "editor5", []string{auth.RoleEditor}), true
	case cwAdmin:
		return auth.NewPrincipal(1, "admin", []string{auth.RoleAdministrator}), true
	}
	return auth.Principal{}, false
}

type cwEnv struct {
	t     *testing.T
	h     http.Handler
	repos *storage.Repositories
	actor cwActor
}

func seedCommentWriteRows(t *testing.T, repos *storage.Repositories) {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := repos.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	const ins = `INSERT INTO wp_comments (comment_ID, comment_post_ID, comment_author, comment_author_email, comment_author_url, comment_author_IP, comment_date, comment_date_gmt, comment_content, comment_approved, comment_agent, comment_parent, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	exec(ins, 110, 1, "Reply", "reply@example.com", "", "198.51.100.10", "2024-02-01 10:00:00", "2024-02-01 10:00:00", "reply to 101", "1", "Agent R", 101, 0)
	exec(ins, 111, 1, "Admin", "admin@example.com", "https://admin.example.com", "198.51.100.11", "2024-02-02 10:00:00", "2024-02-02 10:00:00", "by user one", "1", "Agent U", 0, 1)
	exec(ins, 112, 999, "Orphan", "orphan@example.com", "", "198.51.100.12", "2024-02-03 10:00:00", "2024-02-03 10:00:00", "post is gone", "1", "Agent O", 0, 0)
	exec(ins, 113, 2, "Other", "other@example.com", "", "198.51.100.13", "2024-02-04 10:00:00", "2024-02-04 10:00:00", "on post two", "1", "Agent T", 0, 0)
	exec(`INSERT INTO wp_users (ID, user_login, user_nicename, display_name, user_email, user_url) VALUES (?, ?, ?, ?, ?, ?)`,
		7, "seven", "seven", "Seven Name", "seven@example.com", "https://seven.example.com")
	exec(`INSERT INTO wp_commentmeta (comment_id, meta_key, meta_value) VALUES (?, ?, ?)`, 110, "_k", "v")
}

func newCWEnv(t *testing.T, actor cwActor) *cwEnv {
	t.Helper()
	fake := &fakeSessions{}
	if p, ok := actor.principal(); ok {
		fake = &fakeSessions{authPrincipal: p, authSession: domain.Session{ID: "s1", UserID: p.UserID, CSRFToken: "tok"}}
	}
	h, repos, _ := newAppPasswordRESTRouter(t, fake, false, "")
	seedCommentWriteRows(t, repos)
	return &cwEnv{t: t, h: h, repos: repos, actor: actor}
}

func (e *cwEnv) do(method, path, body string) *httptest.ResponseRecorder {
	return e.doReq(method, path, body, true, nil)
}

func (e *cwEnv) doReq(method, path, body string, csrf bool, mod func(*http.Request)) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if e.actor != cwAnon {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
		if csrf {
			req.Header.Set("X-CSRF-Token", "tok")
		}
	}
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *cwEnv) comment(id int64) domain.Comment {
	e.t.Helper()
	c, err := e.repos.Comments.ByID(context.Background(), id)
	if err != nil {
		e.t.Fatalf("ByID(%d): %v", id, err)
	}
	return c
}

func (e *cwEnv) commentGone(id int64) bool {
	_, err := e.repos.Comments.ByID(context.Background(), id)
	return err != nil
}

func cwDecode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

func cwErr(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	b := cwDecode(t, rec)
	if b["code"] != code {
		t.Fatalf("code = %v, want %s; body=%s", b["code"], code, rec.Body.String())
	}
	return b
}

const cw101 = "/wp-json/wp/v2/comments/101"

func TestRESTCommentUpdateCapabilityMatrix(t *testing.T) {
	cases := []struct {
		name     string
		actor    cwActor
		path     string
		want     int
		wantCode string
	}{
		{"anonymous", cwAnon, cw101, 401, "rest_cannot_edit"},
		{"subscriber", cwSubscriber, cw101, 403, "rest_cannot_edit"},
		{"author on a post they do not own", cwAuthorOther, cw101, 403, "rest_cannot_edit"},
		{"author on own post", cwAuthorOwner, cw101, 200, ""},
		{"editor", cwEditor, cw101, 200, ""},
		{"administrator", cwAdmin, cw101, 200, ""},
	}
	for _, tc := range cases {
		t.Run("PUT "+tc.name, func(t *testing.T) {
			e := newCWEnv(t, tc.actor)
			rec := e.do(http.MethodPut, tc.path, `{"content":"changed"}`)
			if tc.want == 200 {
				if rec.Code != 200 {
					t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
				}
				if got := e.comment(101).Content; got != "changed" {
					t.Fatalf("stored content = %q", got)
				}
				return
			}
			cwErr(t, rec, tc.want, tc.wantCode)
			if got := e.comment(101).Content; got != "approved comment" {
				t.Fatalf("a denied update changed the row: %q", got)
			}
		})
	}
	for _, tc := range cases {
		t.Run("DELETE "+tc.name, func(t *testing.T) {
			e := newCWEnv(t, tc.actor)
			rec := e.do(http.MethodDelete, tc.path+"?force=true", "")
			if tc.want == 200 {
				if rec.Code != 200 || !e.commentGone(101) {
					t.Fatalf("status = %d gone=%v body=%s", rec.Code, e.commentGone(101), rec.Body.String())
				}
				return
			}
			cwErr(t, rec, tc.want, "rest_cannot_delete")
			if e.commentGone(101) {
				t.Fatal("a denied delete removed the row")
			}
		})
	}
}

func TestRESTCommentUpdateMissingBefore401(t *testing.T) {
	e := newCWEnv(t, cwAnon)
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodPost, http.MethodDelete} {
		cwErr(t, e.do(m, "/wp-json/wp/v2/comments/9999", `{"content":"x"}`), 404, "rest_comment_invalid_id")
	}
	cwErr(t, e.do(http.MethodPut, "/wp-json/wp/v2/comments/0", `{}`), 404, "rest_comment_invalid_id")
	// A comment whose post was deleted is 404 rest_post_invalid_id, also before 401.
	cwErr(t, e.do(http.MethodPut, "/wp-json/wp/v2/comments/112", `{"content":"x"}`), 404, "rest_post_invalid_id")
	cwErr(t, e.do(http.MethodDelete, "/wp-json/wp/v2/comments/112", ""), 404, "rest_post_invalid_id")
}

func TestRESTCommentUpdateMethodsEquivalent(t *testing.T) {
	var bodies []map[string]any
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodPost} {
		e := newCWEnv(t, cwAdmin)
		rec := e.do(m, cw101, `{"content":"same","author_name":"Same Name"}`)
		if rec.Code != 200 {
			t.Fatalf("%s = %d: %s", m, rec.Code, rec.Body.String())
		}
		b := cwDecode(t, rec)
		delete(b, "_links")
		bodies = append(bodies, b)
	}
	if !reflect.DeepEqual(bodies[0], bodies[1]) || !reflect.DeepEqual(bodies[1], bodies[2]) {
		t.Fatalf("PUT, PATCH and POST differ: %v", bodies)
	}
}

func TestRESTCommentUpdatePartialKeepsOtherFields(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	before := e.comment(111)
	rec := e.do(http.MethodPatch, "/wp-json/wp/v2/comments/111", `{"author_name":"Renamed"}`)
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	after := e.comment(111)
	if after.Author != "Renamed" {
		t.Fatalf("author = %q", after.Author)
	}
	want := before
	want.Author = "Renamed"
	if !reflect.DeepEqual(after, want) {
		t.Fatalf("other fields changed:\n got %+v\nwant %+v", after, want)
	}
	// Stored IP and agent survive an edit that does not supply them.
	if after.AuthorIP != "198.51.100.11" || after.Agent != "Agent U" {
		t.Fatalf("ip/agent not preserved: %q %q", after.AuthorIP, after.Agent)
	}
}

func TestRESTCommentUpdateContentForms(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	if rec := e.do(http.MethodPut, cw101, `{"content":{"raw":"from raw"}}`); rec.Code != 200 {
		t.Fatalf("raw form = %d: %s", rec.Code, rec.Body.String())
	}
	if got := e.comment(101).Content; got != "from raw" {
		t.Fatalf("content = %q", got)
	}
	// An author-role caller has no unfiltered_html: markup-only content is empty after sanitizing.
	a := newCWEnv(t, cwAuthorOwner)
	cwErr(t, a.do(http.MethodPut, cw101, `{"content":"<script>alert(1)</script>"}`), 400, "rest_comment_content_invalid")
	if got := a.comment(101).Content; got != "approved comment" {
		t.Fatalf("content = %q after rejected update", got)
	}
}

func TestRESTCommentUpdateInvalidParams(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	b := cwErr(t, e.do(http.MethodPut, cw101, `{"parent":"x","author_email":"nope","content":"changed"}`), 400, "rest_invalid_param")
	if b["message"] != "Invalid parameter(s): author_email, parent" {
		t.Fatalf("message = %v", b["message"])
	}
	if got := e.comment(101).Content; got != "approved comment" {
		t.Fatalf("a rejected request wrote content: %q", got)
	}
	for _, body := range []string{`{"status":{"a":1}}`, `{"author_url":"not a url"}`, `{"author_ip":"999.1"}`, `{"date":"yesterday"}`, `{"post":-1}`, `{"content":5}`} {
		cwErr(t, e.do(http.MethodPut, cw101, body), 400, "rest_invalid_param")
	}
	b = cwErr(t, e.do(http.MethodPut, cw101, `{not json`), 400, "rest_invalid_param")
	if b["message"] != "Malformed request body." {
		t.Fatalf("message = %v", b["message"])
	}
	// An empty body is {}: nothing changes, 200.
	if rec := e.do(http.MethodPut, cw101, ""); rec.Code != 200 {
		t.Fatalf("empty body = %d: %s", rec.Code, rec.Body.String())
	}
	// Unknown keys, including meta, are ignored.
	if rec := e.do(http.MethodPut, cw101, `{"meta":{"a":"b"},"zzz":1}`); rec.Code != 200 {
		t.Fatalf("unknown keys = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRESTCommentUpdateAuthorIP(t *testing.T) {
	// An author-role caller (no moderate_comments): ip ignored.
	a := newCWEnv(t, cwAuthorOwner)
	if rec := a.do(http.MethodPut, cw101, `{"author_ip":"203.0.113.7"}`); rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := a.comment(101).AuthorIP; got != "198.51.100.1" {
		t.Fatalf("author-role caller changed the IP: %q", got)
	}
	e := newCWEnv(t, cwEditor)
	if rec := e.do(http.MethodPut, cw101, `{"author_ip":"203.0.113.7","author_user_agent":"<b>Agent</b>  X"}`); rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	c := e.comment(101)
	if c.AuthorIP != "203.0.113.7" {
		t.Fatalf("editor IP = %q", c.AuthorIP)
	}
	if c.Agent != "Agent X" {
		t.Fatalf("agent = %q, want tags stripped and whitespace collapsed", c.Agent)
	}
}

func TestRESTCommentUpdateAuthorRules(t *testing.T) {
	// Another user needs moderate_comments.
	a := newCWEnv(t, cwAuthorOwner)
	cwErr(t, a.do(http.MethodPut, cw101, `{"author":7}`), 403, "rest_comment_invalid_author")
	// The caller's own id is allowed without moderate_comments (user 1).
	if rec := a.do(http.MethodPut, cw101, `{"author":1}`); rec.Code != 200 {
		t.Fatalf("own author id = %d: %s", rec.Code, rec.Body.String())
	}
	e := newCWEnv(t, cwEditor)
	cwErr(t, e.do(http.MethodPut, cw101, `{"author":4242}`), 400, "rest_comment_author_invalid")
	rec := e.do(http.MethodPut, cw101, `{"author":7}`)
	if rec.Code != 200 {
		t.Fatalf("author 7 = %d: %s", rec.Code, rec.Body.String())
	}
	c := e.comment(101)
	if c.UserID != 7 || c.Author != "Seven Name" || c.AuthorEmail != "seven@example.com" || c.AuthorURL != "https://seven.example.com" {
		t.Fatalf("user fields not copied: %+v", c)
	}
	// An explicit author_name in the same body wins over the copied name.
	rec = e.do(http.MethodPut, "/wp-json/wp/v2/comments/113", `{"author":7,"author_name":"Explicit"}`)
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if c := e.comment(113); c.UserID != 7 || c.Author != "Explicit" || c.AuthorEmail != "seven@example.com" {
		t.Fatalf("explicit name lost: %+v", c)
	}
	// The same user as stored is a no-op: the stored name stays.
	ad := newCWEnv(t, cwAdmin)
	if rec := ad.do(http.MethodPut, "/wp-json/wp/v2/comments/111", `{"author":1}`); rec.Code != 200 {
		t.Fatalf("same author = %d: %s", rec.Code, rec.Body.String())
	}
	if got := ad.comment(111).Author; got != "Admin" {
		t.Fatalf("author name = %q", got)
	}
}

func TestRESTCommentUpdateType(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	cwErr(t, e.do(http.MethodPut, cw101, `{"type":"note"}`), 404, "rest_comment_invalid_type")
	if rec := e.do(http.MethodPut, cw101, `{"type":"comment"}`); rec.Code != 200 {
		t.Fatalf("type comment = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRESTCommentUpdateMovePost(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	cwErr(t, e.do(http.MethodPut, cw101, `{"post":4040}`), 403, "rest_comment_invalid_post_id")
	if rec := e.do(http.MethodPut, cw101, `{"post":3}`); rec.Code != 200 {
		t.Fatalf("move = %d: %s", rec.Code, rec.Body.String())
	}
	if got := e.comment(101).PostID; got != 3 {
		t.Fatalf("post = %d", got)
	}
	// An author who owns post 1 and not the target cannot move there.
	a := newCWEnv(t, cwAuthorOwner)
	if _, err := a.repos.DB().ExecContext(context.Background(), `UPDATE wp_posts SET post_author = 50 WHERE ID = 3`); err != nil {
		t.Fatal(err)
	}
	cwErr(t, a.do(http.MethodPut, cw101, `{"post":3}`), 403, "rest_cannot_edit")
}

func TestRESTCommentUpdateParentRules(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	// 113 is on post 2, 101 on post 1; 110 is a reply to 101.
	for _, body := range []string{`{"parent":9999}`, `{"parent":113}`} {
		cwErr(t, e.do(http.MethodPut, cw101, body), 400, "rest_comment_invalid_parent")
	}
	cwErr(t, e.do(http.MethodPut, cw101, `{"parent":101}`), 400, "rest_comment_invalid_parent")
	cwErr(t, e.do(http.MethodPut, cw101, `{"parent":110}`), 400, "rest_comment_invalid_parent") // descendant
	if rec := e.do(http.MethodPut, "/wp-json/wp/v2/comments/111", `{"parent":101}`); rec.Code != 200 {
		t.Fatalf("valid parent = %d: %s", rec.Code, rec.Body.String())
	}
	if got := e.comment(111).Parent; got != 101 {
		t.Fatalf("parent = %d", got)
	}
	if rec := e.do(http.MethodPut, "/wp-json/wp/v2/comments/111", `{"parent":0}`); rec.Code != 200 || e.comment(111).Parent != 0 {
		t.Fatalf("clearing parent failed: %d", rec.Code)
	}
}

func TestRESTCommentUpdateLengthCodes(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	cases := []struct{ body, code string }{
		{`{"author_name":"` + strings.Repeat("a", 246) + `"}`, "comment_author_column_length"},
		{`{"author_email":"` + strings.Repeat("a", 96) + `@b.co"}`, "comment_author_email_column_length"},
		{`{"author_url":"https://x.test/` + strings.Repeat("a", 200) + `"}`, "comment_author_url_column_length"},
		{`{"content":"` + strings.Repeat("a", 65526) + `"}`, "comment_content_column_length"},
	}
	for _, tc := range cases {
		b := cwErr(t, e.do(http.MethodPut, cw101, tc.body), 400, tc.code)
		if b["message"] != "Comment field exceeds maximum length allowed." {
			t.Errorf("%s message = %v", tc.code, b["message"])
		}
	}
	if rec := e.do(http.MethodPut, cw101, `{"author_name":"`+strings.Repeat("a", 245)+`"}`); rec.Code != 200 {
		t.Fatalf("boundary = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRESTCommentUpdateDate(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	if rec := e.do(http.MethodPut, cw101, `{"date":"2023-03-04T05:06:07"}`); rec.Code != 200 {
		t.Fatalf("date = %d: %s", rec.Code, rec.Body.String())
	}
	c := e.comment(101)
	if got := c.Date.Format("2006-01-02T15:04:05"); got != "2023-03-04T05:06:07" {
		t.Fatalf("date = %s", got)
	}
	if !c.DateGMT.Equal(c.Date) {
		t.Fatalf("date_gmt %v != date %v", c.DateGMT, c.Date)
	}
	if rec := e.do(http.MethodPut, cw101, `{"date_gmt":"2022-01-02T03:04:05"}`); rec.Code != 200 {
		t.Fatalf("date_gmt = %d: %s", rec.Code, rec.Body.String())
	}
	if got := e.comment(101).DateGMT.Format("2006-01-02T15:04:05"); got != "2022-01-02T03:04:05" {
		t.Fatalf("date_gmt = %s", got)
	}
}

func TestRESTCommentUpdateStatus(t *testing.T) {
	cases := []struct {
		id     string
		status string
		want   string // stored comment_approved
	}{
		{"101", "hold", "0"}, {"101", "0", "0"}, {"102", "approved", "1"}, {"102", "approve", "1"},
		{"102", "1", "1"}, {"101", "spam", "spam"}, {"103", "unspam", "0"}, {"101", "trash", "trash"},
		{"104", "untrash", "0"}, {"101", "approved", "1"}, // same status: unchanged
		{"101", "bogus", "1"}, // unknown: unchanged
	}
	for _, tc := range cases {
		t.Run(tc.id+" "+tc.status, func(t *testing.T) {
			e := newCWEnv(t, cwAdmin)
			rec := e.do(http.MethodPut, "/wp-json/wp/v2/comments/"+tc.id, `{"status":"`+tc.status+`"}`)
			if rec.Code != 200 {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			id := map[string]int64{"101": 101, "102": 102, "103": 103, "104": 104}[tc.id]
			if got := e.comment(id).Status; got != tc.want {
				t.Fatalf("stored status = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("trash writes the trash meta, untrash removes it", func(t *testing.T) {
		e := newCWEnv(t, cwAdmin)
		e.do(http.MethodPut, cw101, `{"status":"trash"}`)
		if v, _ := e.repos.CommentMeta.Get(context.Background(), 101, "_wp_trash_meta_status"); v != "1" {
			t.Fatalf("_wp_trash_meta_status = %q", v)
		}
		e.do(http.MethodPut, cw101, `{"status":"untrash"}`)
		if v, _ := e.repos.CommentMeta.Get(context.Background(), 101, "_wp_trash_meta_status"); v != "" {
			t.Fatalf("_wp_trash_meta_status = %q after untrash", v)
		}
		if got := e.comment(101).Status; got != "1" {
			t.Fatalf("status = %q", got)
		}
	})
	t.Run("fields and status apply together", func(t *testing.T) {
		e := newCWEnv(t, cwAdmin)
		rec := e.do(http.MethodPut, "/wp-json/wp/v2/comments/102", `{"content":"both","status":"approved"}`)
		if rec.Code != 200 {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		if c := e.comment(102); c.Content != "both" || c.Status != "1" {
			t.Fatalf("got %+v", c)
		}
		if b := cwDecode(t, rec); b["status"] != "approved" {
			t.Fatalf("response status = %v", b["status"])
		}
	})
	t.Run("a failed validation applies neither", func(t *testing.T) {
		e := newCWEnv(t, cwAdmin)
		cwErr(t, e.do(http.MethodPut, "/wp-json/wp/v2/comments/102", `{"content":"<script>x</script>","author_email":"nope","status":"approved"}`), 400, "rest_invalid_param")
		if c := e.comment(102); c.Status != "0" || c.Content != "held comment" {
			t.Fatalf("partial application: %+v", c)
		}
		cwErr(t, e.do(http.MethodPut, "/wp-json/wp/v2/comments/102", `{"parent":9999,"status":"approved"}`), 400, "rest_comment_invalid_parent")
		if got := e.comment(102).Status; got != "0" {
			t.Fatalf("status changed despite failed update: %q", got)
		}
	})
}

func TestRESTCommentUpdateResponseShape(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	rec := e.do(http.MethodPut, "/wp-json/wp/v2/comments/111?context=view", `{"content":"shape <b>x</b>"}`)
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	b := cwDecode(t, rec)
	var keys []string
	for k := range b {
		keys = append(keys, k)
	}
	want := []string{"_links", "author", "author_email", "author_ip", "author_name", "author_url", "author_user_agent",
		"content", "date", "date_gmt", "id", "link", "meta", "parent", "post", "status", "type"}
	if !sameKeySet(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if b["type"] != "comment" || b["author"] != float64(1) || b["author_ip"] != "198.51.100.11" || b["author_user_agent"] != "Agent U" {
		t.Fatalf("scalar fields: %v", b)
	}
	if m, ok := b["meta"].(map[string]any); !ok || len(m) != 0 {
		t.Fatalf("meta = %#v, want {}", b["meta"])
	}
	cont := b["content"].(map[string]any)
	if cont["raw"] != "shape <b>x</b>" || cont["rendered"] != "shape &lt;b&gt;x&lt;/b&gt;" {
		t.Fatalf("content = %v", cont)
	}
	if link, _ := b["link"].(string); !strings.HasPrefix(link, "http://example.com/") {
		t.Fatalf("link = %v, want absolute", b["link"])
	}
	links := b["_links"].(map[string]any)
	if !sameKeySet(mapKeys(links), []string{"self", "collection", "author", "up"}) {
		t.Fatalf("_links = %v", mapKeys(links))
	}
	up := links["up"].([]any)[0].(map[string]any)
	if up["post_type"] != "post" || up["embeddable"] != true {
		t.Fatalf("up = %v", up)
	}
	if au := links["author"].([]any)[0].(map[string]any); au["embeddable"] != true {
		t.Fatalf("author link = %v", au)
	}
	for rel, v := range links {
		if h := v.([]any)[0].(map[string]any)["href"].(string); !strings.HasPrefix(h, "http://example.com/") {
			t.Errorf("%s href %q is not absolute", rel, h)
		}
	}
	// A guest comment has no author link; a reply has in-reply-to.
	rec = e.do(http.MethodPut, "/wp-json/wp/v2/comments/110", `{}`)
	links = cwDecode(t, rec)["_links"].(map[string]any)
	if _, ok := links["author"]; ok {
		t.Error("guest comment has an author link")
	}
	if _, ok := links["in-reply-to"]; !ok {
		t.Error("reply has no in-reply-to link")
	}
	// _fields keeps two keys.
	rec = e.do(http.MethodPut, "/wp-json/wp/v2/comments/101?_fields=id,status", `{}`)
	if got := mapKeys(cwDecode(t, rec)); !sameKeySet(got, []string{"id", "status"}) {
		t.Fatalf("_fields keys = %v", got)
	}
}

func mapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sameKeySet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, k := range a {
		seen[k] = true
	}
	for _, k := range b {
		if !seen[k] {
			return false
		}
	}
	return true
}

func TestRESTCommentDeleteTrashThenForce(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	rec := e.do(http.MethodDelete, cw101, "")
	if rec.Code != 200 {
		t.Fatalf("trash = %d: %s", rec.Code, rec.Body.String())
	}
	if b := cwDecode(t, rec); b["status"] != "trash" || b["id"] != float64(101) {
		t.Fatalf("body = %v", b)
	}
	if v, _ := e.repos.CommentMeta.Get(context.Background(), 101, "_wp_trash_meta_status"); v != "1" {
		t.Fatalf("_wp_trash_meta_status = %q", v)
	}
	b := cwErr(t, e.do(http.MethodDelete, cw101, ""), 410, "rest_already_trashed")
	if b["message"] != "The comment has already been trashed." {
		t.Fatalf("message = %v", b["message"])
	}
	// A comment seeded in the trash is already trashed too.
	cwErr(t, e.do(http.MethodDelete, "/wp-json/wp/v2/comments/104", ""), 410, "rest_already_trashed")

	rec = e.do(http.MethodDelete, cw101+"?force=true", "")
	if rec.Code != 200 {
		t.Fatalf("force = %d: %s", rec.Code, rec.Body.String())
	}
	env := cwDecode(t, rec)
	prev, ok := env["previous"].(map[string]any)
	if env["deleted"] != true || !ok || prev["id"] != float64(101) || prev["type"] != "comment" {
		t.Fatalf("envelope = %v", env)
	}
	if !e.commentGone(101) {
		t.Fatal("row still present")
	}
	cwErr(t, e.do(http.MethodGet, cw101, ""), 404, "rest_comment_invalid_id")
	// The reply was re-pointed to the deleted comment's own parent (0).
	if got := e.comment(110).Parent; got != 0 {
		t.Fatalf("reply parent = %d, want 0", got)
	}
}

func TestRESTCommentDeleteForceReparentsAndRemovesMeta(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	if _, err := e.repos.DB().ExecContext(context.Background(), `UPDATE wp_comments SET comment_parent = 111 WHERE comment_ID = 101`); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(http.MethodDelete, cw101+"?force=1", ""); rec.Code != 200 {
		t.Fatalf("force = %d: %s", rec.Code, rec.Body.String())
	}
	if got := e.comment(110).Parent; got != 111 {
		t.Fatalf("reply parent = %d, want the deleted comment's parent 111", got)
	}
	if m, _ := e.repos.CommentMeta.ByComment(context.Background(), 101); len(m) != 0 {
		t.Fatalf("commentmeta survived: %v", m)
	}
}

func TestRESTCommentWriteCSRF(t *testing.T) {
	e := newCWEnv(t, cwAdmin)
	cwErr(t, e.doReq(http.MethodPut, cw101, `{"content":"x"}`, false, nil), 403, "rest_forbidden")
	cwErr(t, e.doReq(http.MethodDelete, cw101+"?force=true", "", false, nil), 403, "rest_forbidden")
	if e.commentGone(101) || e.comment(101).Content != "approved comment" {
		t.Fatal("a request without the CSRF token changed state")
	}
	if rec := e.do(http.MethodPut, cw101, `{"content":"with token"}`); rec.Code != 200 {
		t.Fatalf("with token = %d", rec.Code)
	}
}

func TestRESTCommentWriteAppPasswordNeedsNoCSRF(t *testing.T) {
	h, repos, ap := newAppPasswordRESTRouter(t, &fakeSessions{}, false, "")
	if err := repos.UserMeta.Set(context.Background(), 1, "wp_capabilities", `a:1:{s:13:"administrator";b:1;}`); err != nil {
		t.Fatal(err)
	}
	secret := mintAppPassword(t, context.Background(), ap)
	req := httptest.NewRequest(http.MethodPut, cw101, strings.NewReader(`{"content":"via app password"}`))
	req.SetBasicAuth("admin", secret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	c, err := repos.Comments.ByID(context.Background(), 101)
	if err != nil || c.Content != "via app password" {
		t.Fatalf("stored = %+v err=%v", c, err)
	}
}

func TestRESTCommentWriteResponseFilter(t *testing.T) {
	registerRESTResponseMarkerFilter()
	e := newCWEnv(t, cwAdmin)
	mark := func(r *http.Request) {
		*r = *r.WithContext(context.WithValue(r.Context(), restResponseFilterCtxKey{}, true))
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, cw101},
		{http.MethodDelete, cw101 + "?force=true"},
	} {
		rec := e.doReq(tc.method, tc.path, `{"content":"f"}`, true, mark)
		if rec.Code != 200 {
			t.Fatalf("%s = %d: %s", tc.method, rec.Code, rec.Body.String())
		}
		if cwDecode(t, rec)[restResponseFilterMarkerField] != true {
			t.Errorf("%s: rest.response filter did not see the body", tc.method)
		}
	}
}

func TestRESTCommentWriteStubs(t *testing.T) {
	// The collection verbs stay 501 with the editor attached.
	e := newCWEnv(t, cwAdmin)
	for _, m := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if rec := e.do(m, "/wp-json/wp/v2/comments", `{}`); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s /comments = %d, want 501", m, rec.Code)
		}
	}
	// Without an editor the item routes keep today's 501.
	h := newRESTRouter(t, &fakeSessions{})
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(m, cw101, nil))
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("%s /comments/101 without editor = %d, want 501", m, rec.Code)
		}
	}
}

func TestRESTCommentWriteRouteIndex(t *testing.T) {
	const route = "/wp/v2/comments/(?P<id>[\\d]+)"
	methods := func(h http.Handler, path string) []string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body struct {
			Routes map[string]struct {
				Methods []string `json:"methods"`
			} `json:"routes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return body.Routes[route].Methods
	}
	with := newCWEnv(t, cwAnon).h
	want := []string{"GET", "PUT", "PATCH", "POST", "DELETE"}
	for _, path := range []string{"/wp-json/", "/wp-json/wp/v2/"} {
		if got := methods(with, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s with editor: %v, want %v", path, got, want)
		}
		if got := methods(newRESTRouter(t, &fakeSessions{}), path); !reflect.DeepEqual(got, []string{"GET"}) {
			t.Errorf("%s without editor: %v, want [GET]", path, got)
		}
	}
}

package main

import (
	"net/http"
	"strconv"
	"testing"
)

// M25 task 3.3: PUT and DELETE /wp-json/wp/v2/comments/{id} through the real
// buildHandler on SQLite with an Application Password. They fail with 501 until
// task 3.4 attaches the comment editor in assembly.go.
func TestBuildHandlerRESTCommentWrite(t *testing.T) {
	env := newCustomWriteHandler(t, false)
	l := lifecycleHelper{t: t, env: env}
	secret := l.appPassword("admin")
	postID := createRESTRow(t, env, &env.Admin, "/wp-json/wp/v2/posts", "Commented")
	commentID := seedRawComment(t, env, postID, "1")
	path := "/wp-json/wp/v2/comments/" + strconv.FormatInt(commentID, 10)

	rec := l.doAppPassword("admin", secret, http.MethodPut, path, `{"content":"edited over REST"}`)
	l.want(rec, http.StatusOK, "PUT comment")
	if got := trashString(t, env, "SELECT comment_content FROM "+env.Prefix+"comments WHERE comment_ID = ?", commentID); got != "edited over REST" {
		t.Fatalf("stored content = %q", got)
	}

	rec = l.doAppPassword("admin", secret, http.MethodDelete, path+"?force=true", "")
	l.want(rec, http.StatusOK, "DELETE comment force")
	if n := hardeningCount(t, env, "SELECT COUNT(*) FROM "+env.Prefix+"comments WHERE comment_ID = ?", commentID); n != 0 {
		t.Fatalf("comment row still present (%d)", n)
	}
	if n := hardeningCount(t, env, "SELECT COUNT(*) FROM "+env.Prefix+"commentmeta WHERE comment_id = ?", commentID); n != 0 {
		t.Fatalf("commentmeta rows still present (%d)", n)
	}
}

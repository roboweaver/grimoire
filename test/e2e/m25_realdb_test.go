package e2e_test

import (
	"os"
	"regexp"
	"testing"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage"
)

// realWPM25MaxParents bounds how many parents of revisions the check reads.
const realWPM25MaxParents = 200

// realWPM25MaxComments bounds how many comments the check reads.
const realWPM25MaxComments = 1000

// TestM25RealDBE2E is a READ-ONLY check of M25 against a real WordPress
// database (M25 task 9.1). It uses the same GRIMOIRE_TEST_WP_DSN and
// GRIMOIRE_TEST_WP_PREFIX as the other real-database checks and skips without
// the DSN.
//
// It maps comments through content.CommentEdit and the revisions and autosaves
// of up to 200 parents through RESTMapper.Revision, and requires that no read
// errors and nothing panics. It logs counts of zero dates, unknown
// comment_approved values and empty guids; those describe the data, so they
// are logged and never fail. Only SELECT statements run.
func TestM25RealDBE2E(t *testing.T) {
	dsn := os.Getenv(realWPEnvDSN)
	if dsn == "" {
		t.Skipf("set %s to run the real WordPress M25 check", realWPEnvDSN)
	}
	prefix := os.Getenv(realWPEnvPrefix)
	if prefix == "" {
		prefix = realWPDefaultPrefix
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_]+$`).MatchString(prefix) {
		t.Fatalf("%s=%q is not a plain table prefix", realWPEnvPrefix, prefix)
	}
	ctx := t.Context()
	repos, err := storage.New(config.DatabaseConfig{Vendor: "mysql", DSN: dsn, TablePrefix: prefix})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	t.Cleanup(func() { repos.Close() })
	db := repos.DB()
	mapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, prefix)

	comments, err := repos.Comments.List(ctx, domain.CommentFilter{Limit: realWPM25MaxComments})
	if err != nil {
		t.Fatalf("list comments: %v", err)
	}
	zeroCommentDates := 0
	for _, c := range comments {
		_ = content.CommentEdit(c)
		if c.Date.IsZero() || c.Date.Unix() == 0 {
			zeroCommentDates++
		}
	}
	unknownApproved := realWPCount(t, db,
		"SELECT COUNT(*) FROM `"+prefix+"comments` WHERE comment_approved NOT IN ('0','1','spam','trash','post-trashed')")

	rows, err := db.QueryContext(ctx,
		"SELECT DISTINCT post_parent FROM `"+prefix+"posts` WHERE post_type = 'revision' AND post_parent > 0 "+
			"ORDER BY post_parent LIMIT ?", realWPM25MaxParents)
	if err != nil {
		t.Fatalf("list revision parents: %v", err)
	}
	var parents []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan: %v", err)
		}
		parents = append(parents, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("list revision parents: %v", err)
	}
	rows.Close()

	revisions, autosaves, zeroRevDates, emptyGUIDs := 0, 0, 0, 0
	check := func(p domain.Post) {
		r := mapper.Revision(ctx, p, true)
		_ = mapper.Revision(ctx, p, false)
		if r.Date == nil || r.DateGMT == nil || r.Modified == nil || r.ModifiedGMT == nil {
			zeroRevDates++
		}
		if p.GUID == "" {
			emptyGUIDs++
		}
	}
	for _, parent := range parents {
		list, err := repos.RevisionBrowser.ListRevisionPosts(ctx, parent, false)
		if err != nil {
			t.Fatalf("ListRevisionPosts(%d): %v", parent, err)
		}
		for _, p := range list {
			revisions++
			check(p)
		}
		autos, err := repos.RevisionBrowser.AutosavesOf(ctx, parent)
		if err != nil {
			t.Fatalf("AutosavesOf(%d): %v", parent, err)
		}
		for _, p := range autos {
			autosaves++
			check(p)
		}
	}
	t.Logf("M25 real-DB check: prefix=%s comments=%d comment_zero_dates=%d unknown_comment_approved=%d "+
		"parents=%d revisions=%d autosaves=%d revision_zero_dates=%d revision_empty_guids=%d",
		prefix, len(comments), zeroCommentDates, unknownApproved, len(parents), revisions, autosaves, zeroRevDates, emptyGUIDs)
}

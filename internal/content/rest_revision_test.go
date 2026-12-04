package content

import (
	"context"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
)

// M25 Req 9.1-9.2: the revision view model.
func TestRESTMapperRevision(t *testing.T) {
	m, _, _, _ := newTestMapper()
	d := time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)
	p := domain.Post{
		ID: 7, Author: 3, Date: d, DateGMT: time.Time{}, Modified: d, ModifiedGMT: d,
		ParentID: 5, Slug: "5-revision-v1", GUID: "g", Title: "T",
		Content: "<!-- wp:paragraph --><p>c</p><!-- /wp:paragraph -->", Excerpt: "ex",
	}
	view := m.Revision(context.Background(), p, false)
	if view.DateGMT != nil {
		t.Errorf("zero date_gmt = %v, want nil", *view.DateGMT)
	}
	if view.Date == nil || *view.Date != "2024-05-01T10:00:00" {
		t.Errorf("date = %v", view.Date)
	}
	if view.Content.Rendered != "<p>c</p>" || view.Content.Raw != nil || view.Title.Raw != nil {
		t.Errorf("view content/title = %+v / %+v", view.Content, view.Title)
	}
	if view.Excerpt.Rendered != "<p>ex</p>" {
		t.Errorf("excerpt rendered = %q", view.Excerpt.Rendered)
	}
	if view.Meta == nil || len(view.Meta) != 0 || view.Parent != 5 || view.Author != 3 {
		t.Errorf("meta/parent/author = %v/%d/%d", view.Meta, view.Parent, view.Author)
	}
	edit := m.Revision(context.Background(), p, true)
	if edit.Content.Raw == nil || *edit.Content.Raw != p.Content || edit.GUID.Raw == nil || *edit.GUID.Raw != "g" || *edit.Excerpt.Raw != "ex" {
		t.Errorf("edit raw = %+v", edit)
	}
	p.Excerpt = ""
	if got := m.Revision(context.Background(), p, false).Excerpt.Rendered; got != "" {
		t.Errorf("empty excerpt rendered = %q, want empty (no automatic excerpt)", got)
	}
}

package content

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/sanitize"
)

// memComments is an in-memory store that implements the four comment ports the
// service uses, with the semantics the storage contract pins: Update never
// writes the status, Delete re-parents replies and drops the row.
type memComments struct {
	rows    map[int64]domain.Comment
	meta    *fakeCommentMeta
	updates int
	deletes []int64
}

func newMemComments(cs ...domain.Comment) *memComments {
	m := &memComments{rows: map[int64]domain.Comment{}, meta: &fakeCommentMeta{}}
	for _, c := range cs {
		m.rows[c.ID] = c
	}
	return m
}

func (m *memComments) List(context.Context, domain.CommentFilter) ([]domain.Comment, error) {
	return nil, nil
}
func (m *memComments) Count(context.Context, domain.CommentFilter) (int, error) { return 0, nil }
func (m *memComments) ByID(_ context.Context, id int64) (domain.Comment, error) {
	c, ok := m.rows[id]
	if !ok {
		return domain.Comment{}, domain.ErrNotFound
	}
	return c, nil
}
func (m *memComments) Create(context.Context, domain.Comment) (int64, error) { return 0, nil }
func (m *memComments) UpdateStatus(_ context.Context, id int64, status string) error {
	c, ok := m.rows[id]
	if !ok {
		return domain.ErrNotFound
	}
	c.Status = status
	m.rows[id] = c
	return nil
}
func (m *memComments) Update(_ context.Context, c domain.Comment) error {
	old, ok := m.rows[c.ID]
	if !ok {
		return domain.ErrNotFound
	}
	c.Status = old.Status
	m.rows[c.ID] = c
	m.updates++
	return nil
}
func (m *memComments) Delete(_ context.Context, id int64) error {
	old, ok := m.rows[id]
	if !ok {
		return domain.ErrNotFound
	}
	for k, c := range m.rows {
		if c.Parent == id {
			c.Parent = old.Parent
			m.rows[k] = c
		}
	}
	delete(m.rows, id)
	m.deletes = append(m.deletes, id)
	return nil
}

var cuT0 = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

func cuSeed() []domain.Comment {
	base := func(id, parent int64) domain.Comment {
		return domain.Comment{
			ID: id, PostID: 5, Parent: parent, Author: "Au", AuthorEmail: "a@example.test",
			AuthorURL: "https://a.example.test/", AuthorIP: "198.51.100.7", Agent: "UA/1",
			Content: "<p>hello</p>", Status: "1", Date: cuT0, DateGMT: cuT0, UserID: 0,
		}
	}
	other := base(20, 0)
	other.PostID = 6
	return []domain.Comment{base(1, 0), base(2, 1), base(3, 2), base(4, 2), base(10, 0), other}
}

func cuService(t *testing.T, withEditor bool) (*CommentService, *memComments) {
	t.Helper()
	m := newMemComments(cuSeed()...)
	posts := &fakePostWriter{store: map[int64]domain.Post{
		5: {ID: 5, Type: "post", Status: "publish"},
		6: {ID: 6, Type: "post", Status: "publish"},
		7: {ID: 7, Type: "post", Status: "publish"},
	}}
	svc := NewCommentService(m, m, m.meta, posts, nil, nil)
	if withEditor {
		svc = svc.WithEditor(m)
	}
	return svc, m
}

func sp(s string) *string       { return &s }
func ip(i int64) *int64         { return &i }
func tp(t time.Time) *time.Time { return &t }

func TestCommentUpdateAppliesEachField(t *testing.T) {
	when := time.Date(2022, 3, 4, 5, 6, 7, 0, time.FixedZone("x", 3600))
	cases := map[string]struct {
		patch CommentPatch
		check func(domain.Comment) bool
	}{
		"post":   {CommentPatch{PostID: ip(7)}, func(c domain.Comment) bool { return c.PostID == 7 }},
		"parent": {CommentPatch{Parent: ip(10)}, func(c domain.Comment) bool { return c.Parent == 10 && c.PostID == 5 }},
		"user":   {CommentPatch{UserID: ip(9)}, func(c domain.Comment) bool { return c.UserID == 9 }},
		"author": {CommentPatch{Author: sp("N")}, func(c domain.Comment) bool { return c.Author == "N" }},
		"email":  {CommentPatch{AuthorEmail: sp("n@example.test")}, func(c domain.Comment) bool { return c.AuthorEmail == "n@example.test" }},
		"url":    {CommentPatch{AuthorURL: sp("https://n.example.test/")}, func(c domain.Comment) bool { return c.AuthorURL == "https://n.example.test/" }},
		"ip":     {CommentPatch{AuthorIP: sp("203.0.113.1")}, func(c domain.Comment) bool { return c.AuthorIP == "203.0.113.1" }},
		"agent":  {CommentPatch{Agent: sp("UA/2")}, func(c domain.Comment) bool { return c.Agent == "UA/2" }},
		"content": {CommentPatch{Content: sp("  <p>new</p>  ")}, func(c domain.Comment) bool {
			return strings.TrimSpace(c.Content) == c.Content && strings.Contains(c.Content, "new")
		}},
		"date": {CommentPatch{Date: tp(when)}, func(c domain.Comment) bool {
			return c.Date.Equal(when) && c.DateGMT.Equal(when.UTC()) && c.DateGMT.Location() == time.UTC
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, m := cuService(t, true)
			before := m.rows[2]
			got, err := svc.Update(context.Background(), sanitize.Anonymous(), 2, tc.patch)
			if err != nil {
				t.Fatalf("Update: %v", err)
			}
			if !tc.check(got) {
				t.Errorf("patch not applied: %+v", got)
			}
			if got.Status != before.Status || got.ID != 2 {
				t.Errorf("status/id changed: %+v", got)
			}
			if !reflectEqualExcept(before, got, name) {
				t.Errorf("unrelated fields changed:\n before %+v\n after  %+v", before, got)
			}
		})
	}
}

// reflectEqualExcept reports whether before and after agree on every field the
// patch named by key did not target.
func reflectEqualExcept(before, after domain.Comment, key string) bool {
	zero := func(c domain.Comment) domain.Comment {
		switch key {
		case "post":
			c.PostID = 0
		case "parent":
			c.Parent = 0
		case "user":
			c.UserID = 0
		case "author":
			c.Author = ""
		case "email":
			c.AuthorEmail = ""
		case "url":
			c.AuthorURL = ""
		case "ip":
			c.AuthorIP = ""
		case "agent":
			c.Agent = ""
		case "content":
			c.Content = ""
		case "date":
			c.Date, c.DateGMT = time.Time{}, time.Time{}
		}
		return c
	}
	return zero(before) == zero(after)
}

func TestCommentUpdateNilPatchChangesNothing(t *testing.T) {
	// P3: for every comment and an empty patch the stored row is unchanged.
	prop := func(pick uint8) bool {
		svc, m := cuService(t, true)
		ids := []int64{1, 2, 3, 4, 10, 20}
		id := ids[int(pick)%len(ids)]
		before := m.rows[id]
		got, err := svc.Update(context.Background(), sanitize.Anonymous(), id, CommentPatch{})
		return err == nil && got == before && m.rows[id] == before
	}
	if err := quick.Check(prop, &quick.Config{Rand: rand.New(rand.NewSource(25)), MaxCount: 30}); err != nil {
		t.Error(err)
	}
}

func TestCommentUpdateSanitizesByTier(t *testing.T) {
	const raw = `<p>hi</p><script>alert(1)</script>`
	svc, _ := cuService(t, true)
	got, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, CommentPatch{Content: sp(raw)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if strings.Contains(got.Content, "<script") {
		t.Errorf("anonymous tier kept <script>: %q", got.Content)
	}
	priv := auth.NewPrincipal(3, "u", []string{"unfiltered_html"})
	got, err = svc.Update(context.Background(), sanitize.For(priv), 1, CommentPatch{Content: sp(raw)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !strings.Contains(got.Content, "<script") {
		t.Errorf("unfiltered_html tier lost <script>: %q", got.Content)
	}
}

func TestCommentUpdateEmptyAfterSanitize(t *testing.T) {
	svc, m := cuService(t, true)
	before := m.rows[1]
	for _, in := range []string{"", "   ", "<script>x</script>"} {
		_, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, CommentPatch{Content: sp(in), Author: sp("changed")})
		if !errors.Is(err, ErrCommentEmpty) {
			t.Errorf("content %q: err = %v, want ErrCommentEmpty", in, err)
		}
	}
	if m.rows[1] != before || m.updates != 0 {
		t.Errorf("a rejected update wrote: %+v updates=%d", m.rows[1], m.updates)
	}
}

func TestCommentUpdateParentRules(t *testing.T) {
	cases := []struct {
		name   string
		id     int64
		parent int64
		want   error
		wantP  int64
	}{
		{"self", 1, 1, ErrCommentParentInvalid, 0},
		{"child as parent (cycle)", 1, 2, ErrCommentParentInvalid, 0},
		{"deep descendant (cycle)", 1, 3, ErrCommentParentInvalid, 0},
		{"other post", 2, 20, ErrCommentParentInvalid, 1},
		{"missing", 2, 999, ErrCommentParentInvalid, 1},
		{"clear", 2, 0, nil, 0},
		{"valid sibling", 3, 4, nil, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, m := cuService(t, true)
			got, err := svc.Update(context.Background(), sanitize.Anonymous(), tc.id, CommentPatch{Parent: ip(tc.parent)})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if m.updates != 0 {
					t.Errorf("rejected update wrote")
				}
				return
			}
			if got.Parent != tc.wantP {
				t.Errorf("Parent = %d, want %d", got.Parent, tc.wantP)
			}
		})
	}
}

func TestCommentUpdateParentChecksNewPost(t *testing.T) {
	// The parent check uses the patched post: parent 20 lives on post 6.
	svc, _ := cuService(t, true)
	got, err := svc.Update(context.Background(), sanitize.Anonymous(), 2, CommentPatch{PostID: ip(6), Parent: ip(20)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.PostID != 6 || got.Parent != 20 {
		t.Errorf("got post=%d parent=%d", got.PostID, got.Parent)
	}
}

func TestCommentUpdatePostMissing(t *testing.T) {
	svc, m := cuService(t, true)
	_, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, CommentPatch{PostID: ip(404)})
	if !errors.Is(err, ErrCommentPostInvalid) {
		t.Fatalf("err = %v, want ErrCommentPostInvalid", err)
	}
	if m.updates != 0 {
		t.Error("rejected update wrote")
	}
}

func TestCommentUpdateByteLimits(t *testing.T) {
	cases := []struct {
		code  string
		limit int
		patch func(string) CommentPatch
	}{
		{"comment_author_column_length", 245, func(s string) CommentPatch { return CommentPatch{Author: &s} }},
		{"comment_author_email_column_length", 100, func(s string) CommentPatch { return CommentPatch{AuthorEmail: &s} }},
		{"comment_author_url_column_length", 200, func(s string) CommentPatch { return CommentPatch{AuthorURL: &s} }},
		{"comment_content_column_length", 65525, func(s string) CommentPatch { return CommentPatch{Content: &s} }},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			svc, m := cuService(t, true)
			if _, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, tc.patch(strings.Repeat("a", tc.limit))); err != nil {
				t.Fatalf("at the limit: %v", err)
			}
			m.updates = 0
			_, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, tc.patch(strings.Repeat("a", tc.limit+1)))
			var le *CommentLengthError
			if !errors.As(err, &le) || le.Code != tc.code {
				t.Fatalf("over the limit: err = %v, want *CommentLengthError{%s}", err, tc.code)
			}
			if m.updates != 0 {
				t.Error("rejected update wrote")
			}
		})
	}
	// Byte length, not rune count: 123 three-byte runes are 369 bytes.
	svc, _ := cuService(t, true)
	_, err := svc.Update(context.Background(), sanitize.Anonymous(), 1, CommentPatch{Author: sp(strings.Repeat("€", 82))})
	var le *CommentLengthError
	if !errors.As(err, &le) {
		t.Errorf("82 x 3-byte runes (246 bytes): err = %v, want length error", err)
	}
}

func TestCommentUpdateMissingAndUnavailable(t *testing.T) {
	svc, _ := cuService(t, true)
	if _, err := svc.Update(context.Background(), sanitize.Anonymous(), 999, CommentPatch{Author: sp("x")}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing: err = %v, want ErrNotFound", err)
	}
	bare, _ := cuService(t, false)
	if bare.HasEditor() {
		t.Error("HasEditor() = true without WithEditor")
	}
	if _, err := bare.Update(context.Background(), sanitize.Anonymous(), 1, CommentPatch{Author: sp("x")}); !errors.Is(err, ErrCommentEditorUnavailable) {
		t.Errorf("Update without editor: err = %v", err)
	}
	if _, err := bare.Delete(context.Background(), 1); !errors.Is(err, ErrCommentEditorUnavailable) {
		t.Errorf("Delete without editor: err = %v", err)
	}
	if !svc.HasEditor() {
		t.Error("HasEditor() = false with WithEditor")
	}
}

func TestCommentSetStatusTable(t *testing.T) {
	cases := []struct {
		name        string
		start, in   string
		wantChanged bool
		wantStatus  string
	}{
		{"approved from hold", "0", "approved", true, "1"},
		{"approve from hold", "0", "approve", true, "1"},
		{"1 from hold", "0", "1", true, "1"},
		{"approved when approved", "1", "approved", false, "1"},
		{"hold from approved", "1", "hold", true, "0"},
		{"0 from approved", "1", "0", true, "0"},
		{"hold when hold", "0", "hold", false, "0"},
		{"spam from approved", "1", "spam", true, "spam"},
		{"spam when spam", "spam", "spam", false, "spam"},
		{"trash from approved", "1", "trash", true, "trash"},
		{"trash when trash", "trash", "trash", false, "trash"},
		{"unspam from spam", "spam", "unspam", true, "0"},
		{"unspam always runs", "1", "unspam", true, "0"},
		{"untrash always runs", "0", "untrash", true, "0"},
		{"unknown", "1", "bogus", false, "1"},
		{"empty", "1", "", false, "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, m := cuService(t, true)
			c := m.rows[1]
			c.Status = tc.start
			m.rows[1] = c
			changed, err := svc.SetStatus(context.Background(), 1, tc.in)
			if err != nil {
				t.Fatalf("SetStatus: %v", err)
			}
			if changed != tc.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tc.wantChanged)
			}
			if got := m.rows[1].Status; got != tc.wantStatus {
				t.Errorf("status = %q, want %q", got, tc.wantStatus)
			}
		})
	}
}

func TestCommentSetStatusTrashMeta(t *testing.T) {
	svc, m := cuService(t, true)
	if _, err := svc.SetStatus(context.Background(), 1, "trash"); err != nil {
		t.Fatal(err)
	}
	if v := m.meta.values[1][wpTrashMetaStatus]; v != "1" {
		t.Errorf("%s = %q, want 1", wpTrashMetaStatus, v)
	}
	if m.meta.values[1][wpTrashMetaTime] == "" {
		t.Errorf("%s not written", wpTrashMetaTime)
	}
	if _, err := svc.SetStatus(context.Background(), 1, "untrash"); err != nil {
		t.Fatal(err)
	}
	if got := m.rows[1].Status; got != "1" {
		t.Errorf("status after untrash = %q, want the pre-trash 1", got)
	}
	if _, ok := m.meta.values[1][wpTrashMetaStatus]; ok {
		t.Errorf("%s still present after untrash", wpTrashMetaStatus)
	}
	if _, ok := m.meta.values[1][wpTrashMetaTime]; ok {
		t.Errorf("%s still present after untrash", wpTrashMetaTime)
	}
}

func TestCommentSetStatusMissing(t *testing.T) {
	svc, _ := cuService(t, true)
	if _, err := svc.SetStatus(context.Background(), 999, "approve"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestCommentSetStatusProperty(t *testing.T) {
	// P2: for every recognized value, SetStatus then ByID shows the requested status.
	values := []struct{ in, want string }{
		{"approved", "1"}, {"approve", "1"}, {"1", "1"}, {"hold", "0"}, {"0", "0"},
		{"spam", "spam"}, {"unspam", "0"}, {"trash", "trash"}, {"untrash", "0"},
	}
	starts := []string{"1", "0", "spam"}
	prop := func(v, s uint8) bool {
		svc, m := cuService(t, true)
		c := m.rows[1]
		c.Status = starts[int(s)%len(starts)]
		m.rows[1] = c
		pick := values[int(v)%len(values)]
		if _, err := svc.SetStatus(context.Background(), 1, pick.in); err != nil {
			return false
		}
		got, err := svc.ByID(context.Background(), 1)
		return err == nil && got.Status == pick.want
	}
	if err := quick.Check(prop, &quick.Config{Rand: rand.New(rand.NewSource(25)), MaxCount: 100}); err != nil {
		t.Error(err)
	}
}

func TestCommentDelete(t *testing.T) {
	svc, m := cuService(t, true)
	before := m.rows[2]
	got, err := svc.Delete(context.Background(), 2)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got != before {
		t.Errorf("returned %+v, want the earlier row %+v", got, before)
	}
	if _, ok := m.rows[2]; ok {
		t.Error("comment still stored")
	}
	if m.rows[3].Parent != 1 || m.rows[4].Parent != 1 {
		t.Errorf("replies not re-parented: %d %d", m.rows[3].Parent, m.rows[4].Parent)
	}
	if _, err := svc.Delete(context.Background(), 2); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete err = %v, want ErrNotFound", err)
	}
}

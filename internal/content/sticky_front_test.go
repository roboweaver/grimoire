package content

import (
	"context"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/php"
)

// mustSerialize encodes ids the way WordPress stores sticky_posts.
func mustSerialize(ids []int64) string {
	list := make([]int, 0, len(ids))
	for _, id := range ids {
		list = append(list, int(id))
	}
	out, err := php.Serialize(list)
	if err != nil {
		panic(err)
	}
	return out
}

func TestStickyIDs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []int64
	}{
		{"well formed", `a:2:{i:0;i:5;i:1;i:3;}`, []int64{5, 3}},
		{"empty array", `a:0:{}`, nil},
		{"empty string", ``, nil},
		{"garbage", `not serialized`, nil},
		{"string element dropped", `a:2:{i:0;i:5;i:1;s:1:"x";}`, []int64{5}},
		{"negative and zero dropped", `a:3:{i:0;i:-4;i:1;i:0;i:2;i:7;}`, []int64{7}},
		{"duplicates removed", `a:3:{i:0;i:5;i:1;i:3;i:2;i:5;}`, []int64{5, 3}},
		{"not an array", `i:5;`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := StickyIDs(tc.raw)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("StickyIDs(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

// stickyRepo serves PublishedByID from a map, so off-page fetches can differ.
type stickyRepo struct {
	*fakePostRepo
	byID map[int64]domain.Post
}

func (f *stickyRepo) PublishedByID(ctx context.Context, id int64, types ...string) (domain.Post, error) {
	if p, ok := f.byID[id]; ok {
		return p, nil
	}
	return domain.Post{}, domain.ErrNotFound
}

func stickyPost(id int64, typ string, day int) domain.Post {
	return domain.Post{ID: id, Type: typ, Date: time.Date(2024, 1, day, 0, 0, 0, 0, time.UTC)}
}

func ids(posts []domain.Post) []int64 {
	out := make([]int64, 0, len(posts))
	for _, p := range posts {
		out = append(out, p.ID)
	}
	return out
}

func newStickySvc(natural []domain.Post, others map[int64]domain.Post, total int) *PostService {
	repo := &stickyRepo{fakePostRepo: &fakePostRepo{recentPosts: natural}, byID: others}
	return NewPostService(repo).WithCounter(&fakePostCounter{count: total})
}

func TestRecentPageStickyOrdering(t *testing.T) {
	natural := []domain.Post{stickyPost(10, "post", 20), stickyPost(11, "post", 19), stickyPost(12, "post", 18), stickyPost(13, "post", 17)}
	others := map[int64]domain.Post{
		50: stickyPost(50, "post", 5),
		51: stickyPost(51, "post", 9),
		52: stickyPost(52, "page", 12), // page type: dropped
		// 53 missing, 54 draft: both absent from the map.
	}
	svc := newStickySvc(natural, others, 40)
	// 12 and 10 are on the page; 50, 51 off page; 52 page row, 53/54 unpublished.
	got, pg, err := svc.RecentPageSticky(context.Background(), 1, 10, []int64{12, 50, 52, 53, 54, 10, 51})
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{10, 12, 51, 50, 11, 13}
	if !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("order = %v, want %v", ids(got), want)
	}
	if pg.Total != 40 {
		t.Fatalf("Total = %d, want 40", pg.Total)
	}
}

func TestRecentPageStickyUnchanged(t *testing.T) {
	natural := []domain.Post{stickyPost(10, "post", 20), stickyPost(11, "post", 19)}
	others := map[int64]domain.Post{50: stickyPost(50, "post", 5)}
	svc := newStickySvc(natural, others, 20)
	for name, tc := range map[string]struct {
		page   int
		sticky []int64
	}{"page 2": {2, []int64{50, 11}}, "empty list": {1, nil}} {
		t.Run(name, func(t *testing.T) {
			got, _, err := svc.RecentPageSticky(context.Background(), tc.page, 10, tc.sticky)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids(got), []int64{10, 11}) {
				t.Fatalf("got %v, want natural order", ids(got))
			}
		})
	}
}

func TestRecentPageStickyTieBreakByID(t *testing.T) {
	others := map[int64]domain.Post{60: stickyPost(60, "post", 3), 61: stickyPost(61, "post", 3)}
	svc := newStickySvc([]domain.Post{stickyPost(10, "post", 20)}, others, 3)
	got, _, err := svc.RecentPageSticky(context.Background(), 1, 10, []int64{60, 61})
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{61, 60, 10}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("got %v, want %v", ids(got), want)
	}
}

// P2: every natural row appears exactly once and every valid sticky row exactly
// once, whatever the sticky list holds.
func TestRecentPageStickyNoDuplicatesProperty(t *testing.T) {
	prop := func(naturalN uint8, rawSticky []uint8) bool {
		n := int(naturalN%12) + 1
		var natural []domain.Post
		for i := 0; i < n; i++ {
			natural = append(natural, stickyPost(int64(i+1), "post", 28-i))
		}
		others := map[int64]domain.Post{}
		for id := int64(13); id < 20; id++ {
			others[id] = stickyPost(id, "post", int(id%27)+1)
		}
		var sticky []int64
		for _, b := range rawSticky {
			sticky = append(sticky, int64(b%24)) // includes 0, valid, and missing ids
		}
		sticky = StickyIDs(mustSerialize(sticky))
		svc := newStickySvc(natural, others, 100)
		got, _, err := svc.RecentPageSticky(context.Background(), 1, 10, sticky)
		if err != nil {
			return false
		}
		seen := map[int64]int{}
		for _, p := range got {
			seen[p.ID]++
		}
		for id, c := range seen {
			if c != 1 {
				return false
			}
			_ = id
		}
		for _, p := range natural {
			if seen[p.ID] != 1 {
				return false
			}
		}
		for _, id := range sticky {
			if _, ok := others[id]; ok && seen[id] != 1 {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 300, Rand: rand.New(rand.NewSource(26))}); err != nil {
		t.Fatal(err)
	}
}

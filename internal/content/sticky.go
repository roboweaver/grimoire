package content

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/php"
)

// StickyIDs parses the sticky_posts option value. Malformed input, non-integer
// values and non-positive ids are dropped, duplicates are removed, and the
// remaining ids keep the option's own order.
func StickyIDs(raw string) []int64 {
	v, err := php.Unserialize(raw)
	if err != nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	type entry struct {
		key int
		id  int64
	}
	entries := make([]entry, 0, len(m))
	for k, raw := range m {
		key, kerr := strconv.Atoi(k)
		if kerr != nil {
			continue
		}
		var id int64
		switch n := raw.(type) {
		case int:
			id = int64(n)
		case int64:
			id = n
		default:
			continue
		}
		if id < 1 {
			continue
		}
		entries = append(entries, entry{key, id})
	}
	slices.SortFunc(entries, func(a, b entry) int { return a.key - b.key })
	var out []int64
	seen := map[int64]bool{}
	for _, e := range entries {
		if !seen[e.id] {
			seen[e.id] = true
			out = append(out, e.id)
		}
	}
	return out
}

// RecentPageSticky is RecentPage with WordPress's sticky rule applied on page 1:
// sticky rows already on the page move to the front in page order, then the
// remaining published sticky posts follow, newest first, then the rest of the
// page. Page 2 and later, and an empty sticky list, return RecentPage's result.
// Page is RecentPage's, so totals do not change and the first page may hold more
// than perPage rows.
func (s *PostService) RecentPageSticky(ctx context.Context, page, perPage int, sticky []int64) ([]domain.Post, Page, error) {
	posts, pg, err := s.RecentPage(ctx, page, perPage)
	if err != nil || pg.Page != 1 || len(sticky) == 0 {
		return posts, pg, err
	}
	want := make(map[int64]bool, len(sticky))
	for _, id := range sticky {
		want[id] = true
	}
	onPage := make(map[int64]bool, len(posts))
	var front, rest []domain.Post
	for _, p := range posts {
		onPage[p.ID] = true
		if want[p.ID] {
			front = append(front, p)
		} else {
			rest = append(rest, p)
		}
	}
	var off []domain.Post
	fetched := map[int64]bool{}
	for _, id := range sticky {
		if onPage[id] || fetched[id] {
			continue
		}
		fetched[id] = true
		p, err := s.PublishedByID(ctx, id)
		if errors.Is(err, domain.ErrNotFound) || (err == nil && p.Type != "post") {
			continue
		}
		if err != nil {
			return nil, Page{}, err
		}
		off = append(off, p)
	}
	slices.SortStableFunc(off, func(a, b domain.Post) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		switch {
		case a.ID > b.ID:
			return -1
		case a.ID < b.ID:
			return 1
		}
		return 0
	})
	out := make([]domain.Post, 0, len(posts)+len(off))
	out = append(out, front...)
	out = append(out, off...)
	out = append(out, rest...)
	return out, pg, nil
}

package content

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
)

// capturedPermalinks mirrors internal/web/testdata/wp/permalinks_category.json,
// recorded from a real WordPress 7.2 site (M27 task 3.5; provenance.json).
type capturedPermalinks struct {
	DefaultCategory int64 `json:"default_category"`
	Terms           []struct {
		ID     int64  `json:"id"`
		Slug   string `json:"slug"`
		Parent int64  `json:"parent"`
	} `json:"terms"`
	Users []struct {
		ID       int64  `json:"id"`
		Nicename string `json:"nicename"`
	} `json:"users"`
	Posts []struct {
		ID         int64   `json:"id"`
		Slug       string  `json:"slug"`
		Author     int64   `json:"author"`
		Date       string  `json:"date"`
		Categories []int64 `json:"categories"`
	} `json:"posts"`
	Links map[string]map[string]string `json:"links"`
}

// TestPermalinkCategoryAgainstCapture seeds the captured rows and requires
// grimoire's computed path to equal the path of WordPress's REST link for the
// same post under each captured structure.
func TestPermalinkCategoryAgainstCapture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "web", "testdata", "wp", "permalinks_category.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c capturedPermalinks
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	var graph []domain.Term
	for _, term := range c.Terms {
		graph = append(graph, catTerm(term.ID, term.Parent, term.Slug))
	}
	assigned := map[int64][]int64{}
	for _, p := range c.Posts {
		assigned[p.ID] = p.Categories
	}
	n := 0
	for structure, links := range c.Links {
		st := mustParse(t, structure)
		for _, p := range c.Posts {
			want, ok := links[strconv.FormatInt(p.ID, 10)]
			if !ok {
				continue
			}
			f := newPathFixture(assigned, graph...)
			f.opts.values["default_category"] = strconv.FormatInt(c.DefaultCategory, 10)
			f.users.byID = map[int64]domain.User{}
			for _, u := range c.Users {
				f.users.byID[u.ID] = domain.User{ID: u.ID, Nicename: u.Nicename}
			}
			date, err := time.Parse("2006-01-02T15:04:05", p.Date)
			if err != nil {
				t.Fatal(err)
			}
			post := domain.Post{ID: p.ID, Type: "post", Slug: p.Slug, Author: p.Author, Date: date}
			if err := f.enr.Enrich(context.Background(), st, &post); err != nil {
				t.Fatalf("%s post %d: %v", structure, p.ID, err)
			}
			got := st.Canonical(post)
			if w := strings.TrimPrefix(want, "https://example.test"); got != w {
				t.Errorf("%s post %d: grimoire %q, WordPress %q", structure, p.ID, got, w)
			}
			n++
		}
	}
	if n == 0 {
		t.Fatal("no captured links compared")
	}
}

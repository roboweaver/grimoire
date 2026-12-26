package main

import (
	"strings"
	"testing"

	"github.com/roboweaver/grimoire/internal/routing"
)

func TestCheckAdminPathCollisions(t *testing.T) {
	parse := func(t *testing.T, structure, catBase string) routing.Structure {
		t.Helper()
		st, err := routing.Parse(structure, catBase, "")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	types := []routing.TypeRoute{{Name: "book", Slug: "library", ArchiveSlug: "shelf", WithFront: false}}
	taxes := []routing.TaxRoute{{Name: "genre", Slug: "genres"}}

	cases := []struct {
		name      string
		path      string
		structure string
		catBase   string
		wantErr   string // substring; "" means accepted
	}{
		{"default vs plain", "/grimoire-admin", "/%postname%/", "", ""},
		{"front literal", "/blog", "/blog/%postname%/", "", "permalink structure"},
		{"front literal multi-segment admin", "/blog/console", "/blog/%postname%/", "", "permalink structure"},
		{"no front", "/blog", "/%postname%/", "", ""},
		{"category base", "/topics", "/%postname%/", "topics", "category base"},
		{"default category base", "/category", "/%postname%/", "", "category base"},
		{"author base", "/author", "/%postname%/", "", "author base"},
		{"custom type slug", "/library", "/%postname%/", "", "post type"},
		{"custom type archive", "/shelf", "/%postname%/", "", "post type"},
		{"custom taxonomy slug", "/genres", "/%postname%/", "", "taxonomy"},
		{"legacy admin is allowed", "/admin", "/%author%/%postname%/", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := parse(t, c.structure, c.catBase).WithCustomTypes(types, taxes)
			err := checkAdminPath(c.path, st, types, taxes)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("checkAdminPath(%q) = %v, want nil", c.path, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) || !strings.Contains(err.Error(), "admin.path") {
				t.Fatalf("checkAdminPath(%q) = %v, want an admin.path error mentioning %q", c.path, err, c.wantErr)
			}
		})
	}
}

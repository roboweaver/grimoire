package content

import (
	"context"
	"errors"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
)

// pcPrincipals is the capability matrix of principals the post-row helpers are
// checked against. The last one holds a custom capability family.
func pcPrincipals() map[string]auth.Principal {
	return map[string]auth.Principal{
		"none":        {},
		"subscriber":  actor(auth.RoleSubscriber, 2),
		"contributor": actor(auth.RoleContributor, 2),
		"author":      actor(auth.RoleAuthor, 2),
		"editor":      actor(auth.RoleEditor, 2),
		"admin":       actor(auth.RoleAdministrator, 2),
		"custom": auth.NewPrincipal(2, "u", []string{
			"edit_products", "edit_others_products", "delete_products", "delete_others_products",
		}),
	}
}

func pcRows() []domain.Post {
	var rows []domain.Post
	for _, typ := range []string{"post", "page", "product", "shop_order"} {
		for _, status := range []string{"publish", "private", "draft"} {
			for _, author := range []int64{2, 3} {
				rows = append(rows, domain.Post{ID: 9, Type: typ, Status: status, Author: author})
			}
		}
	}
	return rows
}

func TestCanEditPostRowAgreesWithAuthorizeParent(t *testing.T) {
	reg := ptcRegistry(t)
	for pname, p := range pcPrincipals() {
		for _, row := range pcRows() {
			posts := &fakePostWriter{store: map[int64]domain.Post{row.ID: row}}
			svc := NewRevisionWriteService(&fakeRevisionWriter{}, posts, -1, WithRevisionRegistry(reg))
			_, err := svc.List(context.Background(), p, row.ID)
			want := !errors.Is(err, domain.ErrNotFound)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("List: %v", err)
			}
			if got := CanEditPostRow(reg, p, row); got != want {
				t.Errorf("CanEditPostRow(%s, type=%s status=%s author=%d) = %v, authorizeParent allows %v",
					pname, row.Type, row.Status, row.Author, got, want)
			}
		}
	}
}

func TestCanEditPostRowKnownCells(t *testing.T) {
	reg := ptcRegistry(t)
	ps := pcPrincipals()
	cases := []struct {
		who  string
		row  domain.Post
		want bool
	}{
		{"none", domain.Post{Type: "post", Status: "draft", Author: 0}, false},
		{"subscriber", domain.Post{Type: "post", Status: "draft", Author: 2}, false},
		{"contributor", domain.Post{Type: "post", Status: "draft", Author: 2}, true},
		{"contributor", domain.Post{Type: "post", Status: "publish", Author: 2}, false},
		{"author", domain.Post{Type: "post", Status: "publish", Author: 2}, true},
		{"author", domain.Post{Type: "post", Status: "publish", Author: 3}, false},
		{"editor", domain.Post{Type: "page", Status: "publish", Author: 3}, true},
		{"admin", domain.Post{Type: "post", Status: "private", Author: 3}, true},
		{"admin", domain.Post{Type: "product", Status: "draft", Author: 3}, false}, // no edit_products family
		{"custom", domain.Post{Type: "product", Status: "draft", Author: 3}, true},
		{"custom", domain.Post{Type: "post", Status: "draft", Author: 3}, false},
		{"admin", domain.Post{Type: "shop_order", Status: "draft", Author: 2}, false},
	}
	for _, c := range cases {
		if got := CanEditPostRow(reg, ps[c.who], c.row); got != c.want {
			t.Errorf("CanEditPostRow(%s, %+v) = %v, want %v", c.who, c.row, got, c.want)
		}
	}
}

func TestCanDeletePostRow(t *testing.T) {
	reg := ptcRegistry(t)
	ps := pcPrincipals()
	cases := []struct {
		who  string
		row  domain.Post
		want bool
	}{
		{"none", domain.Post{Type: "post", Status: "draft", Author: 0}, false},
		{"subscriber", domain.Post{Type: "post", Status: "draft", Author: 2}, false},
		{"contributor", domain.Post{Type: "post", Status: "draft", Author: 2}, true},
		{"contributor", domain.Post{Type: "post", Status: "publish", Author: 2}, false},
		{"author", domain.Post{Type: "post", Status: "publish", Author: 2}, true},
		{"author", domain.Post{Type: "post", Status: "draft", Author: 3}, false},
		{"editor", domain.Post{Type: "page", Status: "private", Author: 3}, true},
		{"custom", domain.Post{Type: "product", Status: "draft", Author: 3}, true},
		{"custom", domain.Post{Type: "product", Status: "publish", Author: 3}, false},
		{"admin", domain.Post{Type: "shop_order", Status: "draft", Author: 2}, false},
	}
	for _, c := range cases {
		if got := CanDeletePostRow(reg, ps[c.who], c.row); got != c.want {
			t.Errorf("CanDeletePostRow(%s, %+v) = %v, want %v", c.who, c.row, got, c.want)
		}
	}
}

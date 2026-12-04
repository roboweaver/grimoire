package content

import (
	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
)

// CanEditPostRow reports whether actor may edit the row p, using p's type to
// pick the capability family. False for a type no write service manages. It
// evaluates the same expression RevisionWriteService.authorizeParent does.
func CanEditPostRow(reg *registry.Registry, actor auth.Principal, p domain.Post) bool {
	if !WritableType(reg, p.Type) {
		return false
	}
	suffix, _, _ := CapabilitySuffixFor(reg, p.Type)
	return auth.CanEditPostSuffix(actor, suffix, p.Status, p.Author)
}

// CanDeletePostRow is the delete_* counterpart of CanEditPostRow.
func CanDeletePostRow(reg *registry.Registry, actor auth.Principal, p domain.Post) bool {
	if !WritableType(reg, p.Type) {
		return false
	}
	suffix, _, _ := CapabilitySuffixFor(reg, p.Type)
	return auth.CanDeletePostSuffix(actor, suffix, p.Status, p.Author)
}

package content

import "context"

// ProtectedExcerpt is WordPress's get_the_excerpt text for a locked row.
const ProtectedExcerpt = "There is no excerpt because this is a protected post."

type protectedRevealKey struct{}

// RevealProtected returns ctx marked so RESTMapper keeps a protected row's
// content.rendered and excerpt.rendered. Only the web layer calls it, after
// proving a password or an edit capability.
func RevealProtected(ctx context.Context) context.Context {
	return context.WithValue(ctx, protectedRevealKey{}, true)
}

// protectedRevealed reports whether ctx was marked by RevealProtected.
func protectedRevealed(ctx context.Context) bool {
	v, _ := ctx.Value(protectedRevealKey{}).(bool)
	return v
}

package content

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/routing"
)

// postAuthorReader is the one UserRepository method the enricher needs.
type postAuthorReader interface {
	ByID(ctx context.Context, id int64) (domain.User, error)
}

// PostPathEnricher fills the transient routing fields of a domain.Post
// (CategoryAncestry, AuthorNicename) that Structure.Canonical needs for the
// %category% and %author% tokens, so Canonical stays a pure function of the row.
//
// WordPress takes the primary category as the assigned category with the lowest
// term_id, builds its parent chain, and falls back to the default_category
// option's term when none is assigned (get_permalink, link-template.php).
type PostPathEnricher struct {
	terms domain.PostTermsRepository
	hier  domain.TermReader
	users postAuthorReader
	opts  *OptionService
}

// NewPostPathEnricher builds the enricher. users is a domain.UserRepository in
// production; only ByID is used.
func NewPostPathEnricher(terms domain.PostTermsRepository, hier domain.TermReader, users postAuthorReader, opts *OptionService) *PostPathEnricher {
	return &PostPathEnricher{terms: terms, hier: hier, users: users, opts: opts}
}

// Enrich fills p's transient fields for the tokens st uses. It runs no query
// for a structure without %category% or %author%, and none for a page (a page
// path ignores the structure). An unknown author or category leaves the field
// empty and is not an error: Canonical omits that segment. Any other failure is
// returned, so the caller never builds a path from half-filled fields.
func (e *PostPathEnricher) Enrich(ctx context.Context, st routing.Structure, p *domain.Post) error {
	if !st.Wide() || p.Type == "page" {
		return nil
	}
	memo := postPathMemoFrom(ctx)
	if st.UsesCategory() {
		anc, err := e.categoryAncestry(ctx, memo, p.ID)
		if err != nil {
			return err
		}
		p.CategoryAncestry = anc
	}
	if st.UsesAuthor() {
		nice, err := e.nicename(ctx, memo, p.Author)
		if err != nil {
			return err
		}
		p.AuthorNicename = nice
	}
	return nil
}

func (e *PostPathEnricher) categoryAncestry(ctx context.Context, memo *postPathMemo, postID int64) ([]string, error) {
	ids, err := e.terms.TermsForPost(ctx, postID, TaxonomyCategory)
	if err != nil {
		return nil, err
	}
	var id int64
	if len(ids) > 0 {
		// The repository orders by name; WordPress takes the lowest term_id.
		id = slices.Min(ids)
	} else if n, perr := strconv.ParseInt(e.defaultCategory(ctx, memo), 10, 64); perr == nil && n > 0 {
		id = n
	}
	if id == 0 {
		return nil, nil
	}
	h, err := e.hierarchy(ctx, memo)
	if err != nil {
		return nil, err
	}
	return h.Ancestry(id), nil
}

func (e *PostPathEnricher) hierarchy(ctx context.Context, memo *postPathMemo) (*TermHierarchy, error) {
	if memo == nil {
		return LoadTermHierarchy(ctx, e.hier, TaxonomyCategory)
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if memo.hier != nil {
		return memo.hier, nil
	}
	h, err := LoadTermHierarchy(ctx, e.hier, TaxonomyCategory)
	if err != nil {
		return nil, err
	}
	memo.hier = h
	return h, nil
}

func (e *PostPathEnricher) defaultCategory(ctx context.Context, memo *postPathMemo) string {
	if e.opts == nil {
		return ""
	}
	if memo == nil {
		return e.opts.Get(ctx, "default_category")
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if !memo.defaultSet {
		memo.defaultCat = e.opts.Get(ctx, "default_category")
		memo.defaultSet = true
	}
	return memo.defaultCat
}

func (e *PostPathEnricher) nicename(ctx context.Context, memo *postPathMemo, userID int64) (string, error) {
	if memo != nil {
		memo.mu.Lock()
		v, ok := memo.nicenames[userID]
		memo.mu.Unlock()
		if ok {
			return v, nil
		}
	}
	u, err := e.users.ByID(ctx, userID)
	nice := ""
	switch {
	case err == nil:
		nice = u.Nicename
	case errors.Is(err, domain.ErrNotFound):
	default:
		return "", err
	}
	if memo != nil {
		memo.mu.Lock()
		memo.nicenames[userID] = nice
		memo.mu.Unlock()
	}
	return nice, nil
}

// postPathMemo holds what one request reads more than once.
type postPathMemo struct {
	mu         sync.Mutex
	hier       *TermHierarchy
	defaultCat string
	defaultSet bool
	nicenames  map[int64]string
}

type postPathMemoKey struct{}

// WithPostPathMemo installs a request-scoped memo, so a REST collection of many
// posts loads the category hierarchy once and each author once. Enrich works
// without it, at one hierarchy read per call.
func WithPostPathMemo(ctx context.Context) context.Context {
	if postPathMemoFrom(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, postPathMemoKey{}, &postPathMemo{nicenames: map[int64]string{}})
}

func postPathMemoFrom(ctx context.Context) *postPathMemo {
	m, _ := ctx.Value(postPathMemoKey{}).(*postPathMemo)
	return m
}

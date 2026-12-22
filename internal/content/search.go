package content

import (
	"context"
	"slices"
	"strings"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
)

// SearchService backs GET /wp/v2/search (M24 Requirements 7-8). It holds no
// state beyond its ports and the registry (nil-safe).
type SearchService struct {
	posts domain.PostSearcher
	terms domain.TermReader
	reg   *registry.Registry
}

// NewSearchService builds a SearchService.
func NewSearchService(p domain.PostSearcher, t domain.TermReader, r *registry.Registry) *SearchService {
	return &SearchService{posts: p, terms: t, reg: r}
}

// PostSubtypes lists the searchable post types: post, page, then every public
// registered type in declaration order. attachment is never one.
func (s *SearchService) PostSubtypes() []string {
	out := []string{"post", "page"}
	for _, pt := range s.reg.PostTypes() {
		if pt.Public {
			out = append(out, pt.Name)
		}
	}
	return out
}

// TermSubtypes lists the searchable taxonomies: category, post_tag, then every
// public registered taxonomy in declaration order.
func (s *SearchService) TermSubtypes() []string {
	out := []string{TaxonomyCategory, "post_tag"}
	for _, tx := range s.reg.Taxonomies() {
		if tx.Public {
			out = append(out, tx.Name)
		}
	}
	return out
}

// expandSubtypes resolves an empty list or "any" to every subtype, otherwise
// keeps the requested names.
func expandSubtypes(requested, all []string) []string {
	if len(requested) == 0 || slices.Contains(requested, "any") {
		return all
	}
	return requested
}

// PostSearchInput is one post search. Subtypes are already validated against
// PostSubtypes by the caller; empty or "any" means all of them.
type PostSearchInput struct {
	Search           string
	Subtypes         []string
	Include, Exclude []int64
	Authenticated    bool // a principal is present: protected rows are included
	Limit, Offset    int
}

// SearchPosts returns one page of matching published rows and the total match
// count.
func (s *SearchService) SearchPosts(ctx context.Context, in PostSearchInput) ([]domain.Post, int, error) {
	terms, rawCount := ParseSearchTerms(in.Search)
	f := domain.PostSearchFilter{
		Types:            expandSubtypes(in.Subtypes, s.PostSubtypes()),
		Terms:            terms,
		QueryTermCount:   rawCount,
		Include:          in.Include,
		Exclude:          in.Exclude,
		ExcludeProtected: !in.Authenticated,
		Limit:            in.Limit,
		Offset:           in.Offset,
	}
	if len(terms) > 0 {
		f.Sentence = strings.NewReplacer("\r", "", "\n", "").Replace(in.Search)
	}
	total, err := s.posts.CountSearchPublished(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []domain.Post{}, 0, nil
	}
	rows, err := s.posts.SearchPublished(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// SearchPage is SearchPosts for one numbered page: it clamps page and perPage,
// sets Limit and Offset, and returns the Page for the total. A zero count
// returns an empty slice and the zero Page.
func (s *SearchService) SearchPage(ctx context.Context, in PostSearchInput, page, perPage int) ([]domain.Post, Page, error) {
	limit, offset, clamped := clamp(page, perPage)
	in.Limit, in.Offset = limit, offset
	rows, total, err := s.SearchPosts(ctx, in)
	if err != nil {
		return nil, Page{}, err
	}
	if total == 0 {
		return []domain.Post{}, Page{}, nil
	}
	return rows, newPage(clamped, limit, total), nil
}

// TermSearchInput is one term search; Subtypes are taxonomy names.
type TermSearchInput struct {
	Search           string
	Subtypes         []string
	Include, Exclude []int64
	Limit, Offset    int
}

// SearchTerms returns one page of terms whose name or slug contains the search
// text (case-insensitive, literal), ordered by name then id across the chosen
// taxonomies, and the total. It loads every term of the chosen taxonomies
// (design Decision 5: no storage port; fine at a few thousand terms).
func (s *SearchService) SearchTerms(ctx context.Context, in TermSearchInput) ([]domain.Term, int, error) {
	needle := strings.ToLower(in.Search)
	var matched []domain.Term
	for _, tax := range expandSubtypes(in.Subtypes, s.TermSubtypes()) {
		all, err := s.terms.ListByTaxonomy(ctx, tax)
		if err != nil {
			return nil, 0, err
		}
		for _, t := range all {
			if len(in.Include) > 0 && !slices.Contains(in.Include, t.ID) {
				continue
			}
			if slices.Contains(in.Exclude, t.ID) {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(t.Name), needle) && !strings.Contains(strings.ToLower(t.Slug), needle) {
				continue
			}
			matched = append(matched, t)
		}
	}
	slices.SortStableFunc(matched, func(a, b domain.Term) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	total := len(matched)
	if in.Offset >= total {
		return []domain.Term{}, total, nil
	}
	matched = matched[in.Offset:]
	if in.Limit > 0 && len(matched) > in.Limit {
		matched = matched[:in.Limit]
	}
	return matched, total, nil
}

package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
)

// WithFrontSearch wires the search service behind GET /?s= and
// /search/{term}/. Without it a non-empty s renders the home page and
// /search/x is not a search route. It returns the same Server for chaining.
func (s *Server) WithFrontSearch(svc *content.SearchService) *Server {
	s.search = svc
	return s
}

// serveSearch renders one page of search results. pathForm is true for
// /search/{term}[/page/{n}], whose links stay path-form; the ?s= form keeps the
// term in the query string. Protected rows are excluded for an anonymous
// visitor and listed locked for a signed-in one. Like WordPress, it sets no
// canonical Link header and performs no canonical redirect.
func (s *Server) serveSearch(w http.ResponseWriter, r *http.Request, term string, t routing.Target, pathForm bool) error {
	ctx := r.Context()
	term = cleanSearchTerm(term)
	page := pageFor(r, t)
	_, signedIn := PrincipalFrom(ctx)

	var (
		posts []domain.Post
		pg    content.Page
	)
	// A blank term matches nothing: ParseSearchTerms would make the whitespace
	// itself the one term and match any title with a space in it.
	if strings.TrimSpace(term) != "" {
		var err error
		posts, pg, err = s.search.SearchPage(ctx, content.PostSearchInput{Search: term, Authenticated: signedIn}, page, content.DefaultPerPage)
		if err != nil {
			return err
		}
	}
	if page > 1 && pg.Total > 0 && page > pg.TotalPages {
		return domain.ErrNotFound
	}

	var prev, next string
	if pathForm {
		prev, next = s.permalinks.PageLinks(s.permalinks.SearchPath(term), pg.Page, pg.TotalPages)
	} else {
		prev, next = s.permalinks.PageLinks("/", pg.Page, pg.TotalPages)
		q := "?s=" + url.QueryEscape(term)
		if prev != "" {
			prev += q
		}
		if next != "" {
			next += q
		}
	}
	title, tagline := s.options.SiteInfo(ctx)
	data := render.SearchData{
		SiteTitle:  title,
		Tagline:    tagline,
		Query:      term,
		Posts:      s.postViewsFor(ctx, s.newPostPassChecker(r), posts),
		Pagination: pg,
		PrevURL:    prev,
		NextURL:    next,
	}
	return s.renderHTMLFirst(w, r, "search", nil, data)
}

// cleanSearchTerm drops NUL bytes and invalid UTF-8, which no database column
// holds and which would otherwise reach the query.
func cleanSearchTerm(term string) string {
	term = strings.ReplaceAll(term, "\x00", "")
	return strings.ToValidUTF8(term, "")
}

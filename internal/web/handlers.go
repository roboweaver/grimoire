package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/pkg/extensions"
)

// hookRenderPostHTML is the "render.post_html" filter hook (Req 11.1):
// fired with the fully-rendered HTML buffer for a public single/page view,
// immediately before it is written to the response.
const hookRenderPostHTML = "render.post_html"

// pageParam reads the query-form page number: page, else paged. An absent,
// empty, non-integer, zero or negative value is page 1. Any positive decimal
// integer above routing.MaxPageNumber, including one beyond int64, is clamped to
// MaxPageNumber, so the out-of-range rule answers 404 and no offset arithmetic
// can overflow.
func pageParam(r *http.Request) int {
	q := r.URL.Query()
	raw := q.Get("page")
	if _, ok := q["page"]; !ok {
		raw = q.Get("paged")
	}
	p, err := strconv.Atoi(raw)
	if errors.Is(err, strconv.ErrRange) && !strings.HasPrefix(raw, "-") {
		return routing.MaxPageNumber
	}
	if err != nil || p < 1 {
		return 1
	}
	if p > routing.MaxPageNumber {
		return routing.MaxPageNumber
	}
	return p
}

// pageFor returns the path-form number when the target carries one, else the
// query-form number.
func pageFor(r *http.Request, t routing.Target) int {
	if t.Page > 0 {
		return t.Page
	}
	return pageParam(r)
}

// setCanonicalLink marks a query-form response with a relative canonical Link
// header pointing at the archive page's canonical form. It writes nothing unless
// the query has a page or paged argument. The path is escaped so a slug cannot
// break the header.
func setCanonicalLink(w http.ResponseWriter, r *http.Request, st routing.Structure, base string, page int) {
	q := r.URL.Query()
	_, hasPage := q["page"]
	_, hasPaged := q["paged"]
	if (!hasPage && !hasPaged) || base == "" {
		return
	}
	p := (&url.URL{Path: st.PaginatedPath(base, page)}).EscapedPath()
	w.Header().Set("Link", "<"+p+`>; rel="canonical"`)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) error {
	return s.serveHome(w, r, routing.Target{})
}

// serveHome renders the home list. A zero target is GET /; a KindHome target is
// path-form pagination, which redirects unless the request path is already the
// canonical form of its page.
func (s *Server) serveHome(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	if t.Kind == routing.KindHome {
		if want := s.permalinks.PaginatedPath("/", t.Page); r.URL.Path != want {
			return s.redirectCanonical(w, r, want)
		}
	}
	// Ordered sequence for GET / (shared with M27, see design.md "Merge order and
	// shared work with M27"): rest_route (M27), p and page_id (M27, a redirect),
	// a valid m (below), a non-empty s (M26 PR 3), the static front
	// page, then the recent-posts list. M27 inserts its cases ahead of m.
	if t.Kind == routing.KindNone {
		if handled, err := s.serveQueryRedirect(w, r); handled || err != nil {
			return err
		}
		if d, ok := routing.ParseDateQuery(r.URL.Query().Get("m")); ok {
			return s.serveDateQuery(w, r, d)
		}
	}
	if t.Kind == routing.KindNone || t.Kind == routing.KindHome {
		if q := r.URL.Query().Get("s"); s.search != nil && strings.TrimSpace(q) != "" {
			return s.serveSearch(w, r, q, t, false)
		}
	}
	ctx := r.Context()
	if fp := s.options.FrontPage(ctx); fp.Static && fp.FrontID > 0 {
		post, err := s.posts.PublishedByID(ctx, fp.FrontID)
		switch {
		case err == nil && post.Type == "page":
			if t.Kind == routing.KindHome {
				return domain.ErrNotFound
			}
			return s.renderSingleWith(w, r, post, "front-page")
		case err != nil && !errors.Is(err, domain.ErrNotFound):
			return err
		}
		// An unpublished, trashed, missing or non-page page_on_front lists the
		// posts as it does without a static front page.
	}
	return s.serveRecentList(w, r, t, "/", []string{"front-page", "home"})
}

// serveRecentList renders the recent-posts list. base "/" is the home page, whose
// pagination is path-form; any other base is the posts page (page_for_posts),
// which paginates as {base}?page=N. Page 1 applies the sticky_posts rule.
func (s *Server) serveRecentList(w http.ResponseWriter, r *http.Request, t routing.Target, base string, candidates []string) error {
	ctx := r.Context()
	title, tagline := s.options.SiteInfo(ctx)
	page := pageFor(r, t)
	var posts []domain.Post
	var pg content.Page
	var err error
	if page == 1 {
		posts, pg, err = s.posts.RecentPageSticky(ctx, page, content.DefaultPerPage, content.StickyIDs(s.options.Get(ctx, content.OptionStickyPosts)))
	} else {
		posts, pg, err = s.posts.RecentPage(ctx, page, content.DefaultPerPage)
	}
	if err != nil {
		return err
	}
	if page > 1 && pg.Total > 0 && page > pg.TotalPages {
		return domain.ErrNotFound
	}
	var prev, next string
	if base == "/" {
		prev, next = s.permalinks.PageLinks(base, pg.Page, pg.TotalPages)
		setCanonicalLink(w, r, s.permalinks, base, pg.Page)
	} else {
		prev, next = queryPageLinks(base, pg.Page, pg.TotalPages)
	}
	data := render.IndexData{
		SiteTitle:  title,
		Tagline:    tagline,
		Posts:      s.postViewsFor(ctx, s.newPostPassChecker(r), posts),
		Pagination: pg,
		PrevURL:    prev,
		NextURL:    next,
	}
	return s.renderHTMLFirst(w, r, "home", candidates, data)
}

// queryPageLinks builds the previous and next URLs of the posts page, which
// paginates with ?page=N because a page's own path has no /page/N/ form. The
// first page is base itself.
func queryPageLinks(base string, page, totalPages int) (prev, next string) {
	if base == "" {
		return "", ""
	}
	path := (&url.URL{Path: base}).EscapedPath()
	if page > 1 {
		prev = path
		if page > 2 {
			prev += "?page=" + strconv.Itoa(page-1)
		}
	}
	if page < 1 {
		page = 1
	}
	if page < totalPages {
		next = path + "?page=" + strconv.Itoa(page+1)
	}
	return prev, next
}

// pageCanonicalPath is the canonical path of a page: "/" for the static front
// page, else the structure's page path for its ancestry. M27's ?page_id=
// redirect uses it so the front page's ID answers "/".
func (s *Server) pageCanonicalPath(ctx context.Context, post domain.Post, ancestry []string) string {
	if fp := s.options.FrontPage(ctx); fp.Static && fp.FrontID == post.ID {
		return "/"
	}
	return s.permalinks.PagePath(ancestry)
}

// isPostsPage reports whether post is the page that lists the posts
// (show_on_front=page and page_for_posts naming it).
func (s *Server) isPostsPage(ctx context.Context, post domain.Post) bool {
	fp := s.options.FrontPage(ctx)
	return post.Type == "page" && fp.Static && fp.PostsPageID == post.ID
}

// serveDateQuery serves GET /?m=YYYY[MM[DD]] as the date archive, in place with
// 200. Only the zero home target reaches it, and only for a value
// routing.ParseDateQuery accepted; any other value renders the home page.
//
// A structured site links to the path form of the archive and always sets the
// canonical Link header, because this response duplicates that path's content.
// A Flat site has no date path, so its links stay on /?m=... and it sets no
// header.
func (s *Server) serveDateQuery(w http.ResponseWriter, r *http.Request, d routing.DateRef) error {
	ctx := r.Context()
	page := pageParam(r)
	a, err := s.posts.DateArchive(ctx, d, page, content.DefaultPerPage)
	if err != nil {
		return err
	}
	if page > 1 && a.Page.Total > 0 && page > a.Page.TotalPages {
		return domain.ErrNotFound
	}
	var prev, next, baseURL string
	if base := s.permalinks.DatePath(d); base != "" {
		prev, next = s.permalinks.PageLinks(base, a.Page.Page, a.Page.TotalPages)
		baseURL = base
		p := (&url.URL{Path: s.permalinks.PaginatedPath(base, a.Page.Page)}).EscapedPath()
		w.Header().Set("Link", "<"+p+`>; rel="canonical"`)
	} else {
		baseURL = "/?m=" + routing.DateQuery(d)
		if a.Page.Page > 1 {
			prev = baseURL
			if a.Page.Page > 2 {
				prev += "&page=" + strconv.Itoa(a.Page.Page-1)
			}
		}
		if a.Page.Page < a.Page.TotalPages {
			next = baseURL + "&page=" + strconv.Itoa(a.Page.Page+1)
		}
	}
	title, tagline := s.options.SiteInfo(ctx)
	data := render.ArchiveData{
		SiteTitle:  title,
		Tagline:    tagline,
		Kind:       "date",
		Heading:    a.Heading,
		BaseURL:    baseURL,
		Term:       termView(a.Term),
		Posts:      s.postViewsFor(ctx, s.newPostPassChecker(r), a.Posts),
		Pagination: a.Page,
		PrevURL:    prev,
		NextURL:    next,
	}
	return s.renderHTML(w, r, "date", data)
}

// resolve is the one dispatcher every ambiguous content route is registered to.
// It classifies the request path exactly once and delegates on the result (Req
// 9.1, 9.2).
//
// Precedence therefore lives in routing.Structure.Classify -- a pure function
// with a documented table and a unit test per row -- rather than in the order
// routes were registered. That matters because chi resolves a collision at a
// parameter node silently in favour of whichever pattern was registered last
// rather than panicking (M9a probed this; see router.go's route-registration
// comment), which makes registration-order precedence unreviewable. Pointing
// every colliding pattern at this one handler is what makes chi's choice
// unobservable rather than something the code has to win.
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) error {
	switch t := s.permalinks.Classify(r.URL.Path); t.Kind {
	case routing.KindHome:
		return s.serveHome(w, r, t)
	case routing.KindSearch:
		if s.search == nil {
			return domain.ErrNotFound
		}
		return s.serveSearch(w, r, strings.Join(t.Segments, "/"), t, true)
	case routing.KindPost:
		return s.single(w, r, t)
	case routing.KindCategory:
		return s.categoryArchive(w, r, t)
	case routing.KindTag:
		return s.tagArchive(w, r, t)
	case routing.KindAuthor:
		return s.authorArchive(w, r, t)
	case routing.KindDate:
		return s.dateArchive(w, r, t)
	case routing.KindPage:
		// A multi-segment path the classifier handed to the page walk (M15).
		// The page wildcard route is registered only when a PageService is
		// wired (WithPages), so s.pages is non-nil whenever this arm is reached
		// through that route. The nil guard is defensive: a Server without
		// WithPages does not register the wildcard, so a 2+-segment page path
		// 404s at the router before reaching here -- but if one ever does, a
		// 404 is the correct answer, not a nil dereference.
		if s.pages == nil {
			return domain.ErrNotFound
		}
		return s.page(w, r, t)
	case routing.KindCustomPost:
		if s.registry == nil || s.customPosts == nil {
			return domain.ErrNotFound
		}
		return s.customPost(w, r, t)
	case routing.KindCustomArchive:
		if s.registry == nil || s.customPosts == nil {
			return domain.ErrNotFound
		}
		return s.customArchive(w, r, t)
	case routing.KindCustomTerm:
		if s.registry == nil || s.customPosts == nil {
			return domain.ErrNotFound
		}
		return s.customTermArchive(w, r, t)
	default:
		// KindNone: the path carries neither a post nor an archive
		// interpretation. Classify is total, so this is an answer rather than a
		// failure, which is why it is a 404 and not a 500.
		return domain.ErrNotFound
	}
}

// single resolves and renders one post or page.
//
// With no permalink structure configured the flat /{slug} path is canonical and
// this is a slug lookup, exactly as it was before M9a. With a structure
// configured the handler additionally owns canonicalisation: it resolves the
// request by whichever token the structure identifies posts with, rejects date
// components that contradict the post, and permanently redirects any recognised
// path that is not the post's one canonical path (Req 2.3, 2.5, 3.1-3.4).
//
// t is the already-classified target rather than something this handler derives
// for itself, so the post path and the archive paths read one shared answer
// about what a path means and their 301 targets cannot diverge. Behavior is
// unchanged from M9a: Classify's two post rows are exactly the resolution the
// former refFrom performed -- the structure's own shape via ParamsFromPath
// followed by Match, which is still where a path like /2024/1/01/hello-1/ is
// rejected for its digit widths because chi patterns cannot express those (Req
// 2.2), and otherwise the flat single-segment fallback that makes the
// flat-to-canonical 301 reachable (Req 3.1).
func (s *Server) single(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	ctx := r.Context()

	post, err := s.resolveSingle(ctx, t.Post)
	if err != nil {
		return err
	}

	// M15: a page's canonical is its nested post_parent ancestry, not the
	// structure's post-shape Canonical. Both a top-level page (/about) and a
	// nested page's flat leaf (/onboarding, which is actually
	// /handbook/onboarding/) arrive here as KindPost, because the flat /{slug}
	// fallback (classify row 8) claims a single segment. Ask the one page-
	// ancestry computation (PageService.AncestryFor) for the canonical, so
	// single() and page() never disagree -- both end at PagePath(ancestry) for
	// the same page (Req 5.1, 5.4). A top-level page's ancestry is [slug], so
	// its canonical is /about (plus the structure's trailing slash) -- a fixed
	// point, no redirect, no top-level page URL changes (Req 1.2, 4.5). A nested
	// leaf's canonical is the nested path, so single() 301s to it, query raw
	// (Req 5.1, 5.3). The old dated post-shape form (e.g. /2024/05/17/onboarding/)
	// arrives here as KindPost via the structure's own shape and 301s to the
	// nested canonical too, so a page never takes a dated canonical (Req 5.2).
	//
	// Guarded on s.pages != nil: a Server built without WithPages keeps today's
	// behavior exactly -- it falls through to the post-shape Canonical path
	// below, as it did before M15 -- rather than dereferencing a nil service.
	// M27: a wide structure (%category%, %author%) claims every path with enough
	// segments, so a nested page path arrives here as a post. Hand it to the page
	// walk, which decides by the whole segment list (it also tells two pages that
	// share a slug under different parents apart).
	if s.pages != nil && post.Type == "page" && s.permalinks.Wide() {
		if segs := routing.PathSegments(r.URL.Path); len(segs) >= 2 {
			return s.page(w, r, routing.Target{Kind: routing.KindPage, Segments: segs})
		}
	}
	if s.pages != nil && post.Type == "page" {
		ancestry, err := s.pages.AncestryFor(ctx, post.ID)
		if err != nil {
			return err
		}
		canonical := s.pageCanonicalPath(ctx, post, ancestry)
		if r.URL.Path != canonical {
			return s.redirectCanonical(w, r, canonical)
		}
		if s.isPostsPage(ctx, post) {
			return s.serveRecentList(w, r, routing.Target{}, canonical, []string{"home"})
		}
		return s.renderSingle(w, r, post)
	}

	// Without a PageService the static front page still answers at "/" only.
	if s.pages == nil && post.Type == "page" {
		if fp := s.options.FrontPage(ctx); fp.Static && fp.FrontID == post.ID {
			return s.redirectCanonical(w, r, "/")
		}
	}

	// Canonical is the single construction site for a permalink, so the redirect
	// target here cannot drift from the one the REST API reports. It returns the
	// flat path when Flat, which makes this comparison a no-op rather than a
	// special case (Req 3.6).
	//
	// A wide structure needs the category chain and author nicename first. A
	// failure is a 500: redirecting to a path built without them would send the
	// visitor to the wrong URL (M27 Req 2.5).
	if s.permalinks.Wide() && post.Type != "page" {
		if err := s.postPaths.Enrich(ctx, s.permalinks, &post); err != nil {
			return err
		}
	}
	canonical := s.permalinks.Canonical(post)
	if r.URL.Path != canonical {
		return s.redirectCanonical(w, r, canonical)
	}

	if s.isPostsPage(ctx, post) {
		return s.serveRecentList(w, r, routing.Target{}, canonical, []string{"home"})
	}

	return s.renderSingle(w, r, post)
}

// customPost resolves and renders one custom post type item (M12). The
// canonical path is built from the resolved ancestry; a hierarchical type's
// wrong-ancestry request arrives as *content.PageMovedError and 301s to it.
func (s *Server) customPost(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	pt, ok := s.registry.PostType(t.TypeName)
	if !ok {
		return domain.ErrNotFound
	}
	post, ancestry, err := s.customPosts.Resolve(r.Context(), t.TypeName, pt.Hierarchical, t.Segments)
	var moved *content.PageMovedError
	if errors.As(err, &moved) {
		return s.redirectCustom(w, r, s.permalinks.CustomPostPath(t.TypeName, moved.Ancestry))
	}
	if err != nil {
		return err
	}
	canonical := s.permalinks.CustomPostPath(t.TypeName, ancestry)
	if canonical == "" {
		return domain.ErrNotFound
	}
	if r.URL.Path != canonical {
		return s.redirectCanonical(w, r, canonical)
	}
	return s.renderSingle(w, r, post)
}

// customArchive renders a custom post type's archive (M12).
func (s *Server) customArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	pt, ok := s.registry.PostType(t.TypeName)
	if !ok {
		return domain.ErrNotFound
	}
	archive, err := s.customPosts.Archive(r.Context(), t.TypeName, pageFor(r, t), content.DefaultPerPage)
	if err != nil {
		return err
	}
	archive.Heading = pt.Heading()
	return s.renderArchive(w, r, "archive", s.permalinks.CustomArchivePath(t.TypeName), t, archive, render.CustomArchiveCandidates(t.TypeName))
}

// customTermArchive renders a custom taxonomy term archive (M12), listing the
// items of the taxonomy's object types.
func (s *Server) customTermArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	tax, ok := s.registry.Taxonomy(t.TypeName)
	if !ok {
		return domain.ErrNotFound
	}
	archive, err := s.terms.TaxonomyArchive(r.Context(), tax.Name, tax.Hierarchical, tax.ObjectTypes, t.Segments, pageFor(r, t), content.DefaultPerPage)
	var moved *content.CategoryMovedError
	if errors.As(err, &moved) {
		return s.redirectCustom(w, r, s.permalinks.PaginatedPath(s.permalinks.CustomTermPath(tax.Name, moved.Ancestry), t.Page))
	}
	if err != nil {
		return err
	}
	ancestry := archive.Ancestry
	if ancestry == nil {
		ancestry = []string{archive.Term.Slug}
	}
	return s.renderArchive(w, r, "archive", s.permalinks.CustomTermPath(tax.Name, ancestry), t, archive, render.CustomTermCandidates(tax.Name, archive.Term.Slug))
}

// redirectCustom 301s to canonical, treating an empty target as a 404 so a
// redirect to "" is never emitted.
func (s *Server) redirectCustom(w http.ResponseWriter, r *http.Request, canonical string) error {
	if canonical == "" {
		return domain.ErrNotFound
	}
	return s.redirectCanonical(w, r, canonical)
}

// redirectCanonical permanently redirects to canonical, carrying the request's
// query string across unchanged.
//
// 301 rather than 302, matching WordPress's redirect_canonical: these URLs are
// permanent, and the accumulated link equity should follow. The query is
// appended **raw** rather than parsed and re-encoded, because url.Values.Encode
// sorts keys, rewrites %20 as "+" and gives a valueless parameter an "=" — a
// visitor's /?s=caf%C3%A9%20au%20lait would come back subtly different. Dropping
// it altogether is the failure that matters most: it moves a visitor reading
// page 3 of an archive back to page 1 behind a 301 that looks right.
//
// Every caller passes a path a routing.Structure constructor built from
// database-resolved rows — a post's own permalink, a term's ancestry, a
// validated date — never a request path echoed back, so a visitor cannot steer
// the target and no open redirect is reachable here.
func (s *Server) redirectCanonical(w http.ResponseWriter, r *http.Request, canonical string) error {
	target := canonical
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
	return nil
}

// resolveSingle turns a classified post reference into the post it addresses,
// or domain.ErrNotFound.
//
// The ref's components came from the request path rather than from chi's
// parameter names, which is what makes this independent of which route won.
// Both forms of a single-segment structure such as /%postname%/ reach the
// dispatcher, but chi collapses that pattern against the flat /{slug} route, so
// the same post would otherwise arrive as "postname" on one form and "slug" on
// the other.
//
// The empty-ref arm is defensive rather than reachable: Parse rejects a
// structure carrying no identifying token, and Classify's flat row only claims a
// non-empty segment, so a KindPost target always carries a slug or an id.
func (s *Server) resolveSingle(ctx context.Context, ref routing.Ref) (domain.Post, error) {
	var post domain.Post
	var err error
	switch {
	case ref.Slug != "":
		post, err = s.posts.BySlug(ctx, ref.Slug)
	case ref.ID != 0:
		post, err = s.posts.PublishedByID(ctx, ref.ID)
	default:
		return domain.Post{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Post{}, err
	}

	// Req 2.5: the date in the URL must be the post's own. Only the components
	// the structure actually carries are compared, so a month-and-name structure
	// does not assert anything about the day. Dates are compared in the post's
	// stored local time, the same basis Canonical builds from.
	d := post.Date
	if (ref.Year != 0 && ref.Year != d.Year()) ||
		(ref.Month != 0 && ref.Month != int(d.Month())) ||
		(ref.Day != 0 && ref.Day != d.Day()) ||
		(ref.HasHour && ref.Hour != d.Hour()) ||
		(ref.HasMinute && ref.Minute != d.Minute()) ||
		(ref.HasSecond && ref.Second != d.Second()) {
		return domain.Post{}, domain.ErrNotFound
	}

	return post, nil
}

func (s *Server) renderSingle(w http.ResponseWriter, r *http.Request, post domain.Post) error {
	return s.renderSingleWith(w, r, post)
}

// renderSingleWith is renderSingle with extra template candidates tried before
// the ones built from the row: the _wp_page_template value, then the slug, type
// and ID names. Password-protected rows reach the same locked view as in
// renderSingle, whichever template wins.
func (s *Server) renderSingleWith(w http.ResponseWriter, r *http.Request, post domain.Post, extra ...string) error {
	ctx := r.Context()
	kind := "single"
	if post.Type == "page" {
		kind = "page"
	}
	title, tagline := s.options.SiteInfo(ctx)
	comments := []render.CommentView{}
	commentCount := 0
	var pending *render.CommentView
	commentToken := ""
	menu := render.NavMenuView{}
	// A locked row gets the password form and no comment list, count, form data
	// or CSRF cookie, as WordPress's comments_template returns early for it.
	checker := s.newPostPassChecker(r)
	locked := checker.Locked(post)
	if s.comments != nil && !locked {
		items, total, err := s.comments.List(ctx, domain.CommentFilter{PostID: post.ID, Statuses: []string{"1"}})
		if err != nil {
			return err
		}
		for _, c := range items {
			comments = append(comments, s.commentView(c))
		}
		commentCount = total
		tok, err := randToken()
		if err == nil {
			s.setCommentCSRFCookie(w, tok)
			commentToken = tok
		}
	}
	// The pending-comment echo is a GET-side render of the attacker-supplyable
	// query string, re-sanitized here through s.policy (always non-nil, fail
	// closed). It does not read the comment service, so it is produced whenever
	// ?comment=pending is present rather than being gated on s.comments -- the
	// backstop/echo path must be as available as the policy that governs it
	// (Req 6.4, 6.10).
	if r.URL.Query().Get("comment") == "pending" && !locked {
		echo, err := s.pendingEcho(r)
		if err != nil {
			return err // fail closed: no echo rather than an unsanitized one
		}
		pending = echo
	}
	if s.menus != nil {
		m, err := s.menus.ByLocation(ctx, "primary")
		if err != nil {
			return err
		}
		menu = navMenuView(m)
	}
	data := render.SingleData{SiteTitle: title, Tagline: tagline, Post: s.postViewFor(ctx, checker, post), Comments: comments, CommentCount: commentCount, PendingComment: pending, CommentToken: commentToken, Menu: menu}
	if locked {
		data.PasswordForm = &render.PasswordFormView{
			Action:     "/wp-login.php?action=postpass",
			RedirectTo: r.URL.EscapedPath(),
			FieldID:    "pwbox-" + strconv.FormatInt(post.ID, 10),
			Invalid:    checker.Invalid(post),
		}
	}
	templateValue := ""
	if s.pageTemplates != nil {
		v, err := s.pageTemplates.PageTemplate(ctx, post.ID)
		if err != nil {
			return err
		}
		templateValue = v
	}
	candidates := append(append([]string{}, extra...), render.SingularCandidates(kind, post.Type, post.Slug, post.ID, templateValue)...)
	return s.renderHTMLFirst(w, r, kind, candidates, data)
}

// pendingEcho renders the just-submitted comment back to its author from the
// query string of the redirect commentSubmit issued.
//
// SAFETY-CRITICAL (Req 6.4). The query string is attacker-supplyable in a link,
// so the echoed value is re-sanitized here -- it is NOT trusted on the grounds
// that commentSubmit sanitized what it put in the Location header. The tier comes
// from this request's own resolved Principal, read through the same
// PrincipalFrom/sanitize.For pair CommentService.Create's callers use. It is the
// only non-forgeable tier input available on a GET; the alternative -- carrying
// the tier in the URL -- would put a capability claim in the attacker's hands.
// This is NOT a tier inferred from the echo path looking anonymous (Req 6.4): an
// authenticated editor following their own redirect is read as an editor and gets
// tier C, so their echo matches what was stored. See Finding 4 for when echo/
// stored agreement (P7) holds and what happens when it does not.
func (s *Server) pendingEcho(r *http.Request) (*render.CommentView, error) {
	actor := sanitize.Anonymous()
	if p, ok := PrincipalFrom(r.Context()); ok {
		actor = sanitize.For(p)
	}
	clean, err := s.policy.Sanitize(sanitize.CommentContent, actor, r.URL.Query().Get("content"))
	if err != nil {
		return nil, err // fail closed: no echo rather than an unsanitized one
	}
	v := s.commentView(domain.Comment{
		Author:  r.URL.Query().Get("author"), // stays a string, auto-escaped (Req 6.5)
		Content: clean,
		Date:    time.Now(),
	})
	v.PendingEcho = true
	return &v, nil
}

// The four archive handlers below follow one shape, which is what makes
// design.md's status-code table uniform across the kinds: resolve the entity
// (404 when it is absent) -> compute the canonical path from the Structure ->
// 301 to it, query string intact, when the request arrived at a different one ->
// 404 a page past the last -> render. The last three steps are renderArchive's,
// so the kinds can only differ in how they resolve their entity and where their
// canonical path comes from.
//
// Resolution comes first for a reason: /tag/nope must 404, not 301 to a
// canonical path for a tag that does not exist. That ordering costs a redirecting
// request one read it discards, which is the right trade -- the alternative
// advertises URLs that lead nowhere.

// categoryArchive serves a nested category archive (Req 2.3, 3.1).
//
// The segments come from the classifier rather than from a chi parameter,
// because a nested category path has a segment count no chi pattern can express
// (Req 9.5) -- the route is a wildcard rooted at the base.
//
// content.CategoryMovedError is the Req 2.11 recovery arriving here: the segment
// walk failed, but the path's final segment named a category somewhere in the
// taxonomy, so the published URL redirects to that category's canonical path
// instead of 404ing. It covers the flat /category/{slug} grimoire served before
// this milestone -- the zero-ancestor instance of a failed walk -- along with a
// wrong-ancestor and a skipped-level path. errors.As rather than errors.Is
// because the ancestry travels with the error; it is what the redirect target is
// built from, and CategoryMovedError deliberately does not wrap
// domain.ErrNotFound so that forgetting this arm cannot quietly 404 every legacy
// category URL on the site.
func (s *Server) categoryArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	archive, err := s.terms.CategoryArchive(r.Context(), t.Segments, pageFor(r, t), content.DefaultPerPage)
	var moved *content.CategoryMovedError
	if errors.As(err, &moved) {
		return s.redirectCanonical(w, r, s.permalinks.PaginatedPath(s.permalinks.CategoryPath(moved.Ancestry), t.Page))
	}
	if err != nil {
		return err
	}
	// The canonical path is built from the resolved term's own ancestry, not
	// from the requested segments, so it is a fixed point: a request already at
	// it renders rather than redirecting to itself (Req 2.4).
	return s.renderArchive(w, r, "category", s.permalinks.CategoryPath(archive.Ancestry), t, archive, render.TermCandidates("category", archive.Term.Slug, archive.Term.ID))
}

// page serves a nested page path (M15), the page analogue of categoryArchive.
//
// The segments come from the classifier rather than from a chi parameter,
// because a nested page path has a segment count no chi pattern can express
// (Req 9.4) -- the route is a wildcard rooted at a one-segment parameter node.
//
// content.PageMovedError is the Req 5.1/5.2 recovery arriving here: the segment
// walk failed but the path's final segment named a page somewhere in the graph,
// so the published URL 301s to that page's canonical ancestry instead of 404ing.
// It covers the flat /{slug} leaf and the wrong-ancestor forms. errors.As rather
// than errors.Is because the ancestry travels with the error and is what the
// redirect target is built from; PageMovedError deliberately does not wrap
// domain.ErrNotFound, so forgetting this arm is a loud 500 rather than a silent
// 404 of every legacy page URL.
//
// Any other error (including domain.ErrNotFound for a final segment naming no
// page) is returned so the error middleware maps it -- a 404 for not-found,
// exactly as categoryArchive does, the KindNone-equivalent outcome reached by
// the walk rather than the classifier (Req 6.3).
func (s *Server) page(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	leaf, ancestry, err := s.pages.Resolve(r.Context(), t.Segments)
	var moved *content.PageMovedError
	if errors.As(err, &moved) {
		return s.redirectCanonical(w, r, s.permalinks.PagePath(moved.Ancestry))
	}
	if err != nil {
		return err
	}
	// The canonical is built from the RESOLVED leaf's own ancestry, not from the
	// requested segments, so it is a fixed point: a request already at it renders
	// rather than redirecting to itself (Req 3.5, 5.4). The flat /{slug} leaf and
	// the old dated form both differ from it and 301 here; the query string rides
	// across raw via redirectCanonical (Req 5.3).
	ctx := r.Context()
	canonical := s.pageCanonicalPath(ctx, leaf, ancestry)
	if r.URL.Path != canonical {
		return s.redirectCanonical(w, r, canonical)
	}
	if s.isPostsPage(ctx, leaf) {
		return s.serveRecentList(w, r, routing.Target{}, canonical, []string{"home"})
	}
	// renderSingle sets kind "page" by post.Type, so a resolved page renders with
	// the page template (Req 3.2).
	return s.renderSingle(w, r, leaf)
}

// tagArchive serves a tag archive (Req 5.1). post_tag is flat, so there is one
// slug and no ancestry to walk (Req 5.2).
//
// The canonical path is built from the resolved term's slug rather than from the
// requested one, so the Location is derived from the database row the way every
// other archive's is.
func (s *Server) tagArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	archive, err := s.terms.TagArchive(r.Context(), t.Slug, pageFor(r, t), content.DefaultPerPage)
	if err != nil {
		return err
	}
	return s.renderArchive(w, r, "tag", s.permalinks.TagPath(archive.Term.Slug), t, archive, render.TermCandidates("tag", archive.Term.Slug, archive.Term.ID))
}

// authorArchive serves an author archive (Req 7.1).
//
// The canonical path is built from the classified nicename rather than from the
// resolved user, because content.Archive carries no user: its only trace of the
// author is Heading, the display_name, so the archive cannot render a
// user_login the site had not already exposed (Req 7.4).
func (s *Server) authorArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	archive, err := s.posts.AuthorArchive(r.Context(), t.Slug, pageFor(r, t), content.DefaultPerPage)
	if err != nil {
		return err
	}
	return s.renderArchive(w, r, "author", s.permalinks.AuthorPath(t.Slug), t, archive, render.AuthorCandidates(t.Slug, archive.AuthorID))
}

// dateArchive serves a date archive at whichever granularity the path carried
// (Req 6.1).
//
// This is the one kind with no entity to resolve, so nothing here can 404 for
// absence: a real date matching no post is an empty archive (Req 6.5). An
// impossible date is rejected by Classify before a handler is reached, and again
// by DateArchive, which is what makes "404 rather than querying" (Req 6.3) true
// of the service and not only of the router.
func (s *Server) dateArchive(w http.ResponseWriter, r *http.Request, t routing.Target) error {
	archive, err := s.posts.DateArchive(r.Context(), t.Date, pageFor(r, t), content.DefaultPerPage)
	if err != nil {
		return err
	}
	return s.renderArchive(w, r, "date", s.permalinks.DatePath(t.Date), t, archive, nil)
}

// renderArchive is the shared tail of all four archive handlers: canonicalise,
// guard the page range, render.
//
// canonical is the archive's one 200-returning URL, built by a
// routing.Structure constructor -- the same construction site the theme's
// pagination links and the REST "link" field read, so the three cannot diverge.
// It is also BaseURL, which is why the templates build their pagination links
// from it instead of from Term.Slug: that form is wrong the moment a category is
// nested or a base is overridden, and an empty BaseURL renders a broken relative
// link on every paginated archive.
//
// An empty canonical is a 404 rather than a redirect to "": the constructors
// return "" for an archive the structure does not serve at all, such as a date
// archive under plain permalinks (Req 6.8). Classify does not produce those
// targets, so this is a second line of defence rather than a reachable path.
//
// The page guard is the same condition the home route applies, in the same
// order: Total > 0 so an empty archive never 404s on page 2, and after the
// canonical redirect so a non-canonical URL is corrected before its page number
// is judged (Req 8.3).
func (s *Server) renderArchive(w http.ResponseWriter, r *http.Request, kind, canonical string, t routing.Target, a content.Archive, candidates []string) error {
	if canonical == "" {
		return domain.ErrNotFound
	}
	if want := s.permalinks.PaginatedPath(canonical, t.Page); r.URL.Path != want {
		return s.redirectCanonical(w, r, want)
	}
	if page := pageFor(r, t); page > 1 && a.Page.Total > 0 && page > a.Page.TotalPages {
		return domain.ErrNotFound
	}
	prev, next := s.permalinks.PageLinks(canonical, a.Page.Page, a.Page.TotalPages)
	setCanonicalLink(w, r, s.permalinks, canonical, a.Page.Page)
	ctx := r.Context()
	title, tagline := s.options.SiteInfo(ctx)
	data := render.ArchiveData{
		SiteTitle:  title,
		Tagline:    tagline,
		Kind:       kind,
		Heading:    a.Heading,
		BaseURL:    canonical,
		Term:       termView(a.Term),
		Posts:      s.postViewsFor(ctx, s.newPostPassChecker(r), a.Posts),
		Pagination: a.Page,
		PrevURL:    prev,
		NextURL:    next,
	}
	return s.renderHTMLFirst(w, r, kind, candidates, data)
}

// renderHTML renders kind with data into a buffer first, so a template
// execution error surfaces before any bytes reach the client. This lets the
// error middleware map failures to a clean 404/500 instead of appending an
// error to a partially written 200 response.
//
// For the public single/page views specifically (Req 11.1), the fully
// rendered HTML buffer is passed through the "render.post_html" filter
// immediately before it is written to the response, letting a registered
// extension transform the final markup without touching the render engine
// or this handler. r may be nil (as in tests exercising only the
// render-error path); the filter is applied only when r is non-nil, since
// extensions.ApplyFilters needs a context to run under.
func (s *Server) renderHTML(w http.ResponseWriter, r *http.Request, kind string, data any) error {
	return s.renderHTMLFirst(w, r, kind, nil, data)
}

// renderHTMLFirst is renderHTML with candidate template names tried before the
// kind's fixed fallback. The render.post_html filter still keys on kind.
func (s *Server) renderHTMLFirst(w http.ResponseWriter, r *http.Request, kind string, candidates []string, data any) error {
	var buf bytes.Buffer
	if err := s.render.RenderFirst(&buf, kind, candidates, data); err != nil {
		return err
	}
	out := buf.Bytes()
	if r != nil && (kind == "single" || kind == "page") {
		filtered, err := extensions.ApplyFilters(r.Context(), hookRenderPostHTML, out)
		if err != nil {
			return err
		}
		out = filtered
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := w.Write(out)
	return err
}

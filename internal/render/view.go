package render

import (
	"html/template"
	"time"

	"github.com/roboweaver/grimoire/internal/content"
)

// PostView is the template-facing shape of a post or page. Content and Excerpt
// are rendered as trusted HTML because M1/M2 are read-only against a trusted
// WordPress database. Excerpt carries either a manual post_excerpt or an
// auto-derived summary (see internal/content.Excerpt); the template.HTML cast is
// applied at the web trust boundary (internal/web/view.go).
type PostView struct {
	ID               int64
	Slug             string
	Title            string
	Excerpt          template.HTML
	Content          template.HTML
	Date             time.Time
	Author           int64
	FeaturedImageURL string
	// Protected is set for a row that has a post_password. Locked is set when
	// the visitor has not unlocked it: Content is then empty and Excerpt is the
	// protected-post text (M26).
	Protected bool
	Locked    bool
}

// PasswordFormView backs the password form a locked single shows. FieldID is
// the id of the password input ("pwbox-{ID}"); Invalid is set when the visitor
// sent a postpass cookie that does not unlock the row.
type PasswordFormView struct {
	Action, RedirectTo, FieldID string
	Invalid                     bool
}

// TermView is the template-facing shape of a taxonomy term.
type TermView struct {
	ID       int64
	Name     string
	Slug     string
	Taxonomy string
}

// NotFoundData backs the 404 template.
type NotFoundData struct {
	SiteTitle string
	Tagline   string
}

// IndexData backs the home/index template.
type IndexData struct {
	SiteTitle  string
	Tagline    string
	Posts      []PostView
	Pagination content.Page
	// PrevURL and NextURL are the adjacent-page links, built by the handler from
	// routing.Structure.PageLinks. Empty means no such page; themes render a link
	// only when set.
	PrevURL, NextURL string
}

// SearchData backs the search template. Query is the visitor's raw search text;
// templates print it through html/template escaping only.
type SearchData struct {
	SiteTitle  string
	Tagline    string
	Query      string
	Posts      []PostView
	Pagination content.Page
	// PrevURL and NextURL are the adjacent-page links, which keep the search
	// term. Empty means no such page.
	PrevURL, NextURL string
}

// SingleData backs the single/page templates.
type SingleData struct {
	SiteTitle      string
	Tagline        string
	Post           PostView
	Comments       []CommentView
	CommentCount   int
	PendingComment *CommentView
	CommentToken   string
	Menu           NavMenuView
	// PasswordForm is non-nil when the post is locked behind its password.
	PasswordForm *PasswordFormView
}

// ArchiveData backs the category, tag, author and date templates — the four
// archive kinds already registered in the hierarchy map (each {kind} → archive
// → index), so no template-resolution change accompanies it.
//
// Kind names the archive being rendered so a shared archive.tmpl can vary on
// it. Heading is the archive title the handler resolved (a term name, an author
// display name, a formatted date range). BaseURL is the canonical archive path:
// pagination links are built from it rather than reconstructed from Term.Slug,
// which is wrong for a nested category and wrong for an overridden
// category_base. For a Flat-structure ?m= date archive BaseURL is /?m=..., so
// themes should link pages with PrevURL and NextURL rather than build them from
// BaseURL. Term is empty for the author and date kinds.
type ArchiveData struct {
	SiteTitle  string
	Tagline    string
	Kind       string // "category" | "tag" | "author" | "date"
	Heading    string
	BaseURL    string
	Term       TermView
	Posts      []PostView
	Pagination content.Page
	// PrevURL and NextURL are the adjacent-page links, built by the handler from
	// routing.Structure.PageLinks. Empty means no such page; themes render a link
	// only when set.
	PrevURL, NextURL string
}

// CategoryData backs the category template. It is an alias rather than a
// distinct type so existing call sites and theme templates keep working:
// html/template resolves field names at execution time, so a renamed or dropped
// field would turn a working page into a 500 that no compile step catches.
// Adding fields to ArchiveData is additive for every template.
type CategoryData = ArchiveData

// LoginData backs the login template. CSRFToken is embedded as a hidden form
// field for the double-submit check; Error is set (without detail) after a
// failed attempt so the form shows a generic message without enumerating users;
// Redirect carries the post-login destination. Tagline mirrors the other page
// data types so the shared base.tmpl masthead can render it uniformly across
// every page (it is left empty here; the login page has no tagline of its own).
type LoginData struct {
	SiteTitle string
	Tagline   string
	CSRFToken string
	Error     bool
	Redirect  string
}

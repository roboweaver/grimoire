# M26 — Front-end search, template hierarchy, password protection and sticky posts: Design
## Overview
Three pull requests, each a working increment, no schema change and no migration in any of them:
- **PR 1 — password protection.** A failing test that proves the disclosure. The public gate: every `PostView` built for a protected, locked row has no body and the "no excerpt" text. The `postpass` flow: `POST /wp-login.php?action=postpass` sets WordPress's cookie (a `$P$B` phpass hash, so `phpass.Hash` is added). The REST gate: `RESTMapper.restCommon` blanks `content.rendered` and `excerpt.rendered` unless the web layer reveals them. One new package function (`phpass.Hash`), no new port.
- **PR 2 — template hierarchy, front page, sticky posts.** `render.Load` discovers every theme template; `Engine.RenderFirst` and `Engine.Has`; pure candidate builders (`render/candidates.go`); one additive read port `domain.PageTemplateReader` (the `_wp_page_template` value) implemented by `wprepo.PostMetaRepo` with a three-vendor contract test; the `404` template; `show_on_front`, `page_on_front`, `page_for_posts`; sticky ordering.
- **PR 3 — search and docs.** `routing.KindSearch` and `Structure.SearchPath`; `content.SearchService.SearchPage`; `Server.WithFrontSearch`; `serveSearch`; the `search` template; default-theme templates; docs.
**Merge order.** PR 1, PR 2, PR 3, each branched from `main` after the previous one merges. PR 1 has no dependency on the others and ships first because it closes a privacy defect.
### Merge order and shared work with M27
`plans/27-permalink-tokens-and-query-redirects` also edits `serveHome`, `Structure.classifyPath`, the canonical-redirect code in `Server.single` and `Server.page`, and the place where the permalink `Structure` is held. The two milestones are ordered and share four pieces of code.
**Order.** M26 merges before M27 (the roadmap's own order, `remaining-work.md` "Order": M26 early, then M27). M27 branches from `main` after M26 PR 3 merges. M27 PR 1 (tokens, `Structure` changes) does not touch the files M26 PR 1 and PR 2 change, so it may start once PR 2 merges; M27's PR that adds the `?p=` and `?page_id=` redirects must wait for M26 PR 3, because both edit the same query-string branch of `serveHome`.
**Shared work, and who creates it.**
1. **The query-string branch of `serveHome`.** Today it handles `m` (`routing.ParseDateQuery`) and `page`/`paged` (`pageParam`). M26 PR 3 adds `s`. M27 adds `p`, `page_id`, the hour/minute/second forms of `m` and `rest_route`. Precedence on `/`, for both plans: `rest_route` (M27), then `p` and `page_id` (M27, a redirect), then a valid `m` (existing), then a non-empty `s` (M26), then the static front page (M26), then the recent-posts list. M26 PR 3 writes that order as a short ordered sequence in `serveHome`, with one comment naming the M27 entries, so M27 inserts its cases without restructuring.
2. **The canonical path of a page.** M26 PR 2 adds `Server.pageCanonicalPath(ctx, post, ancestry)`, which returns `/` for the front page and `Structure.PagePath(ancestry)` otherwise, and calls it from `Server.single` and `Server.page`. M27's `?page_id=ID` redirect (its Requirement 2) SHALL use this function, so a request for the front page's ID redirects to `/`, not to the page's own path. M27's plan must say so.
3. **`routing.Structure` and `classifyPath`.** M26 PR 3 adds one row (`KindSearch`) and appends `KindSearch` to the accepted kinds in `classifyPaginated`. It adds no field to `Structure` and no field on `Server` that caches a `Structure`; M26 code reads `s.permalinks` inline, as the existing handlers do. M27's runtime reload (its Requirement 4) replaces `Server.permalinks` and `RESTMapper.permalinks` atomically. M26's code is safe under that change because it holds no copy. M27 adds its token rows to the same function, after M26's merge.
4. **Route registration.** `Server.Routes` registers three static routes in M26: `POST /wp-login.php`, `GET /search/*` and the root `NotFound`. None is derived from the `Structure`, so M27's rebuild of the content patterns (`contentPatterns`) does not touch them; if M27 rebuilds the whole chi mux on reload it re-runs `Routes()` and re-registers them. M27's plan must keep `Routes()` as the one place that builds the mux.
`rest_commentlink_test.go` pins that `GET /?p=1` equals `GET /`. M26 does not change that. M27 replaces that test when it adds the redirect.
### Grounding against grimoire at `main` `a36abe1`
Each line below was read from the code, not recalled.
- **Router.** `Server.Routes` (`internal/web/router.go`) registers `/healthz`, static, theme static, `/login`, `/logout`, `POST /comment`, `/wp-content/uploads/*`, `GET /` (`s.home`), the admin and REST groups, then `contentPatterns(s.permalinks)` and, when `s.pages != nil`, `/{slug}/*`, all to `s.handler(s.resolve)`. `requireArchiveDeps` and `requireCustomDeps` panic on missing wiring. The root mux has no `NotFound` handler; `adminAPIRouter` (`adminroutes.go`) and the `/wp-json` sub-router built in `rest_router.go` set their own, and the embedded admin SPA is served by its own handler under `/admin`.
- **Handlers.** `home` calls `serveHome(w, r, routing.Target{})`; `serveHome` handles `KindHome` redirects, the `m` date query, then lists `s.posts.RecentPage(ctx, page, content.DefaultPerPage)` and renders kind `index` with `render.IndexData`. `resolve` classifies once and delegates to `serveHome`, `single`, `categoryArchive`, `tagArchive`, `authorArchive`, `dateArchive`, `page`, `customPost`, `customArchive`, `customTermArchive`. `single` resolves with `resolveSingle`, computes a page's canonical from `s.pages.AncestryFor` and `Structure.PagePath`, then `renderSingle`. `renderSingle` picks kind `single` or `page` from `post.Type`, builds `render.SingleData` and calls `renderHTML`. `renderArchive` is the shared archive tail. `renderHTML` renders into a buffer, applies `render.post_html` for kinds `single` and `page`, and writes. `handler` (`middleware.go`) maps `domain.ErrNotFound` to plain `Not Found`.
- **Views.** `postView` and `postViews` (`internal/web/view.go`) cast `p.Content` and `content.Excerpt(p)` to `template.HTML`. Callers: `serveHome`, `serveDateQuery`, `renderArchive`, `renderSingle`. `termView` fills `render.TermView{Name, Slug, Taxonomy}`.
- **Engine.** `render.Load(themesDir, theme)` requires `base.tmpl` and `index.tmpl`, parses the fixed `contentTemplates` list each with `base.tmpl` and `partials/*.tmpl`, and stores `Engine.templates[name]`. `Render(w, kind, data)` walks `hierarchy[kind]` (default `{"index"}` for an unknown kind) and executes `"base"`. `templateFuncs` has `add` and `sub`. `themes/default/templates` has `base`, `index`, `single`, `page`, `category`, `archive`, `login` and the partials `comments`, `nav-menu`, `post-card`. `theme.yaml` is read by nothing.
- **Routing.** `Structure.Classify` strips a trailing `page/{n}` (`splitPageSuffix`), classifies the rest (`classifyPaginated`, which accepts `KindCategory`, `KindTag`, `KindAuthor`, `KindDate`, `KindCustomArchive`, `KindCustomTerm`), otherwise `classifyPath`: row 1 empty path, rows 2-5 category, tag, author bases, row 6 dates, 6.5 custom archive, 7 the structure's own shape, 7.2 custom single and term, 7.5 two or more segments is `KindPage`, 8 one segment is a flat `KindPost`. `KindHome` is returned only for `/page/{n}`. `Structure.PaginatedPath(base, n)` and `PageLinks(base, page, totalPages)` build pagination URLs; `PaginationPatterns` registers `/page/{pagenum}`.
- **Content.** `PostService` (`internal/content/post.go`): `RecentPage` (type `post` only, `CountByStatus(ctx, "post", "publish")`), `BySlug` (`post` and `page`, published), `PublishedByID`, `AuthorArchive`, `DateArchive`. `clamp(page, perPage)` and `newPage(page, perPage, total)` (`pagination.go`). `content.Excerpt(p)` derives text from the body. `OptionService.Get(ctx, name)` returns `""` for an absent option; there are no constants for `show_on_front`, `page_on_front`, `page_for_posts` or `sticky_posts` (`unstickOptionName` is private to `writeservices.go`). `PostWriteService.unstick` parses `sticky_posts` with `php.Unserialize` into `map[string]any` of `int`. `content.CanEditPostRow(reg, actor, p)` (M25). `SearchService`, `PostSearchInput`, `SearchPosts`, `PostSubtypes` and `ParseSearchTerms` (M24). `RESTMapper.restCommon` builds `Content` and `Excerpt` for every row.
- **Storage.** `domain.PostMetaRepository` reads `_thumbnail_id` and two attachment keys. `wprepo.PostMetaRepo.get` is the private single-key read, ordered `meta_id DESC`. `storage.Repositories.PostMeta` is built in `internal/storage/factory.go`. The contract harness is `storagetest.NewReposWithPrefixFunc`; `postmeta_contract.go` registers `runPostMetaContract` and siblings in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go`.
- **Auth and cookies.** `Server.authCfg.Secure` (`AuthConfig`) drives the session cookie's `Secure`; `authhandlers.go` sets session cookies with `HttpOnly`, `SameSite=Lax`, `Path=/`. `PrincipalFrom(ctx)` returns the resolved principal when `SessionMiddleware` is mounted.
- **Wiring.** `buildHandler` (`cmd/grimoire/assembly.go`) builds `options := content.NewOptionService(repos.Options)`, the `posts` service, the REST search with `content.NewSearchService(repos.PostSearch, repos.TermReader, deps.Registry)`, and chains `With...` calls on `web.NewServer(...)`. `resolvePermalinks` (`cmd/grimoire/permalinks.go`) reads the permalink options once.
- **Tests and harness.** `newTestServerSeeded(t, structure, extra seedFunc)`, `get`, `getWithCookie` (`handlers_test.go`); `newRESTRouter`, `newAppPasswordRESTRouter` (`rest_router_test.go`, `rest_apppassword_comments_test.go`); `TestGoldenIndex`, `TestGoldenSingle`, `TestGoldenCategory` (`internal/render/golden_test.go`, files in `internal/render/testdata/golden/`); `TestRenderArchiveKindHierarchy` (`hierarchy_test.go`); `TestUnknownSlug404`; `TestBuiltinGolden` (`cmd/grimoire/assembly_builtin_golden_test.go`); `internal/web/testdata/wp/provenance.json`; real-database tests under `test/e2e/` (`m24_search_realdb_test.go`, `m25_realdb_test.go`) gated on `GRIMOIRE_TEST_WP_DSN`.
## Architecture
```mermaid
flowchart TD
    subgraph "PR 1: password"
        PV[postViewFor / postViewsFor] --> PC[postPassChecker]
        PC --> PH[phpass.Verify]
        PS[POST /wp-login.php?action=postpass] --> PHH[phpass.Hash]
        RM[RESTMapper.restCommon] --> RV[content.RevealProtected]
        RW[web REST handlers] --> RV
    end
    subgraph "PR 2: hierarchy, front page, sticky"
        EL[render.Load discovers templates] --> EF[Engine.RenderFirst, Engine.Has]
        CB[render/candidates.go] --> EF
        H[handlers single, page, archives] --> CB
        H --> PT[domain.PageTemplateReader]
        PT --> MR[wprepo.PostMetaRepo.PageTemplate]
        NF[Server.pageHandler, frontNotFound] --> EF
        FP[OptionService.FrontPage] --> SH[serveHome]
        ST[content.StickyIDs, PostService.RecentPageSticky] --> SH
    end
    subgraph "PR 3: search"
        CL[routing KindSearch row] --> RS[resolve]
        SH --> SS[serveSearch]
        RS --> SS
        SS --> SP[content.SearchService.SearchPage]
        SP --> PS2[domain.PostSearcher]
        SS --> EF
    end
```
One request, one path: chi route, `Server.pageHandler`, handler, resolution of the entity (404 when absent), canonical redirect, page range guard, view construction through the password gate, candidate list, `renderHTMLFirst`, write.
## Components and Interfaces
### PR 1 — `phpass.Hash`, `internal/auth/phpass/hash.go` (new)
```go
// Hash returns a portable phpass hash of password in the form
// PasswordHash(8, true)->HashPassword() produces: "$P$B" + 8 salt characters
// from 6 random bytes + the iterated-MD5 digest, 34 characters in all. It exists
// for the post password cookie (M26) only; user passwords are hashed with bcrypt.
func Hash(password string) (string, error)
```
It draws 6 bytes from `crypto/rand`, encodes them with `encode64(b, 6)` for the salt, builds `"$P$" + string(itoa64[13]) + salt`, and runs the same loop as `Verify` (extract that loop into an unexported `crypt(password, setting string) string` that both use, so the two cannot drift). The package comment changes from "there is deliberately no Hash function" to "Hash exists only for the post password cookie". `//nolint:gosec` comments follow the existing ones.
### PR 1 — `content` marker and the REST mapper, `internal/content/protected.go` (new)
```go
// RevealProtected returns ctx marked so RESTMapper keeps a protected row's
// content.rendered and excerpt.rendered. Only the web layer calls it, after
// proving a password or an edit capability.
func RevealProtected(ctx context.Context) context.Context

// ProtectedExcerpt is WordPress's get_the_excerpt text for a locked row.
const ProtectedExcerpt = "There is no excerpt because this is a protected post."
```
`RESTMapper.restCommon` (`rest.go`): when `p.Password != ""` and the context is not marked, `Content.Rendered` and `Excerpt.Rendered` are `""`; `Protected` stays `p.Password != ""`. Nothing else in the mapper changes; `Revision` and `Autosave` mapping are editor-only and untouched.
### PR 1 — REST gate, `internal/web/rest_posts.go`, `rest_custom_posts.go`, `rest_media.go`
```go
// restProtectedAccess marks r's context when the caller may read p's body, and
// reports a wrong password. It returns the (possibly marked) request.
func (s *Server) restProtectedAccess(r *http.Request, p domain.Post) (*http.Request, restPasswordResult)
```
Result is one of `granted`, `none` (no password supplied; blanked unless editor), `incorrect` (supplied and wrong). Rules, in order: a principal with `content.CanEditPostRow(s.registry, principal, p)` reveals; otherwise a `password` query value equal to `p.Password` under `subtle.ConstantTimeCompare` reveals; a non-empty value that differs is `incorrect`. Call sites, all through `mapRESTPost` or its callers: `handleRESTPostsCollection` (collection: reveal per row; `incorrect` is ignored and the row stays blank), `writeRESTPostsBySlug` and `handleRESTPostSingle` (item: `incorrect` answers `403 rest_post_incorrect_password`, "Incorrect post password."), `handleRESTPostUpdate` and `writeRESTPostResult` (writer: the caller already passed the write check, so the same edit rule reveals), and the `up` embed in `rest_media.go` (`restMapper.Page`/`Post` of the parent, revealed under the same rules). `mapRESTPost` takes the possibly marked request, so its body is unchanged except for the context it passes.
### PR 1 — the public gate and the postpass flow, `internal/web/postpass.go` (new)
```go
// postPassChecker decides, once per request, whether the visitor holds a valid
// postpass cookie for a row. It reads the siteurl option and the cookie lazily
// and memoizes phpass.Verify per distinct post_password.
type postPassChecker struct { /* r, s, cookie string, haveCookie bool, memo map[string]bool */ }

func (s *Server) newPostPassChecker(r *http.Request) *postPassChecker
func (c *postPassChecker) Locked(p domain.Post) bool   // p.Password != "" && !valid
func (c *postPassChecker) Invalid(p domain.Post) bool  // cookie present but not valid for p

func postPassCookieName(siteURL string) string        // "wp-postpass_" + hex(md5(siteURL))
func safeLocalRedirect(raw string) string             // Requirement 2.4
func (s *Server) postPassSubmit(w http.ResponseWriter, r *http.Request) error
func (s *Server) postViewFor(ctx context.Context, c *postPassChecker, p domain.Post) render.PostView
func (s *Server) postViewsFor(ctx context.Context, c *postPassChecker, ps []domain.Post) []render.PostView
```
`postViewFor` is where the gate sits. For a protected row it sets `Protected = true`. If `c.Locked(p)`, it first blanks `p.Content` and `p.Excerpt` on the **copy** it was given, then builds the view with `postView` (so `content.Excerpt(p)` derives nothing), then sets `Locked = true` and `Excerpt` to the escaped `content.ProtectedExcerpt` text. Blanking before the view is built is what makes the gate fail closed.
`postPassSubmit` (route `POST /wp-login.php`, registered always, through `s.handler`): parse the form with `r.ParseForm`; if `r.URL.Query().Get("action") != "postpass"` return `domain.ErrNotFound` (the `404` of today); read `redirect_to` through `safeLocalRedirect`; if `post_password` is present, set the cookie (`Name: postPassCookieName(siteurl)`, `Value: phpass.Hash(...)`, `Path: "/"`, `Expires: now + 10 days`, `HttpOnly: true`, `SameSite: Lax`, `Secure: s.authCfg.Secure || r.TLS != nil`); answer `302`. A `phpass.Hash` error answers `500` through `handler`. The body is limited with `http.MaxBytesReader` (64 KiB).
`renderSingle` builds a `render.PasswordFormView{Action: "/wp-login.php?action=postpass", RedirectTo: r.URL.Path, FieldID: "pwbox-"+ID, Invalid: c.Invalid(post)}` when the row is locked, sets `Comments` to empty and `CommentCount` to 0, and skips the comment CSRF cookie and the comment form data (WordPress's `comments_template` returns early for a locked post). `RedirectTo` is the request path, which for a served single is already the canonical path (the canonical redirect ran first).
### PR 1 — `internal/render/view.go`
```go
type PostView struct { /* existing fields */
    Protected bool // the row has a post_password
    Locked    bool // Protected and no valid cookie: Content is empty, Excerpt is the protected text
}
type PasswordFormView struct {
    Action, RedirectTo, FieldID string
    Invalid                     bool
}
// SingleData gains: PasswordForm *PasswordFormView
```
All additive. A template that ignores them keeps compiling, and renders no body for a locked row because the body is already empty.
### PR 2 — the engine, `internal/render/engine.go`
```go
// Load parses base.tmpl once per content template. Content templates are every
// templates/*.tmpl and templates/*/*.tmpl except base.tmpl and partials/*.
func Load(themesDir, theme string) (*Engine, error)

func (e *Engine) Has(name string) bool
func (e *Engine) RenderFirst(w io.Writer, kind string, candidates []string, data any) error
func (e *Engine) Render(w io.Writer, kind string, data any) error // = RenderFirst(w, kind, nil, data)
```
Name of a template: path relative to `templates/`, slash-separated, without `.tmpl` (`page-templates/wide`). A file in a subdirectory whose base name equals `base.tmpl` or a partial's base name is a `Load` error naming it, because `template.ParseFiles` names templates by base name and the two would collide. `contentTemplates` is replaced by the discovery; the `partials/comments` and `partials/nav-menu` entries it carried were already skipped (`strings.HasPrefix(name, "partials/")`). `RenderFirst` tries each candidate present in `e.templates`, then `hierarchy[kind]`, then returns `render: no template available for kind %q`. The `hierarchy` map becomes:
| Kind | Fixed fallback |
|---|---|
| `index` | `index` |
| `single` | `single`, `singular`, `index` |
| `page` | `page`, `singular`, `single`, `index` |
| `category`, `tag`, `author`, `date` | `{kind}`, `archive`, `index` |
| `archive` | `archive`, `index` |
| `home` (new) | `front-page`, `home`, `index` |
| `search` (new) | `search`, `index` |
| `404` (new) | `404` |
| `login` | `login` |
`singular` is added to `single` and `page` as WordPress has it; `single` stays after it for a page, the one extra candidate (Correction 5).
### PR 2 — candidate builders, `internal/render/candidates.go` (new)
Pure functions, table-tested. An empty or `/`-containing slug and a zero ID drop their entries, so no candidate name can address a subdirectory by accident.
```go
// SingularCandidates: kind "single" or "page".
func SingularCandidates(kind, postType, slug string, id int64, templateValue string) []string
// TermCandidates: kind "category" or "tag": {kind}-{slug}, {kind}-{id}.
func TermCandidates(kind, slug string, id int64) []string
// AuthorCandidates: author-{nicename}, author-{id}.
func AuthorCandidates(nicename string, id int64) []string
// CustomArchiveCandidates: archive-{type}.
func CustomArchiveCandidates(postType string) []string
// CustomTermCandidates: taxonomy-{tax}-{slug}, taxonomy-{tax}, taxonomy.
func CustomTermCandidates(taxonomy, slug string) []string
// PageTemplateName maps a _wp_page_template value to a template name, or "", false.
func PageTemplateName(value string) (string, bool)
```
`SingularCandidates("single", "product", "widget", 7, "templates/wide.php")` returns `[wide, single-product-widget, single-product]`, to which `RenderFirst` appends `single`, `singular`, `index`. `("page", "page", "about", 9, "")` returns `[page-about, page-9]`, then the fixed `page`, `singular`, `single`, `index`. `PageTemplateName` trims spaces, drops one `.php` or `.tmpl` suffix, drops one leading `templates/` element (so a ported theme keeps its WordPress value), and returns false for `""`, `default`, a leading `/`, a `..` element, a `:` or a backslash. The value `templates/wide.php` becomes `wide` (file `templates/wide.tmpl`); `page-templates/wide.php` becomes `page-templates/wide` (file `templates/page-templates/wide.tmpl`). The docs state the mapping.
### PR 2 — page template storage, `internal/domain/repository.go`, `internal/storage/wprepo/postmeta.go`
```go
// PageTemplateReader reads the _wp_page_template postmeta of a row.
type PageTemplateReader interface {
    // PageTemplate returns the value of the row's _wp_page_template meta, or ""
    // when the key is absent. When the key appears more than once the row with the
    // lowest meta_id wins, as get_post_meta( $id, $key, true ) returns it.
    PageTemplate(ctx context.Context, postID int64) (string, error)
}
```
Separate from `PostMetaRepository` so existing fakes of that interface keep compiling. `PostMetaRepo.PageTemplate` is one `SELECT meta_value ... WHERE post_id = ? AND meta_key = '_wp_page_template' ORDER BY meta_id ASC LIMIT 1`, with the same `bun.Ident` handling as `get` and `sql.ErrNoRows` mapped to `""`. `storage.Repositories` gains `PageTemplate domain.PageTemplateReader` set in `factory.go` to the same `PostMetaRepo`. The contract is `RunPageTemplateContract(t, newRepos NewReposWithPrefixFunc)` in `storagetest/pagetemplate_contract.go`, registered in the three vendor test files.
### PR 2 — handlers, `internal/web/handlers.go`
`Server` gains `pageTemplates domain.PageTemplateReader` (`WithPageTemplates`, nil allowed: no template value). `renderSingle(w, r, post)` becomes a thin wrapper over `renderSingleWith(w, r, post, extra ...string)`. It reads the template value (`s.pageTemplates.PageTemplate`, one query, skipped when nil), builds `render.SingularCandidates(kind, post.Type, post.Slug, post.ID, value)`, prepends `extra`, and calls `renderHTMLFirst(w, r, kind, candidates, data)`. `renderHTML(w, r, kind, data)` stays and calls `renderHTMLFirst(w, r, kind, nil, data)`; the `render.post_html` filter still keys on `kind` (`single`, `page`). Archives: `categoryArchive` and `tagArchive` pass `render.TermCandidates(kind, term.Slug, term.ID)` through `renderArchive`, which gains a `candidates []string` parameter; `authorArchive` passes `AuthorCandidates(t.Slug, archive.AuthorID)`; `customArchive` and `customTermArchive` pass the custom candidates; `dateArchive` and `serveDateQuery` pass nil. `termView` fills the new `TermView.ID`. `content.Archive` gains `AuthorID int64`, set by `PostService.AuthorArchive` from `user.ID`. Both fields are additive.
### PR 2 — the 404 template, `internal/web/notfound.go` (new)
```go
func (s *Server) pageHandler(h handlerFunc) http.Handler   // handler, but ErrNotFound -> s.writeNotFound
func (s *Server) frontNotFound(w http.ResponseWriter, r *http.Request)
func (s *Server) writeNotFound(w http.ResponseWriter, r *http.Request, plain func())
```
`writeNotFound` renders `render.NotFoundData{SiteTitle, Tagline}` into a buffer with `RenderFirst(&buf, "404", nil, data)` when `s.render.Has("404")`, then writes `404` and the buffer; on a render error, or when the theme has no `404`, it calls `plain`: `pageHandler` passes the `http.Error(w, "Not Found", http.StatusNotFound)` that `handler` writes today, and `frontNotFound` passes `http.NotFound(w, r)`, the body chi writes today for an unmatched path. Either way a theme without `404.tmpl` sees no change. `Routes()` registers `s.pageHandler` (not `s.handler`) for `GET /`, every `contentPatterns` entry, `/{slug}/*` and `/search/*`, and sets `r.NotFound(http.HandlerFunc(s.frontNotFound))` on the root mux. `/login`, `/logout`, `POST /comment`, uploads, static and theme static keep `s.handler` or their own handlers, so their `404` bodies are unchanged. chi copies a root `NotFound` into every mounted sub-router that has none (`/wp-json` outside `/wp/v2`, for example), so setting it cannot be scoped by mount. `frontNotFound` therefore starts with a path check: a path equal to or under `/wp-json`, `/admin`, `/theme`, `/wp-content` or `/assets` goes to `http.NotFound(w, r)`, which is the body chi writes today. The `/wp/v2` and `/admin/api` sub-routers keep their own `NotFound` and never reach it. The option read for `SiteInfo` runs only on the `404` template path.
### PR 2 — front page and sticky posts, `internal/content/frontpage.go`, `sticky.go` (new), `option.go`
```go
const (
    OptionShowOnFront = "show_on_front"
    OptionPageOnFront = "page_on_front"
    OptionPageForPosts = "page_for_posts"
    OptionStickyPosts = "sticky_posts"
)
type FrontPageSetting struct {
    Static      bool  // show_on_front == "page"
    FrontID     int64 // page_on_front (0 when unset or not positive)
    PostsPageID int64 // page_for_posts
}
func (s *OptionService) FrontPage(ctx context.Context) FrontPageSetting

// StickyIDs parses the sticky_posts option value. Malformed input, non-integer
// values and non-positive ids are dropped; order and duplicates are removed.
func StickyIDs(raw string) []int64

// RecentPageSticky is RecentPage with WordPress's sticky rule applied on page 1.
func (s *PostService) RecentPageSticky(ctx context.Context, page, perPage int, sticky []int64) ([]domain.Post, Page, error)
```
`RecentPageSticky` calls `RecentPage`, returns it unchanged when `page != 1` or `sticky` is empty, otherwise moves the sticky rows already on the page to the front in page order, then fetches each remaining id with `PublishedByID` (skipping `domain.ErrNotFound` and any row whose `Type` is not `post`), orders those by `Date` descending then `ID` descending, and inserts them after the moved rows. `Page` is the one `RecentPage` returned, so totals do not change. No new port: the sticky list is short and each fetch is a primary-key read.
In `serveHome` (and in the shared `serveRecentList` below):
```go
fp := s.options.FrontPage(ctx)            // one to three option reads, only on the home route
```
- `Static` and `FrontID` names a published `page` (`s.posts.PublishedByID`, type check): `KindNone` renders it through `renderSingleWith(w, r, post, "front-page")` and the page candidates; `KindHome` (`/page/{n}`) answers `domain.ErrNotFound`.
- Otherwise the recent-posts list renders through `renderHTMLFirst(w, r, "home", []string{"front-page", "home"}, data)`, with `RecentPageSticky` on page 1.
`serveRecentList(w, r, t, base string, candidates []string)` is the list body factored out of `serveHome`, so the posts page reuses it. `Server.single` and `Server.page` call `s.isPostsPage(ctx, post)` (`Static`, `PostsPageID == post.ID`, type `page`) after their canonical redirect and, when true, call `serveRecentList` with candidates `[]string{"home"}` and the page's own canonical path as `base` (so `PageLinks` builds `{path}?page=N` through a small `queryPageLinks(base, page, total)` helper: the path-form is not supported there).
`Server.pageCanonicalPath(ctx, post, ancestry)` returns `"/"` when `Static` and `post.ID == FrontID`, else `s.permalinks.PagePath(ancestry)`. `single` calls it in its page branch; `page` calls it before its own comparison. When `s.pages == nil`, `single` still redirects the front page to `/` through a guard placed before the `Canonical` comparison.
### PR 2 — wiring
`buildHandler` adds `.WithPageTemplates(repos.PageTemplate)`. Nothing else: the front page and sticky read through `s.options` and `s.posts`, both already wired.
### PR 3 — routing, `internal/routing/classify.go`, `routing.go`
```go
// KindSearch addresses /search/{term}[/page/{n}]. Target.Segments holds the term
// segments after "search". It is appended after KindHome so no value shifts.
KindSearch
func (s Structure) SearchPath(term string) string // "/search/" + escaped segments, trailing slash per s.TrailingSlash
```
Row 7.4 in `classifyPath`: placed after row 7.2 (custom single and term) and before row 7.5 (nested page), so every base that exists today, including a custom type slugged `search` and a `category_base` of `search`, keeps winning. It claims a path whose first segment is `search` and which has at least one further segment, sets `Kind = KindSearch` and `Segments = segs[1:]`. `classifyPaginated` accepts `KindSearch` so `/search/term/page/2/` classifies with `Page = 2`. `Server.resolve` gains `case routing.KindSearch`: `s.search == nil` answers `domain.ErrNotFound`, otherwise `serveSearch`. `Server.Routes` registers `GET /search/*` to `s.pageHandler(s.resolve)` only when `s.search != nil`. A page whose slug is `search` and that has children is shadowed for those children, as in WordPress; the bare `/search` still reaches the flat row. `Structure.Notes()` is unchanged.
### PR 3 — `content.SearchService.SearchPage`, `internal/content/search.go`
```go
// SearchPage is SearchPosts for one numbered page: it clamps page and perPage
// like the archives, fills Limit and Offset, and returns the Page contract.
func (s *SearchService) SearchPage(ctx context.Context, in PostSearchInput, page, perPage int) ([]domain.Post, Page, error)
```
It computes `limit, offset, clamped := clamp(page, perPage)`, calls `SearchPosts` with `Limit` and `Offset` set, and returns `newPage(clamped, limit, total)`. `SearchPosts` and the REST search are unchanged.
### PR 3 — search handler, `internal/web/search.go` (new)
```go
func (s *Server) WithFrontSearch(svc *content.SearchService) *Server
func (s *Server) serveSearch(w http.ResponseWriter, r *http.Request, term string, t routing.Target, pathForm bool) error
```
`serveHome` calls `serveSearch(w, r, term, t, false)` when `t.Kind` is `KindNone` or `KindHome`, `s.search != nil`, no valid `m`, and `strings.TrimSpace(r.URL.Query().Get("s")) != ""`; `resolve` calls it with `pathForm = true` and `term = strings.Join(t.Segments, "/")`. The handler: `page := pageFor(r, t)`; principal present means `Authenticated`; `rows, pg, err := s.search.SearchPage(ctx, content.PostSearchInput{Search: term, Authenticated: ok}, page, content.DefaultPerPage)`; `page > 1 && pg.Total > 0 && page > pg.TotalPages` is `domain.ErrNotFound`. Links: in the path form `base := s.permalinks.SearchPath(term)` and `prev, next := s.permalinks.PageLinks(base, pg.Page, pg.TotalPages)`; in the query form `base := "/"`, `PageLinks` as above, then `?s=` plus `url.QueryEscape(term)` appended to each non-empty link. Views come from `postViewsFor` with a fresh `postPassChecker`, so a locked row renders with no body. The data is `render.SearchData`; the kind is `search`, candidates nil (fixed fallback `search`, `index`). The handler sets no cache or `Link` header, performs no canonical redirect (WordPress's `redirect_canonical` skips searches), and echoes the term only through the template.
### PR 3 — default theme
`themes/default/templates/`: `search.tmpl` (heading "Search results for: {{.Query}}", a search form posting `GET /` with `name="s"`, the card grid and the same pagination block as `archive.tmpl`, "No results." when empty), `404.tmpl`, `home.tmpl` (same body as `index.tmpl`), `front-page.tmpl` (same, so a site can edit it), `singular.tmpl` (the article block of `single.tmpl`), `partials/password-form.tmpl`; `single.tmpl` renders the form in place of the content when `.PasswordForm`; `single.tmpl` and `post-card.tmpl` print "Protected: " when `.Post.Protected` or `.Protected`. All use `{{.Query}}` and every other value through `html/template` auto-escaping; none uses `template.HTML` for visitor input. `home.tmpl`, `front-page.tmpl` and `singular.tmpl` duplicate existing bodies on purpose, so the default theme documents each candidate by file; they add no new behavior. If review prefers fewer files, `home` and `front-page` can be dropped without changing the engine.
### Extension hooks
- `rest.pre_dispatch` and `rest.response` apply unchanged to the REST reads; the blanked body is what filters see.
- `render.post_html` (`hookRenderPostHTML`) fires for kinds `single` and `page` as today, including for the static front page (kind `page`) and, with a locked row, for the form-only page. It does not fire for `search`, `404` or `home`.
- No new hook. Hook breadth is M36.
### Public and REST visibility summary
| Request | Anonymous, no cookie | Anonymous, valid cookie | Signed-in editor (web) | REST, no `password` | REST, right `password` | REST, wrong `password` (item) | REST editor |
|---|---|---|---|---|---|---|---|
| Single of a protected row | form, no body | body | form, no body (cookie rule, no capability bypass) | n/a | n/a | n/a | n/a |
| List card of a protected row | text only, no excerpt | excerpt | no excerpt | n/a | n/a | n/a | n/a |
| Search | excluded | excluded | listed, locked | n/a | n/a | n/a | n/a |
| `GET /posts/{id}` | n/a | n/a | n/a | `200`, `rendered: ""`, `protected: true` | `200`, body | `403 rest_post_incorrect_password` | `200`, body |
| `GET /posts` (row) | n/a | n/a | n/a | blank | blank unless the same value matches | blank | body |
## Data Models
No table, column or index is added. Rows touched:
| Table | Columns | By |
|---|---|---|
| `{prefix}posts` | `post_password` (read: gate, search filter, REST); `post_content`, `post_excerpt`, `post_title`, `post_name`, `post_type`, `post_status`, `post_date`, `ID`, `post_parent` (read, existing) | `PostRepo`, `PostSearcher` |
| `{prefix}postmeta` | `_wp_page_template` (read, new) | `PostMetaRepo.PageTemplate` |
| `{prefix}options` | `siteurl` (cookie hash), `show_on_front`, `page_on_front`, `page_for_posts`, `sticky_posts` (read) | `OptionService` |
No row is written by M26 except the cookie, which is client-side.
## Error Handling
| Condition | Status | Body |
|---|---|---|
| `POST /wp-login.php` without `action=postpass` | 404 | `Not Found` |
| `POST /wp-login.php?action=postpass`, any `post_password` or none | 302 | `Location` is the sanitized `redirect_to` |
| `phpass.Hash` fails (no entropy) | 500 | `Internal Server Error` |
| REST item read with a wrong `password` | 403 | `rest_post_incorrect_password`, "Incorrect post password." |
| Search page past the last, with results | 404 | theme `404` or `Not Found` |
| Search with no match | 200 | `search` template, empty list |
| Front page requested at `/page/{n}/` in static mode | 404 | as above |
| Front page's own path | 301 | `Location: /`, query kept |
| Unmatched path under the root mux | 404 | theme `404` when present, else chi's `404 page not found` as today |
| `404` template fails to execute | 404 | plain `Not Found` |
| Template parse error in a discovered file | startup failure | `render: parse {name}: ...` |
| Unknown or invalid `_wp_page_template` value | 200 | falls through to the next candidate |
## Testing Strategy
- **Unit (`internal/auth/phpass`).** `Hash` returns 34 characters starting `$P$B`; two hashes of one password differ; `Verify(pw, Hash(pw))` is true and `Verify(other, Hash(pw))` false; the vectors already in `phpass_test.go` still pass after the shared `crypt` extraction; a WordPress-issued `$P$B` hash for a known password verifies.
- **Unit (`internal/content`).** `protected_test.go`: `restCommon` blanks both fields for a protected row, keeps them for an unmarked-then-marked context, never blanks an unprotected row. `sticky_test.go`: `StickyIDs` over well-formed, empty, malformed, non-integer, duplicate and non-positive input; `RecentPageSticky` moves in-page stickies in page order, inserts off-page stickies newest first, drops draft, trashed, page-type and missing ids, leaves page 2 and an empty list untouched, keeps `Page.Total`. `frontpage_test.go`: `FrontPage` for `posts`, `page`, absent and non-numeric options. `search_page_test.go`: `SearchPage` clamps, offsets and totals over a fake `PostSearcher`.
- **Unit (`internal/render`).** `candidates_test.go`: table of every builder, including a slug with `/`, a zero ID, an empty slug, and `PageTemplateName` over `default`, empty, `../x.php`, `/etc/x.php`, `a:b.php`, `templates/wide.php`, `wide.tmpl`. `engine_discovery_test.go`: nested template discovery, `base.tmpl` and `partials/` exclusion, a basename collision error, a parse error naming the file. `hierarchy_test.go` gains the new kinds in the style of `TestRenderArchiveKindHierarchy`: each file on disk wins in the documented order, and a theme with only `index.tmpl` resolves every kind. `TestGoldenIndex`, `TestGoldenSingle`, `TestGoldenCategory` pass unmodified.
- **Handler (`internal/web`).** `postpass_test.go` (PR 1; its first test is the RED proof): a protected post's body is absent from `/{slug}`, `/`, a category archive and a nested page for an anonymous visitor; the excerpt text appears in cards; the form renders with `pwbox-{ID}`; a valid cookie (built with `phpass.Hash`) shows the body; a cookie for another password, a non-`$P$B` cookie and a garbage cookie stay locked, with `Invalid` set for a present cookie; a signed-in editor without the cookie stays locked; comments are absent when locked; `POST /wp-login.php?action=postpass` sets the cookie with the documented attributes, answers `302`, and rejects `//evil.test`, `http://evil.test`, `/\evil` and a value with CRLF; `action=login` answers `404`; the cookie name uses `md5(siteurl)`. `rest_postpass_test.go` on `newAppPasswordRESTRouter`: anonymous collection and item blank `content.rendered` and `excerpt.rendered` for a protected row; `?password=` right reveals, wrong is `403 rest_post_incorrect_password` on the item and blank on the collection; an administrator Application Password reveals; the media `up` embed of a protected parent blanks; an unprotected row is unchanged; `content.protected` stays `true`. `candidates_handler_test.go` (PR 2): a seeded theme directory with `page-about.tmpl`, `single-product-widget.tmpl`, `category-news.tmpl`, `author-{nicename}.tmpl`, `templates/wide.tmpl` and a `_wp_page_template` row picks each. `notfound_test.go`: `/nope` and `/a/b/c` return the theme `404` body with `404` when the theme has one and plain text when not; `/wp-json/nope`, `/admin/nope`, `/wp-content/uploads/nope` keep their bodies; a `404.tmpl` that errors falls back to plain. `frontpage_test.go`: static mode renders the page at `/`, `/page/2/` is `404`, the page's own path `301`s to `/` with the query kept, `page_for_posts` lists posts at its path with `?page=2`, absent or unpublished `page_on_front` lists posts, `front-page.tmpl` wins at `/` in both modes. `sticky_home_test.go`: first page order and off-page insertion, page 2, category archive and `?s=` unchanged. `search_test.go` (PR 3): match, no match (`200`), hostile input (markup, `%`, `_`, 10 000 bytes, NUL, invalid UTF-8) escaped and harmless, pagination links with `?s=`, `/page/2/?s=` and `/search/term/page/2/`, past-the-end `404`, empty `s` renders the home page, valid `m` wins, a server built without `WithFrontSearch` renders the home page for `?s=x`, a protected row is excluded anonymously and listed locked when signed in, `index.tmpl` fallback when `search.tmpl` is absent.
- **Routing (`internal/routing`).** `classify_search_test.go`: `/search/a`, `/search/a/b`, `/search/a/page/2/`, `/search` (flat post), `/search/` (flat post), a custom type slugged `search`, `category_base=search` and a `front` structure; The classifier stays a pure function of the path and the `Structure`. `SearchPath` escaping and trailing slash.
- **Contract (`internal/storage/storagetest`).** `RunPageTemplateContract` (`pagetemplate_contract.go`): absent key is `""`, a present key returns its value, a duplicated key returns the lowest `meta_id`, other posts' rows and other keys are ignored. It takes `NewReposWithPrefixFunc`, holds no vendor or prefix literal, and is registered as `TestSQLitePageTemplateContract`, `TestMySQLPageTemplateContract`, `TestPostgresPageTemplateContract` (copy the skip pattern of `TestMySQLPostDependentsPurgerContract`).
- **Wiring (`cmd/grimoire`).** `assembly_postpass_test.go` (PR 1) drives `buildHandler`: a protected post's body is absent over HTTP and over REST, and present with the cookie. `assembly_hierarchy_test.go` (PR 2) proves `_wp_page_template` through the real assembly. `assembly_front_search_test.go` (PR 3) proves `GET /?s=` and `GET /search/x/` through `buildHandler`, beside the existing `assembly_search_test.go`. `TestBuiltinGolden` stays green with no `-update`; no response it drives changes.
- **Golden captures.** Captured, privacy-redacted WordPress output goes to `internal/web/testdata/wp/` beside M24's and M25's files, with entries in `provenance.json`: `postpass_form.html` and `postpass_set_cookie.txt` (PR 1), `search_results.html` and `search_empty.html` (PR 3). Tests compare structure (form fields, cookie attributes, `Location`), not theme markup.
- **Real database.** `test/e2e/m26_realdb_test.go`: read-only census gated on `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX` (skips without the DSN; validate the prefix as `m22_trash_realdb_test.go` does). It counts rows with a `post_password`, rows with a `_wp_page_template`, and parses the `sticky_posts` and `show_on_front` options of the real site, requiring no error and no panic on values such as `default`, an empty option or a nested serialized array, and runs the search service for a sample term. Nothing is written.
- **Cross-vendor.** PR 2 runs the whole storage suite on throwaway MySQL 8.0 and PostgreSQL 16 containers before merge (commands in `tasks.md`), and CI runs the same suite. PR 1 and PR 3 change no storage.
- **Property tests.** `testing/quick`, seeded, as `internal/sanitize` and M22 do: P1 for any `post_password` and cookie, `Locked` is false only when `phpass.Verify` accepts; P2 `RecentPageSticky` returns every natural row exactly once and every valid sticky row exactly once; P3 any `_wp_page_template` value yields only a loaded template name or none; P4 `safeLocalRedirect` returns a string starting with a single `/` for every input.
## Delivery
Three pull requests, in order, each with its own gate (`tasks.md`). Rollback of any PR is a revert: no migration, no config key, no data written in a new shape. PR 1's cookie is a client-side artifact; after a revert, an issued cookie is ignored. PR 2's `Load` change is the only startup-visible behavior; a theme with a malformed unused template file now fails to load (see Risks), so PR 2 lands with a note in the PR description telling operators to run `grimoire` against their theme directory before deploying.
## Decisions awaiting sign-off
The twelve open questions in `requirements.md` each have a default that the tasks implement. Questions that change a task: 2 (tasks 1.3, 3.2), 3 (task 3.2), 4 (task 8.2), 5 (task 13.2), 6 (tasks 12.2, 13.2), 7 (tasks 9.3, 9.4), 8 (task 3.2), 9 (task 8.2), 10 (none; a note), 11 (task 2.4), 1 and 12 (none).
## Risks
- **A protected post that was public is now blank.** That is the fix, and it is visible. Sites that published protected posts without knowing they were readable will see the form. The compatibility docs and the PR description say so.
- **Cookie cost.** `phpass.Verify` with cost character `B` runs 8 192 MD5 rounds. A list page with many protected rows verifies once per distinct password (memoized per request); a page of ten distinct passwords costs about ten verifications, well under a millisecond each. The cookie holds one value, so a visitor unlocks one password at a time, as in WordPress.
- **Offline guessing.** The cookie value is a salted iterated-MD5 hash of the post password, exactly WordPress's, so it is as weak as WordPress's against a stolen cookie. `HttpOnly` and `SameSite=Lax` reduce theft; they do not change the format. The alternative (Open question 2) trades interchange with WordPress for a server-held secret.
- **`/wp-login.php` ownership.** M26 serves one `POST` use of a URL that M35 will redirect for `GET`. M35's plan must keep `action=postpass` working. The risk is a merge-time conflict, not a runtime one.
- **Theme loading is stricter.** `Load` now parses every `.tmpl` under `templates/` and one level below. A stray, unparsable file that was ignored before fails startup with its name. Mitigation: the error names the file, and the default theme and the `testdata` themes in the repository contain none.
- **`LIKE` search cost.** M24's search scans `post_title`, `post_excerpt` and `post_content` with `LOWER(...) LIKE '%term%'`. The public `/?s=` is unauthenticated, so a visitor can trigger it at will. It is the same scan WordPress runs. The plan adds no rate limit; the existing request logger shows it. A site with large content may need a reverse-proxy limit. Full-text indexes are out of scope.
- **Search links go through the flat path.** Result cards link to `/{slug}` (the default theme's `post-card`), which `301`s to the canonical permalink on a structured site. It works; a theme author can build links from a permalink helper later.
- **Static front page and `?page=`.** `?page=2` on `/` in static mode is ignored. A site that used both is unusual; the compatibility docs list it.
- **Sticky rows can exceed the page size.** That is WordPress's behavior; a theme that assumes exactly ten cards still renders.
- **Capturing WordPress output.** No running WordPress was queried while writing this plan. The password form markup, the `Set-Cookie` attributes and the search page head come from reading code. The capture tasks (3.1b, 13.1b) settle them before golden files are final; without a capture the PR description says so and the tests rely on this document.
- **Real-site data.** `sticky_posts` can be `a:0:{}` or hold non-integer values, `_wp_page_template` is `default` on most pages, and `page_on_front` can name a trashed row. The real-database check covers all three.
## Traceability
| Requirement | Design section |
|---|---|
| 1 | PR 1 `postPassChecker`, `postViewFor`; `render.PostView`; visibility summary |
| 2 | PR 1 `phpass.Hash`; `postPassSubmit`; `PasswordFormView` |
| 3 | PR 1 `content.RevealProtected`; `restProtectedAccess`; `RESTMapper.restCommon` |
| 4 | PR 2 engine; `hierarchy` table |
| 5, 6 | PR 2 candidate builders; `domain.PageTemplateReader`; handlers |
| 7 | PR 2 `notfound.go` |
| 8, 9 | PR 2 front page and sticky; merge order and shared work with M27 |
| 10 | PR 3 routing; `SearchPage`; `serveSearch` |
| 11 | PR 3 default theme; wiring; Extension hooks; `tasks.md` documentation tasks |

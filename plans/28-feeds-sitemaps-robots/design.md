# M28 — Feeds, sitemaps and robots.txt: Design

## Overview

Serve RSS 2.0 and Atom feeds for the site, categories, tags, authors, search, custom types and comments, plus `robots.txt`, `wp-sitemap.xml` and the `blog_public` noindex header. Add the shared content pipeline that M29's shortcodes extend.

**Size:** M. **Dependencies:** none for correctness; M27 (shipped) provides the canonical URL of every item.

Three pull requests, in order. PR 1 creates the pipeline and the site feeds. PR 2 adds the archive, search, custom-type and comment feeds and three read ports. PR 3 adds `robots.txt`, sitemaps, the noindex header and the last docs. Each PR is a revert-safe increment: no migration, no write path, no change to a WordPress-owned table.

### Merge order and shared work with M29

M28 is expected to merge before M29. The two milestones both touch how stored `post_content` becomes output HTML, so the work is split as follows. M29's `design.md` carries the mirror of this section.

| # | Shared item | Who creates it | Who uses it |
|---|---|---|---|
| 1 | `content.ContentPipeline`, `content.ContentStage`, `content.NewContentPipeline`, `(*ContentPipeline).With`, `(*ContentPipeline).Render`, and the priority constants `content.StagePriorityBlocks` (10), `content.StagePriorityShortcodes` (11), `content.StagePriorityImages` (12), in `internal/content/pipeline.go` | **M28 PR 1** | M28 feeds and REST (`RESTMapper.renderContent`). M29 adds one stage at priority 11 with `With`, and calls `Render` from the front-end `postView` path. |
| 2 | The extension filter `content.HookTheContent` = `"content.the_content"` (`extensions.ApplyFilters[string]`), run last by `Render` | **M28 PR 1** | Compiled Go extensions. M29's core shortcodes do **not** use it; they are a registry stage. |
| 3 | `content.FeedContext(ctx)` and `content.IsFeed(ctx)` | **M28 PR 1** | M29 shortcodes read `IsFeed` to return feed-safe markup (no `<iframe>`, `<script>`, player markup, no relative URLs). |
| 4 | `content.Excerpt` stripping of shortcodes (`shortcodeRE` in `internal/content/excerpt.go`) | exists; **M28 does not change it** | M29 replaces `shortcodeRE` with the registry-aware `StripShortcodes`. Feed excerpts call `content.Excerpt` and nothing else, so M29's change reaches feeds with no feed change. M28 PR 1 adds a test that pins today's behavior for a feed item (`TestFeedExcerptStripsBracketedText`); M29 updates that test in the same PR that changes the behavior. |
| 5 | The protected-row gate (feed handlers never call `Render` for a locked row) | **M28** | M29: shortcode code runs only inside `Render`, so a locked row's shortcodes never execute in a feed. On the front end the existing `postViewWith` blanks `Content` before `postView`; M29 keeps that order. |
| 6 | Front-end use of the pipeline (`postView` in `internal/web/view.go`) | **M29** (not M28) | M28 leaves the front end casting raw `p.Content`, so the page HTML does not change in M28. Routing the front end through the pipeline also strips block comments there, which is a visible HTML change, and M29 needs it anyway. |
| 7 | `RESTMapper.WithContentPipeline`, `Server.WithContentPipeline`, and the `cmd/grimoire` wiring that builds one pipeline and hands it to both | **M28 PR 1** | M29 adds its stage to the pipeline `cmd/grimoire/assembly.go` builds, in one place. |

Rules that keep the two plans consistent:

- **Stage order** follows WordPress's priorities (`the_content`: `do_shortcode` 11, `wp_filter_content_tags` 12): strip block comments (10), shortcodes (11), REST-only image rewrite (12), then the `content.the_content` filter. grimoire has no `wpautop` or `wptexturize` stage, so `shortcode_unautop` has nothing to undo; M29 does not add one.
- **Feeds and REST get the same text.** A feed's `content:encoded` and REST `content.rendered` differ only by the REST image stage (feeds have no attachment-metadata port in the handler and skip `srcset`).
- **M29 PR 1 branches after M28 PR 1 merges.** M29's parser package (`internal/shortcode`) has no dependency on M28 and can be developed in parallel, but its pipeline wiring task rebases onto M28 PR 1. M28 PR 2 and PR 3 do not depend on M29 and may merge before or after it.
- **`Excerpt` signature.** Neither milestone changes `content.Excerpt(p domain.Post) string`. M29 changes its body only.

### Grounding against grimoire at `main` `a1c7a6e`

| Piece | Today | Used by M28 as |
|---|---|---|
| `routing.Structure.Classify` (`internal/routing/classify.go`) | Pure, total classifier with a precedence table; handles `page/{n}` through `splitPageSuffix` | Called on the base path left after `SplitFeedSuffix`. M28 adds no row. |
| `Server.Routes` (`internal/web/router.go`) | `restRouteRewrite` runs as middleware before the session middleware; admin and REST register before the content patterns | `Server.feedRoute` joins it as a second pre-routing step. |
| `web.Reloadable` (`internal/web/reload.go`) | M27 swaps the whole handler | A swap rebuilds `Server` from `Routes()`, so feed, sitemap and robots routes and the sitemap cache follow without extra code. |
| `PostService.Recent`, `TermService.CategoryArchive`, `TagArchive`, `PostService.AuthorArchive`, `SearchService.SearchPage`, `CustomPostService` | Page-1 reads that already apply `post_status = 'publish'` | Called with page 1 and `perPage = posts_per_rss`. |
| `PostPathEnricher.Enrich` and `Server.pageCanonicalPath` | Fill the transient `domain.Post` fields `Canonical` needs | Called per item through `Server.itemPath`, a new helper that wraps what `Server.single` does today. |
| `content.ProtectedExcerpt`, `postPassChecker.Locked` | Protected-row text and test | The text is reused; `Locked` is **not** used, since a feed never unlocks. |
| `Server.commentView` (`internal/web/comments.go`) | Tier-A sanitize of comment content | Reused as `Server.commentHTML` (extracted; same call) for the comment feed. |
| `OptionService.Get`, `GetErr` | `Get` returns `""` for absence and for errors; `GetErr` keeps errors | `GetErr` for `blog_public` (an error must not read as "not public"); `Get` for the display options. |
| `registry.Registry.Routes`, `PostType.HasArchive` | Public custom types and taxonomies with routes | Types and taxonomies for feeds and sitemaps. |
| `adminMount()` (`internal/web/adminroutes.go`) | The configured admin path | `robots.txt` `Disallow` line and the `feedRoute` skip list. |

## Architecture

```
request
  └─ RequestLogger, Recoverer
      └─ restRouteRewrite              (M27)
          └─ feedRoute                 (M28, new)     feed suffix or ?feed=  → feed handler
              └─ SessionMiddleware
                  └─ chi routes
                        GET/HEAD /robots.txt            (M28 PR 3) → serveRobots
                        GET/HEAD /wp-sitemap.xml        (M28 PR 3) → serveSitemapIndex
                        GET/HEAD /wp-sitemap-*.xml      (M28 PR 3) → serveSitemap
                        … existing routes …
```

`feedRoute` handles only `GET` and `HEAD` requests that carry a feed suffix or `feed` query key; any other method on a feed URL gets `405`. It never matches a path under `adminMount()`, `/wp-json`, `/wp-content`, `/assets` or `/theme` (the same prefixes `frontNotFound` hands back to chi).

A new package `internal/feed` holds the XML model and writers and imports nothing from `internal/web`, `internal/content` or the database. A new package `internal/sitemap` does the same for sitemaps. The handlers in `internal/web` map domain rows to those models. This keeps the XML golden tests free of a database.

## Components and Interfaces

### PR 1 — content pipeline, `internal/content/pipeline.go` (new)

```go
// A stage is one step of the_content. Lower Priority runs first.
type ContentStage struct {
    Name     string
    Priority int
    Run      func(ctx context.Context, s string) string
}

const (
    StagePriorityBlocks     = 10 // strip Gutenberg block comments
    StagePriorityShortcodes = 11 // M29
    StagePriorityImages     = 12 // REST-only today
)

const HookTheContent = "content.the_content"

type ContentPipeline struct{ stages []ContentStage }

func NewContentPipeline() *ContentPipeline                    // one stage: StripBlockComments
func (p *ContentPipeline) With(st ContentStage) *ContentPipeline // returns a copy; stable sort by Priority
func (p *ContentPipeline) Render(ctx context.Context, s string) string

func FeedContext(ctx context.Context) context.Context
func IsFeed(ctx context.Context) bool
```

- `Render` on a nil receiver behaves as `NewContentPipeline()`. It never returns an error: `extensions.ApplyFilters[string]` errors are logged with `slog` (hook name, no content) and the pre-error value is returned, which matches the registry's own contract.
- `With` copies, so two pipelines built from one base cannot share a stage slice. The stages hold no state; a stage must be safe for concurrent use.
- `FeedContext` and `IsFeed` use an unexported context key, the same shape as `RevealProtected` and `protectedRevealed` in `internal/content/protected.go`.
- **REST wiring.** `RESTMapper` gains a `pipeline *ContentPipeline` field and `WithContentPipeline(p)`. `renderContent(ctx, s)` becomes `m.pipeline.With(m.imageStage()).Render(ctx, s)`, where `imageStage()` returns a `ContentStage{Name: "images", Priority: StagePriorityImages, Run: ...}` that calls the existing `containsIMG` probe and `rewriteImages`, and is a pass-through when `m.meta == nil`. The existing short-circuit (no image, no `meta`, return the stripped string untouched) is kept inside the stage, so comment-free, image-free content stays byte-identical (the REST "Req 4.5" guarantee quoted in the current doc comment). The `With` copy is built once in `WithContentPipeline`, not per request.
- **Server wiring.** `Server.WithContentPipeline(p)` stores the pipeline; the feed handlers use it. `cmd/grimoire/assembly.go` builds one `NewContentPipeline()` and passes it to the `Server` and the `RESTMapper`.

### PR 1 — settings, `internal/content/option.go`, `feedsettings.go` (new)

```go
const (
    OptionPostsPerRSS  = "posts_per_rss"
    OptionRSSUseExcerpt = "rss_use_excerpt"
    OptionBlogPublic   = "blog_public"
    OptionWPLang       = "WPLANG"
)

type FeedSettings struct {
    PerFeed     int    // 1..MaxPerPage, default 10
    UseExcerpt  bool   // rss_use_excerpt == "1"
    Language    string // "en-US" when WPLANG is empty; "_" becomes "-"
}

func (s *OptionService) Feed(ctx context.Context) FeedSettings
func (s *OptionService) Public(ctx context.Context) (bool, error) // GetErr; "" and "0" are false
```

`Public` follows PHP's `(bool)` of the stored string: `""` and `"0"` are false, everything else true. An absent option reads as not public, as in WordPress (`get_option` returns `false`). A database error is returned, never read as `false`. `Feed` uses `Get` and the same trimming and parsing as `FrontPage` (non-numeric reads as the default).

### PR 1 — routing helpers, `internal/routing/feed.go` (new)

```go
// SplitFeedSuffix peels a trailing "feed/" or "feed/{type}/" from path.
// base keeps its leading slash and no trailing slash ("" for the site).
func SplitFeedSuffix(path string) (base, feedType string, ok bool)

// FeedPath returns base + "/feed/" (rss2) or base + "/feed/atom/".
func FeedPath(base, feedType string) string
```

`SplitFeedSuffix` accepts `feed`, `rss2` and `atom` after `feed/`, nothing else. A one-segment path `/feed` returns `ok` with an empty base and the caller decides the `301` for a missing trailing slash with `strings.HasSuffix(path, "/")`. It is pure, has no allocation beyond the returned strings, and caps the segment count it examines (it reads the last two segments only). `rss`, `rdf`, `atom` and `rss2` as bare last segments are not feed suffixes (Open question 6), so `/atom/` stays a page lookup.

`ParsePageNumber` and `MaxPageNumber` (`internal/routing/classify.go`) are reused by the sitemap handler for file numbers.

### PR 1 — XML model and writers, `internal/feed` (new)

```go
type Channel struct {
    Title, Link, Description, Language, SelfURL string
    Updated  time.Time
    Items    []Item
}
type Item struct {
    Title, Link, GUID, Creator, AuthorURL string
    Published, Updated time.Time
    Categories []string
    Summary, Content  string  // already HTML; written as CDATA
    CommentsURL, CommentFeedURL string
    CommentCount int
    HasReplies bool
    Enclosures []Enclosure
}
type Enclosure struct{ URL string; Length int64; Type string }

func WriteRSS2(w io.Writer, c Channel, fullText bool) error
func WriteAtom(w io.Writer, c Channel, fullText bool) error
type CommentChannel / CommentItem, WriteCommentsRSS2, WriteCommentsAtom
```

- Elements are written with `encoding/xml`'s `Encoder` and `,cdata` fields, so escaping is the standard library's; there is no hand-built XML. A helper `cleanXML(s string) string` drops runes outside the XML 1.0 `Char` production before any text reaches the encoder (`encoding/xml` writes `,cdata` content as given and does not drop them).
- `Content` is written with `]]>` replaced by `]]&gt;` first (core's rule), so a post cannot close the CDATA section.
- Element order and namespaces follow `feed-rss2.php` and `feed-atom.php` (Requirement 2). `lastBuildDate` and `pubDate` use `"Mon, 02 Jan 2006 15:04:05 +0000"`; Atom uses `2006-01-02T15:04:05Z`. All times are UTC from the `*_gmt` columns.
- The writers take plain strings, not `domain.Post`, so the package is trivially testable and cannot reach a protected body: the web layer decides what text goes in.
- Output is written to a `bytes.Buffer` by the caller; the writers return an error only for a writer failure.

### PR 1 — handlers, `internal/web/feedroutes.go`, `feedhandlers.go` (new)

`Server.feedRoute(next http.Handler) http.Handler`:

1. `feedRequest(r)` decides: path suffix via `routing.SplitFeedSuffix`, or `r.URL.Query().Get("feed")` on `/` (and on `/` with `s=`). Returns the base path, the feed type and a `comments` flag (`comments-rss2`, `comments-atom`).
2. A path equal to `/feed` (no slash) answers `301` to `/feed/` with the query kept. An unknown type answers `404` via `s.writeNotFound`.
3. It calls `s.permalinks.Classify(base)` and dispatches on `Target.Kind`: `KindNone` with an empty base is the site feed; `KindCategory`, `KindTag`, `KindAuthor`, `KindSearch`, `KindCustomArchive`, `KindCustomTerm` are archive feeds (PR 2); `KindPost` and `KindPage` are post comment feeds (PR 2); every other kind answers `404`. PR 1 handles the site feed and answers `404` for the rest, so PR 1 is a complete increment.
4. For `?feed=` with `p` or `page_id`, the row is looked up with `PostService.PublishedByIDTypes` (published only), then served as that row's comment feed (PR 2).

`Server.serveFeed(w, r, spec)` is the one function that renders every feed:

1. Read `FeedSettings`, the `home` base URL, `SiteInfo`.
2. Load the rows through the service the caller chose (page 1, `PerFeed`).
3. For each row build a `feed.Item`: `Server.itemPath` gives the canonical path (`PostPathEnricher.Enrich` for wide structures, `pageCanonicalPath` for pages, `Canonical` otherwise; an enrich error degrades to the flat `/{slug}` path and is logged, as `RESTMapper.postLink` does), the author comes from `UserRepository.ByID` through a per-request memo, categories and tags from `TermsForPost` and `TermReader.TermsByIDs`, comment counts from one `FeedCommentReader.CountsByPost` call (PR 2; PR 1 reads `Comment` counts through the existing `CommentRepository.Count` per item, capped at 100 queries, and PR 2 replaces that with the grouped read).
4. For a locked row (`p.Password != ""`): title `Protected: …`, summary and content `content.ProtectedExcerpt`, no pipeline call, no `Excerpt`, no enclosure read. For any other row: `Excerpt(p)` and `s.pipeline.Render(content.FeedContext(ctx), p.Content)`.
5. Write into a buffer, compute the `ETag`, apply the conditional rules, write headers and body (omit the body for `HEAD` and `304`).

`ETag` is `"` + the first 16 bytes of SHA-256 of the body, hex-encoded, + `"`. `Last-Modified` is the newest `ModifiedGMT` among the rows, formatted with `http.TimeFormat`. The `304` test is a small pure function `feedNotModified(ifNoneMatch, ifModifiedSince, etag string, lastMod time.Time) bool` implementing core's rule, so it is unit-tested without HTTP. `If-None-Match` is compared as a list (a `*` or a comma-separated list is accepted; weak validators `W/` are compared weakly).

**Base URL.** `Server.feedBase(r)` returns the `home` option with trailing slashes trimmed, then `siteurl`, then `restAbs`'s scheme and host from the request. Item links are `base + path`. The front end's `rewriteSelfURLs` is deliberately not applied.

**Language, generator.** `<language>` is `FeedSettings.Language`. No `<generator>` element is written (core's carries its version; grimoire leaks nothing).

### PR 2 — archive, search and custom-type feeds, `internal/web/feedhandlers.go`

| Target | Rows | Title (core text) | `link` |
|---|---|---|---|
| `KindCategory` | `TermService.CategoryArchive(ctx, t.Segments, 1, PerFeed)` | `{blogname} » {term}` | `CategoryPath(arch.Ancestry)` |
| `KindTag` | `TermService.TagArchive(ctx, t.Slug, 1, PerFeed)` | `{blogname} » {term}` | `TagPath(slug)` |
| `KindAuthor` | `PostService.AuthorArchive(ctx, t.Slug, 1, PerFeed)` | `{blogname} » Posts by {display name}` | `AuthorPath(nicename)` |
| `KindSearch` or `?s=` | `SearchService.SearchPage(ctx, PostSearchInput{Search: term}, 1, PerFeed)`; `Authenticated` is always `false` | `{blogname} » Search Results for “{term}”` | `SearchPath(term)` |
| `KindCustomArchive` | `CustomPostService.Archive(ctx, t.TypeName, 1, PerFeed)` | `{blogname} » {PostType.Heading()}` | `CustomArchivePath(typeName)` |
| `KindCustomTerm` | `TermService.TaxonomyArchive(...)` | `{blogname} » {term}` | `CustomTermPath(...)` |

These are the calls the page handlers make today (`Server.serveSearch`, the archive handlers around `renderArchive`), minus the template. A `domain.ErrNotFound` from any of them becomes the `404` page. The handlers reuse the services, so every rule they already apply (publish only, descendant categories, protected rows excluded from search for anonymous callers) holds for feeds without a second copy.

The feed's `atom:link rel="self"` is the request's feed URL (`FeedPath(base, type)`) with the query kept for `?s=`.

### PR 2 — comment feeds, `internal/web/feedcomments.go` (new)

- Site comment feed: `FeedCommentReader.PublishedComments(ctx, FeedCommentFilter{Limit: PerFeed})`.
- Post comment feed: the same call with `PostID` set, after resolving the row with the front end's published-only lookup (`PostService.BySlug`, `PublishedByID`, `PageService`, the same paths `Server.single` and `Server.page` use). A locked row's comments are listed with the protected placeholder text and without reading the comment text (the port returns text; the handler discards it before building the item, and a test asserts the model never receives it).
- Comment HTML goes through `Server.commentHTML`, the extracted body of `Server.commentView`: `policy.Sanitize(sanitize.CommentContent, sanitize.Anonymous(), c.Content)`, empty string on error. The RSS `description` is the same text through a small tag stripper (`feed.PlainText`).
- Titles use the post title with the same `Protected: ` rule as items.

### PR 2 — enclosure, `internal/web/feedhandlers.go`

`parseEnclosure(raw string) (feed.Enclosure, bool)` is a pure function: split on `\n`, require at least three lines, trim, require an `http` or `https` URL (`url.Parse`, host present), parse line 2 with `strconv.ParseUint` (a failure means skip, unlike core's `absint`, which would print `0`), take the type up to the first space or tab and require `type/subtype` token characters. The XML encoder escapes attribute values, so a value cannot break out of the attribute. `EnclosureReader.Enclosures(ctx, postIDs)` returns the raw values for a batch of ids in one query.

### PR 2 — ports, `internal/domain/repository.go`, `internal/storage/wprepo`

```go
// FeedComment is one approved comment with the post it belongs to.
type FeedComment struct {
    Comment Comment
    Post    Post // ID, Title, Slug, Type, Status, Password, GUID, Date, CommentStatus; no Content
}
type FeedCommentFilter struct {
    PostID int64 // 0 = every published post
    Limit  int
}
type FeedCommentReader interface {
    // PublishedComments returns approved comments (comment_approved = '1') whose
    // post is post_status = 'publish', newest first (comment_date_gmt DESC, comment_ID DESC).
    PublishedComments(ctx context.Context, f FeedCommentFilter) ([]FeedComment, error)
    // CountsByPost returns the approved-comment count for each id, one grouped query.
    CountsByPost(ctx context.Context, postIDs []int64) (map[int64]int, error)
}
type EnclosureReader interface {
    // Enclosures returns every 'enclosure' postmeta value for each id.
    Enclosures(ctx context.Context, postIDs []int64) (map[int64][]string, error)
}
```

- Both are implemented in `internal/storage/wprepo` next to `CommentRepo` and `PostMetaRepo` (`comments.go`, `postmeta.go`), through `bun`, so one adapter serves the three vendors; the placeholders and the `{prefix}` follow the neighbors. The comment `Post` carries no `post_content`, so a protected body is never read for a comments feed.
- `Limit` is clamped to `1..MaxPerPage` in the repository, not only in the handler. `postIDs` is capped at `MaxPerPage` entries per call.
- New contract tests in `internal/storage/storagetest/contract.go` cover: a comment on a draft, private, trashed and protected post (the first three excluded; the protected one returned with `Password` set); a non-approved comment; ordering and the `Limit`; `CountsByPost` on unknown ids; `Enclosures` with several values and none.
- `cmd/grimoire/assembly.go` wires the two readers into the `Server`; `Server.Routes` panics at startup when the feed handlers exist and a reader is missing, in the style of `requirePathDeps` (a named message beats a nil dereference on the first request).

### PR 3 — `robots.txt`, `internal/web/robots.go` (new)

`serveRobots` calls `OptionService.Public` and writes:

```
User-agent: *
Disallow: /grimoire-admin/

Sitemap: https://example.com/wp-sitemap.xml
```

The `Disallow` path is `adminMount() + "/"`. The blank line and `Sitemap:` line are written only when public. A read error is a `500`. The route is registered with `r.Method(http.MethodGet, "/robots.txt", ...)` and `HEAD`, before the content patterns. `Content-Type: text/plain; charset=utf-8`; no cache headers (core sets none).

### PR 3 — noindex, `internal/web/handlers.go`

`renderHTMLFirst` and `writeNotFound` call `s.noindexHeader(w, r)`: when `OptionService.Public` returns `(false, nil)`, set `X-Robots-Tag: noindex, nofollow`. A read error sets nothing (the page still renders). The cost is one option read per HTML response, as `SiteInfo` already does.

### PR 3 — sitemaps, `internal/sitemap` and `internal/web/sitemap.go` (new)

```go
package sitemap

const MaxURLs = 2000      // wp_sitemaps_get_max_urls default
const MaxSitemaps = 50000 // WP_Sitemaps_Index max_sitemaps

type URL struct{ Loc string; LastMod time.Time } // zero LastMod omitted
func WriteIndex(w io.Writer, locs []string) error
func WriteURLSet(w io.Writer, urls []URL) error
func Name(provider, subtype string, page int) string // "wp-sitemap-posts-post-1.xml"
func ParseName(file string) (provider, subtype string, page int, ok bool)
```

`ParseName` implements core's two rewrite shapes, `^wp-sitemap-([a-z]+?)-([a-z\d_-]+?)-(\d+?)\.xml$` and `^wp-sitemap-([a-z]+?)-(\d+?)\.xml$`, without a regexp that could backtrack on hostile input: it splits on `-`, takes the last field as digits, and applies `routing.ParsePageNumber`. The handler is registered at `/wp-sitemap.xml` and `/{file}` is **not** used (a one-segment wildcard would collide with the flat `/{slug}` row). It is registered as `r.Method(GET, "/wp-sitemap-*", …)`: a wildcard rooted at a literal prefix does not collide with `/{slug}` since chi prefers the static prefix, and the handler `404`s any name `ParseName` rejects. Task 12.2 probes that chi accepts the pattern (the M9a, M9b, M15 notes record that chi collisions are silent) and falls back to a `feedRoute`-style rewrite step if it does not.

`internal/web/sitemap.go`:

- **Index** (`serveSitemapIndex`): for each provider, count pages with `SitemapReader` (posts: one count per public type; taxonomies: one count per public taxonomy; users: one count) and list `Name(...)` for each page from 1 to `ceil(count / MaxURLs)`, stopping at `MaxSitemaps`. The `page` type is listed first when `show_on_front` is not `page` even with no pages, as core's `get_max_num_pages` minimum of 1 does.
- **Posts**: `SitemapReader.SitemapPosts(ctx, SitemapPostFilter{Type, Limit: MaxURLs, Offset: (n-1)*MaxURLs})`, `ID` ascending. `loc` through `Server.itemPath`; `lastmod` from `ModifiedGMT`.
- **Taxonomies**: `SitemapReader.SitemapTerms(ctx, taxonomy, limit, offset)`; `loc` through `CategoryPath` (with `TermHierarchy.Ancestry` loaded once per request via `LoadTermHierarchy`), `TagPath`, `CustomTermPath`.
- **Users**: `SitemapReader.SitemapAuthors(ctx, types, limit, offset)`; `loc` is `AuthorPath(nicename)`; an author with an empty `user_nicename` is skipped (it has no author URL; `RESTMapper.userLink`'s `/?author={id}` is not served).
- **Cache**: `sitemapCache`, a map guarded by a mutex, at most 64 entries, 60-second TTL, keyed by the request path, holding the encoded bytes. A full cache evicts the oldest entry. It is a field of `Server`, which `Rebuilt` copies; a copy must get a fresh cache (task 12.2 adds it to `Rebuilt`, and `go vet`'s copylocks check guards a mutex held by value, so the cache is held by pointer).
- The out-of-range check runs **before** rendering, using the count, so `/wp-sitemap-posts-post-999999999.xml` costs one `COUNT` and returns `404`.

```go
type SitemapReader interface {
    CountSitemapPosts(ctx context.Context, f SitemapPostFilter) (int, error)
    SitemapPosts(ctx context.Context, f SitemapPostFilter, limit, offset int) ([]Post, error)
    CountSitemapTerms(ctx context.Context, taxonomy string) (int, error)
    SitemapTerms(ctx context.Context, taxonomy string, limit, offset int) ([]Term, error)
    CountSitemapAuthors(ctx context.Context, types []string) (int, error)
    SitemapAuthors(ctx context.Context, types []string, limit, offset int) ([]User, error)
}
type SitemapPostFilter struct{ Type string; ExcludeProtected bool }
```

`SitemapPosts` returns published rows of one type ordered by `ID` ascending, without `post_content` (a sitemap never needs it), and with `post_password = ''` applied when `ExcludeProtected`. `SitemapTerms` returns terms with at least one published, unprotected-or-protected object (a term's presence is public via archives) of the taxonomy, joined through `term_relationships` and `posts`. `SitemapAuthors` returns users with at least one published row in `types`. The `Limit`s are clamped to `MaxURLs`.

## Data Models

No schema change, no migration. Three new interfaces in `internal/domain` and their `wprepo` implementations. Two new options read: `posts_per_rss`, `rss_use_excerpt`, `WPLANG`, `blog_public`. No new configuration key (Open question 1). One new `Server` field group: `pipeline`, `feedComments`, `enclosures`, `sitemaps`, `sitemapCache`.

## Error Handling

- A feed, `robots.txt` or sitemap read error is a `500` through `pageHandler`'s existing path; the body is built in a buffer first so a failure never leaves half an XML document after a `200`.
- `domain.ErrNotFound` from a service is the theme `404`.
- Enrich and enclosure and author-read errors degrade the single item (flat path, no enclosure, empty creator) and log at `WARN` with the post id; they do not fail the feed, as `RESTMapper.postLink` does.
- `blog_public` read errors: `500` for `robots.txt` and sitemaps; no header and no failure for the noindex header.
- A filter or panic inside the content pipeline returns the pre-error text (the registry contract); the request continues.

## Testing Strategy

- **Pure units first** (no database): `routing.SplitFeedSuffix` table and property test (round trip with `FeedPath`), `feedNotModified` truth table over the four header combinations, `parseEnclosure`, `sitemap.ParseName` (fuzz with `go test -fuzz` seeds, and a table of hostile names: huge numbers, `wp-sitemap--1.xml`, unicode), `cleanXML`, `feed.Write*` against goldens.
- **Golden XML** from core output (`testdata/wp/`, `provenance.json` created by M24): site RSS 2.0 and Atom full-text and summary, a protected item, a category feed, a post comment feed, `robots.txt` public and non-public, a sitemap index and a posts sitemap. Where no plugin-free capture exists, the golden is derived from the core source (`feed-rss2.php` etc., quoted in this design) and the test comment says so.
- **Handler tests** in `internal/web` through `httptest`, one fixture holding every kind of hostile row: draft, private, future, trashed, protected (with a manual excerpt and a body containing `[secret]`), a comment on each, an `enclosure` on a protected post. Assertions are on the **absence** of each secret string in every feed, sitemap and `robots.txt` body.
- **Wiring tests** through `cmd/grimoire` `buildHandler` on SQLite (`assembly_feeds_test.go`, `assembly_sitemaps_test.go`).
- **Pipeline tests** in `internal/content`: stage order, nil receiver, filter error, the REST byte-identity pin over the existing `rest_render_test.go` inputs.
- **Real-database** read-only tests gated on `GRIMOIRE_TEST_WP_DSN` (`realdb_feed_test.go`, `realdb_sitemap_test.go`): every published post in the dev database appears in the feed or sitemap with a `loc` that `Structure.Classify` resolves back to the same post.
- **Cross-vendor**: the three new ports get contract tests; PR 2 and PR 3 run `storagetest` on SQLite, MySQL 8.0 and PostgreSQL 16 containers before merge. Throwaway containers only; none of the containers named in the brief is touched.
- **Security tests** (Requirement 9.6) and **DoS tests**: a `posts_per_rss` of `1000000` lists at most 100 items; a sitemap number of `999999999` costs one `COUNT`; a 100 KB search term is capped by `ParseSearchTerms`; `]]>` and control characters in titles and content are neutralized.
- **Gate**: `gofmt -l .` empty; `go vet ./...`, `go build ./...`, `go test ./...`; `TestBuiltinGolden` runs in every gate and a failure is a stop, not an `-update`. The `-race` run covers `./internal/web ./internal/content` for the sitemap cache and the pipeline.

## Delivery

Three PRs in the order above. Rollback of any PR is a revert. PR 1 changes REST code (`renderContent`) behind a byte-identity test and adds routes; a site that never requests a feed sees no change. PR 2 adds read-only ports. PR 3's visible change for an existing site is the noindex header when `blog_public` is `0` and a `robots.txt` where there was a `404`.

## Decisions awaiting sign-off

The twelve open questions in `requirements.md` each have a default the tasks implement. Questions that change a task: 1 (tasks 4.2, 9.2, 12.2), 2 (4.2), 3 (12.1, 12.2), 4 (12.1, 12.2), 5 (4.1, 4.2), 6 (2.1, 2.2), 7 (4.2), 8 (12.2), 10 (10.2), 12 (3.1, 13.1). Questions 9 and 11 change documentation only.

## Risks

- **Protected-row leaks.** The feed handler must not call `Render`, `Excerpt` or the enclosure reader for a locked row, and must not echo a manual excerpt. One function (`itemFor`) builds every item and has the only branch; tests plant `[secret]` bodies and excerpts and search every response. A future handler that bypasses `itemFor` fails the planted-secret tests.
- **Comment feed on unpublished posts.** The existing `CommentRepository.List` would leak; the new port joins `posts`. The contract test inserts comments on a draft, a private, a trashed and a protected post.
- **`%category%` and `%author%` cost.** Each item needs `Enrich` (one `TermsForPost`, a memoized hierarchy and user read). A feed of 100 items costs up to 100 extra reads; a sitemap file of 2000 posts up to 2000, so the sitemap is cached for 60 seconds. Sites on the default structures add no query.
- **Anonymous amplification.** Index requests cost a handful of `COUNT` queries. They are cached. File requests beyond the last page cost one `COUNT`. Feeds are capped at 100 items. No unbounded read exists.
- **`feed` suffix and real slugs.** A post or page slugged `feed` is shadowed (Open question 11). A page whose path ends in `feed` (`/docs/feed/`) is also shadowed: core has the same rule. Documented.
- **Pipeline refactor of REST.** `renderContent` changes from a method body to a pipeline call. Guard: the existing `rest_render_test.go`, `rest_render_post_html_test.go` and the `rest_wp_golden_test.go` goldens run unchanged, plus a new byte-identity table over images, comments, and plain content.
- **Chi pattern for `/wp-sitemap-*`.** chi resolves wildcard collisions silently. Task 12.2 probes it, as M9a and M15 did, and keeps a fallback.
- **Golden source.** The dev site is plugin-modified (Evidence). Goldens derived from core source rather than capture may diverge in whitespace; XML consumers parse them equal. The tests compare canonicalized XML (decode and re-encode), not bytes, for the parts core builds by `echo` with tabs.
- **Clock.** `lastBuildDate` for an empty feed is `now`; tests inject `Server.now`-style clock through a field (`feedNow func() time.Time`).

## Traceability

| Requirement | Design section |
|---|---|
| 1 | PR 1 content pipeline; settings; routing helpers; merge order and shared work |
| 2 | PR 1 XML model; handlers (`feedRoute`, `serveFeed`) |
| 3 | PR 1 handlers step 3-4; `internal/feed` escaping |
| 4 | PR 1 handlers (`ETag`, `feedNotModified`) |
| 5 | PR 2 archive, search and custom-type feeds |
| 6 | PR 2 comment feeds; enclosure; ports |
| 7 | PR 3 `robots.txt` |
| 8 | PR 3 sitemaps; noindex |
| 9 | Architecture; ports; Risks |
| 10 | `tasks.md` documentation, wiring and gate tasks |

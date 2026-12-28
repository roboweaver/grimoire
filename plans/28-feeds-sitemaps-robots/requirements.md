# Requirements Document

M28 — Feeds, sitemaps and robots.txt

## Introduction

> **Status: 📝 Planned (full depth).** Written against `main` at `a1c7a6e` (M24, M25, M26 and M27 shipped, PRs #103-#121, and the configurable admin path merged). Items that need an owner decision are under "Open questions"; the tasks implement the defaults.

grimoire serves no feed, no `robots.txt` and no sitemap. `GET /feed/` is routed as a one-segment path to the flat `/{slug}` row, finds no post and answers the theme's `404`. Feed readers, search engines and every tool that discovers a site through `<link rel="alternate">` or `robots.txt` get nothing. The word `feed` is only a reserved word (`reservedRoutes` in `internal/registry/reserved.go`, `adminReservedSegments` in `internal/config/config.go`).

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 4, and the "Custom post type date archives and feeds" row. **Depends on:** nothing for correctness. M27 (shipped) supplies the canonical URL for each item: `Structure.Canonical` plus `content.PostPathEnricher` for `%category%` and `%author%` structures.

**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. Feeds, sitemaps and `robots.txt` are clients' entry points, so they are in scope. PHP themes and plugins are an open analysis item and the project's goal is to reduce reliance on PHP, so nothing here executes PHP or assumes it can. Templates stay Go `html/template`; this milestone adds XML writers, not templates.

M28 ships as three pull requests, each a working increment:

- **PR 1, content pipeline and site feeds:** the shared `content.ContentPipeline` (created here; M29 extends it), `posts_per_rss` and `rss_use_excerpt`, RSS 2.0 and Atom for the site (`/feed/`, `/feed/rss2/`, `/feed/atom/`, `?feed=`), conditional GET and `HEAD`, the protected-row rule. Requirements 1-4 and 9.
- **PR 2, archive, search, custom-type and comment feeds:** category, tag, author, search, custom-type archive and custom-term feeds, the site and per-post comment feeds, `enclosure`. Three new read ports, so this PR runs the cross-vendor suite. Requirements 5-6.
- **PR 3, `robots.txt`, sitemaps and noindex:** `/robots.txt`, `/wp-sitemap.xml` and its sub-sitemaps, the `blog_public` handling, the noindex header, documentation. Requirements 7-8 and 10.

**Merge order and shared work with M29.** M28 is expected to merge before M29. M28 PR 1 creates the content pipeline that M29's shortcode stage plugs into; see "Merge order and shared work with M29" in `design.md`.

## Corrections to the outline, from the code and WordPress core

The outline this file replaces was written before the code was read for this plan. These items change it. WordPress core was read in the dev container (`wp-wordpress`, WordPress 7.2, files under `wp-includes/`, read-only) and the dev site was queried with `curl`.

| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | Req 2.1: `/robots.txt` returns "the WordPress default rules and a `Sitemap:` line, and `Disallow: /` when `blog_public` is `0`." | Wrong for current core. `do_robots()` (`functions.php`) writes `User-agent: *`, `Disallow: {admin path}` and `Allow: {admin-ajax path}`, then passes the text and `(bool) get_option( 'blog_public' )` to the `robots_txt` filter. It adds no `Disallow: /`. Core's sitemap code appends `Sitemap: {index url}` through that filter, **only** when the site is public (`WP_Sitemaps::add_robots`). A non-public site is marked by `noindex` in the robots meta tag (`wp_robots_noindex`, `robots-template.php`), not in `robots.txt`. Requirement 7 follows core. |
| 2 | Req 2.2: "a sitemap index with `posts`, `pages`, `taxonomies` and `users` sub-sitemaps." | Core has three providers: `posts`, `taxonomies`, `users` (`WP_Sitemaps::register_sitemaps`). `pages` is the `page` subtype of `posts`. The files are `wp-sitemap.xml`, `wp-sitemap-posts-{type}-{n}.xml`, `wp-sitemap-taxonomies-{taxonomy}-{n}.xml` and `wp-sitemap-users-{n}.xml` (rewrite rules in `WP_Sitemaps::register_rewrites`). The index lists only sitemaps that have at least one page, and caps at 50000 entries. Post entries carry `lastmod` (`post_modified_gmt`, W3C); taxonomy and user entries carry only `loc`. The whole feature is off when `blog_public` is falsy (`sitemaps_enabled`). |
| 3 | "Feed content uses the same `the_content` pipeline as REST `content.rendered`." | There is no shared pipeline to reuse. The REST path is `RESTMapper.renderContent` (`internal/content/rest.go`: `StripBlockComments`, then `rewriteImages` only when an attachment-metadata port is wired). The front end casts the raw `p.Content` (`postView`, `internal/web/view.go`) and never strips block comments. `Excerpt` (`internal/content/excerpt.go`) is a third path. M28 PR 1 creates `content.ContentPipeline` so feeds, REST and, later, M29 share one definition. |
| 4 | "Remove `feed` from the reserved-words list only after the route exists, and keep it reserved for posts." | Do not remove it. `/feed/` stays a route, so a custom base or an admin mount named `feed` still collides. Both lists (`reservedRoutes`, `adminReservedSegments`) keep `feed`; PR 3 adds `comments`, `robots.txt` and `wp-sitemap.xml` to `reservedRoutes`. What changes is the comment above `reservedRoutes`. WordPress also refuses `feed`, `rdf`, `rss`, `rss2` and `atom` as flat post slugs (`wp_unique_post_slug` reads `$wp_rewrite->feeds`); grimoire has no slug-collision check for them, see Open question 11. |
| 5 | "New package `internal/feed` ... `internal/web` adds the routes before the `/{slug}` wildcard." | Not by registering chi patterns. A feed suffix applies to paths of any depth (`/category/a/b/feed/`, `/2024/05/hello/feed/`), and `chi` patterns cannot express a trailing literal after a wildcard. The `/{slug}/*` wildcard is registered only when a `PageService` is wired (`Server.WithPages`). M28 uses a request rewrite step like M27's `restRouteRewrite`: a middleware `Server.feedRoute` that recognizes the suffix or `?feed=`, classifies the remaining path with `Structure.Classify`, and serves the feed itself. It runs before routing, so it needs no chi pattern and cannot be shadowed. |
| 6 | Req 1.1: "`/feed/` or `/feed/rss2/`... newest `posts_per_rss` published posts." | Right, with details. `posts_per_rss` is read nowhere in the code (no match under `internal/` or `cmd/`), so the option, its default (10) and its bounds are new. The setting `rss_use_excerpt` is also unread. Both are plain options, not REST settings. Feeds list only `post_type = post` unless the request names a type. |
| 7 | Req 1.4: "`/comments/feed/` or `/{post}/feed/` ... SHALL return approved comments." | `CommentRepository.List` with `PostID` 0 and status `1` spans **every** post, including comments on drafts, private and password-protected posts: the only post-status clause is `comment_approved <> 'post-trashed'` (`internal/storage/wprepo/comments.go`). A site-wide comments feed built on it would leak comments on unpublished posts. PR 2 adds a port that joins `posts` and requires `post_status = 'publish'`. |
| 8 | Req 1.5: "honor `If-None-Match` and `If-Modified-Since` and emit `Last-Modified` and `ETag`." | WordPress derives both from one site-wide stamp: the newest `post_modified_gmt` of any public post (or the newer of that and the newest comment for comment feeds), `ETag = '"' . md5( $last_modified ) . '"'`, and a `304` when both validators match, or when either matches and the other is absent (`WP::send_headers`, `class-wp.php`). That stamp does not change when a post is trashed or unpublished, so a client can hold a stale feed. grimoire derives `ETag` from the response body instead (Open question 5). |
| 9 | Req 1.6: "SHALL NOT include password-protected bodies." | Core shows a placeholder, not nothing. `get_the_excerpt()` returns "There is no excerpt because this is a protected post." (`post-template.php`), and `get_the_content()` returns the password form (`get_the_password_form`). grimoire already has the text: `content.ProtectedExcerpt`. Feeds never read the `wp-postpass_` cookie, so a feed never unlocks a row and a shared cache cannot hold a protected body. Open question 2 covers the form. |
| 10 | "Podcast and media enclosures beyond the core `enclosure` meta" is out of scope. | The core `enclosure` meta is therefore in scope. `rss_enclosure()` reads every `enclosure` postmeta value, splits it on newlines (url, length, type), skips values with fewer than three lines, and skips the whole step for a password-protected post. grimoire has no port for arbitrary postmeta keys (`PostMetaRepository` reads `FeaturedMediaID`, `AttachmentMetadata` and `BackupSizes`). PR 2 adds `domain.EnclosureReader`. |
| 11 | Not in the outline. | `docs/compatibility.md` assigns "the `noindex` robots meta and search feeds" to M28 (the M26 search note). Core adds `noindex, nofollow` to the robots meta when `blog_public` is `0`. M28 sends the equivalent `X-Robots-Tag` header from the front-end render path (Requirement 8), so no template changes. |
| 12 | Not in the outline. | `/favicon.ico` is already served (`registerStatic`, `internal/web/static.go`) from an embedded icon, not from the `site_icon` option. M28 leaves it alone. RSS `<image>` (core emits the site icon) is out of scope. |
| 13 | "`?s=x&feed=rss2`." | Right, and `?feed=` works on any path in core: `/?feed=rss2`, `/?s=x&feed=rss2`, `/?cat=...`. M27 left `?feed=` unserved on purpose ("`?feed=` ... not served" in `docs/compatibility.md`, M27 Open question 12). M28 serves `?feed=` on `/` and on the search form. The dev site answered `/?feed=rss2` with `200` and no redirect. |

## Answers the code settles

Questions the task brief asked, each answered from the code at `a1c7a6e`.

| Question | Answer | Where |
|---|---|---|
| Does any feed, sitemap or robots route exist? | No. Searching `internal/`, `cmd/` and `pkg/` for `feed`, `robots` and `sitemap` finds only the reserved-word lists, the `feed:` URL scheme in the sanitizer's allowed-scheme list (`internal/sanitize/tables.go`) and doc comments. `GET /feed/` answers `404`; `GET /robots.txt` answers the theme `404` (flat `/{slug}` finds no post). | `Server.Routes`; `internal/registry/reserved.go`; `internal/config/config.go` |
| What does `feed` do as a reserved word today? | `reservedRoutes` stops a custom post-type or taxonomy base from starting with `feed`; `adminReservedSegments` stops `admin.path` from being `/feed`. Nothing stops a **post** slugged `feed`: `/feed/` would resolve it through the flat row today. After M28 the route wins and that post is unreachable at that URL (Open question 11). | `registry.ReservedRoutes`; `config.ValidateAdminPath` |
| Is `blog_public` read? | No. No code reads it. `OptionService` has constants for `blogname`, `blogdescription`, `siteurl`, `home`, the permalink options, `show_on_front`, `page_on_front`, `page_for_posts` and `sticky_posts` only. | `internal/content/option.go` |
| Are `posts_per_rss`, `rss_use_excerpt`, `WPLANG` read? | No. `posts_per_page` is a REST setting (`settings.go`) but the front end uses `content.DefaultPerPage` (10), so even that option is not honored on the site. | `internal/content/settings.go`, `pagination.go` |
| How do excerpts strip shortcodes today? | `Excerpt(p)` applies the regex `\[[^\]]*\]` (`shortcodeRE`) to the whole content: every bracketed span is removed, including `[1]` and `[sic]`, and a `[[escaped]]` shortcode loses its brackets. A non-empty `post_excerpt` is returned verbatim. | `internal/content/excerpt.go` |
| What `the_content`-like pipeline exists? | Two partial ones. REST: `RESTMapper.renderContent` = `StripBlockComments` then `rewriteImages` (lazy-load, `srcset`). Front end: none; `postView` emits `rewriteSelfURLs(p.Content, baseURLs)`. There is no `wpautop`, no `wptexturize`, no `do_shortcode` anywhere. The only extension filter on rendered posts is `render.post_html` (`hookRenderPostHTML`) on the whole HTML page of a `single` or `page` view. | `internal/content/rest.go`, `internal/web/view.go`, `internal/web/handlers.go` |
| Which hooks exist? | `pkg/extensions` provides `RegisterAction`, `RegisterFilter[T]`, `DoAction`, `ApplyFilters[T]`. Hook names in use: `render.post_html`, `rest.pre_dispatch`, `rest.response`, `comment.submitted` (`HookCommentSubmitted`). | `pkg/extensions/registry.go` |
| How is a protected row withheld today? | `Server.postViewWith` blanks `Content` and `Excerpt` when `postPassChecker.Locked(p)` and sets the excerpt to `content.ProtectedExcerpt`. REST withholds `content.rendered` unless `content.RevealProtected(ctx)` marked the context (`RESTMapper.restCommon`). Search excludes protected rows for anonymous callers (`PostSearchInput.ExcludeProtected`). Archive and recent listings (`RecentPosts`, `PublishedArchive`) include them. | `internal/web/postpass.go`, `internal/content/protected.go`, `search.go` |
| What guarantees non-published rows stay out of reads? | `PostRepository.RecentPosts`, `PublishedArchive` and `CountPublishedArchive` apply `post_status = 'publish'` unconditionally; the filter has no status field (`domain.ArchiveFilter` doc comment). | `internal/domain/repository.go` |
| How does a link get built? | `Structure.Canonical(post)` after `PostPathEnricher.Enrich` for wide structures (`Server.single`, `serveQueryRedirect`), `PageService.AncestryFor` for pages (`Server.pageCanonicalPath`). The REST mapper does the same in `RESTMapper.postLink`. | `internal/routing/routing.go`, `internal/content/postpath.go` |
| Where do absolute URLs come from? | REST uses the request (`restAbs`, `internal/web/rest_envelope.go`). Options `home` and `siteurl` are read by `OptionService.BaseURLs`. A feed must carry absolute URLs; M28 uses the `home` option and falls back to `siteurl`, then to the request (Design, "Base URL"). | `internal/web/rest_envelope.go`, `internal/content/option.go` |
| What does the router do with an unmatched path? | `r.NotFound(http.HandlerFunc(s.frontNotFound))` renders the theme `404` and hands `/wp-json`, `/theme`, `/wp-content`, `/assets` and the admin mount back to chi's plain body. | `internal/web/notfound.go` |
| Is `HEAD` served? | The content routes are registered with `r.Method(http.MethodGet, ...)`. Nothing routes `HEAD`. The feed step handles `HEAD` itself. | `Server.Routes` |
| How are existing extensions/shortcodes related? | `pkg/extensions` is a hook registry, not a shortcode registry. M29 adds the shortcode registry as a separate compiled-Go package. | `pkg/extensions/doc.go` |

## Evidence

WordPress core 7.2, read from the dev container (`docker exec wp-wordpress`, read-only, no option or content changed):

- `wp-includes/feed-rss2.php`, `feed-atom.php`, `feed-rss2-comments.php`, `feed-atom-comments.php`: element sets, the `rss_use_excerpt` branch (RSS 2.0 emits `description` and `content:encoded` unless the option is set; Atom emits `summary` and `content` unless it is set), `get_comments_number() || comments_open()` guards, the protected-comments branch of the comments feed.
- `wp-includes/feed.php`: `get_the_content_feed()` (`the_content` filter, then `]]>` to `]]&gt;`), `the_excerpt_rss()`, `rss_enclosure()`, `atom_enclosure()`, `get_the_category_rss()`, `get_feed_build_date()`, `feed_content_type()` (`rss2` and `rss` give `application/rss+xml`, `atom` gives `application/atom+xml`, `rdf` gives `application/rdf+xml`).
- `wp-includes/class-wp.php`, `send_headers()`: `Last-Modified`, `ETag` and the `304` rule.
- `wp-includes/post-template.php`: `get_the_content()` (password form for a locked post), `get_the_excerpt()` (protected notice).
- `wp-includes/functions.php`, `do_robots()`; `wp-includes/robots-template.php`, `wp_robots_noindex()`, `wp_robots_no_robots()`.
- `wp-includes/sitemaps/class-wp-sitemaps.php`, `class-wp-sitemaps-index.php`, `class-wp-sitemaps-renderer.php`, `providers/class-wp-sitemaps-posts.php`, `-taxonomies.php`, `-users.php`; `wp-includes/sitemaps.php`, `wp_sitemaps_get_max_urls()` (default `2000`).
- Dev site (`http://localhost:8090`, `curl` only): `/feed/`, `/feed/atom/`, `/?feed=rss2`, `/?s=a&feed=rss2` answered `200` with `Last-Modified` and `ETag`; `If-None-Match` with the returned `ETag` answered `304`.

**Not core output, so not usable as a golden.** The dev site runs All in One SEO, Jetpack and other plugins (`wp-content/plugins`). Its `/robots.txt` (lists two `Sitemap:` lines), its `/wp-sitemap.xml` (`302` to `/sitemap.xml`, an AIOSEO sitemap), its `/comments/feed/` (`403`, from a comments-disabling plugin), its `X-Robots-Tag: noindex, follow` header on feeds, and the "The post ... first appeared on ..." footer in item descriptions all come from plugins. Capture tasks (3.1, 13.1) need a plugin-free WordPress, which the maintainer supplies; the plan's tests rely on the core source until then.

grimoire code read for this plan: `internal/web/router.go` (`Server.Routes`, `restRouteRewrite` use), `internal/web/handlers.go` (`serveHome`, `serveRecentList`, `renderHTMLFirst`, `hookRenderPostHTML`), `internal/web/notfound.go`, `internal/web/postpass.go`, `internal/web/view.go`, `internal/web/search.go`, `internal/web/adminroutes.go`, `internal/web/reload.go`, `internal/routing/classify.go`, `internal/routing/routing.go`, `internal/content/excerpt.go`, `protected.go`, `rest.go`, `search.go`, `option.go`, `comments.go`, `post.go`, `term.go`, `postpath.go`, `internal/domain/repository.go`, `entities.go`, `internal/registry/reserved.go`, `registry.go`, `internal/config/config.go`, `pkg/extensions/registry.go`, `cmd/grimoire/assembly.go`.

## Glossary

- **Feed type:** `rss2` (RSS 2.0) or `atom` (Atom 1.0). `feed` means the default, `rss2`. `rss` (RSS 0.92) and `rdf` are not served (Open question 6).
- **Feed suffix:** the trailing `feed/` or `feed/{type}/` of a path, or the `?feed=` query key.
- **Locked row:** a published row with a non-empty `post_password`. In a feed every such row is locked.
- **Content pipeline:** `content.ContentPipeline`, the ordered stages that turn stored `post_content` into the HTML a reader gets (Design).
- **Protected placeholder:** `content.ProtectedExcerpt`, "There is no excerpt because this is a protected post."
- **Public site:** `blog_public` is a non-empty value other than `0`, which is PHP's `(bool)` of the stored string.

## Requirements

### Requirement 1: Content pipeline, feed settings and feed URL forms

**User story:** As a maintainer, I want one definition of "the rendered content of a post", so that feeds, REST and M29's shortcodes cannot drift.

#### Acceptance criteria

1. The system SHALL provide `content.ContentPipeline` in `internal/content/pipeline.go`: an ordered list of stages, each with a name, a priority and a `func(ctx context.Context, s string) string`, run in ascending priority, ties in registration order. The default pipeline has one stage, "strip block comments" (`StripBlockComments`, priority 10). `StagePriorityShortcodes` (11) and `StagePriorityImages` (12) are defined for M29 and the REST mapper.
2. After the stages, `Render` SHALL apply the extension filter `content.the_content` (`extensions.ApplyFilters[string]`). A filter error or panic SHALL return the value as it stood before the failing filter and log the hook name; `Render` itself never returns an error.
3. A nil `*ContentPipeline` SHALL behave as the default pipeline.
4. `RESTMapper.renderContent` SHALL run the shared pipeline plus its image stage (`rewriteImages`, priority 12) and SHALL return byte-identical output to today for every input the existing REST tests cover.
5. `content.FeedContext(ctx)` SHALL mark a context as rendering for a feed and `content.IsFeed(ctx)` SHALL report it. M29's shortcodes use it to emit markup that is safe for a feed reader.
6. `OptionService` SHALL read `posts_per_rss` (default 10, values below 1 read as the default, values above `content.MaxPerPage` (100) read as 100) and `rss_use_excerpt` (`1` means summary-only; anything else means full text) and `WPLANG` (default `en-US`; an underscore becomes a hyphen).
7. `routing.SplitFeedSuffix(path)` SHALL peel a trailing `feed/` or `feed/{type}/` (`type` one of `feed`, `rss2`, `atom`, case-sensitive) and return the base path, the type and `ok`. A path whose last segment is `feed` with nothing before it returns an empty base. `rss`, `rdf` and any other type are not suffixes.

### Requirement 2: Site feeds

**User story:** As a feed reader user, I want `/feed/` and its variants.

#### Acceptance criteria

1. WHEN a client requests `GET` or `HEAD` `/feed/` or `/feed/rss2/` or `/?feed=rss2` or `/?feed=feed`, THEN the system SHALL return RSS 2.0 for the newest `posts_per_rss` published `post` rows, newest `post_date` first (ties by `ID` descending, the order of `PostRepository.RecentPosts`), with `Content-Type: application/rss+xml; charset=UTF-8`.
2. WHEN a client requests `/feed/atom/` or `/?feed=atom`, THEN the system SHALL return Atom 1.0 with `Content-Type: application/atom+xml; charset=UTF-8`.
3. WHEN the path is `/feed` (no trailing slash), THEN the system SHALL answer `301` to `/feed/`, keeping the query string. WHEN the type is unknown (`/feed/foo/`, `/?feed=foo`, `/feed/rss/`, `/feed/rdf/`), THEN the system SHALL answer `404` through the theme's `404` template.
4. The RSS channel SHALL carry `title` (`blogname`, entity-decoded as `OptionService.SiteInfo` does), `atom:link rel="self"`, `link` (the `home` option), `description` (`blogdescription`), `lastBuildDate` (the newest `post_modified_gmt` among the items, RFC 1123 with `+0000`; `now` when there are none), `language`, `sy:updatePeriod` `hourly`, `sy:updateFrequency` `1`. The `rss` element SHALL declare the namespaces `content`, `wfw`, `dc`, `atom`, `sy`, `slash`.
5. Each RSS item SHALL carry `title`, `link` (absolute canonical URL), `comments` (the post URL plus `#comments`) and `wfw:commentRss` and `slash:comments` when the post has an approved comment or `comment_status` is `open`, `dc:creator` (the author's `display_name`; the `user_nicename` when that is empty; never `user_login` or email), `pubDate` (`post_date_gmt`, `+0000`), one `category` per category and tag name (names de-duplicated, entity-decoded), `guid isPermaLink="false"` (`post.guid`; `{home}/?p={id}` when empty), then the description and content rules of Requirement 3.
6. The Atom feed SHALL carry `title`, `subtitle`, `updated`, `link rel="alternate"`, `id` (`{home}/feed/atom/`), `link rel="self"`, and per entry `author` (`name`, and `uri` only when the user has a non-empty `user_url`), `title`, `link rel="alternate"`, `id` (the guid), `updated` (`post_modified_gmt`), `published`, `category scheme term`, `summary`, `content` (full-text mode only), and the `replies` links and `thr:total` under the same guard as `wfw:commentRss`.
7. The system SHALL NOT list a draft, pending, private, future, trashed, or revision row, and SHALL NOT list a row of a type other than `post` unless Requirement 5 names it.
8. A feed SHALL be served when `blog_public` is `0` too; WordPress does.

### Requirement 3: Item content, excerpts and protected rows

**User story:** As a feed reader user, I want the post text, and as a site owner, I want a protected post's text to stay private.

#### Acceptance criteria

1. In full-text mode (`rss_use_excerpt` not `1`), RSS 2.0 items SHALL carry `description` (the excerpt) and `content:encoded` (the full content); Atom entries SHALL carry `summary` and `content type="html"` with `xml:base` set to the item link. When the rendered content is empty, `content:encoded` SHALL carry the excerpt, as core does.
2. In summary mode, RSS items SHALL carry `description` only and Atom entries `summary` only.
3. The excerpt SHALL be `content.Excerpt(p)`. The content SHALL be `ContentPipeline.Render` run on a context marked with `content.FeedContext`. Neither SHALL be passed through `rewriteSelfURLs` (feeds need absolute URLs) and neither SHALL be altered beyond the pipeline.
4. WHEN the row is protected (`Post.Password != ""`), THEN the item SHALL carry the title prefixed `Protected: `, `description` set to `content.ProtectedExcerpt`, and `content:encoded` (or Atom `content`) set to the same text. The system SHALL NOT call `ContentPipeline.Render`, `Excerpt`, or the enclosure reader for that row, SHALL NOT read the `wp-postpass_` cookie, and SHALL NOT include the manual `post_excerpt`.
5. CDATA content SHALL contain `]]>` only as `]]&gt;`. Characters outside the XML 1.0 `Char` production SHALL be removed from every text field. Titles and names SHALL be entity-decoded then XML-escaped; they SHALL NOT contain markup.
6. Comment text, comment author email and IP SHALL never appear in a post feed.

### Requirement 4: Conditional GET, `HEAD` and headers

**User story:** As a feed reader, I want cheap polling.

#### Acceptance criteria

1. Every feed response SHALL carry `Last-Modified` (the newest `post_modified_gmt` among the listed rows and, for comment feeds, the newest listed comment's `comment_date_gmt`; the current time when empty) and a quoted `ETag`, the lowercase hex SHA-256 prefix (16 bytes) of the response body.
2. The `304` rule SHALL be core's: WHEN both `If-None-Match` and `If-Modified-Since` are present, THEN `304` only if the client date is at or after `Last-Modified` and the `ETag` matches; otherwise `304` if either matches. A `304` has no body and keeps both validators.
3. `HEAD` SHALL return the headers of the matching `GET` and no body.
4. Any method other than `GET` and `HEAD` on a feed URL SHALL answer `405` with `Allow: GET, HEAD`.
5. A feed response SHALL NOT set a cookie and SHALL NOT vary on cookies; the response is identical for an anonymous and a signed-in visitor.
6. A request that fails to read the database SHALL answer `500` through the existing error path, never a partial feed.

### Requirement 5: Category, tag, author, search and custom-type feeds

**User story:** As a feed reader user, I want a feed for one category, tag, author, search or custom type.

#### Acceptance criteria

1. WHEN a client requests `{CategoryPath}feed/` or `feed/{type}/` for an existing category, THEN the system SHALL return the newest `posts_per_rss` published posts in that category and its descendants (`TermService.CategoryArchive`), with `title` `{blogname} » {term name}`. The same holds for `/tag/{slug}/feed/` (`TermService.TagArchive`) and `/author/{nicename}/feed/` (`PostService.AuthorArchive`, `title` `{blogname} » Posts by {display name}`).
2. WHEN a client requests `/?s=term&feed=rss2` or `/search/{term}/feed/`, THEN the system SHALL return the matching posts using `SearchService.SearchPage` with `Authenticated: false`, so protected rows are excluded as in M26. The `title` SHALL be `{blogname} » Search Results for “{term}”`. A blank term SHALL be the site feed.
3. WHEN the base path is a registered custom type's archive (`KindCustomArchive`), THEN the system SHALL return that type's published rows; WHEN it is a custom taxonomy term (`KindCustomTerm`), THEN the rows with that term. A type or taxonomy that is not public SHALL answer `404`.
4. WHEN the category, tag, author or term does not exist, THEN the system SHALL answer `404`. A date archive base SHALL answer `404` (date feeds are out of scope).
5. The feed `link` SHALL be the archive's canonical URL; the `atom:link rel="self"` SHALL be the feed URL requested.
6. Protected rows in these feeds SHALL follow Requirement 3.4.
7. A search term SHALL pass through `ParseSearchTerms`, so the term-count and cleaning rules of the page search apply to the feed.

### Requirement 6: Comment feeds and enclosures

**User story:** As a reader, I want to follow new comments.

#### Acceptance criteria

1. WHEN a client requests `/comments/feed/`, `/comments/feed/{type}/` or `/?feed=comments-rss2` or `/?feed=comments-atom`, THEN the system SHALL return the newest `posts_per_rss` approved comments on **published** posts, titled `Comments for {blogname}`, each item titled `Comment on {post title} by {author}`.
2. WHEN a client requests `{post canonical path}feed/` (or `feed/atom/`) for a published post or page, THEN the system SHALL return that row's approved comments, titled `Comments on: {post title}`, each item titled `By: {author}`. The row is resolved as the front end resolves it (published only); an unknown or unpublished row answers `404`.
3. Each comment item SHALL carry `link` (`{post URL}#comment-{id}`), `dc:creator` (comment author), `pubDate`, `guid isPermaLink="false"` (`{post guid}#comment-{id}` as core's `comment_guid`), and `description` and `content:encoded` (RSS) or `content` (Atom) holding the comment text.
4. Comment text SHALL be the comment content passed through the tier-A comment policy as the page does: `Server.policy.Sanitize(sanitize.CommentContent, sanitize.Anonymous(), c.Content)`, failing closed to the empty string. The RSS `description` SHALL be the same text with tags removed.
5. WHEN the post is protected, THEN the comment item SHALL carry the text `Protected Comments: Please enter your password to view comments.` in place of the comment text, and no comment text SHALL be read for it. Items for comments on a protected post stay in the feed, as in core.
6. The system SHALL NOT list a comment that is unapproved, spam, trashed, or attached to a post that is not published, and SHALL NOT output `comment_author_email`, `comment_author_IP` or `comment_agent`.
7. WHEN a published, unprotected post has `enclosure` postmeta, THEN its RSS item SHALL carry one `<enclosure url length type/>` per value that has at least three lines: the first line an `http` or `https` URL, the second a non-negative integer, the third a media type (text before the first space or tab). Values that fail a check are skipped. Atom entries SHALL carry `<link rel="enclosure" href length type/>`. A protected row SHALL carry none.

### Requirement 7: `robots.txt`

**User story:** As a search engine, I want `robots.txt`.

#### Acceptance criteria

1. WHEN a client requests `GET` or `HEAD` `/robots.txt`, THEN the system SHALL answer `200`, `Content-Type: text/plain; charset=utf-8`, with `User-agent: *`, then `Disallow: {admin mount}/` (the configured `admin.path`, `/grimoire-admin/` by default).
2. WHEN the site is public (`blog_public` is a non-empty value other than `0`), THEN the body SHALL end with a blank line, then `Sitemap: {home}/wp-sitemap.xml`, then a newline. WHEN it is not, THEN there SHALL be no `Sitemap:` line and no `Disallow: /`.
3. WHEN the option read fails, THEN the system SHALL answer `500`, not the public form.
4. The system SHALL NOT emit an `Allow:` line for `admin-ajax.php`; grimoire has no such file.
5. `robots.txt` SHALL be served before the flat `/{slug}` row, and a post slugged `robots.txt` is unreachable at that URL (WordPress's own file takes the same position).

### Requirement 8: Sitemaps and the noindex header

**User story:** As a search engine, I want `wp-sitemap.xml`.

#### Acceptance criteria

1. WHEN the site is public and a client requests `/wp-sitemap.xml`, THEN the system SHALL answer `200`, `Content-Type: application/xml; charset=UTF-8`, a `sitemapindex` (`http://www.sitemaps.org/schemas/sitemap/0.9`) listing one `sitemap/loc` for each page of each sitemap that has entries, at most 50000 entries. WHEN the site is not public, THEN `404`.
2. WHEN a client requests `/wp-sitemap-posts-{type}-{n}.xml`, THEN the system SHALL return a `urlset` of at most 2000 `url` entries (`loc`, `lastmod` as W3C date-time from `post_modified_gmt`), ordered by `ID` ascending, for published rows of that type. The types SHALL be `post`, `page` and every registered public custom type; `attachment` SHALL NOT be listed. Entries SHALL exclude protected rows (Open question 3), and every other non-published row.
3. WHEN `show_on_front` is not `page`, THEN page 1 of the `page` sitemap SHALL begin with the home URL, with `lastmod` the newest `post_modified_gmt` among published posts, as core does.
4. WHEN a client requests `/wp-sitemap-taxonomies-{taxonomy}-{n}.xml`, THEN the system SHALL list terms of that taxonomy that have at least one published object, at most 2000 per file, each with `loc` the canonical term URL and no `lastmod`. The taxonomies SHALL be `category`, `post_tag` and every registered public custom taxonomy.
5. WHEN a client requests `/wp-sitemap-users-{n}.xml`, THEN the system SHALL list authors with at least one published row of a public type other than `page`, each as the author archive URL, no `lastmod`, at most 2000 per file (Open question 4).
6. WHEN the type, taxonomy or provider is unknown, or `n` is `0`, not a number, or beyond the last page, THEN `404`. `n` SHALL be parsed with `routing.ParsePageNumber`.
7. The `loc` of every entry SHALL be an absolute URL built from the `home` option, XML-escaped, and SHALL never contain a protected, unpublished or trashed row's URL.
8. Responses SHALL support `HEAD`. A response SHALL be served from a bounded in-process cache for at most 60 seconds (Open question 8).
9. WHEN `blog_public` is `0`, THEN every front-end HTML response (`renderHTMLFirst` and `writeNotFound`) SHALL carry `X-Robots-Tag: noindex, nofollow`; WHEN it is public, no such header. Feeds, REST, `robots.txt` and sitemaps SHALL NOT carry it.

### Requirement 9: Routing, reserved words and security limits

**User story:** As an operator, I want the new URLs to coexist with posts, pages and the admin, and to be safe to expose.

#### Acceptance criteria

1. `Server.feedRoute` SHALL run before routing and the session middleware, SHALL ignore paths under the admin mount, `/wp-json`, `/wp-content`, `/assets` and `/theme`, and SHALL pass every request that is not a feed request to the next handler unchanged.
2. `?feed=` SHALL take precedence over `?p=`, `?page_id=` and `?m=` (the M27 query routes); `?p={id}&feed=rss2` SHALL return that row's comment feed when the row is published, and `404` otherwise.
3. `reservedRoutes` SHALL list `feed`, `comments`, `robots.txt` and `wp-sitemap.xml`; `adminReservedSegments` SHALL list `comments`. `feed` stays in both.
4. Every feed SHALL list at most `content.MaxPerPage` (100) items regardless of `posts_per_rss`. A sitemap file SHALL hold at most 2000 URLs, and the index at most 50000 entries. The page number of a sitemap file SHALL be limited by `routing.MaxPageNumber`.
5. A feed or sitemap request SHALL read no more rows than its limit plus one count query per sitemap provider. No request SHALL load every row of a table into memory.
6. A feed, sitemap or `robots.txt` response SHALL never contain a row that is not `publish`, a protected body or excerpt, a comment on an unpublished post, an email, an IP, a password hash, an activation key, or a user login. Tests SHALL assert each against a fixture holding one such row of every kind.
7. A panic or error inside a feed handler SHALL end in the existing `Recoverer` or the `500` page and SHALL NOT write a partial XML document after headers were sent: the body is built in a buffer first.

### Requirement 10: Documentation, wiring and tests

**User story:** As a maintainer, I want the behavior documented and pinned.

#### Acceptance criteria

1. `docs/compatibility.md` SHALL describe each shipped behavior in the PR that ships it: feeds (forms, element set, settings, protected rule, conditional GET), `robots.txt`, sitemaps, the noindex header, the new ports and the deviations from WordPress (Open questions 2 to 6).
2. `plans/README.md` (row 28), `plans/wordpress-core-parity-roadmap/remaining-work.md` (Tier 1 item 4 and the custom-type feeds row) and the comment above `reservedRoutes` SHALL be updated in the PR that ships the change.
3. Each PR SHALL carry a wiring test through `cmd/grimoire` `buildHandler` on SQLite, so a handler that no assembly path wires fails a test, not production.
4. The three new ports (`SitemapReader`, `FeedCommentReader`, `EnclosureReader`) SHALL have contract tests in `internal/storage/storagetest` that run on SQLite, MySQL 8.0 and PostgreSQL 16 before PR 2 and PR 3 merge.
5. Goldens for feed and sitemap XML SHALL come from WordPress core output (Requirement 2, 3.1 and 13.1 capture tasks) or, when no plugin-free capture exists, from the core source quoted in `design.md`, and the PR description SHALL say which.

## Out of scope

- RSS 0.92 (`/feed/rss/`) and RDF (`/feed/rdf/`) feed types, and the short forms `/atom/`, `/rss2/`, `/category/x/atom/` (Open question 6).
- Date-archive feeds (`/2024/05/feed/`) and custom-type date archives. Feeds for a post type that is not registered with a public route.
- Feed pagination (`?paged=N`, `/feed/page/2/`). Every feed is page 1.
- Podcast and media RSS namespaces (`itunes:`, `media:`), `enclosure` beyond the core `enclosure` meta, the site icon in `<image>`, Atom `source`, `wfw` comment POST endpoints, trackbacks and pingbacks.
- Feed autodiscovery `<link rel="alternate">` in the theme head (Open question 9).
- Sitemap stylesheets (`wp-sitemap.xsl`), image, video and news sitemaps, the plain-permalink forms `?sitemap=index`, `changefreq` and `priority`, and per-sitemap filter hooks.
- A `robots_txt` filter, a configurable `robots.txt`, `Allow: admin-ajax.php`, and a physical `robots.txt` override.
- Honoring `posts_per_page` on the site (M26 Open question), the `site_icon` option, `favicon.ico` changes.
- Noindex through a `<meta>` tag in the default theme (the header is the default; Open question 10).
- Outbound requests of any kind. M28 fetches nothing.

## Open questions

Each has a default; the tasks implement it. Ask the owner before the task named, and record the answer in `tasks.md` Notes.

1. **Are feeds, sitemaps and `robots.txt` on by default?** Default: yes, with no configuration key. WordPress serves them on every site, a migrated site's feed subscribers expect the URL to keep working, and `robots.txt` and the sitemap follow `blog_public`. Alternative: a `feeds.enabled` / `sitemaps.enabled` key defaulting to on. Affects tasks 4.2, 9.2 and 12.2.
2. **What does a locked row show in a feed?** Default: `description` and `content:encoded` hold only `content.ProtectedExcerpt`, and the title is `Protected: {title}`. Core puts the password form in `content:encoded`. Alternative: emit the form, which posts to `/wp-login.php?action=postpass` and gives readers a way in. The default avoids HTML a feed reader cannot submit. Affects task 4.2.
3. **Do protected rows appear in sitemaps?** Default: no. Core lists them (its query is `post_status = publish`). A protected post is still reachable by URL and appears in archives, but a sitemap is a request to search engines to index it, and the body is not public. Alternative: list them as core does. Affects tasks 12.1 and 12.2.
4. **Does the users sitemap exist?** Default: yes, matching core (`WP_Sitemaps_Users`), because author archive URLs are public already (`/author/{nicename}/`, REST `/users` for authors). Alternative: omit it so the sitemap does not enumerate authors. Affects tasks 12.1 and 12.2.
5. **`ETag` and `Last-Modified` scheme.** Default: `ETag` is a hash of the response body and `Last-Modified` the newest listed `post_modified_gmt`, so trashing or unpublishing a row changes the validator. Core keys both to the site-wide newest-modified stamp, which misses those changes. Alternative: copy core's scheme. Affects task 4.2.
6. **Legacy feed types and short forms.** Default: `rss` (0.92), `rdf`, `/atom/`, `/rss2/` and `/{archive}/atom/` answer `404`. Core serves them. The links core itself generates are `/feed/` and `/feed/atom/`. Alternative: map `rss` and `rdf` to RSS 2.0, or serve the short forms. Affects tasks 2.1 and 2.2.
7. **Which types does the default site feed list?** Default: `post` only, as core does. A registered custom type has its own feed at its archive (Requirement 5.3). Alternative: none. Affects task 4.2.
8. **Sitemap caching.** Default: an in-process cache of at most 64 entries, 60-second TTL, keyed by request path, cleared on handler swap. A `%category%` or `%author%` structure needs one `TermsForPost` read per listed post, up to 2000 queries per sitemap file, and the endpoint is anonymous. Alternative: no cache. Affects task 12.2.
9. **Feed autodiscovery in the theme head.** Default: not in M28. The default theme's data structs (`render.IndexData`, `SingleData`, `NotFoundData`) carry no site-wide feed URL, and adding one touches every template data type. Feeds still work from a known URL. Alternative: a `FeedURL` field plus `<link rel="alternate" ...>` in `themes/default/templates/base.tmpl`, one task in PR 1. Affects docs only.
10. **How `blog_public = 0` marks HTML.** Default: an `X-Robots-Tag: noindex, nofollow` response header from `renderHTMLFirst` and `writeNotFound`. Core uses `<meta name="robots">`. Both are honored by crawlers; the header needs no template change. Alternative: the meta tag in `base.tmpl`, which needs a data field on every page type. Affects task 10.2.
11. **A post slugged `feed`, `rss`, `rdf`, `rss2` or `atom`.** Default: document that `/feed/` is the feed and such a post is unreachable at its flat URL; no new slug check on write (write paths are not touched). Core refuses these slugs on save. Alternative: refuse them in `PostWriteService` too, a write-path change for a later milestone. Affects docs only.
12. **Real WordPress capture.** Tasks 3.1 and 13.1 need a plugin-free WordPress 6.x or 7.x site and no secrets. Default: if none is available when PR 1 opens, the PR description says so and the goldens are derived from the core source quoted in `design.md`. The dev site cannot supply them (Evidence).

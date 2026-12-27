# Requirements Document

M27 — Permalink tokens, query-string redirects and runtime reload

## Introduction

> **Status: ✅ Implemented (PR 1 and PR 2 shipped, PR 3 implemented and pending merge; owner checkpoint tasks 5, 10 and 15 remain open).** Written against `main` at `a36abe1` (M24 and M25 shipped, PRs #103-#108) and the M26 plan at `a577433`. Items that needed an owner decision are under "Open questions"; the tasks implement the defaults except where `tasks.md` Notes records an owner answer.

A grimoire site cannot use a `permalink_structure` that contains `%category%`, `%author%`, `%hour%`, `%minute%` or `%second%`: `routing.Parse` rejects it, the server falls back to flat `/{slug}` routes and warns at startup, and every URL the site published returns `404`. Links of the form `/?p=123` and `/?page_id=45` render the home page. `/?rest_route=/wp/v2/posts` renders the home page. `?m=` accepts only the year, month and day forms. A changed `permalink_structure` needed a restart (closed by PR 3). This milestone closes all five.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 8, and the "Known gap" rows for `?m=`, `%category%`/`%author%` and the restart. **Depends on:** nothing for correctness. It shares routing and canonical-redirect code with M26 and merges after it; see "Merge order and shared work with M26" in `design.md`.

**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. PHP themes and plugins are an open analysis item, so nothing here executes PHP or assumes it can. Templates stay Go `html/template` themes. This milestone changes URLs, redirects and routing only; it adds no template.

M27 ships as three pull requests, each a working increment:

- **PR 1, permalink tokens:** `%author%`, `%hour%`, `%minute%` and `%second%` in `internal/routing`; `%category%` with variable-length matching, a post-path enricher in `internal/content`, and the handler and REST wiring that feed it; the startup `WARN` and `migrate -check` messages. Requirements 1-3.
- **PR 2, query-string routes:** `?p=` and `?page_id=` redirects, `?rest_route=` and `/index.php`, and the hour, minute and second forms of `?m=`. Requirements 4-6.
- **PR 3, runtime reload and docs:** the reload watcher, the swap of the whole handler, the configuration key, `SIGHUP`, and the documentation. Requirements 7-8.

## Corrections to the outline, from the code and WordPress core

The outline this file replaces was written before the code was read for this plan. These items change it.

| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | "Classifier changes are in `internal/routing` (`classify.go`, `routing.go`); `Canonical` stays the single URL builder." | Right, but not enough. `Structure.Canonical` is a pure function of a `domain.Post`, and `%category%` and `%author%` need data the post row does not carry: the category slugs and the author's `user_nicename`. M15 solved the same problem for pages with a transient field, `domain.Post.PageAncestry`, filled by the caller before `Canonical` runs (`RESTMapper.postLink`, `Server.single`). This plan does the same with two new transient fields and a `content` service that fills them. `Canonical` stays pure. |
| 2 | "`%category%` needs a primary-category lookup; WordPress uses the first term by `term_id`." | Confirmed, with two details the outline omitted. `get_permalink()` (`link-template.php`) sorts the post's categories by `term_id` ascending and takes the first, then builds the **parent chain** (`get_category_parents( $parent, false, '/', true ) . $slug`), so the token is a nested path such as `news/local`, not one slug. When the post has no category it uses the term named by the `default_category` option. `TermHierarchy.Ancestry` (`internal/content/archive.go`) already returns that root-first chain. |
| 3 | Req 1.1: "... and `301` other forms to it." | Kept, and it matches WordPress. WordPress matches by post name, the category constraint fails inside `WP_Query`, and `redirect_guess_404_permalink()` then `301`s to the permalink. grimoire gets the same result without a second step: `Server.single` compares `r.URL.Path` with `Canonical(post)` and redirects (`redirectCanonical`). A **wrong date** in the URL stays a `404`, as M9a shipped it (`resolveSingle`, "Req 2.5"). The two behaviors differ, and the docs say so (Open question 11). |
| 4 | Not in the outline. | `%category%` has a variable number of path segments (`(.+?)` in WordPress's rewrite tag). Four pieces of today's code assume a fixed count: `Structure.ChiPatterns` (chi has no pattern for it), `Structure.ParamsFromPath` (`len(parts) != len(s.segments)` returns false), `Structure.Match`, and the classifier's row 7. Requirement 2 handles each. |
| 5 | Not in the outline. | A structure that starts with `%category%` or `%author%` makes row 7 of `classifyPath` claim every path with two or more segments. That path would take them from three things: custom post type singles (row 7.2), M26's `/search/{term}/` (row 7.4, planned) and nested pages (row 7.5, `KindPage`). WordPress avoids the page case with `use_verbose_page_rules` (`class-wp-rewrite.php`): when the first tag could match a page name, it checks that the URL is a page before accepting it as a post. Requirement 2.6-2.8 gives grimoire the equivalent. |
| 6 | "Support ... `%hour%`, `%minute%`, `%second%`" with "two digits". | Right. WordPress's rewrite tags for all three are `([0-9]{1,2})` (`class-wp-rewrite.php`), so `/2024/5/7/x/` matches and `redirect_canonical` pads it. grimoire's `%monthnum%` and `%day%` already require exactly two digits (`fixedWidthInt`; M9a Req 2.2) and answer `404` otherwise. The new tokens follow that rule, so one rule covers every date token. The difference is documented (Open question 9). |
| 7 | Req 2.1: "`301` to the canonical URL and keep other query values." | WordPress keeps the other query values and **removes** the ones the redirect consumed: `remove_query_arg( array( 'p', 'post_type' ) )` for `?p=`, `remove_query_arg( 'page_id' )` for `?page_id=` (`canonical.php`). grimoire's `redirectCanonical` appends the whole raw query, which would leave `?p=5` on the target. PR 2 adds a variant that drops the consumed keys and keeps every other byte of the raw query. |
| 8 | Req 2.2: "IF the row is not published or does not exist, THEN `404` and SHALL NOT reveal that the row exists." | Kept, and it is stricter than WordPress. `redirect_canonical` runs `SELECT post_type, post_parent FROM posts WHERE ID = %d` and redirects to `get_permalink()` for **any existing row**, including a draft. grimoire answers `404` for anything but a published row (`PostService.PublishedByID`). Documented as a divergence (Open question 5). |
| 9 | Req 2.1: `?page_id=ID` redirects to "the canonical URL". | For the static front page the canonical URL is `/`, not the page's own path: WordPress's `_get_page_link` returns `home_url( '/' )` when `show_on_front` is `page` and the id equals `page_on_front`. M26 PR 2 adds `Server.pageCanonicalPath` for exactly this; `?page_id=` SHALL use it. |
| 10 | Not in the outline. | `?p=` is not only for posts. WordPress redirects `?p=<page id>` too (the `post_count < 1` branch of `redirect_canonical`), and grimoire itself advertises `/?p={id}&post_type={name}` for custom post types that have no public route (`RESTMapper.CustomPostLink`, `internal/content/rest.go`) and `/?p={id}#comment-{id}` as every comment's `link` (`commentLink`). `?p=` therefore resolves posts, pages and the registered public custom types, and answers `404` for everything else. |
| 11 | Req 3.1: "WHEN `/` or `/index.php` receives `rest_route`." | `/index.php` is not routed today: `GET /index.php` falls to the flat `/{slug}` row and looks up a post slugged `index.php`. WordPress serves `rest_route` on any path (`rest_api_init` adds it as a public query var, `rest_api_loaded` reads it). The default keeps the outline's two paths (Open question 7). Also from `rest_api_loaded`: an empty `rest_route` is ignored, a non-string value (`rest_route[]=x`) answers `400 rest_path_invalid_type`, and the route is `untrailingslashit`ed, an empty result meaning `/`. |
| 12 | "Support the hour/minute/second forms of `?m=`." | WordPress's rule (`class-wp-query.php`, `get_posts`) is by string length: year always, month if `strlen > 5`, day if `> 7`, hour if `> 9`, minute if `> 11`, second if `> 13`. A 9-digit value is therefore the day archive with the last digit ignored. grimoire's M16 rule is exact lengths 4, 6 and 8; PR 2 adds 10, 12 and 14 and keeps every other length ignored, so no URL that served before changes. The remaining-work table also lists "`?m=` off the home route" under M27. That needs date filters inside the category, tag and author services; the default leaves it out (Open question 4). |
| 13 | "Runtime reload: hold the compiled structure behind an atomic pointer." | One pointer is not enough. The structure is held in two places (`Server.permalinks` in `internal/web/router.go`, `RESTMapper.permalinks` in `internal/content/rest.go`), and the chi route set is **derived from it at registration time** (`contentPatterns(s.permalinks)` in `Server.Routes`), so a new structure needs a new mux. The design swaps the whole `http.Handler` atomically and builds the new one from a shallow copy of the `Server` and a copy of the `RESTMapper`. In-flight requests finish on the handler they started with. |
| 14 | "Reload on an interval and on `SIGHUP`." | No `SIGHUP` handling exists. `cmd/grimoire/main.go` handles `SIGINT` and `SIGTERM` only, through `signal.NotifyContext`. The interval model is `SchedulerConfig.EffectiveTrashPurgeInterval` (`internal/config/config.go`): a `*int` key, so `0` can mean "off", plus a YAML probe that rejects non-integers. |
| 15 | "Reload when the `permalink_structure`, `category_base` or `tag_base` option changes." | Add: `OptionService.Get` returns `""` for any error (`internal/content/option.go`), and `""` is WordPress's "plain" setting. A transient database error read through `Get` would reload the site as flat. The watcher reads through `GetErr`, which keeps the error. Also: none of the three options is writable over REST (`/wp/v2/settings` does not list them, `internal/content/settings.go`), so a change comes from WordPress sharing the database, from `grimoire-cli`, or from SQL. |
| 16 | "Real-database fixtures (`realdb_*_test.go`) must be extended for each new token." | The dev WordPress database uses `/%year%/%monthnum%/%day%/%postname%/`, so none of the new tokens is exercised by an existing real-database test (`internal/routing/realdb_test.go`, `test/e2e/m9_permalinks_realdb_test.go`). PR 1 adds a read-only census that builds every published post's canonical path under each new structure and classifies it back, and a capture task that records WordPress's own `link` values for the same rows. |
| 17 | Open question: "Should `/index.php/` prefixed structures be supported?" | They already parse: `Parse( "/index.php/%year%/%postname%/" )` yields a non-flat `Structure` whose front is the literal `index.php`, `Canonical` returns `/index.php/2024/hello/`, `CategoryPath` returns `/index.php/category/x/`, and `Classify` classifies the post path. (Checked with a throwaway test while writing this plan; PR 1 adds the permanent tests.) No code change is needed beyond serving a bare `/index.php` as `/` (Requirement 5). |
| 18 | "**Depends on:** None." | M26 and M27 both edit `serveHome`, `classifyPath`, the canonical-redirect code in `Server.single` and `Server.page`, and the place the `Structure` is held. M26 merges first. The shared work is listed in `design.md`. |

## Answers the code settles

Questions the task brief asked, each answered from the code at `a36abe1`.

| Question | Answer | Where |
|---|---|---|
| Do `?p=` and `?page_id=` redirects exist? | No. No handler reads `p` or `page_id`. `GET /?p=1` renders the home page. `TestNoRouteServesTheAdvertisedCommentLink` (`internal/web/rest_commentlink_test.go`) pins it: it asserts `/?p=1` answers `200` with the same body as `/`. PR 2 replaces that assertion. | `serveHome`; Requirement 4 |
| Is `?rest_route=` served? | No. `/?rest_route=/wp/v2/posts` renders the home page. No route is registered for `/index.php`. | `Server.Routes`; Requirement 5 |
| How do query-string routes resolve today? | Only `m` (a valid `YYYY`, `YYYYMM` or `YYYYMMDD` renders the date archive: `serveHome` calls `routing.ParseDateQuery`, then `serveDateQuery`) and `page`/`paged` (`pageParam`). Every other key is ignored. Only `GET /` reads `m`: the zero `routing.Target` reaches it. | `serveHome`, `serveDateQuery`, `pageParam` |
| How does a `permalink_structure` change take effect today? | It does not. `resolvePermalinks` (`cmd/grimoire/permalinks.go`) reads the three options once at startup. The result goes to `registry.Build`, to `buildHandler`, and from there to `web.Server.WithPermalinks` and `content.RESTMapper.WithPermalinks`. `Server.Routes` registers the chi patterns once. `docs/compatibility.md` (M9a) and the README say a restart is required. | `cmd/grimoire/main.go`, `assembly.go`, `router.go` |
| What does the unsupported-token fallback do? | `routing.Parse` returns a flat `Structure` and an error wrapping `ErrUnsupported` that names the tokens. `resolvePermalinks` logs it at `WARN` ("falling back to flat /{slug} routes, so published URLs will not resolve") with `supported_tokens`, and serves flat. `grimoire-cli migrate -check` (`cmd/grimoire-cli/permalinks.go`) prints the same text. Both read `routing.SupportedTokens()`. | `routing.go`, `cmd/grimoire/permalinks.go`, `cmd/grimoire-cli/permalinks.go` |
| Which tokens exist? | Five: `%postname%`, `%post_id%`, `%year%`, `%monthnum%`, `%day%` (`tokenNames` in `routing.go`). | `routing.go` |
| Does anything handle `SIGHUP`? | No. | `cmd/grimoire/main.go` |
| Who holds a `routing.Structure`? | `web.Server` and `content.RESTMapper`, and nothing else. `RESTMapper` is also reached through the `Server` (`s.restMapper`). | `grep permalinks internal cmd` |
| Can REST change `permalink_structure`? | No. `/wp/v2/settings` exposes a fixed list that excludes the three permalink options. | `internal/content/settings.go` |
| Do `PublishedByID` and `BySlug` filter by status? | Yes, `post_status = 'publish'`, and by type (`post` and `page` when none is given). `PublishedByID` is documented as the safe lookup for ids that arrive from a visitor's URL. | `domain.PostRepository` |
| Does `redirectCanonical` keep the query? | Yes, the whole raw query, byte for byte. It cannot drop a key. | `internal/web/handlers.go` |
| Do custom post types get a canonical by id? | Yes. `CustomPostService.AncestryFor(ctx, typeName, id)` returns the slug chain, and `Structure.CustomPostPath(typeName, ancestry)` builds the path. | `internal/content/custompost.go`, `routing.go` |

## Evidence

WordPress core (trunk, `wordpress-develop`), read for this plan:

- `src/wp-includes/link-template.php`: `get_permalink()`, the `%category%`, `%author%` and date replacements, and `get_attachment_link()`.
- `src/wp-includes/canonical.php`: `redirect_canonical()`, the `?p=`, `?page_id=` and `?m=` branches, the consumed-argument removal, and the `post_count < 1` branch that redirects any existing id.
- `src/wp-includes/class-wp-rewrite.php`: `$rewritecode`, `$rewritereplace` (`([0-9]{1,2})` for hour, minute and second, `([^/]+)` for `%author%` and `%postname%`), and `$use_verbose_page_rules`.
- `src/wp-includes/class-wp-query.php`: the `m` handling in `get_posts` (length thresholds 5, 7, 9, 11, 13) and `parse_query`'s `is_time`.
- `src/wp-includes/rest-api.php`: `rest_api_init` (`rest_route` as a query var), `rest_api_loaded`.

Not verified: no running WordPress was queried while writing this plan. The `(.+?)` rewrite regex of the `%category%` tag comes from core's taxonomy registration (`WP_Taxonomy::add_rewrite_rules`), which was **not** fetched; the capture task (3.5) settles it. The category `link` values and the exact form of a wrong-category redirect also come from reading code. The tests rely on `design.md` where no capture is possible.

## Glossary

- **Wide shape**: a `permalink_structure` whose path accepts a segment that is not fixed text or a fixed-width number: any structure containing `%category%` or `%author%`. Row 7 of the classifier can claim any path of the right length for these.
- **Transient field**: a `domain.Post` field that is never persisted and exists to feed the pure `Structure.Canonical`. `PageAncestry` is the existing one.
- **Enricher**: `content.PostPathEnricher`, the service that fills the transient fields from the database.
- **Primary category**: the assigned category with the lowest `term_id`, or the `default_category` term when none is assigned.
- **Consumed key**: a query key a redirect has already acted on (`p`, `post_type`, `page_id`), and which the redirect therefore drops.
- **Reloadable**: the `http.Handler` wrapper that holds the current handler behind an atomic pointer.

## Requirements

### Requirement 1: `%author%`, `%hour%`, `%minute%` and `%second%`

**User story:** As a site owner whose WordPress used one of these tokens, I want my published URLs to resolve, so that links and search results keep working after the move.

#### Acceptance criteria

1. WHEN `permalink_structure` contains `%author%`, THEN `routing.Parse` SHALL accept it, `Structure.Canonical` SHALL write the post author's `user_nicename` at that position, and `Structure.Classify` SHALL match any non-empty single segment there.
2. WHEN it contains `%hour%`, `%minute%` or `%second%`, THEN the system SHALL match them as exactly two ASCII digits in the ranges 00-23, 00-59 and 00-59, and build them with two digits from the post's stored `post_date`, in the same stored-local-time basis as `%year%`, `%monthnum%` and `%day%` (`Canonical` already documents it).
3. WHEN a request carries a time component that differs from the post's own, THEN `Server.resolveSingle` SHALL answer `404`, as it does for a differing year, month or day. Only the components the structure carries are compared.
4. WHEN a request carries an author segment that is not the post's author's `user_nicename`, THEN the system SHALL `301` to the canonical path and keep the query (Requirement 2.5 states the rule for both tokens).
5. For a post whose author row does not exist, `Canonical` SHALL omit the `%author%` segment and its slash, and the resulting path SHALL be served without a redirect loop.
6. `routing.SupportedTokens()` SHALL list all ten tokens. The unsupported-token message from `Parse` SHALL name only tokens that are still unsupported.
7. A structure that never used these tokens SHALL behave byte for byte as before: no new query runs for it, and `TestCanonical`, `TestCanonicalIsFixedPoint` and the golden tests keep passing unmodified.

### Requirement 2: `%category%`

**User story:** As a site owner with `/%category%/%postname%/`, I want posts to resolve at the category path WordPress built, and every other form to `301` to it.

#### Acceptance criteria

1. WHEN `permalink_structure` contains `%category%` once, THEN `routing.Parse` SHALL accept it. A structure with two `%category%` tokens SHALL be reported as unsupported with a message that says so, because the token's segment count is variable and two of them cannot be split.
2. `Structure.Canonical` SHALL write the primary category's root-first slug chain at the token's position. The primary category is the assigned category with the lowest `term_id`; when none is assigned it is the `default_category` option's term; when neither exists the segment and its slash are omitted (Open question 10). A nested category yields `parent/child`.
3. `Structure.Classify` SHALL match one or more segments at the token's position. `ChiPatterns` SHALL return a pattern that reaches the dispatcher for any depth, and `ParamsFromPath` and `Match` SHALL accept the variable count.
4. WHEN the resolved post's primary category chain differs from the request's, including a missing, flat, wrong-parent or unknown chain, THEN the system SHALL `301` to `Canonical` and keep the raw query. The post is found by its slug or id, as today.
5. WHEN the structure contains `%category%` or `%author%`, THEN `Server.single` SHALL fill the transient fields before it compares the path, through `content.PostPathEnricher`. WHEN the enricher fails, THEN the request SHALL fail with `500` rather than redirect to a wrongly built URL.
6. WHEN the structure is wide, THEN the classifier SHALL evaluate the custom-post-type rows (7.2) and, once M26 has merged, the search row (7.4) **before** row 7, so `/book/foo/` and `/search/foo/` keep their meaning. A structure that is not wide SHALL keep today's row order.
7. WHEN the structure is wide and a request names a nested page, THEN `Server.single` SHALL hand the request to `Server.page` with the path's segments, so the M15 page walk decides, including for two pages that share a slug under different parents.
8. A category archive, tag archive, author archive, date archive or custom base that exists today SHALL keep winning over a post path (rows 2-6.5 stay first), exactly as the shadowing rules in `docs/compatibility.md` say.
9. WHEN a post is in more than one category, THEN the canonical path SHALL not depend on the order the database returns them in.
10. A structure that does not use `%category%` or `%author%` SHALL cost no extra query on any path.

### Requirement 3: Startup, diagnostics and `migrate -check`

**User story:** As an operator, I want the startup `WARN` and `grimoire-cli migrate -check` to name only structures grimoire still cannot serve.

#### Acceptance criteria

1. `resolvePermalinks` and `grimoire-cli migrate -check` SHALL log or print the new token list from `routing.SupportedTokens()`, and SHALL name only the tokens `Parse` rejects. A structure with `%category%` SHALL produce the "resolved structure" `INFO` line and no `WARN`.
2. `Server.Routes` SHALL panic with a message that names `WithPostPaths` when the structure uses `%category%` or `%author%` and no enricher is wired, in the manner of `requireArchiveDeps`.
3. `Structure.Notes()` SHALL stay empty for a structure with a new token and no collisions. A base that collides with the structure's front SHALL be reported as it is today.
4. `/index.php/%postname%/`, `/index.php/%year%/%postname%/` and the other "almost pretty" structures SHALL have permanent tests that pin today's behavior (a literal front). No code change is needed for them.

### Requirement 4: `?p=ID` and `?page_id=ID`

**User story:** As a visitor with an old link, I want `?p=ID` and `?page_id=ID` to take me to the page, so that links from before the move still work.

#### Acceptance criteria

1. WHEN a request to `/` carries a positive-integer `p` value that names a published `post`, a published `page` or a published row of a registered public custom post type, THEN the system SHALL answer `301` to the row's canonical path, and SHALL drop the `p` and `post_type` keys and keep every other byte of the query.
2. WHEN a request to `/` carries a positive-integer `page_id` that names a published `page`, THEN the system SHALL answer `301` to `Server.pageCanonicalPath`, which is `/` for the static front page and `Structure.PagePath(ancestry)` otherwise, and SHALL drop `page_id`. WHEN both `p` and `page_id` are present, `p` SHALL win.
3. IF the row does not exist, is not published, is of another type, or is of a registered type that has no public route, THEN the system SHALL answer `404` and SHALL NOT reveal whether the row exists. This holds for a signed-in caller too (Open question 5).
4. IF the value is not a positive integer of at most 18 digits (`abc`, `0`, `-1`, `+5`, `1.5`, empty), THEN the system SHALL ignore the key and render as it does today.
5. WHEN several `p` values are present, THEN the first SHALL be used, as for `m`.
6. The redirect SHALL work for every permalink structure including the flat one, where the canonical path is `/{slug}`. It SHALL work for a post whose canonical path needs the enricher (Requirement 2).
7. The comment link `/?p={post}#comment-{id}` that REST advertises SHALL resolve to the post: the `301` target carries no fragment, and the browser keeps the original fragment across the redirect.
8. The home page, `/page/{n}/`, archives and every other route SHALL be unchanged: `p` and `page_id` are read only on the zero-target home route (`GET /` and, after Requirement 5, `GET /index.php`).

### Requirement 5: `?rest_route=` and `/index.php`

**User story:** As a REST client on a site without pretty permalinks, I want `?rest_route=/wp/v2/posts` to work.

#### Acceptance criteria

1. WHEN a request to `/` or `/index.php`, with any method, carries a non-empty `rest_route` string, THEN the system SHALL dispatch it to the same handler as `/wp-json{route}`, with the same middleware, authentication, status and body, and SHALL remove `rest_route` from the query the REST handler sees and keep every other key.
2. The route SHALL be `untrailingslashit`ed, and an empty result SHALL mean `/wp-json/`. A route that does not start with `/`, or that contains a `..` segment, SHALL answer `404` with the REST error `rest_no_route`.
3. WHEN `rest_route` is sent as an array (`rest_route[]=x` or `rest_route[k]=x`), THEN the system SHALL answer `400` with the REST error `rest_path_invalid_type`, as WordPress does for a non-string value. WHEN a plain `rest_route` key repeats, THEN the first value SHALL be used, as for `m` and `p` (WordPress keeps the last).
4. WHEN `rest_route` is absent or empty, THEN the request SHALL be handled as today.
5. `rest_route` SHALL be evaluated before every other query key on `/`, which is the first entry of the precedence order in `design.md`.
6. WHEN the request path is exactly `/index.php` and a GET or HEAD carries none of `p`, `page_id`, `m` and `rest_route`, THEN the system SHALL answer `301` to `/` keeping the query unchanged (owner decision, Open question 8). Otherwise it SHALL serve it as `/`, so `/index.php?p=5` and `/index.php?m=2024` behave as `/?p=5` and `/?m=2024`. `/index.php/...` paths SHALL be unchanged.
7. WHEN no REST server is configured (`restMapper` is nil), THEN `rest_route` SHALL be ignored and `/` SHALL render the home page, because no `/wp-json` routes exist.

### Requirement 6: The hour, minute and second forms of `?m=`

**User story:** As a visitor with an old link, I want `?m=2024051712` and its longer forms to show the archive for that hour.

#### Acceptance criteria

1. `routing.ParseDateQuery` SHALL accept 10, 12 and 14 ASCII digits (`YYYYMMDDHH`, `YYYYMMDDHHMM`, `YYYYMMDDHHMMSS`) whose hour is 00-23 and whose minute and second are 00-59, in addition to today's 4, 6 and 8. Every other length, and every non-digit, SHALL stay ignored as today.
2. `DateRef.Range` SHALL return the half-open interval of the hour, minute or second, on the same UTC wall-clock basis as the day archive, so `PostService.DateArchive` and the `PublishedArchive` and `CountPublishedArchive` queries need no change in shape.
3. `GET /?m=…` with a time form SHALL answer `200` with the posts in that interval, a heading that names the time (`17 May 2024, 12:00` for an hour), the `date` template, and pagination through `?m=…&page=N`. A page past the last SHALL answer `404`.
4. A time form SHALL NOT set the `Link: rel="canonical"` header and SHALL NOT have a path form: `Structure.DatePath` returns `""` for it. Today's forms keep both.
5. `routing.DateQuery` SHALL round-trip every form `ParseDateQuery` accepts.
6. `?m=` SHALL stay read on the zero-target home route only (Open question 4). `TestDateQueryIgnoredElsewhere` keeps passing.

### Requirement 7: Runtime reload

**User story:** As an operator, I want a changed `permalink_structure` to take effect without a restart.

#### Acceptance criteria

1. WHEN the `permalink_structure`, `category_base` or `tag_base` option differs from the applied one, THEN the system SHALL build a new `Structure`, validate it, build a new handler from it, and swap the handler atomically, on the next poll or on `SIGHUP`, whichever comes first.
2. WHILE a swap happens, in-flight requests SHALL finish on the handler they started with, and no request SHALL see a half-built structure or a route set from a different structure. A race-detector test SHALL cover it.
3. The watcher SHALL read the three options through `OptionService.GetErr`. WHEN a read fails, THEN it SHALL keep the current handler and log the error; it SHALL NOT treat an error as an empty option.
4. WHEN the new structure fails `routing.Parse` (unsupported), or `registry.Build` rejects it against the configured content types, or building the handler panics, THEN the system SHALL keep the current handler and log an `ERROR` that names the option values and the reason (Open question 1). It SHALL retry on the next change, not on every poll.
5. WHEN nothing changed, THEN the poll SHALL cost three single-row option reads and SHALL log nothing at `INFO`.
6. The poll interval SHALL come from `permalinks.reload_interval_seconds` (default `60`). `0` SHALL turn polling off and leave `SIGHUP` working. A negative or non-integer value SHALL fail `config.Load` with a message that names the key. A missing `permalinks:` block SHALL be valid.
7. `SIGHUP` SHALL force an immediate check. On a platform without `SIGHUP` the polling still works.
8. A successful reload SHALL log the old and new `Raw` structure, `category_base` and `tag_base` at `INFO`, and every `Structure.Notes()` entry at `WARN`, as `resolvePermalinks` does at startup.
9. The REST `link` fields and the canonical redirects SHALL change together: after a swap no response mixes the old and new structures, because the web `Server` and the `RESTMapper` of one handler are built together.

### Requirement 8: Documentation, wiring and tests

**User story:** As a maintainer, I want the docs and the assembled binary to agree with the code.

#### Acceptance criteria

1. `README.md`, `docs/compatibility.md`, `plans/README.md` and the roadmap's `remaining-work.md` SHALL describe what each pull request ships, in the same pull request.
2. The stale statements SHALL be corrected: the README's "A structure using `%category%` or `%author%` ... is not supported" and "Changing `permalink_structure` requires a restart", the compatibility document's M9a "Changing `permalink_structure` in WordPress requires restarting grimoire" and the M9b "The `%category%`/`%author%` permalink tokens ... remain out of scope", the M16 "Still open" bullet and its "hour, minute and second forms ... are not supported", and the package comment of `internal/routing/routing.go`.
3. `cmd/grimoire` SHALL have assembly tests that drive `buildHandler` (PR 1, PR 2) and the watcher (PR 3) through the real wiring.
4. `TestBuiltinGolden` and `TestGoldenIndex`, `TestGoldenSingle` and `TestGoldenCategory` SHALL pass unmodified in every gate.

## Out of scope

- Custom rewrite rules (`add_rewrite_rule`), `%tag%`, `%pagename%` and `%search%` as permalink tokens, plugin-registered tags.
- Attachment pages and `?attachment_id=`.
- Other legacy query redirects: `?cat=`, `?tag=`, `?author=`, `?name=`, `?pagename=`, `?feed=`, `?w=`, `?year=&monthnum=` (Open question 12).
- `redirect_guess_404_permalink`, WordPress's guessing of a post from a partial slug, and the trailing-digit `<!--nextpage-->` page handling.
- `?m=` off the home route (Open question 4).
- Unpadded date and time values in paths such as `/2024/5/7/x/` (Open question 9).
- `rest_route` on paths other than `/` and `/index.php`, `/index.php/wp-json/...`, and `?p=` on other paths (Open questions 6 and 7).
- Honoring `posts_per_page`, and everything else M26 owns.
- Changing the REST `link` of any row beyond what a new token requires. The comment link stays `/?p={post}#comment-{id}`.
- Reload of anything other than the three permalink options: theme, configuration file, registry and the other options stay startup-only.
- A new storage port or any schema change. No migration.

## Open questions

1. **A reload to a structure grimoire cannot serve.** Default: refuse it, keep serving the previous structure, log `ERROR`. Startup falls back to flat with a `WARN`; a running site should not turn every published URL into a `404` because someone mistyped an option. Alternative: apply the same flat fallback as startup, so the two paths agree.
2. **Reload configuration key.** Default: `permalinks.reload_interval_seconds`, an optional integer, default `60`, `0` turns polling off. Alternative: a fixed interval and no key, which adds no configuration surface but cannot be turned off.
3. **Reload trigger beyond polling and `SIGHUP`.** Default: none. No admin or REST route changes the three options, so there is no in-process writer to notify. Revisit if a settings screen (M38) writes them.
4. **`?m=` off the home route.** Default: not in M27. WordPress combines `m` with any archive as an `AND` filter. `domain.ArchiveFilter` already carries `Taxonomy`, `TermIDs`, `AuthorID`, `Start` and `End` together, but `TermService.CategoryArchive`, `TagArchive` and `PostService.AuthorArchive` take no date, and each would gain a parameter and a canonical-link rule. The roadmap row is re-pointed to "unscheduled". Alternative: add it to PR 2 as its own phase.
5. **`?p=` for rows that are not published.** Default: `404` for everyone, signed in or not, so the existence of a draft is never visible. WordPress redirects any existing row. Alternative: for a caller who can edit the row, redirect to the canonical path and let the later `404` happen there.
6. **`?p=` and `?page_id=` on paths other than `/` and `/index.php`.** Default: only those two (the outline's scope). WordPress honors them on any path. Alternative: run the redirect in a root middleware for every `GET`.
7. **`rest_route` on other paths.** Default: only `/` and `/index.php`. WordPress honors it anywhere. Alternative: the same root middleware, for every path.
8. **A bare `/index.php`.** Default: serve it as `/` with `200`. Alternative: `301` to `/`. **Resolved (owner, 2026-12-28): `301` to `/`, matching WordPress 7.2** (measured: bare, unknown keys kept, HEAD; `?rest_route=` is `200` and `POST` is `200` in WordPress). The goal is to move away from PHP URLs and the redirect is harmless. Keys served by PR 2 (`p`, `page_id`, `m`, `rest_route`) keep the serve-as-`/` behavior.
9. **Unpadded numbers in dated paths.** Default: keep M9a (`/2024/5/7/x/` is a `404`). WordPress matches one or two digits and `301`s to the padded form. Alternative: accept one or two digits for month, day, hour, minute and second and redirect, which changes the rule for tokens that exist today.
10. **A post with no category and no usable `default_category`.** Default: omit the `%category%` segment and its slash (`/hello/` under `/%category%/%postname%/`). WordPress leaves the segment empty. The case needs a database with no `default_category` term, which WordPress's own install never produces. Alternative: fall back to the literal `uncategorized`.
11. **Wrong category or author versus wrong date.** Default: a wrong category or author `301`s to the canonical path; a wrong date stays `404` (M9a). WordPress `301`s both. Alternative: `301` for a wrong date as well, which changes shipped behavior.
12. **The other legacy queries** (`?cat=ID`, `?author=ID`, `?tag=`, `?name=`, `?pagename=`). Default: not served. One matters a little: REST gives a user with an empty `user_nicename` the link `/?author={id}` (`RESTMapper.userLink`), which renders the home page today. Alternative: add `?author=ID` and `?cat=ID` to PR 2.
13. **Real WordPress capture.** The capture task (3.5) needs a maintainer with a WordPress 6.x site and no secrets. Default: if none is possible when PR 1 opens, the PR description says so and the tests rely on `design.md`.
14. **Admin mount shadows `%author%` posts for author nicename `admin` (found in PR 1, task 3.3).** **Resolved** by the configurable admin path (`admin.path`, default `/grimoire-admin`, legacy `/admin` redirect that only covers the SPA entry points; see `docs/compatibility.md` and `plans/wordpress-core-parity-roadmap/remaining-work.md` item 20a). Original owner decision: document it as a known limit now (`docs/compatibility.md`) and fix routing later as a separate change, not in M27. The admin app is mounted at a hard-coded `/admin` (no config key), so `/admin/{slug}/` under an `%author%` structure goes to the admin mount. Preferred fix: mount the admin at `/wp-admin` by default, make the path configurable, keep `/admin` as an alias or redirect. WordPress mounts its admin at `/wp-admin`, so it does not collide. Overlaps M35 (`../35-auth-flows-and-wp-login-urls`). `TestAdminMountShadowsAdminAuthorKnownLimit` pins today's behavior; the regression table uses author nicename `editor`.

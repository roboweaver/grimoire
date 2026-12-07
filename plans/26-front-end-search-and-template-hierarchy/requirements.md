# Requirements Document
M26 — Front-end search, template hierarchy, password protection and sticky posts
## Introduction
> **Status: 📝 Planned (full depth).** Written against `main` at `a36abe1` (M24 and M25 shipped, PRs #103-#108). Read the code and the WordPress core source (trunk) listed under "Evidence" before changing any answer below. Items that need an owner decision are under "Open questions". Each has a default, and the tasks implement the defaults.
Visitors to a grimoire site cannot search it, a password-protected post is published with its full body, sticky posts do not float, and a theme can supply only the template files that grimoire's fixed map names. This milestone serves `/?s=` and `/search/{term}/`, withholds the body of password-protected rows until the visitor supplies the password, floats sticky posts on the first home page, serves a static front page, and resolves templates through WordPress's candidate lists (`single-{type}-{slug}`, `page-{slug}`, `front-page`, `home`, `404`, `search`, `category-{slug}`, `_wp_page_template` and the rest) over Go `html/template` themes.
**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 items 5 and 6, plus the two verified gaps (`post_password`, sticky posts). **Depends on:** nothing for correctness. It reuses M24's keyword search (`content.ParseSearchTerms`, `domain.PostSearcher`, `content.SearchService`), which is shipped. It shares routing and canonical-redirect code with M27; see "Merge order and shared work with M27" in `design.md`.
**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. PHP themes and plugins are an open analysis item, so nothing here executes PHP or assumes it can. Templates stay Go `html/template` themes; a WordPress theme author ports a theme by writing `.tmpl` files that use the same candidate names.
M26 ships as three pull requests, each a working increment:
- **PR 1, password protection:** a failing test that proves the disclosure, the public render gate, the password form and `postpass` cookie, and the REST gate on `content.rendered` and `excerpt.rendered`. It is first because it closes a privacy defect. Requirements 1-3.
- **PR 2, template hierarchy, front page and sticky posts:** the candidate resolver in `internal/render`, the new singular, archive and home candidates, `_wp_page_template`, the `404` template, `show_on_front` and `page_on_front`, and sticky ordering on the first home page. Requirements 4-9.
- **PR 3, search and docs:** `/?s=`, `/search/{term}/`, the `search` template, the default theme's new templates and the compatibility docs. Requirements 10-11.
## Corrections to the outline, from the code and WordPress core
The outline this file replaces was written before the code was read for this plan. These items change it.
| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | "A published row with a `post_password` appears to render its full body on the public site and in REST `content.rendered`. Confirm with a test first." | Confirmed by reading the code; PR 1 task 1.1 turns it into failing tests. `PostService.BySlug` and `PostService.PublishedByID` filter on `post_status = 'publish'` only. `renderSingle` (`internal/web/handlers.go`) passes `post.Content` through `postView` (`internal/web/view.go`), which casts it to `template.HTML` unchanged. `postView` also fills `Excerpt` from `content.Excerpt(p)`, which derives text from the body, so a list page leaks the first words of a protected post. `RESTMapper.restCommon` (`internal/content/rest.go`) sets `Content.Rendered` from `renderContent(ctx, p.Content)` and `Excerpt` from `Excerpt(p)` for every row and only sets `Protected: p.Password != ""`. `GET /wp/v2/posts`, `/posts/{id}` and the page and custom-type equivalents therefore return the body to anonymous callers. |
| 2 | "Password check: the cookie format is `wp-postpass_` plus the COOKIEHASH and a phpass hash of the password." | Confirmed from core. `post_password_required()` (`wp-includes/post-template.php`) reads `$_COOKIE['wp-postpass_' . COOKIEHASH]`, requires the value to start with `$P$B`, and calls `PasswordHash( 8, true )->CheckPassword( $post->post_password, $hash )`. `COOKIEHASH` is `md5( get_site_option( 'siteurl' ) )` (`wp-includes/default-constants.php`), or `''` when the option is empty. The cookie is set by `wp-login.php?action=postpass` with `HashPassword( wp_unslash( $_POST['post_password'] ) )`, expiry `time() + 10 * DAY_IN_SECONDS`, then `wp_safe_redirect( $redirect_to )`. The stored cookie is a salted hash of the plaintext post password, not of the post. `internal/auth/phpass` verifies `$P$` hashes (`Verify`) and has no `Hash`; its package comment says that is deliberate. PR 1 adds `Hash` for this one purpose and amends the comment (Open question 2). |
| 3 | "Replace the fixed hierarchy map with a candidate-list resolver." | Right, with one fact the outline missed. `render.Load` parses only the names in `contentTemplates` (`index`, `single`, `page`, `category`, `tag`, `author`, `date`, `archive`, `login`, `partials/comments`, `partials/nav-menu`). A theme file such as `page-about.tmpl` or `single-product.tmpl` is never read, so a resolver over the existing map would find nothing. `Load` must discover every `templates/*.tmpl` and `templates/*/*.tmpl` except `base.tmpl` and `partials/`. |
| 4 | Single post: `single-T`, `single`, `singular`, `index`. | WordPress's order (`get_single_template`, trunk) is `_wp_page_template` value (any post type since 4.7), `single-{type}-{slug}`, `single-{type}`, `single`, then `singular`, then `index`. The outline omitted `single-{type}-{slug}` and the template value. The current `hierarchy["single"]` is `{single, index}`. |
| 5 | Page: `_wp_page_template`, `page-{slug}`, `page-{id}`, `page`, `singular`, `index`. | Matches `get_page_template` (trunk). grimoire's current page list is `{page, single, index}`, so a page falls back to `single` today. WordPress never falls back to `single` for a page. M26 keeps `single` after `singular` so a theme that relies on today's fallback keeps rendering (Requirement 5.5); this is a deliberate extra candidate, listed in the compatibility docs. |
| 6 | Home: "`front-page` (if `show_on_front` is `page`), `home`, then `index`." | Wrong on the condition. In `wp-includes/template-loader.php` the order is `is_embed`, `is_404`, `is_search`, `is_front_page`, `is_home`, ... `is_front_page()` is true for the posts index too (`show_on_front = posts` and `is_home()`), so `front-page.php` wins over `home.php` on a default install. `home.php` is the template for the posts page when `show_on_front = page` and `page_for_posts` is set, and for the posts index otherwise. With `show_on_front = page` the front page is a page: it takes `front-page`, then the page candidates. |
| 7 | Not in the outline. | grimoire has no static front page. `show_on_front`, `page_on_front` and `page_for_posts` are read and written by REST `/settings` (`internal/content/settings.go`, M24 PR 2) and by nothing on the front end: `docs/compatibility.md` says "The front page is M26". `serveHome` always lists recent posts. A site that set a static front page in WordPress renders the wrong home page. Requirement 8 closes it. |
| 8 | "Search uses the keyword filter from M24, adds `search` to the router, and registers `search` as a reserved path only if `/search/term` is wanted." | M24 shipped the filter, so M26 builds no query: `content.SearchService.SearchPosts` takes `PostSearchInput` and returns rows and a total. It lacks the page contract the front end needs (`content.Page`); PR 3 adds `SearchPage` over it. `/search/{term}/` is WordPress's pretty search URL (`search_base`, `WP_Rewrite::get_search_permastruct`, no front). Default: serve it (Open question 6). It is classified in `routing.Structure.classifyPath`, not reserved by a chi pattern alone. |
| 9 | "Search uses the keyword filter from M24." | The filter hides protected rows from an anonymous caller (`PostSearchInput.Authenticated` false sets `ExcludeProtected`). That is WordPress's rule: `WP_Query::parse_search` appends `post_password = ''` when `! is_user_logged_in()`. The front-end search passes `Authenticated` from `PrincipalFrom`. A signed-in visitor sees protected rows in results, locked (Requirement 1). |
| 10 | Req 1.1: "paginated at `/page/{n}/` with `?s=` preserved." | Right, and the code already supports it for the home list: `PaginatedPath("/", n)` yields `/page/{n}` for every structure including Flat (M21), and `redirectCanonical` keeps the raw query. The search handler builds `prev` and `next` as `PaginatedPath("/", n) + "?s=" + url.QueryEscape(term)`. The `/search/{term}/` form paginates at `/search/{term}/page/{n}/`. |
| 11 | Req 1.1: "WHEN a request has a non-empty `s` query value on `/`." | Kept. WordPress sets `is_search` whenever `s` is present, even empty, and then lists every post under the search template. M26 treats an empty or whitespace-only `s` as today's behavior (the home page) so no existing URL changes (Open question 5). |
| 12 | Req 2.4: "render the `404` template with status `404`, falling back to `index`." | Today every miss is plain text. `Server.handler` (`internal/web/middleware.go`) answers `domain.ErrNotFound` with `http.Error(w, "Not Found", 404)`, and the root chi mux has no `NotFound` handler, so an unmatched path gets chi's default `404 page not found`. Falling back to `index` for a theme without `404.tmpl` would change the body existing sites return and what `TestUnknownSlug404` and its siblings in `handlers_test.go` see. Default: render `404` when the theme has one, otherwise keep the plain text (Open question 4). |
| 13 | Req 2.5: "category or tag archive: `{kind}-{slug}`, `{kind}-{id}`, `{kind}`, `archive`, `index`." | Right for categories and tags (`get_category_template`, `get_tag_template`). WordPress also has `author-{nicename}`, `author-{id}`, `author`, `archive-{post_type}` and `taxonomy-{tax}-{term}`, `taxonomy-{tax}`, `taxonomy`. `TermView` has no ID and `content.Archive` has no author ID, so both gain an additive field. Included by default (Open question 9). Date archives have no per-value candidates in WordPress. |
| 14 | "`_wp_page_template` is read from postmeta; the value names a file in the active theme." | `domain.PostMetaRepository` can read only `_thumbnail_id`, `_wp_attachment_metadata` and `_wp_attachment_backup_sizes`; `wprepo.PostMetaRepo.get` is unexported. PR 2 adds one additive method on a new port, `domain.PageTemplateReader`. The stored value is a PHP path such as `templates/full-width.php` or `default`. grimoire maps it to a template name by dropping a `.php` or `.tmpl` suffix, and accepts it only when the result is a loaded template of the active theme (never a file path), mirroring `validate_file()`. |
| 15 | "Sticky: place published posts listed in `sticky_posts` before other posts, in date order, without duplicating them." | `WP_Query::the_posts` (trunk) is more specific. On the first page of the posts index (`is_home`, `$page <= 1`, `ignore_sticky_posts` false) it moves the sticky rows that are already in the page to the front, then **adds** the sticky rows that were not in the page, so the first page can hold more than `posts_per_page` rows. `found_posts` and the page count do not change. Fetched stickies are `post_status = publish`, of the queried post type, ordered by date descending. The plan follows this. |
| 16 | No finding. | `serveHome` uses `content.DefaultPerPage` (10), never the `posts_per_page` option, for the home list, every archive and (in this plan) search. The option is writable over REST since M24 PR 2 and read by nothing. Out of scope here; Open question 10. |
| 17 | No finding. | `themes/default/theme.yaml` holds `name`, `version` and `description`, and no code reads it (`render.Load(themesDir, theme)` takes the directory name from `cfg.Theme`). Child themes (`Template:` header) therefore have no mechanism to extend. Deferred (Open question 1). |
| 18 | No finding. | The default theme's `post-card` partial links to `/{{.Slug}}`, not the canonical permalink, so a search result under a structured site reaches the post through the flat-to-canonical `301`. It works today for the home list and archives and is not changed here. |
## Answers the code settles
Questions the task brief asked, each answered from the code at `a36abe1`.
| Question | Answer | Where |
|---|---|---|
| Do `?p=` and `?page_id=` redirects exist? | No. `GET /?p=1` renders the home page. `rest_commentlink_test.go` pins this: it asserts `/?p=1` answers `200` with the same body as `/`. M27 owns the redirects. | `serveHome`; M27 Requirement 2 |
| Is `?rest_route=` served? | No. Nothing in `internal/web` reads `rest_route`; `/?rest_route=/wp/v2/posts` renders the home page. M27 owns it. | M27 Requirement 3 |
| How do query-string routes resolve today? | Only `m` (a valid `YYYY[MM[DD]]` renders the date archive, `serveHome` calling `routing.ParseDateQuery`) and `page`/`paged` (`pageParam`). Every other key is ignored and the home page renders. `?s=` is among the ignored keys. | `serveHome`, `serveDateQuery`, `pageParam` |
| Does a search page route exist? | No. `/search` classifies as the flat post slug `search` (`classifyPath` row 8) and answers `404` unless such a post exists. `/search/foo` is `KindPage` when a `PageService` is wired (the page walk answers `404`) and matches no chi route otherwise. | `internal/routing/classify.go`, `Server.Routes` |
| How does `permalink_structure` reload work today? | It does not. `resolvePermalinks` (`cmd/grimoire/permalinks.go`) reads `permalink_structure`, `category_base` and `tag_base` once through `content.OptionService`; `buildHandler` (`cmd/grimoire/assembly.go`) hands the one `routing.Structure` to `Server.WithPermalinks` and `RESTMapper.WithPermalinks`. `Server.Routes` derives the chi patterns from it at registration. A change needs a restart. M27 owns reload. | M27 Requirement 4 |
| Does the WARN fallback for unsupported tokens still apply? | Yes. `resolvePermalinks` logs `unsupported permalink_structure: falling back to flat /{slug} routes` when `routing.Parse` returns an error. M26 does not change it. | `cmd/grimoire/permalinks.go` |
| Is there a front-end 404 template? | No. See Correction 12. | `Server.handler` |
| Does anything read `show_on_front`, `page_on_front` or `page_for_posts`? | Only the REST settings table (`internal/content/settings.go`). | Correction 7 |
## Evidence
WordPress core (trunk, `wordpress-develop`), read for this plan:
- `src/wp-includes/template-loader.php`: the `$tag_templates` order.
- `src/wp-includes/template.php`: `get_query_template`, `get_index_template`, `get_404_template`, `get_search_template`, `get_front_page_template`, `get_home_template`, `get_singular_template`, `get_single_template`, `get_page_template`, `get_category_template`, `get_tag_template`.
- `src/wp-includes/class-wp-query.php`: `parse_query` (`is_search` is set from `isset( $this->query['s'] )`), `parse_search` (the `post_password = ''` clause for logged-out callers), `the_posts` sticky handling, `get_posts` front-page handling.
- `src/wp-includes/post-template.php`: `post_password_required`, `get_the_password_form`, `get_the_excerpt` (the protected-post text), `get_the_title` (the `Protected: %s` format).
- `src/wp-login.php`: `case 'postpass'`.
- `src/wp-includes/default-constants.php`: `COOKIEHASH`.
- `src/wp-includes/link-template.php` and `canonical.php`: the front page's permalink is `home_url( '/' )`, and `redirect_canonical` does not run for searches.
- `src/wp-includes/rest-api/endpoints/class-wp-rest-posts-controller.php`: `check_password_required`, `can_access_password_content`, the `rest_post_incorrect_password` check, and the `content.rendered` and `excerpt.rendered` blanking.
Not verified: no running WordPress was queried. Exact HTML of the password form, the `Set-Cookie` attributes and the search page head come from reading code, so PR 1 and PR 3 each include a capture task before their golden files are final.
## Glossary
- **Protected row**: a `posts` row whose `post_password` is not empty.
- **Locked**: a protected row for which the request carries no valid password proof, so its body and excerpt are withheld.
- **Postpass cookie**: `wp-postpass_{COOKIEHASH}`, whose value is a phpass hash of the plaintext post password. `COOKIEHASH` is `md5(siteurl option)`.
- **Candidate list**: the ordered template names tried for one render; the first that the active theme loaded wins.
- **Template value**: the `_wp_page_template` postmeta value of a row.
- **Front page**: the page at `/` when `show_on_front` is `page` and `page_on_front` names a published page; otherwise the recent-posts index.
- **Posts page**: the page named by `page_for_posts` when `show_on_front` is `page`; it lists recent posts.
## Requirements
### Requirement 1: Protected rows do not disclose their body on public pages
**User story:** As a site owner, I want a password-protected post to stay protected, so that publishing it does not publish its text.
#### Acceptance criteria
1. WHEN a row has a non-empty `post_password` and the request carries no valid postpass cookie for it, THEN the system SHALL withhold the body: `PostView.Content` and `PostView.Excerpt` SHALL NOT contain any text derived from `post_content` or `post_excerpt`, on the single view, the home list, every archive kind, the nested page view and (PR 3) search results. This holds for `post`, `page` and registered types.
2. WHEN a protected row is locked, THEN `PostView.Excerpt` SHALL be the text "There is no excerpt because this is a protected post." (WordPress's `get_the_excerpt` text) and `PostView.Content` SHALL be empty. The single view SHALL carry a `PasswordForm` (Requirement 2) for the theme to render.
3. WHEN the request carries a valid postpass cookie for the row, THEN the system SHALL render the body and the excerpt as for any other row.
4. The default theme SHALL show "Protected: " before the title of a protected row on the single view and in cards, as WordPress's `protected_title_format` does. `PostView.Title` itself SHALL NOT change.
5. The gate SHALL fail closed: it is applied where the view is built (`postView` callers), not in templates, so a theme that ignores `PostView.Locked` cannot leak the body.
6. A visitor who is signed in SHALL NOT bypass the gate on the public site. (WordPress does not either: `post_password_required` ignores capabilities.)
7. WHEN a locked row is rendered on its own page, THEN the system SHALL render no comments and no comment form for it (`comments_template` returns early for a locked post), and SHALL NOT set the comment CSRF cookie.
8. A row without a password SHALL render byte-for-byte as before. `TestGoldenIndex`, `TestGoldenSingle`, `TestGoldenCategory` and `TestBuiltinGolden` stay unchanged.
### Requirement 2: The password form and the postpass cookie
**User story:** As a visitor with the password, I want to unlock a post, so that I can read it.
#### Acceptance criteria
1. WHEN a locked protected row is rendered on its own page, THEN `SingleData.PasswordForm` SHALL carry the form action, the `redirect_to` value (the row's canonical path), a field id `pwbox-{ID}` and `Invalid` (true when a postpass cookie is present but does not verify for this row), and the default theme SHALL render a form with a `post_password` field, an `Enter` button and, when `Invalid`, the message "Invalid password." in an element with `role="alert"`.
2. WHEN `POST /wp-login.php?action=postpass` receives `post_password` (a string), THEN the system SHALL set the cookie `wp-postpass_{COOKIEHASH}` to `phpass.Hash` of the submitted value, `Path=/`, expiry ten days from now, and answer `302` to the sanitized `redirect_to`. `Secure` is set when the request is HTTPS (`r.TLS` or the configured secure flag). `HttpOnly` and `SameSite=Lax` are added (Open question 3).
3. WHEN `post_password` is absent or not a string, THEN the system SHALL answer `302` to the sanitized `redirect_to` and set no cookie, as WordPress does.
4. The `redirect_to` value SHALL be accepted only as a local path: it must start with a single `/`, must not start with `//` or `/\`, and must contain no control character. Anything else becomes `/`. The `Referer` header SHALL NOT be used. No open redirect is reachable.
5. `COOKIEHASH` SHALL be `hex(md5(siteurl option))` computed as WordPress does, so a cookie issued by a WordPress on the same site URL verifies in grimoire and the reverse. An empty `siteurl` option gives an empty hash, as in WordPress.
6. The verification SHALL be `phpass.Verify(post_password, cookie value)` and SHALL require the `$P$B` prefix, as `post_password_required` does. A malformed cookie is "locked", never an error.
7. The cookie value SHALL never be logged. The `POST` handler SHALL NOT compare the submitted password against any row (WordPress does not; verification happens when a post is viewed).
8. WHEN a request to `/wp-login.php` is not `POST` with `action=postpass`, THEN the system SHALL answer `404`, as it does today (no `/wp-login.php` route exists; M35 owns the rest of that URL).
### Requirement 3: REST withholds protected content
**User story:** As a site owner, I want REST to honor the same protection, so that the API is not a way around it.
#### Acceptance criteria
1. WHEN a REST read maps a protected row (`posts`, `pages` and registered types, collection and item, and the `up` embed of a media item), THEN `content.rendered` and `excerpt.rendered` SHALL be `""` unless one of these holds: the request's `password` query value equals `post_password` (compared in constant time), or the caller is a principal for whom `content.CanEditPostRow` is true. `content.protected` stays `true`.
2. WHEN the request carries a `password` query value that does not equal the row's `post_password`, THEN the system SHALL answer `403 rest_post_incorrect_password` ("Incorrect post password.") for that single-item read, as `get_item_permissions_check` does. A collection ignores the value for rows it does not match, and blanks them.
3. The blanking SHALL sit in `RESTMapper.restCommon`, which reads a context marker (`content.RevealProtected`) that only the web layer sets after the checks in 1. A new call site that forgets the check therefore leaks nothing.
4. Write responses (`POST`, `PUT` and `PATCH` on a post) go to a caller who passed the write capability check; they reveal under 1's second condition.
5. `excerpt` in the grimoire response keeps its current shape (`{"rendered"}`); adding WordPress's `raw` and `protected` keys is not part of this milestone (listed under Out of scope).
6. A caller with the edit capability reads the body in any `context`, not only `context=edit` as WordPress requires, because grimoire does not implement `context` on posts (Open question 11).
### Requirement 4: The render engine resolves candidate lists
**User story:** As a theme author, I want WordPress's template names to work, so that a ported theme picks the right file.
#### Acceptance criteria
1. `render.Load` SHALL parse every `templates/*.tmpl` and `templates/*/*.tmpl` of the theme except `base.tmpl` and files under `partials/`, each with `base.tmpl` and the partials, keyed by its path relative to `templates/` without the extension. A parse error names the file and fails `Load`. The existing `index.tmpl` and `base.tmpl` requirement stays.
2. `Engine.RenderFirst(w, kind, candidates, data)` SHALL execute the first candidate that the theme loaded, then the kind's fixed fallback from the `hierarchy` map, and SHALL return the existing "no template available" error when nothing matches. `Engine.Render(w, kind, data)` SHALL behave exactly as before. `Engine.Has(name)` SHALL report whether a template is loaded.
3. A candidate name is only ever a map key, never joined into a file path, so no theme value can read a file.
4. A theme that ships none of the new files SHALL render every page it renders today, byte for byte.
5. The `hierarchy` map SHALL gain `singular`, `search`, `home` and `404` kinds with the fallbacks in `design.md`.
### Requirement 5: Singular candidates and `_wp_page_template`
**User story:** As a theme author, I want per-type, per-slug and per-page templates.
#### Acceptance criteria
1. WHEN a row of type `T` with slug `S` renders as a single, THEN the system SHALL try, in order: the template value, `single-T-S`, `single-T`, `single`, `singular`, `index`.
2. WHEN a page renders, THEN the system SHALL try, in order: the template value, `page-S`, `page-{ID}`, `page`, `singular`, `single`, `index`.
3. WHEN a registered custom type renders, THEN it SHALL follow 1 with `T` its type name.
4. The template value SHALL be read from `_wp_page_template`; when the key appears more than once the row with the lowest `meta_id` wins, as `get_post_meta( $id, $key, true )` returns it (this differs from the unexported `PostMetaRepo.get`, which takes the highest). The value maps to a template name by trimming spaces, dropping one `.php` or `.tmpl` suffix and one leading `templates/` element (`templates/wide.php` is `wide`). `default`, an empty value, a name with a leading `/`, a `..` element, a `:` or a backslash, and a name that is not a loaded template of the active theme SHALL be ignored.
5. A theme with no `singular.tmpl` and no per-slug files SHALL resolve a page to `page` then `single` then `index` exactly as today.
### Requirement 6: Archive candidates
**User story:** As a theme author, I want per-term and per-author templates.
#### Acceptance criteria
1. WHEN a category archive renders, THEN the system SHALL try `category-{slug}`, `category-{id}`, `category`, `archive`, `index`. Tags: `tag-{slug}`, `tag-{id}`, `tag`, `archive`, `index`.
2. WHEN an author archive renders, THEN `author-{nicename}`, `author-{id}`, `author`, `archive`, `index`.
3. WHEN a custom post type archive renders, THEN `archive-{type}`, `archive`, `index`. WHEN a custom taxonomy term archive renders, THEN `taxonomy-{tax}-{slug}`, `taxonomy-{tax}`, `taxonomy`, `archive`, `index`.
4. WHEN a date archive renders, THEN `date`, `archive`, `index`, unchanged.
5. `ArchiveData.Term` SHALL carry the term ID (`TermView.ID`), and the author archive SHALL carry the author ID, both additive fields.
### Requirement 7: The 404 template
**User story:** As a site owner, I want my theme's 404 page for missing content.
#### Acceptance criteria
1. WHEN a front-end route resolves to nothing (`domain.ErrNotFound` from a content handler, or no route matches under the root router), THEN the system SHALL answer `404` with the theme's `404` template when the theme loaded one, with the same layout data as other pages (`NotFoundData{SiteTitle, Tagline}`), and SHALL answer exactly as today when it did not.
2. The template SHALL NOT echo the request path.
3. Every path under `/wp-json`, `/admin`, `/theme`, `/wp-content` and `/assets`, and `/healthz`, SHALL keep its current `404` body (the `rest_no_route` and admin JSON bodies, and chi's `404 page not found` where a sub-router has no handler of its own).
4. A render error in the `404` template SHALL fall back to the plain text `404`, not a `500`.
### Requirement 8: The static front page
**User story:** As a site owner who set a static front page in WordPress, I want `/` to show it.
#### Acceptance criteria
1. WHEN `show_on_front` is `page` and `page_on_front` names a published `page`, THEN `GET /` SHALL render that page through the page candidates, preceded by `front-page`, with the comment and menu data a page view carries. `GET /page/{n}/` SHALL answer `404` in that mode.
2. WHEN `show_on_front` is `page` and `page_for_posts` names a published page, THEN that page's canonical URL SHALL list recent posts (the home list) through `home` then `index`, and SHALL NOT render the page's own content. Later pages use the query form (`?page=N` or `?paged=N`, links built as `{page path}?page=N`). The path form `/{page path}/page/{n}/` is not supported (see Out of scope).
3. WHEN the front page's own permalink is requested (for example `/sample-page/`), THEN the system SHALL answer `301` to `/`, as WordPress's front-page link rule does (`get_page_link` returns `home_url( '/' )` for `page_on_front`).
4. WHEN `show_on_front` is `posts`, `page_on_front` names a missing, unpublished or non-page row, or the options are absent, THEN `GET /` SHALL list recent posts as today, through `front-page`, `home`, `index`.
5. `GET /?m=` (a valid value) and `GET /?s=` (a non-empty value) keep precedence over the front page, in that order (Requirement 10.7); `?page=` and `?paged=` on `/` in static mode are ignored.
6. The web canonical of a page (`Server.single`, `Server.page`) SHALL come from one function (`pageCanonicalPath`), which M27's `?page_id=` redirect reuses. The REST `link` of the front page is unchanged (the page's own path, which redirects to `/`); changing it needs the front-page option inside `RESTMapper` for every mapped page (Out of scope).
### Requirement 9: Sticky posts float on the first home page
**User story:** As a site owner, I want sticky posts first on the home page.
#### Acceptance criteria
1. WHEN page 1 of the recent-posts index (the home page, or the posts page) renders, THEN the system SHALL read the `sticky_posts` option (PHP-serialized array of integers), move the sticky rows already on the page to the front in their page order, then insert the remaining published `post` rows named by the option after them, newest first, with no duplicate. The page can therefore exceed `DefaultPerPage` rows. `Page.Total` and `Page.TotalPages` are unchanged.
2. The same rule SHALL apply to page 1 of the posts page (Requirement 8.2). The system SHALL NOT apply it to page 2 and later of either, to archives, to search, or to a static front page's own content.
3. A missing option, a malformed value, an id that is not a published `post`, a trashed, draft or non-`post` row, and a duplicate id SHALL be ignored without an error.
4. A sticky row that is protected SHALL follow Requirement 1.
### Requirement 10: Front-end search
**User story:** As a visitor, I want to search the site, so that I can find content.
#### Acceptance criteria
1. WHEN `GET /` carries a non-empty `s` value (after trimming spaces), THEN the system SHALL render the `search` template with the matching published rows of `post`, `page` and every public registered type (`content.SearchService.PostSubtypes`), ordered as `SearchPublished` orders them (relevance, then `post_date DESC, ID DESC`), `DefaultPerPage` per page, with status `200`.
2. WHEN `GET /page/{n}/` carries a non-empty `s`, or `/` carries `s` and `page` or `paged`, THEN the system SHALL show page `n` of the same results. Pagination links SHALL be `PaginatedPath("/", n)` plus `?s=` and the query-escaped term; the previous link of page 2 is `/?s=…`. A page past the last with results SHALL answer `404`, as archives do.
3. WHEN `GET /search/{term}/` (any structure, with or without the trailing slash) names a term, THEN the system SHALL render the same results and SHALL paginate at `/search/{term}/page/{n}/`. The slash form is not canonicalized (WordPress does not redirect searches).
4. WHEN there are no matches, THEN the system SHALL render the `search` template with an empty result list and status `200`.
5. The system SHALL escape the term wherever it is echoed (`html/template` contextual escaping of `SearchData.Query`) and SHALL pass it to storage only through the parameterized `PostSearchFilter`. Hostile input (markup, `%`, `_`, a 10 000-byte value, NUL, a lone surrogate) SHALL neither break the page nor change the SQL.
6. Protected rows SHALL be excluded for an anonymous visitor and included, locked, for a signed-in one (`PostSearchInput.Authenticated`).
7. WHEN `GET /` carries a valid `m` value, THEN the date archive SHALL win as today and `s` SHALL be ignored. WHEN `s` is empty or only spaces, THEN the home page SHALL render as today (Open question 5). `/search/{term}/` with an empty or whitespace term SHALL render the search template with no results.
8. The `search` template SHALL receive `SearchData{SiteTitle, Tagline, Query, Posts, Pagination, BaseURL, PrevURL, NextURL}`. A theme without `search.tmpl` SHALL render the search through `index` with the same data fields available to `index` (`Posts`, `Pagination`, `PrevURL`, `NextURL`, `SiteTitle`, `Tagline`).
9. The search route SHALL be registered only when a `SearchService` is wired (`Server.WithFrontSearch`); a server built without it answers `GET /?s=x` with the home page and `/search/x` as today.
### Requirement 11: Default theme, wiring, index, hooks and documentation
#### Acceptance criteria
1. The default theme SHALL gain `search.tmpl`, `404.tmpl`, `home.tmpl`, `front-page.tmpl`, `singular.tmpl` and `partials/password-form.tmpl`, and edit `post-card.tmpl` and `single.tmpl` for the protected label and the form. Existing golden renders (`TestGoldenIndex`, `TestGoldenSingle`, `TestGoldenCategory`) stay identical for unprotected rows.
2. `cmd/grimoire/assembly.go` `buildHandler` SHALL pass the same `*content.SearchService` to `WithRESTSearch` and `WithFrontSearch`.
3. `render.post_html` (`hookRenderPostHTML`) SHALL keep firing for the `single` and `page` kinds, whichever candidate rendered. It SHALL NOT fire for `search`, `404` or `home`.
4. No schema change, no migration, no new third-party dependency and no configuration key.
5. `docs/compatibility.md` SHALL gain entries for each PR, listing the candidate order, the kept differences from WordPress, and the known gaps. `README.md`, `plans/README.md` and `plans/wordpress-core-parity-roadmap/remaining-work.md` SHALL be updated as each PR ships. `docs/rest-parity.md` SHALL note the protected-content rule.
6. `TestBuiltinGolden` SHALL stay green with no `-update` in every PR.
## Out of scope
- Block theme templates and `wp_template` rows (M40).
- Child themes (Open question 1).
- Feeds, `robots.txt` and the `noindex` robots meta for search pages (M28).
- `?p=`, `?page_id=`, `?rest_route=`, the `%category%` and `%author%` tokens, `?m=` hour forms, and runtime reload of `permalink_structure` (M27).
- `/wp-login.php` as a login URL, lost password and registration (M35). M26 serves only `POST /wp-login.php?action=postpass`.
- Honoring `posts_per_page` (Open question 10).
- Path-form pagination under the posts page (`/blog/page/2/`). It needs a classifier row for a page path followed by `page/{n}`, which collides with M27's classifier work; query-form pagination works.
- REST `template` property on pages, and the admin page-template picker (needs a theme manifest that lists templates).
- REST `excerpt.raw` and `excerpt.protected`, and `context` on `posts` and `pages` reads.
- Changing the REST `link` of the front page to `/`.
- Search of attachments, comments or terms on the front end, `post_type` and `cat` query filters, and `/?s=` combined with `m`.
- Private posts and the `read_private_posts` capability on the front end.
- Attachment pages and `embed` templates.
- Full-text indexes for search; `LIKE` over title, excerpt and content is M24's design.
## Open questions
1. **Child themes (`Template:` in `theme.yaml`).** Default: no. No code reads `theme.yaml`; a child theme needs a manifest, a second theme directory and a merge rule for partials and `base.tmpl`. Revisit with M40.
2. **Where the password form posts, and issuing a phpass hash.** Default: `POST /wp-login.php?action=postpass` and a `$P$B` cookie of WordPress's format, so a cookie from a WordPress on the same site URL works and copied form markup works. This needs `phpass.Hash` (the package says it deliberately has none) and claims one `POST` use of `/wp-login.php` that M35 must keep. Alternative: a grimoire-only path such as `POST /postpass` and an HMAC cookie with a per-install secret; no `Hash`, no M35 coupling, no cookie interchange.
3. **Cookie attributes.** Default: add `HttpOnly` and `SameSite=Lax` to the postpass cookie. WordPress sets neither. Nothing in the front end reads the cookie from script. Alternative: match WordPress exactly.
4. **`404` for a theme without `404.tmpl`.** Default: plain `Not Found` text as today. Alternative: WordPress's behavior, `index` with status `404`, which would change the body of every miss on existing themes.
5. **Empty `s`.** Default: `GET /?s=` renders the home page as today. WordPress renders the search template and lists every post. Alternative: render `search` with all posts, or with a "type a search" prompt and no rows.
6. **`/search/{term}/`.** Default: served (WordPress serves it). Alternative: `?s=` only, which leaves `/search/x` a `404` and keeps `search` a free slug for a page.
7. **Static front page in this milestone.** Default: yes (Requirement 8), because `front-page` is meaningless without it and the settings are already writable. Alternative: defer, and ship `front-page` and `home` for the posts index only.
8. **Protected rows in lists.** Default: listed for everyone with the body and excerpt withheld, as WordPress lists them; excluded from search for anonymous callers, as WordPress does. Alternative: hide protected rows from every public list.
9. **Author, custom archive and custom taxonomy candidates.** Default: included (Requirement 6.2-6.3), a few lines each. Alternative: only the kinds the outline named.
10. **`posts_per_page`.** Default: unchanged, `DefaultPerPage` everywhere. WordPress uses the option for the home list, archives and search; honoring it is one lookup per list page but changes page counts on sites whose option is not 10. A separate task.
11. **Editors reading protected bodies over REST.** Default: any caller for whom `CanEditPostRow` is true reads the body in every context, because `context=edit` is not implemented on posts. Alternative: strict WordPress, requiring `context=edit`, after M24-style `context` support lands on posts.
12. **Real WordPress capture.** The capture tasks need a maintainer with a WordPress 6.x site; without it the PR description says so and the tests rely on `design.md`.

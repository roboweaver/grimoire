# WordPress Core Parity Roadmap — Remaining Work (after M23)

> **Status: 📝 Planned.** Written against `main` at `db4f34b` (M23 shipped, PRs #81–#100). It replaces the earlier statement that no planned milestones remain. The roadmap's own milestones (M8–M16) and the follow-ups M17–M23 are shipped. What follows is the WordPress surface that no earlier plan listed.

## What grimoire is today

grimoire is a data-model and REST-API-compatible content server. It reads and writes the core WordPress schema, authenticates against WordPress password hashes and Application Passwords, serves most of `/wp-json/wp/v2` for posts, pages, media, users, comments and terms, and renders posts, pages and archives at WordPress permalinks. It has no PHP runtime, no PHP theme loader and no plugin loader. Extensions are compiled Go (`pkg/extensions`). That follows the README goal "No PHP".

## Decisions

**Decided (project owner):**
- **Compatibility target is (a): data and API clients keep working.** Tier 1 and Tier 2 (M24-M39) deliver it.
- **PHP themes and plugins are neither accepted nor rejected.** They need more analysis, because one project goal is better performance by removing reliance on PHP. Until that analysis is done, no plan assumes PHP execution, and the item stays open (Tier 3, item 24). The analysis should compare an embedded PHP runtime, per-theme and per-plugin ports, and a Go-native extension path, with performance cost as the main criterion.

## Open decisions
These need the project owner. Nothing in the milestone plans assumes an answer, except where a plan says so.

These need the project owner. Nothing in the milestone plans assumes an answer, except where a plan says so.

1. **What does "full WordPress compatibility" mean?** *Decided: (a). See Decisions above.*
   - **(a) Data and API clients keep working.** A site's content, users and settings load; REST clients, feeds, permalinks and common front-end behavior work; themes are rewritten as Go templates. Tier 1 and Tier 2 below deliver this.
   - **(b) Existing PHP themes and plugins run unmodified.** This needs an embedded PHP runtime or a per-theme and per-plugin port. It contradicts the "No PHP" goal. No plan here delivers it.
   - The existing docs lean toward (a): "plugin/theme PHP execution remains permanently out of scope" (`requirements.md`, Compatibility boundary). That sentence is a statement in a spec, not a recorded product decision with an owner. The question is open until the owner answers it.
2. **Are the Tier 3 items non-goals or later phases?** XML-RPC, multisite, WP-CLI, PHP themes and plugins, and Gutenberg embedding are listed below with trade-offs. Each is either a recorded non-goal or a later phase once answered.
3. **Block themes (M40).** Do existing block themes need to run unmodified? If not, M40 can be dropped.
4. **Outbound requests.** oEmbed fetching (M29) and email (M35) add outbound network paths to a static binary. Allowed, allow-listed or never? The M29 plan defaults to never for oEmbed: `[embed]` renders a link and makes no outbound request (see its Open question 1). Email (M35) is still open.
5. **New dependency.** M33 proposes `golang.org/x/image` for resizing and WebP. The repo keeps its dependency list short.

## Verification of the items the first report marked unverified

Checked against the code at `db4f34b`. "Not found" means a search of `cmd/`, `internal/` and `pkg/` found no code path; tests were not run.

| Item | Result | Where it is planned |
|---|---|---|
| Image sub-size generation on upload | **Not generated.** No image decoding or resizing in non-test code; no imaging dependency in `go.mod`. M23 deletes size files that exist but nothing creates them. | M33 |
| ~~`?p=ID` and `?page_id=ID` redirects~~ | **Closed by M27 PR 2.** Was: not found. `/?p=` and `/?page_id=` `301` to the canonical permalink; an unpublished row is `404`. | M27 PR 2 |
| ~~`?rest_route=`~~ | **Closed by M27 PR 2.** Was: not found. `/?rest_route=/...` is served as `/wp-json/...` and `/index.php` is served as `/`. | M27 PR 2 |
| `?s=` front-end search | **Closed by M26 PR 3.** Was: not found. `/?s=` and `/search/{term}/` are served by `SearchService.SearchPage` and `search.tmpl`. | M26 PR 3 (shipped) |
| Nav menu locations | **Partial.** `NavMenuRepo.MenuByLocation` reads `nav_menu_locations` from `theme_mods_{theme}`, but the render path asks only for `primary` (`internal/web/handlers.go`). No other location is rendered and the admin cannot assign locations. | M38 |
| `post_password` | **Closed by M26 PR 1.** Was: not enforced on output. Only the REST `content.protected` flag reads it (`internal/content/rest.go`). A published protected row appears to render its body publicly and in REST `content.rendered`. The code read for the M26 plan confirms it: `BySlug` and `PublishedByID` filter on `post_status` only, and `postView` and `RESTMapper.restCommon` emit the body. M26 task 1.1 turns that into a failing test before any change. It was a privacy defect, not only a parity gap. | M26 PR 1 (shipped) |
| Sticky post ordering | **Closed by M26 PR 2.** Was: not implemented. The first home page now floats the ids in `sticky_posts` (`content.StickyIDs`, `PostService.RecentPageSticky`); the first page can exceed ten rows. | M26 PR 2 |
| User management UI | **Missing.** The admin SPA routes are dashboard, posts, pages, comments, media and menus. Users are managed over REST and `grimoire-cli createadmin` only. | M38 |
| Settings screens, taxonomy UI | **Missing** in the admin SPA. | M38 |
| i18n | **Not found** in Go code. | M39 |
| Revision and autosave write path | **Closed by M25.** Was: not sanitized, and the ownership check was loose (found while planning M25). `AutosaveService.Save` and `RevisionWriteService.Restore` write title, content and excerpt without the M10a policy; `revisionOf` accepts any row whose `post_parent` matches, not only `post_type = 'revision'`. Both also affect the admin API. | M25 (ownership in PR 2, sanitization in PR 3; both shipped, closed) |
| `OPTIONS` schema fidelity | **Missing, confirmed.** No `OPTIONS` handling and no CORS headers exist in `internal/web`; `OPTIONS` answers `405 rest_no_route`. M24 PR 3 (shipped) added `OPTIONS` for the new routes only; M25 (shipped) added none. `OPTIONS` on posts, pages, media, comments, terms and users is unscheduled (it matters to Gutenberg's `canUser`, item 25). | M24 (new routes, shipped); rest unscheduled |

## Remaining work, by tier

Sizes: S under a week, M one to three weeks, L one to two months, XL open-ended. They are estimates from the code read, not commitments.

### Tier 1: high value, fits the architecture

| # | Item | Size | Milestone plan |
|---|---|---|---|
| 1 | REST `types`, `taxonomies`, `statuses`, `settings`, `search`, `users/me` (all three PRs shipped) | M | [M24](../24-rest-site-endpoints) |
| 2 | REST comment update and delete (closed by M25 PR 1) | S | [M25](../25-rest-comment-write-and-revisions) |
| 3 | REST revisions and autosaves (closed by M25 PR 2 and PR 3) | S–M | [M25](../25-rest-comment-write-and-revisions) |
| 4 | Feeds, `robots.txt`, sitemaps | M | [M28](../28-feeds-sitemaps-robots) |
| 5 | Front-end search (closed by M26 PR 3) | S–M | [M26](../26-front-end-search-and-template-hierarchy) |
| 6 | Template hierarchy completion (closed by M26 PR 2) | M | [M26](../26-front-end-search-and-template-hierarchy) |
| 7 | Shortcodes | M | [M29](../29-shortcodes) |
| 8 | ~~Permalink tokens, `?p=`, `?page_id=`, `?rest_route=`, runtime reload~~ | M | **Closed by M27** ([M27](../27-permalink-tokens-and-query-redirects)) |
| 9 | WXR import and export | M–L | [M31](../31-wxr-import-export) |
| 10 | `termmeta`, `links`, REST `meta` | M | [M30](../30-termmeta-links-and-meta-fields) |

### Tier 2: needed for block-era sites

| # | Item | Size | Milestone plan |
|---|---|---|---|
| 11 | Block parser, server-side blocks, block REST | L | [M32](../32-block-parser-and-rendering) |
| 12 | Block themes, `theme.json`, template post types | XL | [M40](../40-block-themes) (outline only) |
| 13 | Image sub-sizes and attachment metadata | M | [M33](../33-image-sub-sizes-and-attachment-metadata) |
| 14 | Admin settings, users, taxonomy screens | L | [M38](../38-admin-settings-and-user-screens) |
| 15 | Options fidelity and transients | S–M | [M34](../34-options-transients-and-cron) |
| 16 | Cron compatibility | M | [M34](../34-options-transients-and-cron) |
| 17 | Auth flows, `wp-login.php`, nonces | M | [M35](../35-auth-flows-and-wp-login-urls) |
| 18 | Hook breadth | M–L | [M36](../36-hook-breadth) |
| 19 | Comment extras | M | [M37](../37-comments-extras) |
| 20 | i18n | M | [M39](../39-i18n) |
| 20a 🟢 | Admin mount shadowed `%author%` posts for author nicename `admin` (found in M27 PR 1). **Done:** `admin.path` (default `/grimoire-admin`, env `GRIMOIRE_ADMIN_PATH`) with startup validation, a runtime-injected base path so the embedded SPA is path-agnostic, and `admin.legacy_redirect` (default on) that `307`s only `/admin`, `/admin/`, `/admin/assets/*` and `/admin/api/*`. M35 overlap: the real `/wp-admin` and `/wp-login.php` URLs should redirect to the configured path, not to a hard-coded `/admin`. | S | [M35](../35-auth-flows-and-wp-login-urls), [M27](../27-permalink-tokens-and-query-redirects) |

Rough total for Tiers 1 and 2: 17 milestones, of which two are L, one is XL and the rest are S to M.

### Tier 3: decision needed, no milestone plan written

| # | Item | Size | Trade-offs |
|---|---|---|---|
| 21 | **XML-RPC** (`/xmlrpc.php`, `wp.*`, `metaWeblog.*`, `blogger.*`) | M–L | Serves legacy desktop and mobile clients and pingbacks. It is a well-known attack surface (brute force through `system.multicall`). Omitting it is a defensible, recorded choice. If built, keep it off by default. |
| 22 | **Multisite** (network tables, per-site prefix, super admin) | XL | Needs `blogs`, `site`, `sitemeta`, `signups`, per-site prefixes and host routing. Today one process serves one `table_prefix`. Every repository and the router would change. Alternative: run one grimoire per site. |
| 23 | **WP-CLI subset** (`wp user`, `wp post`, `wp option` mapped to `grimoire-cli`) | M | Cheap for a thin subset and helps scripts. Full WP-CLI compatibility needs PHP and is not reachable. |
| 24 | **PHP themes and plugins** (open: needs analysis; performance goal vs. compatibility) | XL | Needs an embedded PHP runtime or a port of each theme and plugin. Contradicts "No PHP". Recommend recording as a permanent non-goal if decision 1 is (a). |
| 25 | **Gutenberg editor in the admin** | L–XL | Embeds `@wordpress/block-editor` in the Spectrum SPA. Depends on M24, M25 and M32. Brings WordPress's JavaScript, its release cadence and a second UI language into the admin. The current admin uses a Spectrum rich-text editor. |

## Gaps the project already listed, and where they land

| Known gap (`docs/compatibility.md`, gap analysis) | Milestone |
|---|---|
| Child attachment re-pointing on media delete | M33 |
| REST media `DELETE` without `force` answers `400`; WordPress answers `501` | Unscheduled; a small fix. The M25 plan leaves it out (its Open question 11) |
| Term-side post meta (`termmeta`) | M30 |
| WordPress hooks and the object cache | M36 (hooks), M34 (cache, transients) |
| Comment Trash view | M37 |
| Per-type trash opt-out | Unscheduled |
| ~~`?m=` hour, minute, second forms~~ | Closed by M27 PR 2 |
| `?m=` off the home route | Unscheduled (the time forms closed by M27 PR 2); M27 leaves it out by default (its Open question 4). It needs a date filter in the category, tag and author services |
| Post types and taxonomies only in the database are not exposed | Unscheduled; by design of the registry |
| ~~`%category%` and `%author%` permalink tokens (and `%hour%`, `%minute%`, `%second%`)~~ | Closed by M27 PR 1 |
| ~~Changing `permalink_structure` needs a restart~~ | Closed by M27 PR 3 |
| ~~`/wp/v2/types` and `/wp/v2/taxonomies`~~ | Closed by M24 PR 1 |
| ~~`/wp/v2/settings`~~ | Closed by M24 PR 2 |
| ~~`/wp/v2/search` and `OPTIONS` on the new routes~~ | Closed by M24 PR 3 |
| Custom post type date archives and feeds | M28 (feeds); date archives unscheduled |

## Suggested order

1. M24 and M25 first. They reuse existing logic and unblock off-the-shelf REST clients.
2. ✅ Done: M26 early, because it may close a privacy defect (`post_password`). Run its first task before anything else on this list.
3. M27, M28, M29, then M30 and M31.
4. M32 and M33. Then M34 to M39 in any order that suits demand.
5. M40 only after decision 3.

## Documentation to keep in step

- Root `README.md`: updated in the same change as this file.
- `docs/compatibility.md`: historical sentences that say media and user `DELETE` "still return `501`" are marked as closed by M11.
- `docs/user-guide.md`: still states that it describes M1–M10 and lists "Term hierarchy is read-only" and "Only `category` and `post_tag` taxonomies" under Known gaps. Both are stale (M13, M12, M17). It was outside this change; refresh it as a separate documentation task.
- A single parity matrix of every WordPress REST route and core feature with status would make the gaps visible without reading code. The route half is written as [`docs/rest-parity.md`](../../docs/rest-parity.md) (M24 PR 3). A matrix of non-REST features is still open.

# M24 — REST site and editor-boot endpoints: Design
## Overview
Three pull requests, each a working increment, no schema change and no migration in any of them:
- **PR 1 — site descriptors.** A shared request-plumbing helper (`context`, `_fields`, auth status), then `types`, `taxonomies` and `statuses` as read-only views over fixed tables and `internal/registry`, the index entries, and `?context` on `GET /users/me`. Files only under `internal/web` plus one small addition to `internal/content`.
- **PR 2 — settings.** `GET` and `POST`/`PUT`/`PATCH /settings` over `domain.OptionRepository` and `domain.OptionWriter` (both exist), with a per-setting type, validation and sanitize table in `internal/content`.
- **PR 3 — search and OPTIONS.** One new read port `domain.PostSearcher` (implemented by `wprepo.PostRepo`, contract-tested on SQLite, MySQL, PostgreSQL), the `GET /search` handler for posts, terms and post formats, `OPTIONS` for the new routes, and the docs.
PR 2 and PR 3 depend only on the helper from PR 1 (they `import` nothing from each other). Merge order is 1, 2, 3. PR 3 could ship before PR 2; PR 2 cannot ship before PR 1.
### Grounding against grimoire at `main` `e358142`
Each line below was read from the code, not recalled.
- **Routing.** `registerREST` (`internal/web/rest_router.go`) mounts `/wp-json`, applies `ApplicationPasswordAuth` then `SessionMiddleware`, and mounts `/wp/v2` with `restPreDispatch` and a `NotFound`/`MethodNotAllowed` pair that answer `404`/`405 rest_no_route`. Each resource group is one `registerREST…(nr)` call. `restRoutes` and `restRouteIndex` build the `routes` map that `handleRESTIndex` and `handleRESTNamespaceIndex` print.
- **Reserved bases.** `reservedRESTBases` (`internal/registry/reserved.go`) already contains `types`, `taxonomies`, `statuses`, `settings`, `search`, so no registered type or taxonomy can shadow the new routes. No registry change is needed for that.
- **Registry content.** `registry.PostType` holds `Name`, `Slug`, `ArchiveSlug`, `RESTBase`, `Public`, `WithFront`, `Hierarchical`, `CapabilityType`, `Taxonomies`. `registry.Taxonomy` holds `Name`, `Slug`, `RESTBase`, `Public`, `WithFront`, `Hierarchical`, `ObjectTypes`. `PostType.Heading()` turns `shop_order` into `Shop order`. Built-ins are not in the registry (`reservedPostTypes`, `reservedTaxonomies` forbid reusing their names). Accessors: `Registry.PostTypes`, `Taxonomies`, `PostType`, `Taxonomy`, `TaxonomyRESTBase`. A nil `*Registry` is safe (`restRouteIndex` relies on it).
- **Capabilities.** `auth.Principal.Can`, `auth.CapabilitySuffix(capabilityType)` (`"post"` becomes `"posts"`), `auth.CanManageOptions`. `edit_posts`, `edit_pages` and `manage_options` are in `internal/auth/roles.go`. Registered types use `edit_` plus the suffix (`canReadUnpublished` in `rest_posts.go` is the existing example).
- **Auth in handlers.** `PrincipalFrom(ctx)` returns `(auth.Principal, bool)`; the bool is false for anonymous. Session writes check CSRF with `requireSessionCSRFREST` unless `isAppPasswordAuth(ctx)`; `handleRESTUserUpdate` shows the pattern.
- **Envelope helpers.** `writeRESTError`, `writeRESTJSON`, `writeRESTResponse` (fires `rest.response`), `setRESTPaginationHeaders`, `parseRESTPaging`, `restOrder`, `restAbs`, `requestBaseURL`, `newRESTLinks` with `add` and `addEmbeddable`, `withEnvelope`, `embedRequested`. **None reads `context` or `_fields`.** There is no `Link` header helper.
- **Users.** `handleRESTUserMe` always maps with `content.RESTContextEdit`; `mapRESTUser` takes a context argument already, so honoring `?context=view` is a one-line branch. `restUserContext` is the per-record rule for other users.
- **Options.** `domain.OptionRepository.Get` (absent is `domain.ErrNotFound`), `domain.OptionWriter.Set` (upsert, new rows `autoload = 'yes'`) and `Delete` (`ErrNotFound` when absent), implemented by `wprepo.OptionRepo` (`internal/storage/wprepo/repo.go`, `writers.go`). `content.OptionService.Get` and `GetErr` map absence to `""`. `content.OptionWriteService.Set` and `Delete` check `manage_options` and return `content.ErrForbidden`. `storage.Set` carries both ports as `Options` and `OptionWriter`.
- **Post search today.** `AdminPostFilter.Search` plus `applyAdminSearch` (`internal/storage/wprepo/adminreads.go`): one case-insensitive substring over `post_title` and `post_content`, no escaping of `%` and `_`, no excerpt, no `post_password` filter. `PostRepo.ListForAdmin` and `CountForAdmin` default to types `post` and `page`. The REST collection handler (`handleRESTPostsCollection`) passes `q.Get("search")` straight to it.
- **Terms today.** `handleRESTTermsCollection` lists a whole taxonomy with `TermWriteService.ListByTaxonomy`, no paging, no `X-WP-Total`, no `search`. `restTermLink`, `restTermGraph` and `termToREST` build links and the per-request category graph. `domain.TermReader` offers `ListByTaxonomy` and `TermsByIDs` only.
- **Links.** `RESTMapper.postLink` (unexported) calls `routing.Structure.Canonical` and, for a page, the ancestry walk; `RESTMapper.CustomPost` builds a registered type's link from `CustomPostPath` with a `/?p={id}&post_type={name}` fallback. `restTermLink` covers terms.
- **Hooks.** `rest.pre_dispatch` is fired by `restPreDispatch`, mounted only on the `/wp/v2` group (the bare `/wp-json/` index does not fire it). `rest.response` is applied by `writeRESTResponse` only. `TestRESTResponseFilterFiresOnIndexAndAppPasswordRoutes` (`rest_response_filter_test.go`) is the regression for "every success body is filtered".
- **Tests.** `newRESTRouter`, `newRESTRouterWithPermalinks`, `fakeSessions`, `authed`, `decodeRESTErrCode` (`internal/web/rest_router_test.go`, `adminroutes_test.go`, `auth_test.go`), `TestRESTIndex`, `TestRESTNamespaceIndex`. Contract harness: `storagetest.NewReposWithPrefixFunc`, `RunThemeModCleanerContract` and siblings, registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go`. Real-database census: `test/e2e/m22_trash_realdb_test.go`, env `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX` (`realWPEnvDSN`).
- **Assembly.** `buildHandler` (`cmd/grimoire/assembly.go`) chains `.WithREST(...)`, `.WithPostTrash(...)`, `.WithApplicationPasswords(...)`. Assembly tests (`cmd/grimoire/assembly_*_test.go`) drive `buildHandler` to prove wiring.
## Architecture
```mermaid
flowchart TD
    subgraph "PR 1: descriptors"
        REG[internal/registry] --> TYPES[rest_types.go types + taxonomies]
        TBL[built-in tables rest_tables.go] --> TYPES
        TBL --> STAT[rest_statuses.go]
        SCH[rest_schema.go schema tables] --> TYPES
        SCH --> STAT
        CTX[rest_context.go context, _fields, auth status] --> TYPES
        CTX --> STAT
    end
    subgraph "PR 2: settings"
        SET[content.SettingsService] --> OPTR[domain.OptionRepository]
        SET --> OPTW[domain.OptionWriter]
        SETH[rest_settings.go] --> SET
        CTX --> SETH
    end
    subgraph "PR 3: search and OPTIONS"
        SRCH[content.SearchService] --> PS[domain.PostSearcher]
        SRCH --> TR[domain.TermReader]
        PS --> WPR[wprepo.PostRepo SearchPublished]
        SRCHH[rest_search.go] --> SRCH
        SCH --> OPT[rest_options.go OPTIONS]
        SRCHH --> LNK[RESTMapper link helpers]
    end
    CTX --> SRCHH
```
One request, one path: chi route, `restPreDispatch` (fires `rest.pre_dispatch`), handler, `parseRESTContext`, capability check, build the full property map, `filterRESTContext`, `filterRESTFields`, `writeRESTResponse` (fires `rest.response`).
## Components and Interfaces
### PR 1 — shared plumbing, `internal/web/rest_context.go` (new)
```go
// restCtx is the REST "context" query parameter.
type restCtx string
const (
    restCtxView  restCtx = "view"
    restCtxEmbed restCtx = "embed"
    restCtxEdit  restCtx = "edit"
)
// parseRESTContext reads ?context=. Absent means view. A value outside allowed
// writes 400 rest_invalid_param ("Invalid parameter(s): context") and returns ok=false.
func parseRESTContext(w http.ResponseWriter, r *http.Request, allowed ...restCtx) (restCtx, bool)
// restAuthStatus is 401 for an anonymous request and 403 when a principal is present.
func restAuthStatus(r *http.Request) int
// writeRESTDenied writes an error with restAuthStatus.
func writeRESTDenied(w http.ResponseWriter, r *http.Request, code, msg string)
// filterRESTFields applies ?_fields= to a built object (top-level keys, one dotted level).
func filterRESTFields(r *http.Request, obj map[string]any) map[string]any
```
`restAuthStatus` is new because every existing handler hard-codes `401 rest_not_logged_in` or `403 rest_forbidden`; the new routes need WordPress's single rule (`rest_authorization_required_code()`). Existing handlers are not touched.
`_fields` semantics follow `rest_filter_response_fields`: a comma-separated list; a name with a dot keeps only that key of an object property; `_links` and `_embedded` survive only when listed; with no `_fields`, nothing is filtered.
### PR 1 — schema tables, `internal/web/rest_schema.go` (new)
```go
type restProp struct {
    Name        string
    Type        any      // "string" | "boolean" | "integer" | "object" | "array" | []string{"string","boolean"}
    Description string
    Contexts    []restCtx
    ReadOnly    bool
    Enum        []string // optional
    Format      string   // optional ("uri", "email")
}
type restSchemaDef struct {
    Title string
    Props []restProp
}
// filterRESTContext keeps only the properties whose Contexts include ctx.
func filterRESTContext(def restSchemaDef, ctx restCtx, obj map[string]any) map[string]any
```
One table per resource (`schemaType`, `schemaTaxonomy`, `schemaStatus`, `schemaSettings`, `schemaSearchResult`). Responses are filtered by it in PR 1 and PR 2; PR 3 prints the same tables in `OPTIONS`. Descriptions are WordPress's English strings, copied from the controllers named in Requirements "Evidence".
### PR 1 — built-in tables, `internal/web/rest_tables.go` (new)
These are the WordPress 6.x values for the core types, taxonomies and statuses. They are data, not logic, and change only when WordPress changes core.
**Post types** (`restBuiltinTypes`):
| name | `name` | `rest_base` | `hierarchical` | `has_archive` | `icon` | `taxonomies` | `supports` | edit cap | `viewable` | `show_ui` | `show_in_nav_menus` |
|---|---|---|---|---|---|---|---|---|---|---|---|
| `post` | Posts | `posts` | false | false | `dashicons-admin-post` | `category`, `post_tag` | `title`, `editor`, `author`, `thumbnail`, `excerpt`, `trackbacks`, `custom-fields`, `comments`, `revisions`, `post-formats` | `edit_posts` | true | true | true |
| `page` | Pages | `pages` | true | false | `dashicons-admin-page` | none | `title`, `editor`, `author`, `thumbnail`, `page-attributes`, `custom-fields`, `comments`, `revisions` | `edit_pages` | true | true | true |
| `attachment` | Media | `media` | false | false | `dashicons-admin-media` | none | `title`, `author`, `comments` | `edit_posts` | true | true | false |
`description` is `""`. `rest_namespace` is `wp/v2`. `supports` prints as an object of `name: true`. The capability map for edit context (`capabilities`) lists WordPress's `cap` object for the type: `edit_post`, `read_post`, `delete_post`, `edit_posts`, `edit_others_posts`, `delete_posts`, `publish_posts`, `read_private_posts`, `read`, `delete_private_posts`, `delete_published_posts`, `delete_others_posts`, `edit_private_posts`, `edit_published_posts`, `create_posts`, each as the capability string (`edit_pages` family for `page`; `create_posts` is `upload_files` for `attachment`). `labels` carries the WordPress default label set for the type; the exact strings are captured in task 2.1b (they are English text, not logic). The order of `post`, `page`, `attachment` is the registration order of `create_initial_post_types`.
**Taxonomies** (`restBuiltinTaxonomies`):
| name | `name` | `rest_base` | `hierarchical` | `types` | `show_cloud` | `description` |
|---|---|---|---|---|---|---|
| `category` | Categories | `categories` | true | `post` + registered types naming it | false | `""` |
| `post_tag` | Tags | `tags` | false | `post` + registered types naming it | true | `""` |
`visibility` for both: `public` true, `publicly_queryable` true, `show_admin_column` true, `show_in_nav_menus` true, `show_in_quick_edit` true, `show_ui` true. `capabilities`: `manage_terms` `manage_categories`, `edit_terms` `manage_categories`, `delete_terms` `manage_categories`, `assign_terms` `edit_posts`.
**Statuses** (`restStatuses`), derived by hand from `register_post_status` defaults (`public`, `private`, `protected`, `internal` all false unless set; `publicly_queryable` defaults to `public`; `show_in_admin_all_list` defaults to `!internal`; `date_floating` defaults to false):
| slug | `name` | `public` | `private` | `protected` | `queryable` | `show_in_list` | `date_floating` |
|---|---|---|---|---|---|---|---|
| `publish` | Published | true | false | false | true | true | false |
| `future` | Scheduled | false | false | true | false | true | false |
| `draft` | Draft | false | false | true | false | true | true |
| `pending` | Pending | false | false | true | false | true | true |
| `private` | Private | false | true | false | false | true | false |
| `trash` | Trash | false | false | false | false | false | false |
`trash` is `internal` in WordPress; the REST controller appends it by hand, which `restStatuses` mirrors by listing it last.
### PR 1 — derived values for registered types and taxonomies
The registry carries no label, description, icon or `supports`. M24 derives them and writes no config:
| Field | Registered post type | Registered taxonomy |
|---|---|---|
| `name` | `PostType.Heading()` | `Name` with `-` and `_` replaced by spaces, first rune upper-cased (same rule, a small `taxonomyHeading` beside the handler; `registry.Taxonomy` has no `Heading`) |
| `slug` | `Name` | `Name` |
| `description` | `""` | `""` |
| `icon` | `null` | not present |
| `has_archive` | the effective archive slug string, or `false` when `HasArchive()` is false | not present |
| `hierarchical` | `Hierarchical` | `Hierarchical` |
| `supports` | `title`, `editor`, `author`, `excerpt`, `comments`, `revisions`; plus `page-attributes` when `Hierarchical` | not present |
| `visibility` | `show_ui` true, `show_in_nav_menus` = `Public` | `public` = `Public`, `publicly_queryable` = `Public`, `show_ui` true, `show_in_nav_menus` = `Public`, `show_admin_column` false, `show_in_quick_edit` true |
| `viewable` | `Public` | not present |
| `capabilities` | WordPress cap object built from `CapabilityType` (`edit_post` becomes `edit_` + type; the plural family uses `auth.CapabilitySuffix`) | `manage_terms`, `edit_terms`, `delete_terms` `manage_categories`; `assign_terms` `edit_posts` |
| `labels` | the default label set with `name` and `singular_name` from `Heading()` | same |
| `show_cloud` | not present | `false` |
`has_archive` as a string where WordPress would send `true` is allowed by the schema (`string or boolean`); the registry keeps only the resolved slug (`ArchiveSlug`), so `true` and a slug equal to the type slug are indistinguishable. `supports` is a best statement of what the existing write handlers accept for registered types (title, content, excerpt, comment status, parent, revisions via M18), not a stored fact; Open question 1 asks whether config should declare it.
### PR 1 — handlers, `rest_types.go`, `rest_statuses.go` (new)
```go
func (s *Server) registerRESTSite(r chi.Router) {
    r.Method(http.MethodGet, "/types", s.handleRESTTypes())
    r.Method(http.MethodGet, "/types/{type}", s.handleRESTType())
    r.Method(http.MethodGet, "/taxonomies", s.handleRESTTaxonomies())
    r.Method(http.MethodGet, "/taxonomies/{taxonomy}", s.handleRESTTaxonomy())
    r.Method(http.MethodGet, "/statuses", s.handleRESTStatuses())
    r.Method(http.MethodGet, "/statuses/{status}", s.handleRESTStatus())
}
```
`registerRESTSite` is called from `registerREST` next to `registerRESTCustomTerms`. The routes need `s.restMapper != nil` only because `registerREST` returns early without it; they use no other dependency except `s.registry` (nil-safe).
Handler outline (types; the other two follow it):
1. `ctx, ok := parseRESTContext(w, r, restCtxView, restCtxEmbed, restCtxEdit)`.
2. Build the ordered list: built-ins, then `s.registry.PostTypes()`.
3. For `edit`: drop types the caller cannot edit (`principal.Can(editCap)`); with none left, `writeRESTDenied(w, r, "rest_cannot_view", "Sorry, you are not allowed to edit posts in this post type.")`.
4. For each type build a `map[string]any` with every property, run `filterRESTContext`, `filterRESTFields`, attach `_links` built with `newRESTLinks` (`collection`, `wp:items`) through `withEnvelope`.
5. Respond with an object keyed by name using `writeRESTResponse` (200). The collection is `map[string]any`, but key order is not preserved by `encoding/json` for maps (keys sort alphabetically). WordPress order is registration order. Use a small ordered type, `restOrderedMap` (`[]string` keys plus `map[string]any`, with `MarshalJSON`), so clients that rely on order see `post` first. `rest.response` filters receive the `restOrderedMap` value; Requirement 1.7 names this type.
Edge cases: an empty taxonomies result is `restOrderedMap{}` marshaling as `{}`; `?type=` on `/taxonomies` filters by membership in `Taxonomy.ObjectTypes` for registered ones and by the built-in table for `category` and `post_tag`.
`handleRESTStatus` returns `rest_status_invalid` (404) for unknown slugs and for `auto-draft`/`inherit`, which are simply absent from the table. `canReadStatus(r, status)` is `status.Public || canEditAnyType(r)`. `canEditAnyType(r)` checks `edit_posts`, `edit_pages` and `edit_`+suffix for every registered type.
### PR 1 — `GET /users/me` with `context`
`handleRESTUserMe` gains a context branch before mapping. Implementation: read `context`; `view` maps with `content.RESTContextView`; `edit` or absent maps with `content.RESTContextEdit`; `embed` maps as view (users have no embed shape, matching the rest of the codebase); any other value answers `400 rest_invalid_param`. A small `parseRESTUserMeContext` keeps the exception local, so `parseRESTContext`'s default stays `view` for everything else. `TestRESTUserMeAuthenticated` stays green unchanged.
### PR 1 — index
`restRoutes` gains the descriptor routes (methods `GET`, plus `OPTIONS` in PR 3). `restRouteIndex` is where the settings and search routes are added in PRs 2 and 3, only when their service is wired, because it already adds write methods only when a write service exists. `TestRESTIndex` gains assertions for the new keys.
### PR 2 — `internal/content/settings.go` (new)
```go
type settingDef struct {
    Name     string // REST name
    Option   string // options.option_name
    Type     string // "string" | "integer" | "boolean"
    Default  any    // nil when WordPress has none
    Enum     []string
    Format   string // "uri" | "email" | ""
    Sanitize func(in any, stored string) (value any, keep bool)
}
var settingDefs = []settingDef{ /* the 20 rows below, in handbook order */ }
type SettingsService struct {
    opts domain.OptionRepository
    w    domain.OptionWriter
}
func NewSettingsService(r domain.OptionRepository, w domain.OptionWriter) *SettingsService
// Get returns every allow-list setting. ErrForbidden without manage_options.
func (s *SettingsService) Get(ctx context.Context, actor auth.Principal) (map[string]any, error)
// Update validates every supplied key, then writes. It returns the full
// settings object re-read from storage.
func (s *SettingsService) Update(ctx context.Context, actor auth.Principal, patch map[string]json.RawMessage) (map[string]any, error)
// InvalidSettingsError lists the keys that failed schema validation (400).
type InvalidSettingsError struct{ Params []string }
// ErrInvalidStoredValue is returned when a null write meets a stored value that fails its schema (500).
var ErrInvalidStoredValue = errors.New("content: invalid stored setting value")
```
`Update` order: authorize; decode every supplied allow-list key and validate type, format and enum, collecting failing names (all of them, in handbook order); if any failed, return `InvalidSettingsError` with nothing written; then, per key in handbook order, `null` runs the stored-value check and `Delete` (`ErrNotFound` is success), any other value is sanitized and, unless `keep`, written with `Set`. The write loop is not a transaction: `OptionWriter` has no batch method and WordPress's `update_option` loop is not atomic either. A storage error mid-loop returns `500 rest_setting_update_failed` and leaves earlier keys written (Risks).
**Settings table** (handbook order; type is the REST type; "stored form" is what `Set` writes):
| REST name | Option | Type | Default | Validation | Sanitize rule (`sanitize_option` port) | Stored form |
|---|---|---|---|---|---|---|
| `title` | `blogname` | string | none | string | invalid UTF-8: keep stored; else HTML-escape as `esc_html` (`& < > " '` to `&amp; &lt; &gt; &quot; &#039;`, existing valid entities not double-encoded) | the escaped string |
| `description` | `blogdescription` | string | none | string | same as `title` | the escaped string |
| `url` | `siteurl` | string, `uri` | none | string; non-empty after URL cleaning | must contain `http://` or `https://` (case-insensitive), else keep stored; then `esc_url_raw` cleaning (remove characters outside WordPress's allowed URL set, strip `%0d`/`%0a`-style control encodings, scheme must be `http`, `https`, `ftp` or `ftps`) | the cleaned URL |
| `email` | `admin_email` | string, `email` | none | string; matches `is_email` | clean as `sanitize_email`; if not a valid address, keep stored | the cleaned address |
| `timezone` | `timezone_string` | string | none | string | empty, or a name `time.LoadLocation` accepts (case-sensitive, not `Local`); else keep stored | as given |
| `date_format` | `date_format` | string | none | string | strip tags, then drop any remaining markup (`strip_tags` and `wp_kses_data` with no allowed elements) | the stripped string |
| `time_format` | `time_format` | string | none | string | same as `date_format` | the stripped string |
| `start_of_week` | `start_of_week` | integer | none | integer (numeric string and `5.0` accepted, `5.5` rejected) | `absint` | decimal string |
| `language` | `WPLANG` | string | `en_US` | string | the value must be empty or an installed language; grimoire installs none (M39), so any non-empty value keeps the stored value | as given |
| `use_smilies` | `use_smilies` | boolean | `true` | `true`, `false`, `"true"`, `"false"`, `0`, `1`, `"0"`, `"1"` | none | `"1"` for true, `""` for false |
| `default_category` | `default_category` | integer | none | integer | `absint` | decimal string |
| `default_post_format` | `default_post_format` | string | none | string | none | as given |
| `posts_per_page` | `posts_per_page` | integer | `10` | integer | `(int)`; `0` becomes `1`; below `-1` becomes its absolute value | decimal string |
| `show_on_front` | `show_on_front` | string | none | string | anything but `page` becomes `posts` | `page` or `posts` |
| `page_on_front` | `page_on_front` | integer | none | integer | `absint` | decimal string |
| `page_for_posts` | `page_for_posts` | integer | none | integer | `absint` | decimal string |
| `default_ping_status` | `default_ping_status` | string, enum `open`,`closed` | none | enum | `""` or `"0"` becomes `closed` (cannot occur after the enum check) | as given |
| `default_comment_status` | `default_comment_status` | string, enum `open`,`closed` | none | enum | same | as given |
| `site_logo` | `site_logo` | integer | none | integer | none | decimal string |
| `site_icon` | `site_icon` | integer | none | integer | `absint` | decimal string |
**Reading** each option: `Get` on the option; absent means the default (or `null`); a stored string is coerced by type: integer `(int)` of a numeric string (non-numeric yields `null`), boolean `false` for `""`, `"0"` and `"false"` and `true` otherwise, string as stored. A coercion that fails validation yields `null` (`prepare_value`). Values are read one option at a time; 20 point reads per `GET`, which is cheap on a primary-key-indexed `option_name` lookup (the column has a unique index in the WordPress schema).
**Why a Go port of the sanitize rules, not a shared function.** WordPress runs `sanitize_option` inside `update_option`, which grimoire's option writer does not. The REST route is the only grimoire path that writes these 20 options, so the rules live next to the table in `internal/content/settings.go` and `settingsanitize.go` (pure functions, property-tested). If M38's settings screens write the same options later, they call `SettingsService.Update` rather than duplicating the rules.
**Time zone data.** `time.LoadLocation` needs zoneinfo on the host. The binary does not import `time/tzdata` today. PR 2 adds `import _ "time/tzdata"` in `internal/content/settingsanitize.go` (stdlib, about 450 KB), so validation does not depend on the container image. This is the one build-size change in M24 and is recorded in the PR description. (A decision, not a new dependency.)
### PR 2 — `rest_settings.go` (new)
```go
func (s *Server) registerRESTSettings(r chi.Router) {
    if s.restSettings == nil { return }
    r.Method(http.MethodGet, "/settings", s.handleRESTSettingsGet())
    for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
        r.Method(m, "/settings", s.handleRESTSettingsUpdate())
    }
}
func (s *Server) WithRESTSettings(svc *content.SettingsService) *Server
```
`handleRESTSettingsGet`: `PrincipalFrom`; none means `writeRESTDenied(... "rest_forbidden" ...)` (401); service `ErrForbidden` means 403 `rest_forbidden`; otherwise `writeRESTResponse(w, r, 200, map[string]any)`. `handleRESTSettingsUpdate`: CSRF gate as `handleRESTUserUpdate` (skip for `isAppPasswordAuth`; `requireSessionCSRFREST` when a session is on the context), then `json.NewDecoder(r.Body).Decode(&patch)` into `map[string]json.RawMessage` (a malformed body is `400 rest_invalid_param`), then `svc.Update`. Error mapping: `ErrForbidden` is `rest_forbidden` with the auth status; `*InvalidSettingsError` is `400 rest_invalid_param`; `ErrInvalidStoredValue` is `500 rest_invalid_stored_value`; anything else is `500 rest_setting_update_failed`. A `GET` and a write share `Update`'s final re-read, so a write response equals the next `GET`.
`WithRESTSettings` is a chained setter in `router.go` style (`restSettings *content.SettingsService` field on `Server`). `buildHandler` passes `content.NewSettingsService(repos.Options, repos.OptionWriter)`.
### PR 3 — `domain.PostSearcher` and `wprepo` implementation
```go
// SearchTerm is one parsed search word or phrase.
type SearchTerm struct {
    Text    string
    Exclude bool // WordPress "-word"
}
// PostSearchFilter selects published rows by keyword. Types must be non-empty.
type PostSearchFilter struct {
    Types            []string
    Terms            []SearchTerm
    Sentence         string // the whole query, for relevance ordering; "" disables it
    QueryTermCount   int    // number of raw tokens, for relevance ordering
    Include, Exclude []int64
    ExcludeProtected bool // post_password = '' only
    Limit, Offset    int
}
type PostSearcher interface {
    SearchPublished(ctx context.Context, f PostSearchFilter) ([]Post, error)
    CountSearchPublished(ctx context.Context, f PostSearchFilter) (int, error)
}
```
`wprepo.PostRepo` (new file `internal/storage/wprepo/search.go`) builds one `bun` query on `{prefix}posts`: `post_type IN (?)`, `post_status = 'publish'`, `ExcludeProtected` adds `post_password = ''`, `Include` and `Exclude` add `ID IN (?)` and `ID NOT IN (?)`, and for each `SearchTerm` a clause. A positive term: `(LOWER(post_title) LIKE ? ESCAPE '!' OR LOWER(post_excerpt) LIKE ? ESCAPE '!' OR LOWER(post_content) LIKE ? ESCAPE '!')`; an excluded term: the same columns joined by `AND` with `NOT LIKE`. The pattern is `%` + the lower-cased text with `!`, `%` and `_` prefixed by `!` + `%`. `!` is the escape character because `\` needs different quoting in MySQL string literals than in SQLite and PostgreSQL, and `ESCAPE '!'` is the same text on all three. Terms are joined by `AND`.
Ordering when `Sentence` is set follows `parse_search_order`: with `QueryTermCount > 1`, `CASE WHEN LOWER(post_title) LIKE sentence THEN 1 WHEN <all words in title> THEN 2 WHEN <any word in title> THEN 3 WHEN LOWER(post_excerpt) LIKE sentence THEN 4 WHEN LOWER(post_content) LIKE sentence THEN 5 ELSE 6 END` (the sentence arms are dropped when the query has a `-` exclusion at a word start; the "all/any word" arms only when fewer than 7 positive terms, and the "any" arm only for 2 or more), then `post_date DESC, ID DESC`. With one token, `CASE WHEN LOWER(post_title) LIKE term THEN 0 ELSE 1 END`, so title matches first (WordPress's `title LIKE term DESC`). Order-by expressions use bound parameters. `CountSearchPublished` runs the same `WHERE` without ordering or paging.
`storage.Set` gains `PostSearch domain.PostSearcher`, assigned from the same `PostRepo` in `internal/storage/factory.go` that sets `AdminPosts`.
### PR 3 — `internal/content/search.go` (new)
```go
type SearchService struct {
    posts domain.PostSearcher
    terms domain.TermReader
    reg   *registry.Registry
}
func NewSearchService(p domain.PostSearcher, t domain.TermReader, r *registry.Registry) *SearchService
// ParseSearchTerms ports WP_Query::parse_search/parse_search_terms.
func ParseSearchTerms(q string) (terms []domain.SearchTerm, rawCount int)
func (s *SearchService) PostSubtypes() []string      // post, page, public registered types
func (s *SearchService) TermSubtypes() []string      // category, post_tag, public registered taxonomies
func (s *SearchService) SearchPosts(ctx context.Context, in PostSearchInput) ([]domain.Post, int, error)
func (s *SearchService) SearchTerms(ctx context.Context, in TermSearchInput) ([]domain.Term, int, error)
```
`ParseSearchTerms` is exported so M26's front-end `/?s=` calls it and `PostSearcher`; building it once here is the decision recorded in the outline (M26 reuses; M26's plan is not edited by this milestone).
**Search terms (port of `parse_search`).** 1. Remove `\r` and `\n`. 2. Tokenize like the regex `".*?("|$)|((?<=[\t ",+])|^)[^\t ",+]+`: a double-quoted run (to the next `"` or end of string), or a run of characters other than tab, space, `"`, `,`, `+` that starts at the beginning or right after one of those characters. Go's RE2 has no lookbehind, so this is a small hand scanner. 3. For each token: if it matches `^".+"$` trim only `"` and `'`, else trim `"`, `'` and spaces; drop it when empty, when it is one ASCII letter or `-`, or when its lower case is in the stopword list `about, an, are, as, at, be, by, com, for, from, how, in, is, it, of, on, or, that, the, this, to, was, what, when, where, who, will, with, www` (WordPress's English default; the locale filter is not ported). 4. If no terms remain, or more than 9 remain, use the whole cleaned query as one term. 5. A term that starts with `-` is an exclusion; the `-` is removed. `rawCount` is the token count before step 3 (WordPress's `search_terms_count`), which relevance ordering needs.
`SearchPosts` resolves subtypes (`any` expands to `PostSubtypes()`), sets `ExcludeProtected` from "no principal", and calls the port. `SearchTerms` calls `terms.ListByTaxonomy` for each subtype, keeps terms whose name or slug contains the lower-cased text (literal), applies `include` and `exclude`, sorts by name then id, and returns the requested page plus the total. It loads every term of the chosen taxonomies on each call. That is acceptable at the term counts of a typical site (a few thousand) and avoids a storage port; the Risks section records the limit.
### PR 3 — `rest_search.go` (new)
```go
func (s *Server) registerRESTSearch(r chi.Router) {
    if s.restSearch == nil { return }
    r.Method(http.MethodGet, "/search", s.handleRESTSearch())
}
func (s *Server) WithRESTSearch(svc *content.SearchService) *Server
```
`handleRESTSearch` flow: `parseRESTContext(view, embed)`; `type` (default `post`; `term`, `post-format`; else `400 rest_invalid_param`); `subtype` (comma-separated or repeated; `any` wins; unknown `400 rest_invalid_param`); `include` and `exclude` (integer lists; a non-integer item is `400 rest_invalid_param`); `parseRESTPaging`; branch by type; compute `totalPages`; reject `page > totalPages && total > 0` with `400 rest_search_invalid_page_number`; map each row to `map[string]any{id, title, url, type, subtype}` (term rows: `type` is the taxonomy name, no `subtype`) with `_links`; `setRESTPaginationHeaders` and a new `setRESTLinkHeaders(w, r, page, totalPages)`; `filterRESTFields`; `writeRESTResponse` with `[]any`.
URL building. Posts and pages call a new exported `RESTMapper.PostLink(ctx, p) string` (a one-line wrapper over `postLink`, which already handles page ancestry). Registered types call a new exported `RESTMapper.CustomPostLink(pt registry.PostType, p domain.Post, ancestry []string) string`, factored out of `CustomPost` (same code, the `/?p={id}&post_type={name}` fallback included), and `CustomPost` calls it so there is one construction site. Ancestry for a hierarchical registered type comes from `s.restHierarchy(r, typ)`, loaded once per distinct type per request. Terms call `s.restTermLink` with the category graph from `s.restTermGraph`, loaded once. Every URL goes through `restAbs`.
`_links.self` is `restAbs("/wp-json/wp/v2" + s.restPostRoute(typ) + "/" + id)` for posts and `/categories/{id}`, `/tags/{id}`, `/{rest_base}/{id}` for terms, added with `addEmbeddable`. `about` points at `/wp-json/wp/v2/types/{type}` or `/wp-json/wp/v2/taxonomies/{taxonomy}`.
Title: `p.Title`, the same value `restCommon` puts in `title.rendered` today (`internal/content/rest.go`), so a search result's `title` equals the post item's rendered title. No `Protected:` or `Private:` prefix is added anywhere in grimoire's REST output, which is what WordPress's `protected_title_format` override achieves for search. WordPress also runs `get_the_title` filters (`wptexturize`); grimoire does not on the posts routes either, so search stays consistent with them.
### PR 3 — `OPTIONS`, `rest_options.go` (new)
```go
type restOptionsRoute struct {
    Methods []string
    Args    map[string]restArg // query parameters, per method group
    Schema  *restSchemaDef
}
func (s *Server) restOptionsHandler(rt restOptionsRoute) http.HandlerFunc
```
Registered with `r.Method(http.MethodOptions, path, ...)` for each of the eight route patterns, only when the matching `GET` route is registered. The handler sets `Allow` and writes `{namespace: "wp/v2", methods, endpoints:[{methods, args}], schema}` through `writeRESTResponse`. `schema` is printed from the same `restSchemaDef` the response filter uses, as `{"$schema":"http://json-schema.org/draft-04/schema#","title":...,"type":"object","properties":{...}}`. Because chi routes `OPTIONS` to a registered handler before `MethodNotAllowed`, no other route changes. Anonymous access is allowed.
### Extension hooks
- `rest.pre_dispatch` (`RESTRequestContext{Method, Path, Principal}`) fires for every new route through the `/wp/v2` group middleware. `OPTIONS` requests fire it too. It is an action: an extension cannot short-circuit a route, as for every existing route.
- `rest.response` receives each success body: the `restOrderedMap` collection (types, taxonomies, statuses), `map[string]any` (single type/taxonomy/status and settings), `[]any` (search results). An extension that rewrites a type's `supports` or hides a setting sees and returns one of those. Error bodies are not filtered (existing behavior, unchanged).
- WordPress filters that have no grimoire counterpart and are not ported: `rest_prepare_post_type`, `rest_prepare_taxonomy`, `rest_prepare_status`, `rest_pre_get_setting`, `rest_pre_update_setting`, `rest_post_search_query`, `rest_term_search_query`, `rest_post_format_search_query`, `rest_post_search_query`, `wp_search_stopwords`, `post_search_columns`. They belong to M36 (hook breadth). `rest.response` is the single seam today.
- `docs/compatibility.md` records the three body types, so an extension author knows what to type-switch.
## Data Models
No table, column, index or migration. Settings use `{prefix}options` rows (`option_name`, `option_value`, `autoload`) as WordPress does; search reads `{prefix}posts` (`ID`, `post_title`, `post_excerpt`, `post_content`, `post_status`, `post_type`, `post_password`, `post_date`) and `{prefix}terms`/`{prefix}term_taxonomy` through `TermReader`. All three vendors already carry those columns (migrations `0001` onward). The `LIKE` scans have no supporting index (Risks).
## Error Handling
| Condition | Status | Code | Notes |
|---|---|---|---|
| Unknown route, or `POST` to `/types` etc. | 404 / 405 | `rest_no_route` | existing handlers in `registerREST` |
| `?context` outside the route's set | 400 | `rest_invalid_param` | `Invalid parameter(s): context` |
| `/types/{type}` unknown | 404 | `rest_type_invalid` | |
| `/types?context=edit` or `/statuses?context=edit` with no edit capability | 401 or 403 | `rest_cannot_view` | `restAuthStatus` |
| `/types/{type}?context=edit`, `/taxonomies/{t}?context=edit` without capability | 401 or 403 | `rest_forbidden_context` | |
| `/taxonomies/{taxonomy}` unknown | 404 | `rest_taxonomy_invalid` | |
| `/taxonomies?context=edit` with no assign capability | 401 or 403 | `rest_cannot_view` | |
| `/statuses/{status}` unknown | 404 | `rest_status_invalid` | |
| `/statuses/{status}` not readable | 401 or 403 | `rest_cannot_read_status` | |
| `/settings` without `manage_options` | 401 or 403 | `rest_forbidden` | |
| `/settings` write with a session and no CSRF token | 403 | `rest_forbidden` | `requireSessionCSRFREST` |
| `/settings` write: schema failure | 400 | `rest_invalid_param` | names the failing keys; nothing written |
| `/settings` write: undecodable body | 400 | `rest_invalid_param` | |
| `/settings` write: `null` over an invalid stored value | 500 | `rest_invalid_stored_value` | nothing written |
| `/settings` write: storage error | 500 | `rest_setting_update_failed` | earlier keys may be written |
| `/search` bad `type`, `subtype`, `context`, `include`, `exclude` | 400 | `rest_invalid_param` | |
| `/search` page beyond the last | 400 | `rest_search_invalid_page_number` | only when total above zero |
| `/search` storage error | 500 | `rest_search_failed` | |
| `/users/me?context=` invalid | 400 | `rest_invalid_param` | |
| A `rest.response` filter returns an error | 500 | `rest_response_filter_failed` | existing |
## Testing Strategy
**Layers.** Unit tests for pure logic; handler tests through `newRESTRouter` (SQLite, seeded); contract tests for the new port on three vendors; golden JSON for the five new response shapes; a read-only real-database check; assembly tests for wiring.
**PR 1 (`internal/web`, no storage).**
- `rest_context_test.go`: `parseRESTContext` (absent, each allowed value, a bad value, a value allowed on one route and not another), `restAuthStatus` (anonymous 401, authenticated 403), `filterRESTFields` (top-level, dotted, unknown name, `_links` rule), `filterRESTContext` against each schema table, and a table test that every property has at least one context.
- `rest_types_test.go`, `rest_taxonomies_test.go`, `rest_statuses_test.go` via `newRESTRouter` with a registry (`content.NewRESTMapper(...).WithRegistry(...)` plus `WithRegistry` on the server, as `rest_custom_posts_test.go` does): anonymous and editor and administrator callers, each context, the order of keys, `{}` for an empty taxonomy result, `?type=`, unknown names, the `edit`-context denial for a subscriber (403) and anonymous (401), `_links`. A registered public type, a registered non-public type, and a hierarchical one.
- `TestRESTUserMeContext`: `view` has no `email`, `edit` and absent do, `bogus` is 400, anonymous stays 401. `TestRESTUserMeAuthenticated` unchanged.
- `TestRESTIndex` and `TestRESTNamespaceIndex` extended to assert the new route keys and methods.
- Extension test: a `rest.response` filter (scoped by a context key, as `registerRESTResponseMarkerFilter` does) observes the three new body types.
- Golden JSON (tasks 2.1b and 3.1b): `internal/web/testdata/wp/types_view.json`, `types_edit.json`, `taxonomies_view.json`, `taxonomies_edit.json`, `statuses_view.json`, `statuses_edit.json`, with `provenance.json` recording the WordPress version, how it was captured and the redactions (site URL replaced by `https://example.test`). A test compares grimoire's output for the same registry to the golden after removing keys the golden marks as site-specific. Capturing needs a maintainer with a WordPress 6.x site; the task is not skipped. If no capture is possible when the PR is reviewed, the PR records that and the tests use the handbook and source tables above only.
- `TestBuiltinGolden` stays green with no `-update` (no golden-exercised route changes).
**PR 2 (`internal/content`, `internal/web`).**
- `settings_test.go`: every row of the Settings table as table-driven cases (valid, schema failure, sanitize rejection keeping the stored value, `null` delete, absent option default, unparsable stored value reading as `null`); `esc_html` equivalence (`'` to `&#039;`, `"` to `&quot;`, `&amp;` not double-encoded); `isEmail` cases; `urlClean` cases.
- Property tests (`testing/quick`, seeded, `MaxCount: 100`; the `internal/sanitize` convention): (P1) for any generated patch, nothing is written when any key fails validation; (P2) the keys written are a subset of the allow-list, whatever extra keys the patch carries; (P3) `Update` then `Get` returns, for every supplied valid key, the sanitized value or the unchanged stored value; (P4) `sanitize` of `posts_per_page` is never `0` and never below `-1`.
- Handler tests: capability matrix (anonymous 401, subscriber 403, editor 403, administrator 200) for `GET` and each of `POST`, `PUT`, `PATCH`; CSRF (session without token 403, Application Password without token 200); `url` write leaves `home` untouched; body `{"foo": 1}` writes nothing and answers 200 with the unchanged object.
- Cross-vendor: no new storage port, so no new contract. The existing `OptionWriter Set upsert and Delete` subtest in `storagetest/contract.go` covers `Set` and `Delete` on all three vendors. `TestBuildHandlerSettings` (`cmd/grimoire/assembly_settings_test.go`) drives `buildHandler` on SQLite like the other assembly tests, `PATCH`es `title` and `posts_per_page`, and reads the `options` rows through SQL.
- Golden JSON (task 9.5): `internal/web/testdata/wp/settings.json`, same provenance rule.
- Real-WordPress storage form: a read-only check in `test/e2e/m24_settings_realdb_test.go`, gated by `GRIMOIRE_TEST_WP_DSN`, that reads the 20 options from the development database and requires `SettingsService.Get` not to error and each value to be either `null` or of the setting's type; it logs the stored form of `use_smilies`, `default_comment_status` and `blogname` so the "stored form" column can be confirmed.
- Wiring test (9.3, 9.4): removing `WithRESTSettings` from `buildHandler` makes `TestBuildHandlerSettings` fail (the route answers `404 rest_no_route`). The task records the removal and the failure.
**PR 3 (`internal/storage`, `internal/content`, `internal/web`).**
- `ParseSearchTerms` unit table (quotes, `-word`, one-letter drops, stopwords, more than nine terms, `+` and `,` separators, empty after trimming) and a property test (P5): the result never contains an empty term or a stopword unless the whole string fell back to a single term.
- `RunPostSearchContract(t, NewReposWithPrefixFunc)` in `internal/storage/storagetest/postsearch_contract.go`, registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go`. Fixture rows: matches in title only, excerpt only, content only; `%` and `_` in the query; `!` in the query; mixed case; non-`publish` rows; a protected row (with `ExcludeProtected` on and off); `post_type` filtering; `Include`/`Exclude`; an excluded term; relevance order (a title match before an excerpt-only match, equal relevance by date); `Limit`/`Offset`; count equal to the number of rows with no limit. The suite takes the vendor and prefix it is given, with no literal prefix or placeholder style.
- Cross-vendor verification (storage change): the whole storage suite against throwaway `mysql:8.0` and `postgres:16` containers before the PR opens and in the final gate, with the commands of M23's design (`GRIMOIRE_TEST_MYSQL_DSN`, `GRIMOIRE_TEST_POSTGRES_DSN`, `go test ./internal/storage/... -count=1 -v`), containers removed afterwards.
- Handler tests: types of result (`post`, `page`, registered type), anonymous vs authenticated protected-row visibility, draft and private rows never returned, subtype filter, `include`/`exclude`, pagination headers, `Link` headers, `rest_search_invalid_page_number`, `type=term` (category, tag, registered taxonomy; name and slug match; empty term included; order), `type=post-format` empty, `context=edit` rejected, `_fields=id,title`, URLs under a structured permalink (`newRESTRouterWithPermalinks`) including a nested page and a registered type.
- `OPTIONS` tests: each of the eight patterns answers 200 with `Allow` and a body whose `schema.properties` equals the schema table; `OPTIONS /wp-json/wp/v2/posts` still answers 405.
- Golden JSON (task 15.1): `search_post.json`, `search_term.json`, `options_*.json` captured under the same provenance rule.
- Real database: `test/e2e/m24_search_realdb_test.go`, gated by `GRIMOIRE_TEST_WP_DSN`, runs three read-only searches (a title word, a phrase, an exclusion) through `SearchService` against the development database and compares the ordered ids to the same query run through the WordPress REST route when `GRIMOIRE_TEST_WP_URL` is also set (skip otherwise). Nothing is written.
- Wiring test (13.5, 13.6): removing `WithRESTSearch` from `buildHandler` makes `TestBuildHandlerSearch` fail.
**Every PR's final gate:** `gofmt -l .` empty; `go vet ./...`; `go build ./...`; `go test ./...`; `go test -count=2 ./...`; `go test -race ./internal/web ./internal/content ./internal/storage/... ./cmd/grimoire`; `TestBuiltinGolden` green with no `-update`. PR 3 adds the MySQL and PostgreSQL storage run. If a gate step fails, the fix is made and the full gate is rerun, never skipped.
## Delivery
| PR | What a reviewer can use afterwards |
|---|---|
| 1 (site descriptors) | `GET /wp-json/wp/v2/types`, `/taxonomies`, `/statuses` (list and item), `context` and `_fields` on them, `users/me?context=view`, the index entries. A WordPress client's start-up calls for these resources succeed. |
| 2 (settings) | `GET` and `POST`/`PUT`/`PATCH /wp-json/wp/v2/settings` for the 20 settings, with WordPress's validation and sanitize rules, capability and CSRF checks. |
| 3 (search and OPTIONS) | `GET /wp-json/wp/v2/search` for posts, terms and post formats on three databases, `OPTIONS` on the new routes, `docs/rest-parity.md`. |
Each PR is independently mergeable and releasable after its predecessor.
## Decisions awaiting sign-off
Each has a default in this plan and is local to the task named. The owner questions in `requirements.md` ("Open questions") are separate and need an answer before the task that uses them starts.
1. **Ordered collection type (`restOrderedMap`).** `encoding/json` sorts map keys, but WordPress returns types, taxonomies and statuses in registration order, and a client that takes the first entry depends on it. Alternative: a `map[string]any` and sorted keys, which is simpler and breaks the order. Task: PR 1, 1.2.
2. **`time/tzdata` import for timezone validation.** About 450 KB in the binary; removes a dependency on host zoneinfo. Alternative: validate against a hard-coded list (drifts) or accept any name that parses (wrong). Task: PR 2, 8.2.
3. **Language validation.** With no installed language packs, a non-empty `language` write keeps the stored value, as WordPress does on a site with none. Alternative: accept locale-shaped strings. Revisit in M39. Task: PR 2, 7.2.
4. **Search `title` is `p.Title`**, equal to the posts endpoint's `title.rendered`. Alternative: apply `wptexturize`-style entities, which no other grimoire route does. Task: PR 3, 13.4.
5. **Term search loads whole taxonomies.** No storage port; fine at a few thousand terms. Alternative: a `TermSearcher` port with `LIKE` and `LIMIT`. Task: PR 3, 13.2.
6. **`settings` has no `_links`.** Matches WordPress. No alternative proposed.
7. **No `curies`.** Follows the existing routes (Open question 8).
## Risks
- **Search cost on a large `posts` table.** `LOWER(col) LIKE '%x%'` over `post_content` cannot use an index; WordPress's own search has the same cost. The existing admin search already does this. A real-database check on the development database records the time; if it is poor, a full-text index per vendor is a separate decision.
- **Settings write is not atomic.** A storage error between keys leaves earlier keys written. WordPress behaves the same. The response is `500` and a retry is idempotent.
- **`siteurl` writes change what the server advertises.** `OptionService.BaseURLs` reads `siteurl` and `home` to rewrite self-links in content. A wrong `url` write is recoverable by writing it back, but is a foot-gun; capability is `manage_options` only, as in WordPress.
- **Settings the front end ignores.** Writes to `posts_per_page`, `show_on_front`, `page_on_front`, `page_for_posts`, date and time formats, `timezone`, `start_of_week` and `language` store values that nothing in grimoire reads yet. The docs say so, so an operator does not expect a behavior change. M26 and M39 are the consumers.
- **Golden capture dependence.** The label strings and exact key order of `types` and `taxonomies` come from WordPress source read, not a live response. The capture tasks close this; until then tests assert key sets and values, not byte equality.
- **`edit`-context `capabilities` and `labels` for registered types are derived.** A client that reads them to decide UI gets plausible, not site-defined, values. Open question 1.
## Traceability
| Design element | Requirements |
|---|---|
| `rest_context.go` (`parseRESTContext`, `restAuthStatus`, `filterRESTFields`), `rest_schema.go` | 1 |
| `rest_tables.go`, `registerRESTSite`, `handleRESTTypes`, `handleRESTType` | 2 |
| `handleRESTTaxonomies`, `handleRESTTaxonomy` | 3 |
| `handleRESTStatuses`, `handleRESTStatus` | 4 |
| `SettingsService.Get`, `handleRESTSettingsGet` | 5 |
| `SettingsService.Update`, settings table, `handleRESTSettingsUpdate` | 6 |
| `SearchService.SearchPosts`, `ParseSearchTerms`, `domain.PostSearcher`, `handleRESTSearch` | 7, 11 |
| `SearchService.SearchTerms`, post-format branch | 8 |
| `rest_options.go` | 9 |
| `handleRESTUserMe` context branch | 10 |
| `RunPostSearchContract`, `wprepo/search.go` | 11 |
| `restRoutes`, `restRouteIndex`, docs, `docs/rest-parity.md` | 12 |

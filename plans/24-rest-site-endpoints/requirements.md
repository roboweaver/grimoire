# Requirements Document
M24 — REST site and editor-boot endpoints
## Introduction
> **Status: 📝 Planned (full depth).** Written against `main` at `e358142` (M23 shipped, plan roadmap merged in #101). Read the code and the WordPress core source (trunk) listed under "Evidence" before changing any answer below. Items that need an owner decision are under "Open questions" and nothing in them is implemented until answered.
Third-party REST clients and the Gutenberg editor call a fixed set of `wp/v2` routes before they read any content: `types`, `taxonomies`, `statuses`, `settings`, `users/me` and `search`. grimoire serves none of the first five today (`users/me` exists) and has no search route. This milestone adds them, with the field sets, contexts, capability rules and error codes of WordPress core, so an off-the-shelf client that works against a WordPress site on the same database keeps working.
**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 1. **Depends on:** nothing. It reads `internal/registry`, the options repository and the post and term read ports.
**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. Nothing here executes PHP.
M24 ships as three pull requests, each a working increment:
- **PR 1, site descriptors:** shared REST plumbing (`context`, `_fields`, 401-or-403 helper), `GET /types`, `/types/{type}`, `/taxonomies`, `/taxonomies/{taxonomy}`, `/statuses`, `/statuses/{status}`, the index entries, and `?context` handling on `GET /users/me`. No storage change. Requirements 1-4 and 10.
- **PR 2, settings:** `GET` and `POST`/`PUT`/`PATCH` `/settings` over the `options` table through the existing `domain.OptionRepository` and `domain.OptionWriter`. No storage change. Requirements 5-6.
- **PR 3, search and OPTIONS:** `GET /search` for posts, terms and post formats, one new read port (`domain.PostSearcher`) with a contract test on all three vendors, `OPTIONS` for the new routes, and the docs. Requirements 7-9, 11 and 12.
## Corrections to the outline, from the code and WordPress core
The outline this file replaces was written before the code was read for this plan. These items change it.
| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | "`GET /users/me` is not confirmed and is the first task to check." | It exists. `registerRESTUsers` in `internal/web/rest_users.go` registers `GET /users/me`; `handleRESTUserMe` returns the caller's record in edit context and `401 rest_not_logged_in` when anonymous. Tests: `TestRESTUserMeRequiresAuth`, `TestRESTUserMeAuthenticated` (`internal/web/rest_router_test.go`). It ignores `?context` (always edit). WordPress defaults to view. See Requirement 10 and Open question 4. |
| 2 | "WHEN the caller lacks `edit_posts`, THEN return only types with `show_in_rest` and omit edit-context fields." | WordPress returns every `show_in_rest` type to every caller in `view` context, anonymous included. `?context=edit` is the gated one: it needs the type's `edit_posts` capability, else `401`/`403` `rest_cannot_view` (collection) or `rest_forbidden_context` (single). Taxonomies behave the same with `assign_terms`. (`class-wp-rest-post-types-controller.php`, `class-wp-rest-taxonomies-controller.php`.) |
| 3 | `settings` "`400 rest_invalid_param` and write nothing" for any invalid value. | Only schema failures (wrong type, bad `uri`/`email` format, value not in `enum`) answer `400 rest_invalid_param`. A value that passes the schema but is rejected by `sanitize_option` (an invalid `admin_email`, `siteurl` without `http(s)://`, unknown `timezone_string`) is silently replaced by the stored value and the request answers `200` with the unchanged setting. `null` deletes the option. See Requirement 6. |
| 4 | The settings allow-list has 18 keys. | The handbook and core register 20: the 18 plus `site_logo` and `site_icon` (integers, registered by the site-logo and site-icon blocks on `rest_api_init`). M23 already clears both options on media delete, so grimoire knows them. `page_for_privacy_policy` (core trunk) is not in the handbook; see Open question 2. |
| 5 | Search "SHALL NOT return ... password-protected rows to a caller without the matching capability." | WordPress adds `post_password = ''` only when `is_user_logged_in()` is false (`WP_Query::parse_search`). Any logged-in caller sees protected rows (title and URL only, never content). Status is always `publish`. |
| 6 | Search matches `post_title`, `post_excerpt`, `post_content` with one `LIKE`. | WordPress splits the term into words, quoted phrases and `-exclusions`, drops English stopwords and single letters, ANDs the terms and ORs the three columns per term, and orders by title relevance before date. The existing `applyAdminSearch` (`internal/storage/wprepo/adminreads.go`) is one substring on title and content only. See Requirement 7. |
| 7 | `search` covers "posts, terms and post formats" without detail. | `type` is `post` (default), `term` or `post-format`. Terms match name or slug and page in memory (no repository search exists). Post formats have no grimoire backing (`post_format` is a reserved taxonomy name, `internal/registry/reserved.go`), so that type answers an empty result. |
| 8 | "Index golden test updated deliberately." | There is no index golden file. `TestBuiltinGolden` (`cmd/grimoire/assembly_builtin_golden_test.go`) drives posts and pages only. The index is asserted by `TestRESTIndex` and `TestRESTNamespaceIndex`. |
| 9 | `types` and `taxonomies` are "views over `internal/registry`; no storage". | The registry holds only `content:` entries (`Registry.PostTypes`, `Registry.Taxonomies`). `post`, `page`, `attachment`, `category` and `post_tag` are not in it, so the built-ins need a fixed table in code. The registry also has no label, description or `supports` (`internal/registry/types.go`, `internal/config/content.go`). See Requirement 2 and Open question 1. |
| 10 | "Does `?_fields` and `?context=edit` filtering already apply generically? Confirm in `rest_envelope.go`." | Neither does. `rest_envelope.go` has no `context` or `_fields` handling; `grep` finds no `_fields` in `internal/web`. Context is chosen per resource from the principal (`restUserContext` in `rest_users.go`), and only users branch on it (`content.RESTContextView`, `content.RESTContextEdit` in `internal/content/rest.go`). The outline's open question is answered: the new routes need their own helper (Requirement 1). |
| 11 | "`OPTIONS` schema fidelity beyond what the new routes need." | No `OPTIONS` handling exists. `grep` for `MethodOptions` and `Access-Control` in `internal/web` finds nothing, so `OPTIONS` falls to the `MethodNotAllowed` handler in `registerREST` and answers `405 rest_no_route`. See Requirement 9. |
## Evidence
WordPress core (trunk, `wordpress-develop`), read for this plan:
- `src/wp-includes/rest-api/endpoints/class-wp-rest-post-types-controller.php`, `class-wp-rest-taxonomies-controller.php`, `class-wp-rest-post-statuses-controller.php`, `class-wp-rest-settings-controller.php`, `class-wp-rest-search-controller.php`.
- `src/wp-includes/rest-api/search/class-wp-rest-post-search-handler.php`, `class-wp-rest-term-search-handler.php`, `class-wp-rest-post-format-search-handler.php`.
- `src/wp-includes/option.php` (`register_initial_settings`), `src/wp-includes/formatting.php` (`sanitize_option`), `src/wp-includes/post.php` (`create_initial_post_types` status registrations, `register_post_status`), `src/wp-includes/class-wp-query.php` (`parse_search`, `parse_search_terms`, `parse_search_order`, `get_search_stopwords`), `src/wp-includes/blocks/site-logo.php` and `site-icon.php` (`register_setting`).
- REST handbook pages: Types, Taxonomies, Statuses, Site Settings, Search Results (developer.wordpress.org/rest-api/reference/).
Not verified: no running WordPress was queried. Exact JSON bodies (key order, `labels` objects, `curies`) come from reading code, so PR 1 and PR 3 each include a capture task (design "Testing Strategy") before their golden files are final.
## Glossary
- **Context**: the WordPress REST `context` query parameter, `view` (default), `embed` or `edit`. It selects which schema fields a response carries.
- **Schema table**: the Go table that lists, per resource, each property with its JSON type, description, read-only flag and contexts. Responses are filtered by it and `OPTIONS` prints it (one source for both).
- **Auth status**: `401` when the request has no principal, `403` when it has one. WordPress's `rest_authorization_required_code()`.
- **Built-in types and taxonomies**: `post`, `page`, `attachment`; `category`, `post_tag`.
- **Registered types and taxonomies**: entries from the `content:` config, held by `registry.Registry`.
- **Allow-list**: the 20 setting names this milestone reads and writes; no other option is reachable.
- **Protected row**: a post with a non-empty `post_password`.
## Requirements
### Requirement 1: Shared REST request plumbing
**User story:** As a REST client, I want `context`, `_fields` and authorization errors on the new routes to behave as they do on WordPress, so that my client library needs no special cases.
#### Acceptance criteria
1. WHEN a new route receives `?context=` with a value outside that route's allowed set, THEN the system SHALL answer `400 rest_invalid_param` with message `Invalid parameter(s): context` and SHALL NOT run the handler. Allowed sets: `view`, `embed`, `edit` for types, taxonomies, statuses; `view`, `embed` for search; none for settings (the parameter is ignored there, as in WordPress).
2. WHEN `context` is absent, THEN the system SHALL use `view`.
3. WHEN a response is built, THEN the system SHALL keep only the properties whose schema-table contexts include the requested context.
4. WHEN a request carries `_fields=a,b`, THEN the system SHALL keep only those top-level properties (and `_links` only when listed), and SHALL accept one level of dotted names (`capabilities.edit_posts`) for object properties. Unknown names are ignored.
5. WHEN a handler denies a caller, THEN it SHALL answer `401` when the request has no principal and `403` when it has one, with the WordPress code named in the requirement that applies.
6. The system SHALL write every new success body through `writeRESTResponse`, so the `rest.response` filter fires. The new routes are mounted inside the `/wp/v2` group, so `rest.pre_dispatch` fires for them with no extra code. Error bodies go through `writeRESTError` and, as for every existing route, are not filtered.
7. WHEN the `rest.response` filter receives a body from these routes, THEN its Go type SHALL be `map[string]any` for a single type, taxonomy, status or the settings object, `restOrderedMap` (an ordered, JSON-object-marshaling map) for the types, taxonomies and statuses collections, and `[]any` for search results. Design "Extension hooks" records this so extension authors can type-switch.
8. The system SHALL NOT change the behavior of any existing route. `context` and `_fields` are not added to posts, pages, media, comments, terms or users by this milestone (Open question 3).
### Requirement 2: `GET /types` and `GET /types/{type}`
**User story:** As a REST client, I want to discover which post types the site serves, so that I can build editors and menus for them.
#### Acceptance criteria
1. WHEN any caller requests `/types`, THEN the system SHALL return a JSON object keyed by type name with one entry for each of `post`, `page`, `attachment` and each registered post type, in that order (registered types in declaration order).
2. Each entry SHALL carry, by context, the fields of the Types schema: `name`, `slug`, `rest_base`, `rest_namespace` (`embed`, `view`, `edit`); `icon` (`embed`, `view`, `edit`); `description`, `hierarchical`, `has_archive`, `taxonomies` (`view`, `edit`); `capabilities`, `labels`, `supports`, `viewable`, `visibility` (`edit` only). The built-in values are the fixed table in design "Built-in tables". Registered types derive their values as in design "Derived values for registered types".
3. WHEN `context=edit`, THEN the system SHALL return only the types for which the caller holds the type's `edit_posts` capability (`edit_posts` for `post` and `attachment`, `edit_pages` for `page`, `edit_` plus `auth.CapabilitySuffix(capability_type)` for a registered type). IF the caller holds none, THEN it SHALL answer `rest_cannot_view` with the auth status.
4. WHEN a client requests `/types/{type}` for a name that is not one of the entries in criterion 1, THEN the system SHALL answer `404 rest_type_invalid`.
5. WHEN a client requests `/types/{type}?context=edit` without that type's edit capability, THEN the system SHALL answer `rest_forbidden_context` with the auth status.
6. Each entry SHALL carry `_links` with `collection` (`/wp-json/wp/v2/types`) and `wp:items` (the type's REST collection: `/wp-json/wp/v2/posts`, `/pages`, `/media`, or `/{rest_base}`).
7. The `taxonomies` array SHALL list the taxonomy names attached to the type, in registry order: `category` and `post_tag` for `post`; none for `page` and `attachment`; for a registered type its effective `Taxonomies`.
8. `GET /types/{type}` SHALL respond `200` with one entry (not keyed).
### Requirement 3: `GET /taxonomies` and `GET /taxonomies/{taxonomy}`
**User story:** As a REST client, I want to discover the taxonomies, so that I can build term pickers.
#### Acceptance criteria
1. WHEN any caller requests `/taxonomies`, THEN the system SHALL return a JSON object keyed by taxonomy name with `category`, `post_tag` and each registered taxonomy, in that order. WHEN there are no entries after filtering, THEN the body SHALL be `{}`, not `[]`.
2. Each entry SHALL carry: `name`, `slug`, `rest_base`, `rest_namespace` (`embed`, `view`, `edit`); `description`, `hierarchical`, `types` (`view`, `edit`); `capabilities`, `labels`, `show_cloud`, `visibility` (`edit`).
3. WHEN `?type={post type}` is given, THEN the system SHALL return only the taxonomies attached to that type (an unknown type yields `{}`), as `get_object_taxonomies` does.
4. WHEN `context=edit`, THEN the system SHALL return only taxonomies whose `assign_terms` capability (`edit_posts` for every built-in and registered taxonomy) the caller holds. IF there are none, THEN it SHALL answer `rest_cannot_view` with the auth status.
5. WHEN a client requests `/taxonomies/{taxonomy}` for an unknown name, THEN the system SHALL answer `404 rest_taxonomy_invalid`. WHEN `context=edit` and the caller lacks the capability, THEN it SHALL answer `rest_forbidden_context` with the auth status.
6. `types` for `category` and `post_tag` SHALL be `post` plus every registered type whose `Taxonomies` names it. `types` for a registered taxonomy SHALL be its effective `ObjectTypes`.
7. Each entry SHALL carry `_links` with `collection` (`/wp-json/wp/v2/taxonomies`) and `wp:items` (`/wp-json/wp/v2/categories`, `/tags`, or `/{rest_base}`).
### Requirement 4: `GET /statuses` and `GET /statuses/{status}`
**User story:** As a REST client, I want the list of post statuses, so that I can build status pickers.
#### Acceptance criteria
1. The system SHALL serve the statuses `publish`, `future`, `draft`, `pending`, `private`, `trash`, in that order, from the fixed table in design "Built-in tables". It SHALL NOT serve `auto-draft`, `inherit` or the `request-*` statuses (internal in WordPress).
2. WHEN a caller who holds no edit capability for any served type requests `/statuses`, THEN the system SHALL return only `publish` (the only entry whose `public` is true).
3. WHEN a caller who holds an edit capability for at least one type requests `/statuses`, THEN the system SHALL return all six.
4. WHEN `context=edit` and the caller holds no edit capability for any type, THEN the system SHALL answer `rest_cannot_view` with the auth status.
5. WHEN a client requests `/statuses/{status}` for an unknown name (or `auto-draft`, `inherit`), THEN the system SHALL answer `404 rest_status_invalid`. WHEN the status exists but the caller may not read it (every status except `publish` for a caller without an edit capability), THEN it SHALL answer `rest_cannot_read_status` with the auth status.
6. Each entry SHALL carry: `name`, `slug` (`embed`, `view`, `edit`); `public`, `queryable`, `date_floating` (`view`, `edit`); `private`, `protected`, `show_in_list` (`edit`). Each SHALL carry `_links.archives` (`/wp-json/wp/v2/posts`, with `?status={slug}` unless the status is `publish`).
### Requirement 5: `GET /settings`
**User story:** As an administrator or REST client, I want to read the site settings over REST, so that I can show them in an external tool.
#### Acceptance criteria
1. The system SHALL expose exactly the allow-list of design "Settings table": `title`, `description`, `url`, `email`, `timezone`, `date_format`, `time_format`, `start_of_week`, `language`, `use_smilies`, `default_category`, `default_post_format`, `posts_per_page`, `show_on_front`, `page_on_front`, `page_for_posts`, `default_ping_status`, `default_comment_status`, `site_logo`, `site_icon`. No other option SHALL be readable or writable, whatever the request body says.
2. WHEN a caller without `manage_options` requests `/settings`, THEN the system SHALL answer `rest_forbidden` ("Sorry, you are not allowed to do that.") with the auth status.
3. WHEN an authorized caller requests `/settings`, THEN the system SHALL return one JSON object with every allow-list key, each value read from its option and coerced to its schema type (design "Settings table").
4. IF an option row is absent, THEN the value SHALL be the setting's schema default (`language` `en_US`, `use_smilies` `true`, `posts_per_page` `10`) or `null` when it has none.
5. IF a stored value cannot be coerced to the schema type, THEN the value SHALL be `null` (WordPress's `prepare_value`) and the request SHALL still answer `200`.
6. The system SHALL return `title` and `description` exactly as stored. WordPress stores `blogname` and `blogdescription` entity-encoded (`esc_html`) and REST returns them encoded. The decoding that `OptionService.SiteInfo` performs for page chrome SHALL NOT be applied here.
7. The `settings` body SHALL carry no `_links` (WordPress adds none).
### Requirement 6: `POST`, `PUT` and `PATCH` `/settings`
**User story:** As an administrator, I want to change site options over REST, so that I can script site configuration.
#### Acceptance criteria
1. WHEN a caller without `manage_options` sends a write, THEN the system SHALL answer `rest_forbidden` with the auth status and write nothing.
2. WHEN a session-authenticated request (not an Application Password) sends a write without a valid CSRF token, THEN the system SHALL answer `403 rest_forbidden`, as the other REST write handlers do (`requireSessionCSRFREST`). Application Password requests are exempt (`isAppPasswordAuth`).
3. The system SHALL validate every supplied key against its schema before writing anything. IF any key fails (wrong JSON type, `url` not a URI, `email` not an email, `default_ping_status` or `default_comment_status` not `open`/`closed`), THEN it SHALL answer `400 rest_invalid_param` with message `Invalid parameter(s): ` and the failing names, and SHALL write nothing.
4. The system SHALL ignore keys that are not in the allow-list.
5. WHEN a key passes validation, THEN the system SHALL sanitize it with the rule of design "Settings table" (the Go equivalent of `sanitize_option`), then write the option row in the form WordPress stores it.
6. IF a sanitize rule rejects a value (`admin_email` not a valid address, `siteurl` without `http://` or `https://`, `timezone_string` not a known zone, `WPLANG` not an available language), THEN the system SHALL keep the stored value for that key and SHALL NOT answer an error, as `sanitize_option` does.
7. WHEN a key is `null`, THEN the system SHALL delete its option, unless the stored value fails schema validation, in which case it SHALL answer `500 rest_invalid_stored_value` and write nothing for that request.
8. WHEN every supplied key is processed, THEN the system SHALL answer `200` with the full settings object of Requirement 5, re-read from storage.
9. The system SHALL accept a JSON body only (`Content-Type: application/json`), like the other grimoire REST write routes. An undecodable body answers `400 rest_invalid_param`.
10. WHEN a write changes `url`, THEN the system SHALL write `siteurl` only. It SHALL NOT change `home` (WordPress does not either).
### Requirement 7: `GET /search` for posts
**User story:** As a REST client, I want keyword search over posts, pages and registered types, so that link pickers and search boxes work.
#### Acceptance criteria
1. The system SHALL accept `search`, `type` (`post` default, `term`, `post-format`), `subtype` (default `any`), `include`, `exclude`, `context` (`view`, `embed`), `page` and `per_page`.
2. WHEN `type=post`, THEN `subtype=any` SHALL mean `post`, `page` and every registered post type with `public: true`. A non-public registered type is not a subtype. `attachment` is never a subtype. A repeated or comma-separated `subtype` SHALL be accepted; an unknown value SHALL answer `400 rest_invalid_param`.
3. The system SHALL return only rows with `post_status = 'publish'`.
4. WHEN the request has no principal, THEN the system SHALL also exclude rows with a non-empty `post_password`. WHEN it has a principal (session or Application Password, any role), THEN protected rows SHALL be included with title and URL only.
5. WHEN `search` is non-empty, THEN the system SHALL parse it as `WP_Query::parse_search` does (design "Search terms") and match each term against `post_title`, `post_excerpt` and `post_content`, case-insensitively, with `%`, `_` and the escape character in the user's text matched literally.
6. WHEN `search` is empty, THEN the system SHALL return all matching rows ordered `post_date DESC, ID DESC`.
7. The system SHALL order matches by the relevance rule of design "Search terms" first, then `post_date DESC, ID DESC`.
8. Each result SHALL be `{id, title, url, type, subtype}` with `type` `post` and `subtype` the row's post type; `id` an integer; `title` the stored title (no `Protected:` or `Private:` prefix; WordPress's `protected_title_format` override); `url` the absolute canonical URL built by `RESTMapper` link logic (`postLink`, and `CustomPostPath` for registered types).
9. Each result SHALL carry `_links`: `self` (the item route, for example `/wp-json/wp/v2/posts/{id}`, marked `embeddable`), `about` (`/wp-json/wp/v2/types/{type}`), `collection` (`/wp-json/wp/v2/search`).
10. The system SHALL set `X-WP-Total` and `X-WP-TotalPages`. WHEN `page` exceeds the page count and the total is above zero, THEN it SHALL answer `400 rest_search_invalid_page_number`. It SHALL set `Link` headers with `rel="prev"` and `rel="next"` when those pages exist.
11. `include` and `exclude` SHALL be lists of integer ids (comma-separated or repeated); `include` limits the result set, `exclude` removes ids.
12. `per_page` and `page` SHALL be parsed by `parseRESTPaging`, so the existing clamp (default `10`, upper bound `rest.per_page_max`) applies. This differs from WordPress, which answers `400` for out-of-range values; it matches every other grimoire collection (Open question 5).
### Requirement 8: `GET /search` for terms and post formats
**User story:** As a REST client, I want to search terms, so that tag and category pickers work.
#### Acceptance criteria
1. WHEN `type=term`, THEN `subtype=any` SHALL mean `category`, `post_tag` and every registered taxonomy with `public: true`.
2. WHEN `search` is non-empty, THEN the system SHALL return terms whose `name` or `slug` contains the text, case-insensitively and literally. Empty terms (count zero) SHALL be included.
3. The system SHALL order terms by `name` ascending, then id, across the chosen taxonomies, and page the result with `page` and `per_page`.
4. Each result SHALL be `{id, title, url, type}` with `title` the term name, `url` the term archive URL from `restTermLink`, and `type` the taxonomy name. There SHALL be no `subtype` key. _Owner decision (match WordPress): this replaces the original `type` `term` plus `subtype` shape. WordPress 6.9.4 answers `type` as the taxonomy name and no `subtype` (golden `search_term.json`, `WP_REST_Term_Search_Handler::prepare_item`). `?type=term&subtype=<taxonomy>` still selects and filters; only the result body changed._
5. Each result SHALL carry `_links`: `self` (`/wp-json/wp/v2/categories/{id}`, `/tags/{id}` or `/{rest_base}/{id}`, `embeddable`), `about` (`/wp-json/wp/v2/taxonomies/{taxonomy}`), `collection`.
6. WHEN `type=post-format`, THEN the system SHALL answer `200` with `[]`, `X-WP-Total: 0` and `X-WP-TotalPages: 0`, because grimoire has no `post_format` terms to serve (WordPress returns formats only when their terms exist).
7. `include` and `exclude` SHALL apply to term ids. They have no meaning for `post-format`.
8. The pagination headers, `rest_search_invalid_page_number` rule and `Link` headers of Requirement 7.10 SHALL apply.
### Requirement 9: `OPTIONS` for the new routes
**User story:** As a REST client, I want `OPTIONS` on the new routes to describe them, so that schema-driven clients and CORS preflights work for these routes.
#### Acceptance criteria
1. WHEN a client sends `OPTIONS` to `/wp-json/wp/v2/types`, `/types/{type}`, `/taxonomies`, `/taxonomies/{taxonomy}`, `/statuses`, `/statuses/{status}`, `/settings` or `/search`, THEN the system SHALL answer `200` with an `Allow` header listing the registered methods and a body `{namespace, methods, endpoints, schema}`.
2. `schema` SHALL be the JSON Schema (draft-04) printed from the schema table (`title`, `type`, `properties` with `description`, `type`, `context`, `readonly`, `enum`, `format` as listed).
3. `endpoints` SHALL list each method group with an `args` object naming the query parameters of Requirements 2-8 (`context`, `type`, `subtype`, `search`, `page`, `per_page`, `include`, `exclude`) with `type`, `default` and `enum` where WordPress declares them.
4. `OPTIONS` SHALL NOT require authentication.
5. `OPTIONS` on every other `wp/v2` route SHALL be unchanged (`405 rest_no_route`). Generic `OPTIONS` for existing routes is not in this milestone (Open question 6).
6. The system SHALL NOT add CORS headers (`Access-Control-Allow-*`). Cross-origin browser clients stay out of scope (Out of scope).
### Requirement 10: `users/me`
**User story:** As a REST client, I want `GET /users/me` to honor `context`, so that clients that ask for `view` get the public shape.
#### Acceptance criteria
1. WHEN `context=view` is given, THEN the system SHALL return the caller's record in the view shape (`content.RESTContextView`; the same shape `restUserContext` yields for another user's record).
2. WHEN `context=edit` or `context` is absent, THEN the system SHALL keep returning the edit shape (today's behavior; Open question 4).
3. WHEN `context` is another value, THEN the system SHALL answer `400 rest_invalid_param`.
4. The anonymous `401 rest_not_logged_in` answer SHALL NOT change.
5. The route's other behavior (the `GET` list of users, `PUT`/`PATCH`/`POST` on `/users/{id}`) SHALL NOT change. Writes to `/users/me` are out of scope (the route is `/users/{id}`; `me` does not parse as an id and answers `404 rest_user_invalid_id`; Open question 7).
### Requirement 11: Storage and cross-vendor behavior
**User story:** As an operator, I want search to behave identically on SQLite, MySQL and PostgreSQL, so that results do not depend on the database.
#### Acceptance criteria
1. The system SHALL add one read port, `domain.PostSearcher`, implemented by `wprepo.PostRepo`, with `SearchPublished` and `CountSearchPublished`. It SHALL NOT change a schema or add a migration.
2. The query SHALL use `LOWER(column) LIKE ? ESCAPE '!'` with a lower-cased, escaped pattern, so the SQL text is identical on all three vendors (the convention of `applyAdminSearch`).
3. The contract test `RunPostSearchContract` SHALL run on SQLite always, and on MySQL 8.0 and PostgreSQL 16 when `GRIMOIRE_TEST_MYSQL_DSN` and `GRIMOIRE_TEST_POSTGRES_DSN` are set, and SHALL be green on all three before the PR 3 merge.
4. The system SHALL NOT add a table, column or index. If a real-database check shows a search is too slow on a large `posts` table, an index is a separate decision (Risks).
5. Settings SHALL use `domain.OptionRepository.Get` and `domain.OptionWriter.Set` and `Delete` unchanged. `OptionRepo.Set` inserts new rows with `autoload = 'yes'`, which is WordPress's `update_option` default for a new option.
### Requirement 12: Index, configuration, documentation
**User story:** As an integrator, I want discovery to list the new routes, and the docs to say what is covered.
#### Acceptance criteria
1. `restRoutes` and `restRouteIndex` SHALL list `/wp/v2/types`, `/wp/v2/types/(?P<type>[\w-]+)`, `/wp/v2/taxonomies`, `/wp/v2/taxonomies/(?P<taxonomy>[\w-]+)`, `/wp/v2/statuses`, `/wp/v2/statuses/(?P<status>[\w-]+)`, `/wp/v2/settings` and `/wp/v2/search` (each only when its service is wired, as write methods are listed today only when a write service exists), with their methods (`GET`; `GET`, `POST`, `PUT`, `PATCH` for settings) and, from PR 3, `OPTIONS`.
2. The system SHALL add no configuration key. Settings and search have no switch.
3. `docs/compatibility.md` SHALL replace the sentence "`/wp/v2/types` and `/wp/v2/taxonomies` are not implemented; M24 ... plans them" with an M24 entry per PR, in the "Known gaps" style of M22 and M23.
4. `plans/README.md` and `plans/wordpress-core-parity-roadmap/remaining-work.md` SHALL be updated as each PR ships (status, the `OPTIONS` row, the types and taxonomies gap row).
5. PR 3 SHALL add `docs/rest-parity.md`, a table of every `wp/v2` route grimoire serves, with method and status, so gaps are visible without reading code (roadmap "Documentation to keep in step").
## Out of scope
- `block-types`, `blocks`, `themes`, `plugins`, `menus`, `widgets`, `sidebars`, `templates`, `block-renderer`, `pattern-directory`, `global-styles` and other namespaces (M32, M40).
- `context` and `_fields` on the existing routes (Open question 3).
- CORS headers and `Access-Control-Allow-*` on any route.
- `OPTIONS` on existing routes (Open question 6).
- `curies` in `_links` (the existing routes omit them; Open question 8).
- Writes to `/users/me` (Open question 7).
- Settings that WordPress core does not expose over REST (`permalink_structure`, `home`, `blog_public`, `users_can_register`, `default_role`, `thumbnail_size_*`, and plugin-registered settings).
- A configuration knob for registered-type labels, descriptions or `supports` (Open question 1).
- Setting effects: `posts_per_page`, `show_on_front`, `page_on_front`, `page_for_posts`, `date_format`, `time_format`, `timezone`, `start_of_week` and `language` are stored and returned, but the front end does not read them (no Go code outside this milestone's files names these options). Front-page behavior is M26; `language` and locale are M39.
- `_embed` content for search results (Open question 9).
## Open questions
1. **Labels, descriptions and `supports` for registered types.** The registry has no such fields, so `name` is `PostType.Heading()` and `supports`, `labels`, `description` and `visibility` are derived (design "Derived values for registered types"). Should `content.post_types[]` and `content.taxonomies[]` gain `label`, `description`, `supports` keys? Default in this plan: no config change.
2. **`page_for_privacy_policy`.** Core trunk registers a 21st setting (`wp_page_for_privacy_policy`, REST name `page_for_privacy_policy`). The handbook does not list it. Default: left out; add it if the owner wants trunk parity.
3. **`context` and `_fields` on existing routes.** The helper added in PR 1 could be applied to posts, pages, media, comments, terms and users. That changes bodies existing clients receive (posts have no edit context today). Default: new routes only, a separate milestone for the rest.
4. **`users/me` default context.** WordPress answers `view` unless `context=edit`. grimoire answers `edit` always, and `TestRESTUserMeAuthenticated` pins it. Default: keep `edit` as the default, honor an explicit `context=view`. Switching the default is a visible change for clients.
5. **`per_page` out of range.** WordPress answers `400 rest_invalid_param`; grimoire clamps on every collection. Default: clamp, for consistency.
6. **Generic `OPTIONS`.** Gutenberg's `canUser` sends `OPTIONS` to posts and pages, and browsers send preflights. Default: the new routes only; a follow-up task (with M25 or the Gutenberg decision, roadmap item 25) would cover the rest.
7. **`/users/me` writes.** WordPress serves `POST`/`PUT`/`PATCH`/`DELETE /users/me`. grimoire answers `404 rest_user_invalid_id`. Default: out of scope here; it belongs with the user write milestones.
8. **`curies`.** WordPress emits `"curies":[{"name":"wp","href":"https://api.w.org/{rel}","templated":true}]` beside compacted `wp:` links. Existing routes emit `wp:attachment` and `wp:featuredmedia` without it. Default: follow the existing routes; adding `curies` everywhere is one separate change.
9. **`_embed` on search results.** `self` is `embeddable` in WordPress. grimoire has no embed context for posts (it treats `embed` as `view`). Default: the `self` link carries `embeddable: true` and `_embedded` is not populated.

# Implementation Plan: M24 — REST site and editor-boot endpoints
## Overview
> **Add the `wp/v2` endpoints that WordPress clients call on start-up: `types`, `taxonomies`, `statuses`, `settings` (GET and write) and `search`, plus `OPTIONS` on them and `?context` on `users/me`.** No schema change, no migration, no new third-party dependency. One additive storage port (`domain.PostSearcher`). One stdlib import (`time/tzdata`) for timezone validation.
>
> **Three pull requests, each a complete increment, each with its own wiring test and final gate.**
>
> | PR | Phases | Increment |
> |---|---|---|
> | 1 (site descriptors) | 1-6 | `rest_context.go`, `rest_schema.go`, `restOrderedMap`, `types`, `taxonomies`, `statuses`, `users/me?context`, index entries, docs, gate |
> | 2 (settings) | 7-10 | `content.SettingsService`, sanitize table, `GET`/`POST`/`PUT`/`PATCH /settings`, `WithRESTSettings`, wiring test, real-database read check, docs, gate |
> | 3 (search and OPTIONS) | 11-16 | `ParseSearchTerms`, `domain.PostSearcher`, `wprepo` implementation and three-vendor contract, `content.SearchService`, `GET /search`, `OPTIONS`, `docs/rest-parity.md`, gate |
>
> PR 2 and PR 3 branch from `main` after PR 1 merges (they use its helpers). PR 3 does not depend on PR 2.
>
> **Open questions come first.** `requirements.md` lists nine open questions, each with a default. Before starting a task that a question affects, ask the owner and record the answer in this file's Notes. The tasks below implement the defaults. Questions that change a task: 1 (tasks 2.2, 3.2), 2 (task 7.2), 3 (tasks 1.2, 2.2), 4 (task 4.2), 5 (task 13.4), 6 (phase 14), 8 (task 2.2), 9 (task 13.4).
>
> **Strict-TDD spine.** Every behavior-adding implementation task is preceded by the task that writes its failing test, run and seen to fail **for the stated reason** before the implementation starts. A test that fails only because a new symbol does not compile counts as RED. Documentation, capture, verification and gate tasks have no RED step and say so.
>
> **Storage handling.** Only PR 3 touches storage. The `PostSearcher` contract takes `storagetest.NewReposWithPrefixFunc`, reads the vendor and prefix it is given, and holds no literal prefix, vendor name or placeholder style. PR 3 runs the whole storage suite against throwaway MySQL 8.0 and PostgreSQL 16 containers in task 12.3 and again in its final gate.
>
> **Standing gate convention.** After every phase that ends a PR: `gofmt -l .` empty, and `go vet ./...`, `go build ./...`, `go test ./...` green. `TestBuiltinGolden` runs in every gate; a failure there is a stop, not an `-update`. None of this milestone's changes alters a golden-exercised response. When a gate step fails, fix what is visible, rerun the whole gate once, and record the result in the commit message.
>
> **Property tests** use `testing/quick` with a seeded generator, as `internal/sanitize` and M22 do. They sit inside the task that owns the behavior.
>
> **Capture tasks (2.1b, 3.1b, 9.5, 15.1).** These need a maintainer with a WordPress 6.x site and no secrets. They record the WordPress version, the request, and the redactions in `provenance.json`. They are not skipped silently: if no capture is possible when the PR is opened, the PR description says so and the tests rely on the tables in `design.md`.
## Notes
- PR 1 implements the Open question defaults: 1 (no config for labels or `supports`), 3 (`context` and `_fields` on the new routes only), 4 (`users/me` default stays `edit`, explicit `context=view` honored), 8 (no `curies`). Recorded from the task brief, which named the defaults as the decisions.
- PR 1 test note: registered types in the handler tests use their own `capability_type` (`handbook`, `secret`), so the editor case grants `edit_handbooks` and `edit_secrets` explicitly; a second case shows an editor without them sees the three built-ins only.
## Tasks
## Phase 1 — Shared plumbing (`internal/web`, TDD) — PR 1
- [x] 1.1 Write the failing tests first. New `internal/web/rest_context_test.go`: `parseRESTContext` (absent gives `view`; each allowed value; a value outside `allowed` writes `400 rest_invalid_param` with message `Invalid parameter(s): context` and returns `ok=false`); `restAuthStatus` (request with no principal gives 401, with a principal gives 403); `filterRESTFields` (`_fields=id,name` keeps only those; `_fields=capabilities.edit_posts` keeps one key of an object; an unknown name is ignored; `_links` survives only when listed; no `_fields` returns the input unchanged); `filterRESTContext` with a two-property schema (a property with `Contexts: {edit}` is dropped from `view`); `restOrderedMap` marshals in insertion order, an empty one marshals as `{}`, and `Keys` and `Get` work. A table test asserts every property of every `restSchemaDef` has at least one context (start with a stub schema, extended in 2.2, 3.2 and 8.2).
      Files: `internal/web/rest_context_test.go`
      Verify: `go test ./internal/web -run 'TestParseRESTContext|TestRESTAuthStatus|TestFilterRESTFields|TestFilterRESTContext|TestRESTOrderedMap'` fails (compile: the helpers do not exist). _(Req 1.1-1.5)_
- [x] 1.2 Implement the helpers. New `internal/web/rest_context.go` with `restCtx`, `parseRESTContext`, `restAuthStatus`, `writeRESTDenied`, `filterRESTFields`, and `restOrderedMap` (`Set`, `Get`, `Keys`, `MarshalJSON`); new `internal/web/rest_schema.go` with `restProp`, `restSchemaDef` and `filterRESTContext`. `restAuthStatus` uses `PrincipalFrom`. Add no handler yet. Match the comment style of `rest_envelope.go` (the requirement a helper serves is cited in its doc comment).
      Files: `internal/web/rest_context.go`, `internal/web/rest_schema.go`
      Verify: the 1.1 command passes; `go build ./...` clean. _(Req 1.1-1.5, 1.7)_
## Phase 2 — `types` and `taxonomies` (`internal/web`, TDD) — PR 1
- [x] 2.1 Write the failing handler tests first. New `internal/web/rest_types_test.go` using `newRESTRouter` and a server built with a registry (follow the setup in `rest_custom_posts_test.go`: `WithRegistry` on the mapper and the server) holding one public hierarchical type (`handbook`), one non-public type (`secret`), and a taxonomy (`topic`, object type `handbook`). Cases for `/types`: anonymous gets 200 with keys in order `post`, `page`, `attachment`, `handbook`, `secret`; each entry has `name`, `slug`, `rest_base`, `rest_namespace`, `description`, `hierarchical`, `has_archive`, `taxonomies`, `icon` and none of `capabilities`, `labels`, `supports`, `viewable`, `visibility`; `post.taxonomies` is `["category","post_tag"]`; `handbook.taxonomies` includes `topic`; `_links.collection` and `_links["wp:items"]` are absolute (`/wp-json/wp/v2/posts`, `/pages`, `/media`, `/handbook`); `?context=embed` returns only `name`, `slug`, `rest_base`, `rest_namespace`, `icon`; `?context=edit` as anonymous is 401 `rest_cannot_view`, as a subscriber 403 `rest_cannot_view`, as a contributor returns `post` and `attachment` only (no `page`, because `edit_pages` is missing), as an editor all built-ins and registered types whose `edit_{suffix}` the role holds, with `capabilities`, `labels`, `supports`, `viewable`, `visibility`; `?context=bogus` is 400 `rest_invalid_param`; `?_fields=slug` returns only `slug` and `_links` is absent. `/types/post` returns one unkeyed entry; `/types/nope` is 404 `rest_type_invalid`; `/types/page?context=edit` as a contributor is 403 `rest_forbidden_context`. New `rest_taxonomies_test.go`: `/taxonomies` keys `category`, `post_tag`, `topic`; `types` for `category` is `["post"]`; `?type=handbook` returns only `topic`; `?type=page` returns exactly `{}` (the raw body is `{}`); `/taxonomies/nope` is 404 `rest_taxonomy_invalid`; `?context=edit` as anonymous 401 `rest_cannot_view`, as a subscriber 403, as a contributor 200; `visibility` and `capabilities` only in edit.
      Files: `internal/web/rest_types_test.go`, `internal/web/rest_taxonomies_test.go`
      Verify: `go test ./internal/web -run 'TestRESTTypes|TestRESTTaxonomies'` fails with 404 `rest_no_route` on the new paths. _(Req 2, 3)_
- [ ] 2.1b Capture WordPress output for the golden files (no RED step; a capture task). On a WordPress 6.x site, request `GET /wp-json/wp/v2/types?context=edit`, `/types?context=view`, `/taxonomies?context=edit`, `/taxonomies?context=view` with an administrator Application Password. Redact the site URL to `https://example.test`. Save to `internal/web/testdata/wp/types_edit.json`, `types_view.json`, `taxonomies_edit.json`, `taxonomies_view.json` and write `internal/web/testdata/wp/provenance.json` (`wordpress_version`, `captured_at`, `requests`, `redactions`). From the capture, fill in `labels` for `post`, `page`, `attachment`, `category`, `post_tag`, confirm `icon`, `supports`, `capabilities` and `visibility`, and record any difference from the tables in `design.md` ("Built-in tables") in this task's note.
      Files: `internal/web/testdata/wp/*.json`
      Verify: files exist and `provenance.json` parses. _(Req 2.2, 3.2; design "Risks")_
      Note (PR 1): not done. No WordPress 6.x site was available to the implementing agent. `labels`, `supports`, `capabilities`, `icon` and `visibility` were written from the design tables and WordPress's English defaults; tests assert key sets and the design values. The PR description must say so.
- [x] 2.2 Implement `types` and `taxonomies`. New `internal/web/rest_tables.go` (`restBuiltinTypes`, `restBuiltinTaxonomies`, the label sets from 2.1b, derived-value builders for registered entries including `taxonomyHeading`), new `internal/web/rest_types.go` with `registerRESTSite` (`types`, `types/{type}`, `taxonomies`, `taxonomies/{taxonomy}`; the statuses routes are added in 3.2), `handleRESTTypes`, `handleRESTType`, `handleRESTTaxonomies`, `handleRESTTaxonomy`, `schemaType` and `schemaTaxonomy` tables, the edit-capability helpers (`restTypeEditCap`, `canEditAnyType`), and call `s.registerRESTSite(nr)` from `registerREST` beside `registerRESTCustomTerms`. Build each collection as `restOrderedMap`, filter by context and `_fields`, attach `_links` through `newRESTLinks` and `withEnvelope`, write with `writeRESTResponse`. Extend `restRoutes` with the new patterns (`GET`). Apply the Open question 1 default (no config keys) unless the owner has answered otherwise.
      Files: `internal/web/rest_tables.go`, `internal/web/rest_types.go`, `internal/web/rest_router.go`
      Verify: `go test ./internal/web -run 'TestRESTTypes|TestRESTTaxonomies|TestParseRESTContext'` passes; `TestRESTIndex` still passes. _(Req 2, 3, 12.1)_
## Phase 3 — `statuses` (`internal/web`, TDD) — PR 1
- [x] 3.1 Write the failing tests first. New `internal/web/rest_statuses_test.go`: anonymous `/statuses` returns exactly `{"publish": …}` with `name` `Published`, `slug`, `public` true, `queryable` true, `date_floating` false and no `private`, `protected`, `show_in_list`; a contributor sees all six in order `publish`, `future`, `draft`, `pending`, `private`, `trash`; edit context adds `private`, `protected`, `show_in_list`; the values match the `design.md` status table row by row; `?context=edit` as anonymous is 401 `rest_cannot_view`; `/statuses/draft` as anonymous is 401 `rest_cannot_read_status`, as a subscriber 403, as a contributor 200 with `_links.archives` ending `/wp-json/wp/v2/posts?status=draft`; `/statuses/publish` anonymous 200 with `archives` `…/posts` (no `status`); `/statuses/auto-draft` and `/statuses/nope` are 404 `rest_status_invalid`.
      Files: `internal/web/rest_statuses_test.go`
      Verify: `go test ./internal/web -run TestRESTStatuses` fails with 404 `rest_no_route`. _(Req 4)_
- [ ] 3.1b Capture WordPress `GET /wp-json/wp/v2/statuses?context=edit` and `?context=view` (same method and redactions as 2.1b) into `internal/web/testdata/wp/statuses_edit.json` and `statuses_view.json`; confirm the status table in `design.md` and record any difference here. No RED step.
      Files: `internal/web/testdata/wp/statuses_*.json`, `internal/web/testdata/wp/provenance.json`
      Verify: files parse. _(Req 4.6)_
      Note (PR 1): not done, for the same reason as 2.1b. The status table in `design.md` is asserted row by row by `TestRESTStatusesContributorTable`.
- [x] 3.2 Implement `statuses`. New `internal/web/rest_statuses.go` (`restStatuses`, `schemaStatus`, `handleRESTStatuses`, `handleRESTStatus`, `canReadStatus`), register the two routes in `registerRESTSite`, and extend `restRoutes`.
      Files: `internal/web/rest_statuses.go`, `internal/web/rest_types.go`, `internal/web/rest_router.go`
      Verify: `go test ./internal/web -run TestRESTStatuses` passes. _(Req 4, 12.1)_
## Phase 4 — `users/me` context and hook coverage (`internal/web`, TDD) — PR 1
- [x] 4.1 Write the failing tests first. In `internal/web/rest_router_test.go` add `TestRESTUserMeContext`: with an administrator principal `?context=view` has no `email` and no `roles`; `?context=edit` and no parameter keep `email`; `?context=embed` equals the view shape; `?context=bogus` is 400 `rest_invalid_param`; anonymous with any `context` stays 401 `rest_not_logged_in`. In a new `internal/web/rest_site_response_filter_test.go` (modelled on `rest_response_filter_test.go`, scoped with its own context key so the process-wide registry does not leak) assert a `rest.response` filter observes `/types`, `/taxonomies`, `/statuses`, and that `rest.pre_dispatch` fires for `/types` with the request path.
      Files: `internal/web/rest_router_test.go`, `internal/web/rest_site_response_filter_test.go`
      Verify: `go test ./internal/web -run 'TestRESTUserMeContext|TestRESTSiteResponseFilter'` fails (the view case returns the edit shape). _(Req 1.6, 10)_
- [x] 4.2 Implement the `users/me` branch in `handleRESTUserMe` (`internal/web/rest_users.go`): read `context`; `view` and `embed` map with `content.RESTContextView`; `edit` or absent with `content.RESTContextEdit` (Open question 4 default); anything else `400 rest_invalid_param`. Keep it a local helper so `parseRESTContext`'s default stays `view`. Do not change any other user route.
      Files: `internal/web/rest_users.go`
      Verify: `go test ./internal/web -run 'TestRESTUserMe'` passes, including the unchanged `TestRESTUserMeAuthenticated`. _(Req 10)_
## Phase 5 — Documentation and final gate for PR 1
- [x] 5.1 Final documentation for PR 1 (no RED step). `docs/compatibility.md`: replace the M12 sentence "`/wp/v2/types` and `/wp/v2/taxonomies` are not implemented; M24 … plans them" with a pointer to a new "M24 — REST site endpoints (PR 1)" entry that lists the routes, the contexts, the edit-capability rules, the derived values for registered types, the `users/me` context behavior, the three body types a `rest.response` filter sees, and "Known gaps" (no config for labels or `supports`; `context` and `_fields` only on the new routes; no `curies`; no `OPTIONS` yet). `plans/README.md`: M24 row "📝 Planned (PR 1 of 3 shipped)" with the PR 1 summary. `plans/wordpress-core-parity-roadmap/remaining-work.md`: in the table of known gaps mark the `/wp/v2/types` and `/wp/v2/taxonomies` row closed by M24 PR 1. Root `README.md` "REST API & extensions": one sentence naming the new routes. Check every relative link in the changed docs.
      Files: `docs/compatibility.md`, `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`, `README.md`
      Verify: a link check over the changed files finds no broken relative link; `git diff --stat` shows docs only. _(Req 12.3, 12.4)_
- [x] 5.2 Final gate for PR 1. Confirm no new file under `internal/storage/migrations`; `go.mod` and `go.sum` unchanged; `git diff main -- internal/storage internal/domain` is empty. Run `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...`, `go test -count=2 ./...`, `go test -race ./internal/web ./cmd/grimoire`. `TestBuiltinGolden` green with no `-update`. Record the commands and results in the PR description.
      Files: (verification only)
      Verify: all commands green. _(Req 1.8)_
## Phase 6 — Checkpoint
- [ ] 6. Checkpoint — Ensure all tests pass, ask the user if questions arise. Confirm the owner's answers to Open questions 2, 4 and 5 before PR 2 starts.
## Phase 7 — Settings table and sanitize rules (`internal/content`, TDD) — PR 2
- [ ] 7.1 Write the failing tests first. New `internal/content/settings_test.go` and `settingsanitize_test.go`: the allow-list is exactly the 20 names of requirement 5.1 in handbook order; every row of the design "Settings table" as a table-driven case (REST value in, stored string out, or kept); `escHTML` (`'` becomes `&#039;`, `"` becomes `&quot;`, `<` `&lt;`, `&amp;` stays `&amp;`, invalid UTF-8 reports failure); `isEmail` (accepts `a@b.co`, rejects `a@b`, `@b.co`, `a b@c.de`, a domain label starting with `-`); `cleanURL` (requires `http(s)://`, strips spaces and control encodings, rejects `javascript:`); `sanitizePostsPerPage` (0 gives 1, -5 gives 5, -1 stays -1); `sanitizeShowOnFront` (`page` stays, anything else gives `posts`); timezone (`Europe/Paris` accepted, `Mars/Base` rejected, `""` accepted, `local` rejected); `language` (non-empty keeps stored); integer parsing (`"5"` and `5.0` accepted, `5.5` and `"x"` rejected); boolean parsing (`"0"`, `"1"`, `"true"`, `"false"`, `0`, `1`); read coercion (`""`, `"0"`, `"false"` are false; a non-numeric integer reads `null`). Property tests: P4 (`posts_per_page` never 0, never below -1) and P6 (`escHTML` is idempotent: `escHTML(escHTML(x)) == escHTML(x)`).
      Files: `internal/content/settings_test.go`, `internal/content/settingsanitize_test.go`
      Verify: `go test ./internal/content -run 'TestSettings|TestSanitizeSetting|TestPropertySettings'` fails (compile). _(Req 5.1, 5.3-5.6, 6.3-6.6)_
- [ ] 7.2 Implement the table and rules. New `internal/content/settings.go` (`settingDef`, `settingDefs`) and `internal/content/settingsanitize.go` (`escHTML`, `isEmail`, `cleanURL`, `stripTags`, per-setting sanitize functions, integer and boolean parsers, read coercion). Apply the Decision 3 default for `language`.
      Files: `internal/content/settings.go`, `internal/content/settingsanitize.go`
      Verify: the 7.1 command passes. _(Req 5, 6; design Decision 3)_
## Phase 8 — `SettingsService` (`internal/content`, TDD) — PR 2
- [ ] 8.1 Write the failing service tests first. In `internal/content/settings_service_test.go`, with an in-memory `domain.OptionRepository` and `domain.OptionWriter` fake that records every call: `Get` without `manage_options` returns `ErrForbidden` and reads nothing; `Get` returns all 20 keys, defaults for absent rows (`language` `en_US`, `use_smilies` true, `posts_per_page` 10, others `nil`), `title` exactly as stored (an entity stays encoded); `Update` with an unprivileged actor returns `ErrForbidden` and writes nothing; a patch with one schema failure and one valid key writes nothing and returns `*InvalidSettingsError` naming the failure; unknown keys are not written; `null` deletes (`ErrNotFound` from the fake is success); `null` over a stored `posts_per_page` of `abc` returns `ErrInvalidStoredValue` and writes nothing; a sanitize rejection (`email` `nope`) keeps the stored value and writes nothing for that key while other keys are written; `url` writes only `siteurl`; the returned object equals a following `Get`. Property tests: P1 (any patch with a schema failure writes nothing), P2 (written option names are a subset of the 20 option names), P3 (after `Update`, `Get` returns for each valid supplied key the sanitized value or the unchanged stored value).
      Files: `internal/content/settings_service_test.go`
      Verify: `go test ./internal/content -run 'TestSettingsService|TestPropertySettings'` fails (compile). _(Req 5, 6)_
- [ ] 8.2 Implement the service. In `internal/content/settings.go` add `SettingsService`, `NewSettingsService`, `Get`, `Update`, `InvalidSettingsError`, `ErrInvalidStoredValue`. Add `import _ "time/tzdata"` in `settingsanitize.go` with a comment naming the reason (Decision 2). Reuse `auth.CanManageOptions` and `ErrForbidden` as `OptionWriteService` does.
      Files: `internal/content/settings.go`, `internal/content/settingsanitize.go`
      Verify: the 8.1 command passes; `go build ./...`; the binary size change is noted in the commit message. _(Req 5, 6; design Decision 2)_
## Phase 9 — REST handler and wiring (`internal/web`, `cmd/grimoire`, TDD) — PR 2
- [ ] 9.1 Write the failing handler tests first. New `internal/web/rest_settings_test.go` using a new helper variant of `newRESTRouter` that also calls `WithRESTSettings` (the shared helper is left alone so existing index tests are unaffected): `GET` anonymous 401 `rest_forbidden`, subscriber 403, editor 403, administrator 200 with all 20 keys and no `_links`; each of `POST`, `PUT`, `PATCH` changes `title` and returns the full object; a session write without a CSRF token is 403 `rest_forbidden`, with the token 200, and an Application Password write needs no token; `{"posts_per_page":"abc"}` is 400 `rest_invalid_param` naming `posts_per_page` and writes nothing (read the `options` row through SQL); `{"email":"nope"}` is 200 and unchanged; `{"url":"https://x.test"}` changes `siteurl` and not `home`; `{"title":null}` deletes `blogname` and the next `GET` has `title: null`; a body that is not JSON is 400; `{"foo":1}` is 200 and unchanged; `?context=edit` is ignored; the index lists `/wp/v2/settings` with `GET`, `POST`, `PUT`, `PATCH` only when the service is wired.
      Files: `internal/web/rest_settings_test.go`
      Verify: `go test ./internal/web -run TestRESTSettings` fails with 404 `rest_no_route`. _(Req 5, 6, 12.1)_
- [ ] 9.2 Implement the handler. New `internal/web/rest_settings.go` (`registerRESTSettings`, `handleRESTSettingsGet`, `handleRESTSettingsUpdate`, `schemaSettings`, error mapping per design "Error Handling"); add the `restSettings *content.SettingsService` field and `WithRESTSettings` in `internal/web/router.go` beside `WithREST`; call `s.registerRESTSettings(nr)` in `registerREST`; add the route to `restRouteIndex` when wired.
      Files: `internal/web/rest_settings.go`, `internal/web/router.go`, `internal/web/rest_router.go`
      Verify: the 9.1 command passes; `TestRESTIndex` passes. _(Req 5, 6, 12.1)_
- [ ] 9.3 Write the failing assembly test first. New `cmd/grimoire/assembly_settings_test.go` with `TestBuildHandlerSettings`, patterned on `TestBuildHandlerMediaThemeModCleanup` (`assembly_media_thememod_cleanup_test.go`: `newCustomWriteHandler`, `customWriteEnv`, and the `tmcGetOption` read-by-SQL helper): `PATCH /wp-json/wp/v2/settings` as an administrator with `{"title":"A & B","posts_per_page":7}`, then read `blogname` and `posts_per_page` from the options table through SQL and require `A &amp; B` and `7`. The assembly tests run on SQLite; the vendor behavior of `Set` and `Delete` is covered by the existing `OptionWriter Set upsert and Delete` contract subtest.
      Files: `cmd/grimoire/assembly_settings_test.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerSettings` fails with 404. _(Req 6; design "Testing Strategy")_
- [ ] 9.4 Wire the service. In `cmd/grimoire/assembly.go` `buildHandler`, add `.WithRESTSettings(content.NewSettingsService(repos.Options, repos.OptionWriter))` to the chain. Record that deleting that line makes 9.3 fail.
      Files: `cmd/grimoire/assembly.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerSettings` passes; removing the line makes it fail (record both outcomes). _(Req 6)_
- [ ] 9.5 Capture and real-data check (no RED step). (a) Capture WordPress `GET /wp-json/wp/v2/settings` with an administrator Application Password into `internal/web/testdata/wp/settings.json` (redacted as in 2.1b); add a test that compares key sets and types. (b) New `test/e2e/m24_settings_realdb_test.go`, gated by `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX` (`realWPEnvDSN`, patterned on `m22_trash_realdb_test.go`): read-only; call `SettingsService.Get` as an administrator principal, require no error and each value `nil` or of its setting type, and log the stored form of `use_smilies`, `default_comment_status`, `blogname`, `timezone_string` and `WPLANG`. If the logged forms differ from the "Stored form" column in `design.md`, correct the table and the tests in 7.1 and report it in this task's note. Run it against the development database.
      Files: `internal/web/testdata/wp/settings.json`, `test/e2e/m24_settings_realdb_test.go`
      Verify: `GRIMOIRE_TEST_WP_DSN=… GRIMOIRE_TEST_WP_PREFIX=… go test ./test/e2e -run TestM24SettingsRealDB -v` passes, or skips cleanly without the DSN. _(Req 5.3-5.5)_
- [ ] 9.6 Final documentation for PR 2 (no RED step). `docs/compatibility.md`: "M24 — REST site endpoints (PR 2)" with the 20 settings, the sanitize rules, the silent-keep behavior for sanitize rejections, `null` deletes, which settings grimoire stores but does not read yet, and the `time/tzdata` size note. `plans/README.md` and `remaining-work.md` status lines. Root `README.md` sentence for settings.
      Files: `docs/compatibility.md`, `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`, `README.md`
      Verify: link check on changed files. _(Req 12.3, 12.4)_
- [ ] 9.7 Final gate for PR 2. Confirm no migration, no new file under `internal/storage`, `git diff main -- internal/domain` empty, `go.mod` and `go.sum` unchanged (`time/tzdata` is stdlib). Run `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...`, `go test -count=2 ./...`, `go test -race ./internal/web ./internal/content ./cmd/grimoire`, `TestBuiltinGolden`. Run the real-database check from 9.5 once more. Record the commands and results.
      Files: (verification only)
      Verify: all green. _(Req 11.5)_
## Phase 10 — Checkpoint
- [ ] 10. Checkpoint — Ensure all tests pass, ask the user if questions arise.
## Phase 11 — Search term parser (`internal/content`, TDD) — PR 3
- [ ] 11.1 Write the failing tests first. New `internal/content/searchterms_test.go`: a table for `ParseSearchTerms`: `hello world` gives two terms and `rawCount` 2; `"hello world"` gives one phrase term (inner space kept); `hello -world` gives `hello` and an excluded `world`; `a b` (single letters) falls back to the whole string `a b` as one term; `the` (stopword only) falls back to `the`; `go the end` drops `the`; ten words falls back to the whole string; `a,b+c` splits on `,` and `+`; text with `\r\n` has them removed; `""` returns no terms; `'quoted'` has its quotes trimmed; `-` alone is dropped (single `-`). Property test P5: for any generated input the result has no empty `Text`, and contains a stopword or single-letter term only when the result is the whole-string fallback.
      Files: `internal/content/searchterms_test.go`
      Verify: `go test ./internal/content -run 'TestParseSearchTerms|TestPropertyParseSearchTerms'` fails (compile). _(Req 7.5)_
- [ ] 11.2 Implement `ParseSearchTerms` in `internal/content/searchterms.go` with the hand scanner described in design "Search terms". Add `domain.SearchTerm` in the same change (`internal/domain/repository.go`, type only, so the package compiles; the port itself is added in 12.2).
      Files: `internal/content/searchterms.go`, `internal/domain/repository.go`
      Verify: the 11.1 command passes. _(Req 7.5)_
## Phase 12 — `PostSearcher` port and storage (`internal/domain`, `internal/storage`, TDD) — PR 3
- [ ] 12.1 Write the failing contract test first. New `internal/storage/storagetest/postsearch_contract.go` with `RunPostSearchContract(t *testing.T, newRepos NewReposWithPrefixFunc)`, registered in `sqlite_test.go`, `mysql_test.go`, `postgres_test.go`. Seed rows through the writer ports or SQL using the given prefix: published posts and pages with a keyword only in the title, only in the excerpt, only in the content; mixed-case text; `100%` and `a_b` and `x!y` in the text; a draft, a private, a trashed and a scheduled row containing the keyword; a published row with a non-empty `post_password`; a registered-type row (`post_type = 'handbook'`); an attachment containing the keyword. Subtests: each column matches; case-insensitive; `%`, `_` and `!` match literally (searching `100%` does not match `1000`); only `publish` rows returned; `ExcludeProtected` on hides the protected row and off shows it; `Types` filters; `Include` and `Exclude`; an excluded term (`-word`) removes matches; two terms AND together; relevance (title match before excerpt-only match; equal relevance ordered by `post_date DESC, ID DESC`; a two-word query ranks the full-phrase title match first); `Limit` and `Offset` page a stable order; `CountSearchPublished` equals the unpaged result length.
      Files: `internal/storage/storagetest/postsearch_contract.go`, `internal/storage/storagetest/sqlite_test.go`, `internal/storage/storagetest/mysql_test.go`, `internal/storage/storagetest/postgres_test.go`
      Verify: `go test ./internal/storage/storagetest -run PostSearch` fails (compile: no port, no `PostSearch` field). _(Req 11.1-11.3)_
- [ ] 12.2 Implement the port and the storage. In `internal/domain/repository.go` add `PostSearchFilter` and `PostSearcher`. New `internal/storage/wprepo/search.go`: `PostRepo.SearchPublished` and `CountSearchPublished` per design "PostSearcher and wprepo implementation" (`ESCAPE '!'`, lower-cased escaped pattern, `AND` across terms, `OR` across columns, `AND` of `NOT LIKE` for exclusions, relevance `CASE` with bound parameters). Add a compile-time interface check (`var _ domain.PostSearcher = (*PostRepo)(nil)`) at the end of `search.go`, add `PostSearch domain.PostSearcher` to `storage.Set`, and assign it from the same `PostRepo` that provides `AdminPosts` in `internal/storage/factory.go`.
      Files: `internal/domain/repository.go`, `internal/storage/wprepo/search.go`, `internal/storage/factory.go`
      Verify: `go test ./internal/storage/storagetest -run PostSearch` passes on SQLite; `go build ./...`. _(Req 11.1, 11.2)_
- [ ] 12.3 Cross-vendor verification, before wiring (no RED step). Start throwaway containers and run the whole storage suite with both DSN variables set, with no `PostSearch` subtest skipped:
      `docker run -d --name g24-mysql -e MYSQL_ROOT_PASSWORD=grimoire_ci -e MYSQL_DATABASE=grimoire_test -p 3306:3306 mysql:8.0`;
      `docker run -d --name g24-pg -e POSTGRES_PASSWORD=grimoire_ci -e POSTGRES_USER=grimoire -e POSTGRES_DB=grimoire_test -p 5432:5432 postgres:16`;
      wait until both accept connections; then
      `GRIMOIRE_TEST_MYSQL_DSN='root:grimoire_ci@tcp(127.0.0.1:3306)/grimoire_test?parseTime=true&multiStatements=true' GRIMOIRE_TEST_POSTGRES_DSN='postgres://grimoire:grimoire_ci@127.0.0.1:5432/grimoire_test?sslmode=disable' go test ./internal/storage/... -count=1 -v`;
      then `docker rm -f g24-mysql g24-pg`. Fix any vendor difference in `search.go` (for example a `CASE` bind parameter or `ESCAPE` quoting) and rerun the whole command.
      Files: (verification only)
      Verify: the suite is green on SQLite, MySQL and PostgreSQL; `docker ps -a` shows no leftover container. _(Req 11.3)_
## Phase 13 — `SearchService` and `GET /search` (`internal/content`, `internal/web`, `cmd/grimoire`, TDD) — PR 3
- [ ] 13.1 Write the failing service tests first. New `internal/content/search_test.go` with fakes for `PostSearcher` and `TermReader`: `PostSubtypes` is `post`, `page` and public registered types in declaration order (a non-public type is absent, `attachment` is absent); `TermSubtypes` is `category`, `post_tag` and public registered taxonomies; `SearchPosts` expands `any`, passes `ExcludeProtected` true for an anonymous input and false for an authenticated one, passes the parsed terms, sentence and raw count; `SearchTerms` matches name or slug case-insensitively and literally (`%` is not a wildcard), includes terms with zero count, applies `include` and `exclude`, sorts by name then id across taxonomies, pages in memory and reports the total; an empty search returns every term of the chosen taxonomies.
      Files: `internal/content/search_test.go`
      Verify: `go test ./internal/content -run 'TestSearchService'` fails (compile). _(Req 7.2-7.4, 8)_
- [ ] 13.2 Implement `SearchService` in `internal/content/search.go` (`NewSearchService`, `PostSubtypes`, `TermSubtypes`, `SearchPosts`, `SearchTerms`, input structs). Term search loads whole taxonomies through `TermReader.ListByTaxonomy` (Decision 5).
      Files: `internal/content/search.go`
      Verify: the 13.1 command passes. _(Req 7, 8)_
- [ ] 13.3 Write the failing handler tests first. New `internal/web/rest_search_test.go` using a new helper variant of `newRESTRouter` that also calls `WithRESTSearch`, with a registry (public type `handbook`, non-public `secret`, public taxonomy `topic`): a keyword in a published post title returns `{id,title,url,type:"post",subtype:"post"}` with absolute `url` and `_links.self`, `about`, `collection`; a page nested under a parent returns its nested canonical URL under a structured permalink (`newRESTRouterWithPermalinks`); a `handbook` row returns the `CustomPostPath` URL and a `secret` row is never returned; `subtype=page` filters; `subtype=nope` is 400; `type=nope` is 400; `context=edit` is 400; drafts, private and scheduled rows are never returned; a protected row is hidden from anonymous and shown (title and URL only) to a subscriber; `exclude` and `include`; `X-WP-Total` and `X-WP-TotalPages`; `per_page=1&page=2` has `Link` with `rel="prev"` and `rel="next"` when applicable; `page=99` is 400 `rest_search_invalid_page_number`; no match is 200 `[]` with total 0; `search=-hello world` excludes `hello`; relevance puts a title match before a content-only match; `type=term` returns categories, tags and `topic` terms matching name or slug, with `url` from `restTermLink`, ordered by name, and `_links.self` pointing at `/categories/{id}`; `type=post-format` is 200 `[]`; `_fields=id,title` returns only those; the index lists `/wp/v2/search` only when wired.
      Files: `internal/web/rest_search_test.go`
      Verify: `go test ./internal/web -run TestRESTSearch` fails with 404 `rest_no_route`. _(Req 7, 8, 12.1)_
- [ ] 13.4 Implement the handler. New `internal/web/rest_search.go` per design (`registerRESTSearch`, `handleRESTSearch`, `schemaSearchResult`, `setRESTLinkHeaders`); add `RESTMapper.PostLink` and `RESTMapper.CustomPostLink` to `internal/content/rest.go` (the latter factored out of `CustomPost`, which now calls it); add the `restSearch` field and `WithRESTSearch` in `internal/web/router.go`; call `registerRESTSearch` from `registerREST`; add the route to `restRouteIndex` when wired. `title` is `p.Title` (Decision 4); `per_page` and `page` use `parseRESTPaging` (Open question 5 default); `self` carries `embeddable: true` and no `_embedded` is produced (Open question 9 default). Existing `CustomPost` output must not change: the `rest_custom_*_test.go` and `internal/content/rest_custom_test.go` suites are the guard.
      Files: `internal/web/rest_search.go`, `internal/web/router.go`, `internal/web/rest_router.go`, `internal/content/rest.go`
      Verify: the 13.3 command passes; `go test ./internal/web ./internal/content` passes (no custom-post regression). _(Req 7, 8, 12.1)_
- [ ] 13.5 Write the failing assembly test first. New `cmd/grimoire/assembly_search_test.go` with `TestBuildHandlerSearch` (same helpers as 9.3): a seeded published post containing a unique word, `GET /wp-json/wp/v2/search?search=<word>` returns that post and a seeded draft containing the same word is absent.
      Files: `cmd/grimoire/assembly_search_test.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerSearch` fails with 404. _(Req 7)_
- [ ] 13.6 Wire the service. In `buildHandler` add `.WithRESTSearch(content.NewSearchService(repos.PostSearch, repos.TermReader, deps.Registry))`. Record that deleting the line makes 13.5 fail.
      Files: `cmd/grimoire/assembly.go`
      Verify: `go test ./cmd/grimoire -run TestBuildHandlerSearch` passes; removing the line makes it fail (record both). _(Req 7)_
## Phase 14 — `OPTIONS` (`internal/web`, TDD) — PR 3
- [ ] 14.1 Write the failing tests first. New `internal/web/rest_options_test.go`: for each of `/types`, `/types/post`, `/taxonomies`, `/taxonomies/category`, `/statuses`, `/statuses/publish`, `/settings` (with the service wired), `/search`, `OPTIONS` answers 200, sets `Allow` to the registered methods, and the body has `namespace` `wp/v2`, `methods`, `endpoints[].args` naming the documented query parameters with `type`, `default` and `enum`, and `schema.properties` whose names and contexts equal the schema table; `OPTIONS` needs no authentication; `OPTIONS /wp-json/wp/v2/posts` and `/users` still answer 405 `rest_no_route`; `OPTIONS /wp-json/wp/v2/settings` without the service wired is 404.
      Files: `internal/web/rest_options_test.go`
      Verify: `go test ./internal/web -run TestRESTOptions` fails (405). _(Req 9)_
- [ ] 14.2 Implement `OPTIONS`. New `internal/web/rest_options.go` per design; register `OPTIONS` beside each `GET` in `registerRESTSite`, `registerRESTSettings`, `registerRESTSearch`; update `restRoutes` and `restRouteIndex` to list `OPTIONS`. Apply Open question 6 default (new routes only).
      Files: `internal/web/rest_options.go`, `internal/web/rest_types.go`, `internal/web/rest_settings.go`, `internal/web/rest_search.go`, `internal/web/rest_router.go`
      Verify: the 14.1 command passes; `TestRESTMethodNotAllowed` and `TestRESTDeferredWritesReturn501NotMethodNotAllowed` still pass. _(Req 9, 12.1)_
## Phase 15 — Captures, real-data check, documentation, final gate for PR 3
- [ ] 15.1 Capture WordPress output for search and `OPTIONS` (no RED step). On the same WordPress 6.x site: `GET /search?search=<word>`, `?type=term&search=<word>`, `?type=post-format`, and `OPTIONS /types`, `/settings`, `/search`. Save under `internal/web/testdata/wp/` with the redactions of 2.1b, update `provenance.json`, and add tests that compare key sets, types, `_links` rels and `schema.properties` names. Record any difference from `design.md` here (in particular the `OPTIONS` `args` shape and whether `type=post-format` returns formats on that site).
      Files: `internal/web/testdata/wp/search_*.json`, `options_*.json`, `provenance.json`, `internal/web/rest_wp_golden_test.go`
      Verify: `go test ./internal/web -run TestRESTWPGolden` passes. _(Req 7-9)_
- [ ] 15.2 Real-database check (no RED step). New `test/e2e/m24_search_realdb_test.go`, gated by `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX`, read-only: pick three words from the real `posts` table (one common, one rare, one phrase) and an exclusion; run `SearchService.SearchPosts`; require no error, only `publish` rows, no protected row with `ExcludeProtected` on, and a count equal to a direct `SELECT COUNT(*)` with the equivalent `WHERE`; log the elapsed time per query. When `GRIMOIRE_TEST_WP_URL` is also set, fetch the same searches from the WordPress REST route and log whether the ordered ids agree (log, do not fail: WordPress plugins can change search). Run it against the development database and record the timings.
      Files: `test/e2e/m24_search_realdb_test.go`
      Verify: `GRIMOIRE_TEST_WP_DSN=… GRIMOIRE_TEST_WP_PREFIX=… go test ./test/e2e -run TestM24SearchRealDB -v` passes, or skips cleanly. _(Req 11; design "Risks")_
- [ ] 15.3 Final documentation for PR 3 (no RED step). `docs/compatibility.md`: "M24 — REST site endpoints (PR 3)" with search behavior (WordPress's term parsing, stopwords, relevance, protected-row rule for anonymous callers, `post-format` empty, term search loads whole taxonomies), `OPTIONS` on the new routes only, and an updated "Known gaps" list. New `docs/rest-parity.md`: one table of every `wp/v2` route grimoire serves (`restRoutes` plus the registered-type routes) with methods, status (served, partial, missing) and the milestone that owns the gap; link it from `docs/compatibility.md` and `README.md`. `plans/README.md` M24 row to "✅ Implemented (3 of 3 shipped)". `remaining-work.md`: the `OPTIONS` row, the Tier 1 item 1 row and the "parity matrix" documentation note. `docs/user-guide.md` REST section: one sentence listing the new routes (the file is otherwise stale and is not refreshed here).
      Files: `docs/compatibility.md`, `docs/rest-parity.md`, `plans/README.md`, `plans/wordpress-core-parity-roadmap/remaining-work.md`, `README.md`, `docs/user-guide.md`
      Verify: link check over the changed files; `grep -c` of the route patterns in `docs/rest-parity.md` matches `restRoutes`. _(Req 12.3-12.5)_
- [ ] 15.4 Final gate for PR 3, with cross-vendor verification. Confirm no new file under `internal/storage/migrations`; `git diff main -- internal/domain/repository.go` adds exactly `SearchTerm`, `PostSearchFilter` and `PostSearcher`; `go.mod` and `go.sum` unchanged; no new `GRIMOIRE_TEST_*` variable except the optional `GRIMOIRE_TEST_WP_URL`. Run `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test ./...`, `go test -count=2 ./...`, `go test -race ./internal/web ./internal/content ./internal/storage/... ./cmd/grimoire`. Cross-vendor: fresh throwaway MySQL 8.0 and PostgreSQL 16 containers (the 12.3 commands), the whole storage suite with both variables set, no `PostSearch` subtest skipped, final lines in the PR description, containers removed. `TestBuiltinGolden` green with no `-update`.
      Files: (verification only)
      Verify: all green on SQLite, MySQL and PostgreSQL; `docker ps -a` shows no leftover container. _(Req 11.3)_
## Phase 16 — Checkpoint
- [ ] 16. Checkpoint — Ensure all tests pass, ask the user if questions arise.
## Notes
- No sub-task is optional. The contract test, the property tests (P1-P6), the wiring tests, the capture tasks, the cross-vendor run and the `TestBuiltinGolden` check are this milestone's done-definition.
- **TDD exceptions are explicit:** 2.1b, 3.1b, 5.1, 5.2, 9.5, 9.6, 9.7, 12.3, 15.1, 15.2, 15.3, 15.4 (capture, documentation, verification, gate).
- **Wiring is tested where it is wired.** 9.3/9.4 (`TestBuildHandlerSettings`) and 13.5/13.6 (`TestBuildHandlerSearch`) pair one added line with the named test. PR 1 needs no assembly test: `types`, `taxonomies` and `statuses` are registered by `registerREST` itself, which `buildHandler` already calls through `WithREST`.
- **No golden file in `cmd/grimoire/testdata` changes.** `TestBuiltinGolden` staying green with no `-update` is evidence that no existing response changed.
- **Property tests:** P1-P4 and P6 live in 7.1 and 8.1; P5 in 11.1. Each carries a `// Feature: rest-site-endpoints, Property N: …` tag and runs at least 100 iterations with a fixed seed.
- **Answers to open questions** are recorded here when received (none yet).
- **Known divergences kept on purpose** (each in `docs/compatibility.md`): `per_page` clamps instead of answering 400; `users/me` defaults to edit context; no `curies`; no `_embedded` on search; no config for labels, descriptions or `supports`; `context` and `_fields` only on the new routes; `OPTIONS` only on the new routes; the settings sanitize port does not run WordPress filters on `sanitize_option_*`, and `language` accepts no new locale until M39.
- **Not done here (tracked):** `context`/`_fields`/`OPTIONS` on existing routes; `/users/me` writes; `page_for_privacy_policy`; `curies`; CORS; `block-types`, `themes`, `plugins`, `menus` and other namespaces (M32, M40).
## Task Dependency Graph
```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1"] },
    { "id": 1, "tasks": ["1.2"] },
    { "id": 2, "tasks": ["2.1", "2.1b", "3.1b"] },
    { "id": 3, "tasks": ["2.2"] },
    { "id": 4, "tasks": ["3.1"] },
    { "id": 5, "tasks": ["3.2"] },
    { "id": 6, "tasks": ["4.1"] },
    { "id": 7, "tasks": ["4.2"] },
    { "id": 8, "tasks": ["5.1"] },
    { "id": 9, "tasks": ["5.2"] },
    { "id": 10, "tasks": ["6"] },
    { "id": 11, "tasks": ["7.1"] },
    { "id": 12, "tasks": ["7.2"] },
    { "id": 13, "tasks": ["8.1"] },
    { "id": 14, "tasks": ["8.2"] },
    { "id": 15, "tasks": ["9.1"] },
    { "id": 16, "tasks": ["9.2"] },
    { "id": 17, "tasks": ["9.3"] },
    { "id": 18, "tasks": ["9.4"] },
    { "id": 19, "tasks": ["9.5"] },
    { "id": 20, "tasks": ["9.6"] },
    { "id": 21, "tasks": ["9.7"] },
    { "id": 22, "tasks": ["10"] },
    { "id": 23, "tasks": ["11.1"] },
    { "id": 24, "tasks": ["11.2"] },
    { "id": 25, "tasks": ["12.1"] },
    { "id": 26, "tasks": ["12.2"] },
    { "id": 27, "tasks": ["12.3"] },
    { "id": 28, "tasks": ["13.1"] },
    { "id": 29, "tasks": ["13.2"] },
    { "id": 30, "tasks": ["13.3"] },
    { "id": 31, "tasks": ["13.4"] },
    { "id": 32, "tasks": ["13.5"] },
    { "id": 33, "tasks": ["13.6"] },
    { "id": 34, "tasks": ["14.1"] },
    { "id": 35, "tasks": ["14.2"] },
    { "id": 36, "tasks": ["15.1"] },
    { "id": 37, "tasks": ["15.2"] },
    { "id": 38, "tasks": ["15.3"] },
    { "id": 39, "tasks": ["15.4"] },
    { "id": 40, "tasks": ["16"] }
  ]
}
```

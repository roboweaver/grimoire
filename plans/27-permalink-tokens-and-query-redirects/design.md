# M27 — Permalink tokens, query-string redirects and runtime reload: Design

## Overview

Three pull requests, each a working increment. No schema change, no migration, no new storage port, no new dependency, and no template change in any of them. One new configuration key (`permalinks.reload_interval_seconds`, PR 3).

- **PR 1 — permalink tokens.** `routing`: five new tokens (`%author%`, `%hour%`, `%minute%`, `%second%`, `%category%`), variable-length matching for `%category%`, the wide-shape row order, two new `Ref` field groups. `domain.Post`: two transient fields. `content.PostPathEnricher` fills them. `web.Server.single` and `content.RESTMapper.postLink` call it. `cmd/grimoire` and `cmd/grimoire-cli` report the new token list.
- **PR 2 — query-string routes.** `routing.DateRef` gains a time level and `ParseDateQuery` accepts 10, 12 and 14 digits. `serveHome` gains `p` and `page_id` redirects. A root middleware serves `rest_route` and `/index.php`.
- **PR 3 — runtime reload and docs.** `web.Reloadable`, `Server.Rebuilt`, `RESTMapper.Reconfigured`, the watcher in `cmd/grimoire`, the configuration key, `SIGHUP`, and the documentation.

### Merge order and shared work with M26

`plans/26-front-end-search-and-template-hierarchy` edits the same four pieces of code as this milestone, and its `design.md` already records them from its side. This section is the same four items from M27's side, and the two texts agree.

**Order.** M26's three pull requests merge first, in order. M27 merges after M26 PR 3.

- M27 PR 1 may be developed once M26 PR 2 has merged, because M26 PR 2 is the last M26 change to `Server.single` and `Server.page` (it adds `pageCanonicalPath` and the posts-page branch), and PR 1 edits `single`. PR 1 does not merge until M26 PR 3 has, and it rebases onto M26 PR 3 first, because both edit `classifyPath` and `classifyPaginated`.
- M27 PR 2 branches from `main` after M26 PR 3 merges. Its `?p=` and `?page_id=` redirects sit in the same query-string branch of `serveHome` that M26 PR 3 wrote as an ordered sequence, and they call `pageCanonicalPath` from M26 PR 2.
- M27 PR 3 branches from `main` after PR 2. It depends on PR 1 only for the enricher wiring check (`requirePathDeps`) it must keep.

**Shared work, four items.**

1. **The query-string branch of `serveHome`.** The precedence on `/`, for both plans, is: `rest_route`, then `p` and `page_id`, then a valid `m`, then a non-empty `s`, then the static front page, then the recent-posts list. M26 PR 3 writes the sequence once, in `serveHome`, with a comment that names the M27 entries. M27 inserts its two cases (`serveQueryRedirect`, PR 2) at the marked place and extends `ParseDateQuery`. `rest_route` is not inserted into `serveHome`: it runs earlier, in a root middleware (`restRouteRewrite`, PR 2), so it comes before every key the handler reads and the order above holds. M27 PR 2 replaces the assertion in `TestNoRouteServesTheAdvertisedCommentLink` that pins `GET /?p=1` equal to `GET /`.
2. **`Server.pageCanonicalPath`.** M26 PR 2 adds `pageCanonicalPath(ctx, post, ancestry)`, which returns `/` for the static front page and `Structure.PagePath(ancestry)` otherwise. M27's `?page_id=ID` redirect and its `?p=ID` redirect for a page both call it, so a request for the front page's id redirects to `/` and never to the page's own path. When `s.pages` is nil the redirect uses `Structure.Canonical(post)`, whose page guard yields `/{slug}`.
3. **`routing.Structure` and `classifyPath`.** M26 PR 3 adds one row (`KindSearch`, row 7.4) and one accepted kind in `classifyPaginated`, and adds no field to `Structure` and no `Server` field that caches one. M27 PR 1 adds its token rows to the same function after M26 merges. For wide shapes it moves rows 7.2 and 7.4 above row 7 (Requirement 2.6), so `/search/foo/` stays a search under `/%category%/%postname%/`. M27 PR 3 replaces `Server.permalinks` and `RESTMapper.permalinks` by building new copies, and M26's code is safe under that because it reads `s.permalinks` inline and holds no copy.
4. **Static routes in `Server.Routes`.** M26 registers `POST /wp-login.php`, `GET /search/*` and the root `NotFound` in `Routes()`. None derives from the `Structure`. M27's reload re-runs `Routes()` on a copy of the `Server`, which re-registers them. `Routes()` stays the one place that builds the mux. M27 PR 2 adds one root middleware to it and no route.

M26's code must stay safe to copy: `Server` holds no mutex, no atomic and no once by value today, and the reload relies on that. A test in PR 3 asserts it (`go vet`'s copylocks check runs in the gate, and the test builds a copy and serves from both).

### Grounding against grimoire at `main` `a36abe1`

Each line below was read from the code, not recalled.

- **Tokens.** `routing.go` defines `token` (`tokLiteral`, `tokPostname`, `tokPostID`, `tokYear`, `tokMonth`, `tokDay`), `tokenNames` (the five spellings), `paramName`, `segment`, `Structure` (with unexported `segments`, `front`, `notes`, `customTypes`, `customTaxes`, `customNotes`), `Parse`, `leadingLiterals`, `ChiPatterns`, `Ref`, `DateRef`, `DateRef.Range`, `Match`, `Canonical`, `ParamsFromPath`, `SupportedTokens`, `fixedWidthInt`. `Parse` rejects an unrecognised `%…%` token and a structure with no `%postname%` or `%post_id%`, and returns a flat `Structure` with an error wrapping `ErrUnsupported`.
- **Classifier.** `Classify` strips a trailing `page/{n}` (`splitPageSuffix`), tries `classifyPaginated`, otherwise `classifyPath`. `classifyPath` rows: 1 empty path, 2-3 category base, 4 tag base, 5 author base, 6 date (when `servesDateArchives`), 6.5 custom archive, 7 the structure's own shape (`ParamsFromPath` then `Match`), 7.2 custom single and custom term, 7.5 two or more segments is `KindPage`, 8 one segment is a flat `KindPost`. `ParseDateQuery` accepts exactly 4, 6 or 8 digits. `DateQuery` is its inverse.
- **Canonical.** `Structure.Canonical(p domain.Post)` returns `PagePath(pageAncestryFor(p))` for a page, `"/" + p.Slug` when flat, otherwise the joined segments with a trailing slash when `TrailingSlash`. It reads `p.Date` without a time-zone conversion. `domain.Post.PageAncestry` is the existing transient field, filled by `Server.single` (through `s.pages.AncestryFor`) and `RESTMapper.postLink`.
- **Handlers.** `Server.single` resolves with `resolveSingle` (`BySlug` or `PublishedByID`, then the date-component check), then for a page computes the canonical from `s.pages.AncestryFor` and `PagePath`, otherwise compares `r.URL.Path` with `Canonical(post)` and calls `redirectCanonical`. `Server.page` walks `s.pages.Resolve(segments)`, handles `*content.PageMovedError`, and redirects when the path is not `PagePath(ancestry)`. `redirectCanonical` is `http.Redirect(..., 301)` with the raw query appended. `serveHome` handles `KindHome`, then `routing.ParseDateQuery(r.URL.Query().Get("m"))` for a zero target. `serveDateQuery` renders `date` with `ArchiveData` and sets `Link: rel="canonical"` when `DatePath` is non-empty.
- **Router.** `Server.Routes` builds one chi mux: `RequestLogger`, `Recoverer`, optional `SessionMiddleware`, `/healthz`, static, theme static, `/login`, `/logout`, `POST /comment`, uploads, `GET /` (`s.home`), `registerAdmin`, `registerREST` (the `/wp-json` subrouter, `restPreDispatch`), then every `contentPatterns(s.permalinks)` entry and, when `s.pages != nil`, `/{slug}/*`, all to `s.handler(s.resolve)`. `requireCustomDeps` and `requireArchiveDeps` panic on a missing dependency. `Routes` starts no goroutine and uses no `sync.Once`.
- **Content.** `content.PostService` (`BySlug`, `PublishedByID`, `DateArchive`), `content.TermService`, `content.LoadTermHierarchy(ctx, domain.TermReader, taxonomy)` and `TermHierarchy.Ancestry(id)`, `domain.PostTermsRepository.TermsForPost(ctx, postID, taxonomy)` (returns term ids in name order), `domain.TermReader.ListByTaxonomy`, `domain.UserRepository.ByID`, `content.OptionService.Get` and `GetErr`, `content.CustomPostService.AncestryFor`, `registry.Registry.PostType` (with `Public`).
- **REST.** `RESTMapper.postLink(ctx, p)` fills `PageAncestry` for a page and calls `Canonical`. `RESTMapper.Post`, `Page` and `CustomPost` call it through `restCommon`. `RESTMapper.PostLink` is the exported form (`rest_search.go`). `RESTMapper.CustomPostLink` returns `/?p={id}&post_type={name}` for an unrouted type. `commentLink` returns `/?p={post}#comment-{id}`. `Server.registerREST` mounts `/wp-json` only when `s.restMapper != nil`.
- **Startup.** `cmd/grimoire/main.go` calls `resolvePermalinks(ctx, options, log)`, `registry.Build(cfg.Content, permalinks)`, `buildHandler(deps)`, then runs `http.Server` and the scheduler under `signal.NotifyContext(SIGINT, SIGTERM)`. `buildHandler` (`assembly.go`) applies `deps.Permalinks.WithCustomTypes(reg.Routes())`, builds `restMapper` and the `web.Server` with `WithPermalinks(permalinks)` and ends with `.Routes()`.
- **Config.** `config.Config` has `Scheduler SchedulerConfig` whose `TrashPurgeIntervalSeconds *int` has `EffectiveTrashPurgeInterval()`, a YAML probe (`checkTrashPurgeIntervalYAML`) and a `Validate` rule. `Load` runs the probe, `yaml.Unmarshal`, `applyEnv`, `applyDefaults`, `Validate`.
- **Tests and harness.** `routing_test.go` (`TestParsePresets`, `TestParseUnsupported`, `TestMatchDigitWidths`, `TestCanonical`, `TestCanonicalIsFixedPoint`, `TestDateRefRange`), `classify_test.go`, `datequery_test.go` (`TestParseDateQuery_Accepts`, `_Rejects`, `_AcceptedImpliesRange`, `TestDateQuery_RoundTrip`), `web` helpers `newTestServerSeeded`, `newFullRouter`, `regressionStructures` and `canonicalForStructure` (`routes_regression_test.go`), `datequery_test.go` (`TestDateQueryServesArchive`, `TestDateQueryInvalidIgnored`, `TestDateQueryIgnoredElsewhere`), `rest_router_test.go`, `cmd/grimoire/permalinks_test.go`, `cmd/grimoire-cli/permalinks_test.go`, real-database tests `internal/routing/realdb_test.go` and `test/e2e/m9_permalinks_realdb_test.go` (gated on `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX`), `internal/web/testdata/wp/provenance.json`.

## Architecture

```mermaid
flowchart TD
    subgraph "PR 1: tokens"
        P[routing.Parse: ten tokens] --> S[Structure]
        S --> C[Canonical: pure]
        E[content.PostPathEnricher] --> T[domain.Post transient fields]
        T --> C
        SG[Server.single] --> E
        RM[RESTMapper.postLink] --> E
        S --> CL[Classify: wide-shape rows]
    end
    subgraph "PR 2: query routes"
        MW[restRouteRewrite middleware] -->|/wp-json route| REST[REST subrouter]
        MW -->|/index.php becomes /| H[home]
        H --> QR[serveQueryRedirect]
        QR --> PC[pageCanonicalPath, Canonical, CustomPostPath]
        H --> DQ[ParseDateQuery: time forms]
    end
    subgraph "PR 3: reload"
        W[permalinkWatcher: poll, SIGHUP] -->|GetErr x3| O[OptionService]
        W --> PA[routing.Parse, registry.Build]
        PA --> RB[Server.Rebuilt, RESTMapper.Reconfigured]
        RB --> RT[web.Reloadable.Swap]
        RT --> CUR[current http.Handler]
    end
```

One request, one path (unchanged shape): root middleware, chi route, `Server.handler`, `resolve`, classification, entity lookup, enrichment (new, only for wide structures), canonical redirect, render.

## Components and Interfaces

### PR 1 — tokens, `internal/routing/routing.go`, `classify.go`

New tokens: `tokHour`, `tokMinute`, `tokSecond`, `tokAuthor`, `tokCategory`, appended after `tokDay` so no value shifts. `tokenNames` gains `%hour%`, `%minute%`, `%second%`, `%author%`, `%category%`. `paramName` returns `hour`, `minute`, `second`, `author`, `category`.

`Parse` changes in two places:

- A structure with more than one `%category%` returns the flat `Structure` and an error wrapping `ErrUnsupported` that reads `token %category% may appear only once`.
- `SupportedTokens()` returns ten spellings. Nothing else in `Parse` changes: the "no identifying token" rule stays.

`Ref` gains fields, all additive:

```go
type Ref struct {
    // ...existing Slug, ID, Year, Month, Day
    Hour, Minute, Second int
    HasHour, HasMinute, HasSecond bool // 0 is a real hour, so presence is explicit
    Category []string // the path as requested, root first; empty when the structure has no %category%
    Author   string   // the requested nicename; empty when the structure has no %author%
}
func (r Ref) HasTime() bool { return r.HasHour || r.HasMinute || r.HasSecond }
```

`Match` handles the new tokens: `tokHour` accepts `fixedWidthInt(raw, 2)` in 0-23, `tokMinute` and `tokSecond` 0-59, `tokAuthor` a non-empty segment, `tokCategory` a non-empty string whose `/`-split parts are all non-empty. Unlike `%monthnum%`, hour 00 is valid, so the range check is `v < 0 || v > 23` and `ref.HasHour = true`.

`Canonical` handles them: `tokHour`, `tokMinute`, `tokSecond` write `fmt.Sprintf("%02d", p.Date.Hour())` and so on. `tokAuthor` writes `p.AuthorNicename`. `tokCategory` writes `strings.Join(p.CategoryAncestry, "/")`. When the field is empty, the segment and its slash are skipped (Requirement 1.5, 2.2), so the builder loop becomes `if value == "" { continue }` before `b.WriteByte('/')` for those two tokens. Two new transient fields on `domain.Post`, beside `PageAncestry`, with the same comment style:

```go
// CategoryAncestry and AuthorNicename are transient, non-persisted routing fields,
// filled by content.PostPathEnricher before Structure.Canonical runs.
CategoryAncestry []string
AuthorNicename   string
```

`Structure` gains two exported predicates, used to gate every extra query:

```go
func (s Structure) UsesCategory() bool // the structure contains tokCategory
func (s Structure) UsesAuthor() bool
func (s Structure) Wide() bool         // UsesCategory() || UsesAuthor()
```

`ChiPatterns`: for a structure without `%category%`, unchanged (the new fixed-count tokens are `{hour}`, `{minute}`, `{second}`, `{author}` params). For a structure with `%category%`, chi cannot express the path, so it returns the segments **before** the category token, then `/{category}` and `/*`, in both slash forms collapsed into the wildcard: `/%category%/%postname%/` yields `/{category}/*`; `/blog/%year%/%category%/%postname%/` yields `/blog/{year}/{category}/*`. A wildcard spans both slash forms, as the category archive wildcard does. The pattern collides with `/{slug}/*` (registered when `s.pages != nil`) at a parameter node; both go to `s.resolve`, so chi's silent choice is not observable (the router.go comment states this for the existing collisions). `TestChiPatternsCoverBothSlashForms` gets a row.

`ParamsFromPath`: for a structure with `%category%`, `len(parts) < len(s.segments)` fails, and otherwise the category consumes `len(parts) - len(s.segments) + 1` segments, joined by `/` under the key `category`. Without `%category%` the equal-count rule stays.

`classifyPath` — the wide-shape order. Today row 7 is followed by 7.2 (custom) and, after M26 PR 3, 7.4 (search). For a wide structure the order becomes **7.2, 7.4, 7**, then 7.5, 8. The two rows are extracted into one unexported helper, `classifyCustomAndSearch(segs, t) (Target, bool)`, that both orders call, so there is one copy of each row. A non-wide structure keeps **7, 7.2, 7.4, 7.5, 8**. The decision is a single `if s.Wide()` in `classifyPath`. Why only wide: row 7 for a wide structure claims every path with enough segments, so rows placed after it never run. WordPress orders its search and custom-type rules before the post rules (`WP_Rewrite::rewrite_rules`, `$search_rewrite`, then `$post_rewrite`, then the extra permastructs for `use_verbose_page_rules` aside). The page case is the handler's job (below).

The classifier stays a pure function of the path and the `Structure`.

### PR 1 — `content.PostPathEnricher`, `internal/content/postpath.go` (new)

```go
type PostPathEnricher struct {
    terms domain.PostTermsRepository
    hier  domain.TermReader
    users domain.UserRepository
    opts  *OptionService
}
func NewPostPathEnricher(terms domain.PostTermsRepository, hier domain.TermReader, users domain.UserRepository, opts *OptionService) *PostPathEnricher
func (e *PostPathEnricher) Enrich(ctx context.Context, st routing.Structure, p *domain.Post) error
```

Behavior:

1. `if !st.Wide() || p.Type != "post" { return nil }`. No query runs for a structure that does not use the tokens (Requirement 2.10) or for a page (a page is exempt from the structure).
2. If `st.UsesCategory()`: `ids, err := e.terms.TermsForPost(ctx, p.ID, TaxonomyCategory)`; take the **minimum** id (not the first returned: the repository orders by name), which is what makes the choice independent of the database's row order (Requirement 2.9). When `ids` is empty, `n, _ := strconv.ParseInt(e.opts.Get(ctx, "default_category"), 10, 64)` and use `n` when `> 0`. Load the hierarchy with `LoadTermHierarchy(ctx, e.hier, TaxonomyCategory)`, and set `p.CategoryAncestry = h.Ancestry(id)`. An id the graph does not contain yields `nil`, which `Canonical` skips.
3. If `st.UsesAuthor()`: `u, err := e.users.ByID(ctx, p.Author)`; `errors.Is(err, domain.ErrNotFound)` leaves `AuthorNicename` empty and is not an error; any other error is returned. Set `p.AuthorNicename = u.Nicename`.
4. A **request-scoped memo** removes repeated reads inside one request. `content.WithPostPathMemo(ctx) context.Context` installs a `*postPathMemo` (a map of hierarchy by taxonomy, one `*TermHierarchy`, `default_category` and nicename by user id) under a private context key; `Enrich` uses it when present and works without it. `restPreDispatch` (`rest_router.go`) and `Server.handler`'s wrapper install it, so a REST collection of 100 posts loads the hierarchy once. Without the memo each call costs one `ListByTaxonomy` read.

`func (e *PostPathEnricher) EnrichAll(ctx, st, posts []domain.Post) error` calls `Enrich` for each `posts[i]` and is used by no caller in this milestone beyond tests; it exists so M28's feeds and sitemaps (which list many posts) do not reinvent it. If that is a YAGNI concern for the reviewer, drop it: nothing else depends on it.

### PR 1 — handler wiring, `internal/web`

- `Server` gains `postPaths postPathEnricher` (an interface with `Enrich`, for fakes), and `func (s *Server) WithPostPaths(e postPathEnricher) *Server`.
- `Routes()` calls `s.requirePathDeps(s.permalinks)` next to `requireArchiveDeps`: when `s.permalinks.Wide()` and `s.postPaths == nil` it panics with `web: Routes serves a permalink structure with %category% or %author% but the Server has no PostPathEnricher: call Server.WithPostPaths(content.NewPostPathEnricher(...)), or every post request will 500`. The panic matches the posture of the two existing checks.
- `Server.single`, after `resolveSingle` and the page branch, calls `s.postPaths.Enrich(ctx, s.permalinks, &post)` (only when `s.permalinks.Wide()`) and returns its error. Then `Canonical(post)` and the existing comparison. The page branch gains one case: when `s.permalinks.Wide()` and the resolved row is a page and the request path has two or more segments, `single` returns `s.page(w, r, routing.Target{Kind: routing.KindPage, Segments: <the request's segments>})` when `s.pages != nil`, so the M15 walk decides (Requirement 2.7). The segments come from the request path with the same `pathSegments` rule the classifier uses; an exported `routing.PathSegments(path string) []string` wraps it (the function is unexported today).
- `Server.resolveSingle` compares the new time components next to the date ones: `ref.HasHour && ref.Hour != d.Hour()`, and so on, returning `domain.ErrNotFound`. Category and author are not compared there (Requirement 1.4, 2.4).
- `internal/web/rest_envelope.go`, `rest_search.go`: no change; they call `RESTMapper.PostLink`.

### PR 1 — REST, `internal/content/rest.go`

`RESTMapper` gains `postPaths *PostPathEnricher` and `func (m *RESTMapper) WithPostPaths(e *PostPathEnricher) *RESTMapper`. `postLink` calls `m.postPaths.Enrich(ctx, m.permalinks, &p)` for a non-page row when `m.postPaths != nil`, and on error leaves the transient fields empty so `Canonical` degrades instead of failing the response, exactly as it does for a page-ancestry error (the existing doc comment says why: a link field should not 500 a response). `p` is a value parameter, so the mutation is local.

### PR 1 — startup and CLI, `cmd/grimoire`, `cmd/grimoire-cli`

- `resolvePermalinks` needs no logic change. Its `supported_tokens` attribute reads `routing.SupportedTokens()`, so the log line updates by itself. The tests in `cmd/grimoire/permalinks_test.go` that use `/%category%/%postname%/` and `/%author%/%postname%/` as the unsupported examples change to a structure that is still unsupported (`/%year%/%tag%/%postname%/`, and a structure with two `%category%` tokens).
- `cmd/grimoire-cli/permalinks.go` prints the same `routing.SupportedTokens()` list. Its test (`cliStructCategoryAndName`) changes the same way.
- `cmd/grimoire/assembly.go`: `buildHandler` builds `content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)` and passes it to both `restMapper.WithPostPaths` and `Server.WithPostPaths`.
- The `routing.go` package comment ("%category% and %author% are out of scope") is rewritten.

### PR 2 — time forms of `?m=`, `internal/routing/classify.go`, `routing.go`

```go
type TimeLevel uint8
const (TimeNone TimeLevel = iota; TimeHour; TimeMinute; TimeSecond)

type DateRef struct {
    Year, Month, Day     int
    Hour, Minute, Second int
    Level                TimeLevel // TimeNone for every form that exists today
}
```

All existing literals in the repository are keyed (`routing.DateRef{Year: 2024, Month: 5}`), so the new fields do not break them; a grep in task 7.1 confirms it.

- `ParseDateQuery(s)`: lengths 4, 6, 8 unchanged; 10, 12 and 14 add hour, minute, second. The new components use `fixedWidthInt(…, 2)`, hour `<= 23`, minute and second `<= 59`. `Level` is set from the length. The calendar check still goes through `Range`.
- `DateRef.Range`: when `Level != TimeNone`, `Day` must be non-zero (a time without a day names nothing); the interval is `time.Date(Y, M, D, h, m, s, 0, time.UTC)` to `+1h`, `+1m` or `+1s`. The `time.Date` read-back check covers the new components too.
- `DateQuery(d)`: writes the matching number of digits; it stays the inverse of `ParseDateQuery`.
- `DatePath(d)` returns `""` when `d.Level != TimeNone`: there is no path form, and `""` is the existing signal (`serveDateQuery` already has an `else` branch for it).
- `dateHeading(d, start)` (`content/post.go`): hour `2 January 2006, 15:00`, minute `2 January 2006, 15:04`, second `2 January 2006, 15:04:05`.
- `serveDateQuery`: no structural change. For a time form `DatePath` is `""`, so the existing `else` branch sets `baseURL = "/?m=" + routing.DateQuery(d)`, builds `?m=…&page=N` links and sets no `Link` header. Task 7.2 adds the assertion; `TestDateQueryInvalidIgnored` has `?m=2024051712` in its invalid list and that entry moves to the valid list.
- Time basis: `Range` builds UTC bounds and `formatTS` is the identity on them, as `DateRef.Range`'s comment explains; `post_date` is read as UTC wall-clock time. A time archive therefore uses the stored local time, like every other date archive here.

### PR 2 — `?p=` and `?page_id=`, `internal/web/queryredirect.go` (new)

`serveHome` calls, for a zero target (`t.Kind == routing.KindNone`) and before the `m` branch:

```go
if handled, err := s.serveQueryRedirect(w, r); handled || err != nil { return err }
```

M26 PR 3's ordered sequence has a marked slot for it. The function:

```go
// queryID returns the first value of key as a positive int64, or false.
func queryID(q url.Values, key string) (int64, bool)

func (s *Server) serveQueryRedirect(w http.ResponseWriter, r *http.Request) (bool, error)
```

1. `q := r.URL.Query()`. If `id, ok := queryID(q, "p")`: resolve with `s.queryPostTarget(ctx, id)`. Else if `id, ok := queryID(q, "page_id")`: `s.posts.PublishedByID(ctx, id, "page")`. Else return `false, nil`.
2. `queryID` accepts only `^[0-9]{1,18}$` and a value `> 0`. It does not use `url.Values.Get` alone: `Get` returns the first value, which is the rule (Requirement 4.5).
3. `queryPostTarget` looks up `PublishedByID(ctx, id, types...)` with `types = {"post", "page"} + the names of registered post types with Public == true` (from `s.registry`, when non-nil). Not found or filtered out: `domain.ErrNotFound` (a `404`, not an ignored key: the key was valid). The canonical path:
   - type `post`: `s.postPaths.Enrich(ctx, s.permalinks, &post)` when wide, then `s.permalinks.Canonical(post)`.
   - type `page`: ancestry from `s.pages.AncestryFor(ctx, post.ID)` when `s.pages != nil`, then `s.pageCanonicalPath(ctx, post, ancestry)` (M26 PR 2). When `s.pages == nil`, `s.permalinks.Canonical(post)`.
   - a registered public custom type: `s.customPosts.AncestryFor(ctx, typeName, post.ID)` then `s.permalinks.CustomPostPath(typeName, ancestry)`; an empty path is `ErrNotFound`. The type of the row picks the branch; the request's `post_type` value never does (it is only dropped from the target).
4. The target is built by `s.redirectDropping(w, r, canonical, "p", "post_type", "page_id")`: a variant of `redirectCanonical` that removes the named keys from the **raw** query and keeps every other byte, in order. It splits `r.URL.RawQuery` on `&`, drops a piece whose key (the part before the first `=`, percent-decoded with `url.QueryUnescape`, a decode error keeping the piece) is in the drop set, and re-joins. The comment in `redirectCanonical` explains why re-encoding is not used. `http.Redirect(w, r, target, 301)`.
5. `p` wins over `page_id` (Requirement 4.2). Both keys are dropped for a `p` redirect only when they are consumed: a `p` redirect drops `p` and `post_type`, and leaves `page_id` in place, as WordPress does.

`TestNoRouteServesTheAdvertisedCommentLink` changes: its block (1) now asserts that `GET /?p=1` answers `301` to `canonicalForStructure[structure]` for post 1, and the `/?p=1#comment-101` link still resolves to the post (a `301` and a fragment kept by the client). Blocks (2) and (3), the `commentRouteAbsenceCases` paths, stay as they are.

### PR 2 — `rest_route` and `/index.php`, `internal/web/restroute.go` (new)

A root middleware, registered in `Routes()` after `Recoverer` and before `SessionMiddleware`:

```go
func (s *Server) restRouteRewrite(next http.Handler) http.Handler
```

For every request:

1. If `r.URL.Path == "/index.php"`, serve as `/`: clone the request (`r.Clone(ctx)`), set `URL.Path = "/"` and clear `RawPath`. (No redirect; Open question 8.)
2. If the (possibly rewritten) path is `/` and the query has a `rest_route` key **and** `s.restMapper != nil`:
   - a key that starts with `rest_route[` (an array value): write the REST error `rest_path_invalid_type` with `400` through `writeRESTError`, and stop (`rest_api_loaded` returns that for a non-string value). A repeated plain `rest_route` key uses the first value;
   - `route := strings.TrimRight(q.Get("rest_route"), "/")`; the value is first passed through no other decoding (`url.Values` already decoded it once); an empty value skips the rewrite, and an empty `route` after trimming becomes `/`;
   - if `route != "/"` and (`!strings.HasPrefix(route, "/")` or a segment of `route` equals `..`), write `404 rest_no_route` through `writeRESTError` and stop;
   - otherwise clone the request with `URL.Path = "/wp-json" + route` (`/wp-json/` for `/`), `RawPath = ""` and a `RawQuery` that is the original with the `rest_route` pieces removed by the same raw-preserving helper as `redirectDropping`, and call `next` with the clone.
3. Otherwise call `next` unchanged.

Because the rewrite runs before routing, chi routes the clone like any `/wp-json` request: the `/wp-json` group's own `ApplicationPasswordAuth` and `SessionMiddleware` run, the method is preserved, and the response is byte-identical to the pretty-URL request. `RequestLogger` runs first, so the log line shows the original URL. `route` cannot reach `/admin`, `/login` or any other route: the prefix is fixed, and `..` is refused.

REST responses keep their `/wp-json/...` `_links` and `link` values. WordPress's own responses under `?rest_route=` carry `?rest_route=` links on a plain-permalink site. A client that follows the links works with both (documented, Requirement 5).

### PR 3 — swap, `internal/web/reload.go` (new), `router.go`, `internal/content/rest.go`

```go
// Reloadable serves the handler most recently stored in it.
type Reloadable struct{ h atomic.Pointer[http.Handler] }
func NewReloadable(h http.Handler) *Reloadable
func (r *Reloadable) ServeHTTP(w http.ResponseWriter, req *http.Request) // loads once, serves
func (r *Reloadable) Swap(h http.Handler)

// Rebuilt returns a copy of the Server that serves st. The receiver is not modified.
func (s *Server) Rebuilt(st routing.Structure) *Server
// Reconfigured returns a copy of the mapper with st. The receiver is not modified.
func (m *RESTMapper) Reconfigured(st routing.Structure) *RESTMapper
```

`Rebuilt` copies the struct (`c := *s`), sets `c.permalinks = st`, and when `s.restMapper != nil` sets `c.restMapper = s.restMapper.Reconfigured(st)`. A copy is correct because the `Server` holds only pointers to shared, safe services plus the one `Structure` value, and the per-request state lives on the stack. Everything the handlers read of the structure is read through `s`, and `c.Routes()` builds a new mux whose route closures are bound to `c`. A request that began on the old handler keeps the old `*Server` and the old `*RESTMapper`, so a response never mixes two structures (Requirement 7.9). `Reloadable.ServeHTTP` loads the pointer once per request.

### PR 3 — watcher, `cmd/grimoire/permalink_watch.go` (new), `main.go`, `assembly.go`

`buildHandler`'s body moves into `buildServer(deps) (*web.Server, *content.PostWriteService, error)`, which returns the `*web.Server` before `.Routes()`. `buildHandler` becomes `buildServer` plus `.Routes()`, so its signature and every existing assembly test are unchanged. `main` calls `buildServer`, builds `rel := web.NewReloadable(srv.Routes())`, uses `rel` as `http.Server.Handler`, and starts the watcher.

```go
type permalinkKey struct{ structure, categoryBase, tagBase string }

type permalinkWatcher struct {
    opts    *content.OptionService
    cfg     config.ContentConfig
    reg     *registry.Registry
    srv     *web.Server        // the server the current handler was built from
    rel     *web.Reloadable
    log     *slog.Logger
    applied permalinkKey       // the key of the current handler
    failed  *permalinkKey      // the last key that was refused, so a bad value is logged once
}

func (w *permalinkWatcher) Check(ctx context.Context) error          // one poll
func (w *permalinkWatcher) Run(ctx context.Context, every time.Duration, hup <-chan os.Signal)
```

`Check`:

1. Read the three options with `opts.GetErr`. Any error: log `WARN permalink reload: reading options failed`, return it, change nothing.
2. If the key equals `applied`, return nil. If it equals `*failed`, return nil (already reported).
3. `st, err := routing.Parse(key.structure, key.categoryBase, key.tagBase)`. A non-nil error (unsupported) refuses (Open question 1): log `ERROR`, record `failed`, return.
4. `registry.Build(w.cfg, st)` validates the configured content types against the new structure. An error refuses the same way. Its result is discarded: the registry the server holds is unchanged and `reg.Routes()` does not depend on the structure.
5. `st = st.WithCustomTypes(w.reg.Routes())`, as `buildServer` does.
6. `next := w.srv.Rebuilt(st)` and `h, err := safeRoutes(next)`, where `safeRoutes` calls `next.Routes()` under `recover` and turns a panic (a missing dependency) into an error. An error refuses.
7. `w.rel.Swap(h)`; `w.srv = next`; `w.applied = key`; `w.failed = nil`. Log the old and new `Raw`, bases, trailing slash at `INFO`, and `logPermalinkNotes(log, st)` at `WARN`.

`Run` selects on a `time.Ticker` (not created when `every <= 0`), the `hup` channel and `ctx.Done()`, and calls `Check`. `signal.Notify(hup, syscall.SIGHUP)` is set in `main`; the channel is buffered by one. The watcher runs in the goroutine group that `main` already cancels with its signal context, so a shutdown stops it.

Because `Check` reads options through the same `*content.OptionService` the server uses, a reload picks up a change made by WordPress on a shared database. `Check` is not concurrency-safe by itself; `Run` is the only caller, and tests call `Check` directly.

### PR 3 — configuration, `internal/config/config.go`

```go
type PermalinksConfig struct {
    // ReloadIntervalSeconds is how often the server re-reads permalink_structure,
    // category_base and tag_base. nil means the default (60); 0 turns polling off
    // (SIGHUP still reloads).
    ReloadIntervalSeconds *int `yaml:"reload_interval_seconds"`
}
func (p PermalinksConfig) EffectiveReloadInterval() time.Duration
```

`Config` gains `Permalinks PermalinksConfig` with tag `yaml:"permalinks"`. `checkReloadIntervalYAML(raw)` mirrors `checkTrashPurgeIntervalYAML` (a non-integer value names the key). `Validate` rejects a negative value: `config: permalinks.reload_interval_seconds must be zero or a positive integer, got %d`. The default constant is `DefaultReloadIntervalSeconds = 60`.

## Data Models

No table, column or index is added. Rows read:

| Table | Columns | By |
|---|---|---|
| `{prefix}posts` | `ID`, `post_author`, `post_date`, `post_name`, `post_type`, `post_status`, `post_parent` (existing reads) | `PostRepo`, `PageService` |
| `{prefix}term_relationships`, `{prefix}term_taxonomy`, `{prefix}terms` | `term_id`, `parent`, `slug`, `taxonomy` | `PostTermsRepository.TermsForPost`, `TermReader.ListByTaxonomy` |
| `{prefix}users` | `ID`, `user_nicename` | `UserRepository.ByID` |
| `{prefix}options` | `permalink_structure`, `category_base`, `tag_base`, `default_category` (read) | `OptionService` |

Nothing is written.

## Error Handling

| Condition | Status | Body or behavior |
|---|---|---|
| `GET /?p=ID`, published, canonical path known | 301 | `Location` is the canonical path; `p` and `post_type` dropped; other query bytes kept |
| `GET /?p=ID`, absent, draft, trashed, private, other type, unrouted custom type | 404 | `Not Found` (theme `404` when M26 has shipped it) |
| `GET /?p=abc`, `?p=0`, `?p=-1`, `?p=`, `?p=1.5` | 200 | the home page, as today |
| `GET /?page_id=ID`, published page | 301 | `Location` is `pageCanonicalPath`; `/` for the front page |
| `GET /?page_id=ID`, a post or absent | 404 | as above |
| Wrong category or author chain, flat form, wrong trailing slash | 301 | `Location` is `Canonical`; query kept |
| Wrong year, month, day, hour, minute or second | 404 | as today for the date components |
| Enrichment read fails on the public path | 500 | `Internal Server Error` |
| Enrichment read fails in REST | 200 | the item is returned with the degraded link |
| `?rest_route=/wp/v2/posts` | as `/wp-json/wp/v2/posts` | status and body of that route |
| `?rest_route=wp/v2/posts`, `?rest_route=/a/../b` | 404 | `rest_no_route` (REST error JSON) |
| `?rest_route[]=x`, `?rest_route[k]=x` | 400 | `rest_path_invalid_type` |
| `?rest_route=` | 200 | the home page, as today |
| `?m=2024051712` and the 12- and 14-digit forms, valid | 200 | `date` archive, no `Link` header |
| `?m=2024051725`, `?m=20240517126x` | 200 | the home page, as today (ignored) |
| Reload: unsupported structure, `registry.Build` error, panic in `Routes()`, option read error | n/a | current handler kept, `ERROR` or `WARN` logged, retried on change |
| Config `permalinks.reload_interval_seconds: -1` or `1.5` | startup failure | `config: permalinks.reload_interval_seconds must be …` |

## Testing Strategy

- **Unit (`internal/routing`).** `TestParseTokens` (all ten, each alone with `%postname%`, order variants, two `%category%` rejected with its message, the unsupported-token message names only the remaining unsupported ones, `/index.php/…` fronts). `TestMatchTimeTokens` (00, 23, 24, 59, 60, one digit, three digits, letters). `TestCanonicalTokens` (author, hour, minute, second, category with and without ancestry, empty fields skip the segment, `TrailingSlash`). `TestCanonicalClassifyRoundTrip` (a seeded `testing/quick` property: for any slug, nicename, ancestry of safe slugs and any time, `Classify(Canonical(p))` is a `KindPost` whose `Ref` equals the fields `Canonical` wrote, and `Canonical` is a fixed point). `TestChiPatternsCategory`, `TestParamsFromPathCategory` (1, 2 and 5 category segments, trailing slash, double slash), `TestClassifyWideOrder` (custom single, search (after M26), nested page, `/category/x`, `/tag/x`, `/author/x`, `/2024/05` date, a path that is a plain two-segment post, all under `/%category%/%postname%/` and `/%author%/%postname%/`; and the same paths under a non-wide structure to show the order did not move). `TestParseDateQueryTime` (accepts 10, 12, 14; rejects 11, 13, 15, `2024051724`, `20240517126`, `2024051712 `, non-ASCII digits), `TestDateRefRangeTime` (hour, minute, second, a leap day at 23:59:59, impossible dates), `TestDateQueryRoundTripTime`, `TestDatePathTimeIsEmpty`.
- **Unit (`internal/content`).** `postpath_test.go` over fake `PostTermsRepository`, `TermReader` and `UserRepository`: lowest id wins whatever order the repository returns, a nested category yields `parent/child`, the default category applies, an unknown id yields no segment, a missing author is not an error, a repository error is, no query runs for a structure that is not wide or for a page, the memo removes repeated hierarchy reads. `rest_postpath_test.go`: `RESTMapper.postLink` for a `%category%` structure, the degraded link on an enricher error. `TestDateHeadingTime`. `config` tests for the key (missing, `0`, `60`, `-1`, `1.5`, `"x"`).
- **Handler (`internal/web`).** `permalinks_tokens_test.go`: for `/%category%/%postname%/`, `/%author%/%postname%/`, `/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%postname%/` and a mixed one, over the fixture database (`newFullRouter` and a seed helper that files post 1 under a nested category): the canonical path answers `200`, the flat form, a wrong category, a wrong author, a missing trailing slash and a one-segment category each answer `301` to it with the query kept, a wrong time component answers `404`, a nested page answers through `Server.page`, a custom type single is not swallowed, `GET /search/x/` still reaches the search handler (after M26). `regressionStructures` gains the new structures and `canonicalForStructure` their paths. `queryredirect_test.go`: `?p=` for a post, a page, the front page, a custom type, an unrouted type, a draft, a trashed row, a missing id, every invalid value, repeated `p`, `p` with `page_id`, with `post_type` and with other keys in odd encodings (`?s=caf%C3%A9%20au%20lait&p=1` keeps `s` byte for byte), under every `regressionStructures` entry, plus `HEAD` is not claimed. `restroute_test.go`: `?rest_route=/wp/v2/posts` equals `/wp-json/wp/v2/posts` byte for byte (anonymous, with an Application Password, with a session), `POST` to create a post, the extra query keys, `rest_route=/`, trailing slash, the three error rows, `/index.php` equals `/`, `/index.php?p=1`, and no REST server configured. `datequery_test.go` gains the time forms in `TestDateQueryServesArchive` and `TestDateQueryLinksAndPagination`, and the invalid list loses `?m=2024051712`.
- **Reload (`internal/web`, `cmd/grimoire`).** `reload_test.go`: `Reloadable` under `go test -race`: sixteen goroutines issue requests while the test swaps between two handlers 500 times; every response matches one of the two bodies in full, never a mix. `Server.Rebuilt` serves new URLs and leaves the old `Server` untouched (`TestRebuiltDoesNotMutateReceiver`). A copy test builds `*s` and serves from both. `permalink_watch_test.go` (`cmd/grimoire`): a SQLite fixture through `buildServer`; `Check` with the option unchanged does nothing; change `permalink_structure` through the option writer and call `Check`: the next request answers at the new URL and the old URL `301`s; a bad structure, a failing `registry.Build` (a custom type whose slug collides with the new front) and an option-read error keep the old handler and log once each; `SIGHUP` through the channel triggers `Run`'s check; `interval 0` creates no ticker. A `testing/quick` property pins that for any generated sequence of structures, the handler after each `Check` equals a handler built from scratch for the last accepted one (compare the canonical paths of the fixture rows).
- **Wiring (`cmd/grimoire`).** `assembly_tokens_test.go` drives `buildHandler` on SQLite: a `%category%` structure serves and redirects; `assembly_queryroutes_test.go`: `?p=`, `?page_id=` and `?rest_route=` through the real assembly, including REST `link` values for each new token.
- **Real database.** `test/e2e/m27_realdb_test.go`, read-only, gated on `GRIMOIRE_TEST_WP_DSN` and `GRIMOIRE_TEST_WP_PREFIX` (skips without the DSN; validates the prefix as `m22_trash_realdb_test.go` does). For every published post of the dev database it runs the enricher under `/%category%/%postname%/`, `/%author%/%postname%/` and `/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%postname%/`, builds `Canonical`, classifies it back and resolves it through the handler, requiring `200` and no redirect; it lists posts with several categories and checks the lowest-`term_id` rule against a direct query; for each published page it checks that `?page_id=` and `?p=` land on the page's path. Nothing is written.
- **Golden and captured output.** Captured, privacy-redacted WordPress output for PR 1 goes to `internal/web/testdata/wp/permalinks_category.json` (the `link` of a sample of posts under `/%category%/%postname%/`, with their category ancestry and author nicename) with an entry in `provenance.json`. A test compares grimoire's computed link for the same seeded rows. Without a capture the PR description says so (Open question 13). `TestBuiltinGolden`, `TestGoldenIndex`, `TestGoldenSingle` and `TestGoldenCategory` pass unmodified in every gate.
- **Cross-vendor.** No storage change, no new port: the enricher uses `TermsForPost`, `ListByTaxonomy` and `ByID`, all covered by the existing contracts. The cross-vendor suite is not part of this milestone's gate. The real-database test above runs on the MySQL dev stack, and CI runs the SQLite suite.

## Delivery

Three pull requests, in order, each with its own gate (`tasks.md`). Rollback of any PR is a revert: no migration, no data in a new shape. PR 1's behavior change is visible only to a site whose structure uses a new token (it was flat before) and to the diagnostic text. PR 2's behavior change is visible to `GET /?p=…`, `?page_id=…`, `?rest_route=…` and the new `?m=` lengths, all of which render the home page today. PR 3 adds a goroutine and a configuration key with a safe default; setting `permalinks.reload_interval_seconds: 0` removes the poll.

## Decisions awaiting sign-off

The thirteen open questions in `requirements.md` each have a default that the tasks implement. Questions that change a task: 1 (task 13.2), 2 (tasks 11.1, 11.2), 5 (task 7.2), 6 (task 7.2), 7 (task 8.2), 8 (task 8.2), 9 (task 1.2), 10 (task 3.2), 11 (task 3.4), 13 (task 3.5). Questions 3, 4 and 12 change no task: 4 changes one roadmap row (task 9.3).

## Risks

- **A site that was flat becomes structured.** A site whose structure used a new token served flat `/{slug}` URLs with a `WARN` and 404s for its published URLs. After PR 1 it serves them. That is the fix, and it is visible: URLs change from `404` to `200`, and the flat form `301`s to the canonical one.
- **Wide shapes and the classifier.** Row 7 of a wide structure claims every path with enough segments. The plan moves rows 7.2 and 7.4 above it, hands pages to `Server.page`, and keeps rows 2-6.5 first. What it cannot do without a database is know that a first segment is a category, so a category slugged like a registered custom type's rewrite slug is shadowed by the type (the reverse of the archive-base rule). The docs list it.
- **Query cost.** A wide structure adds one `TermsForPost` read, one `ListByTaxonomy` read and one user read per post link. REST already does two `TermsForPost` reads per item. The request-scoped memo removes the repeated hierarchy and user reads. A structure without the tokens adds no query.
- **Default category and ordering.** `TermsForPost` returns ids in name order. The enricher takes the minimum id, so the result does not depend on it. WordPress's `post_link_category` filter (used by SEO plugins) cannot apply: no plugin runs.
- **Reload and `registry.Build`.** A reload that fails validation is refused and logged once. An operator who fixes the option sees the next poll apply it. An operator who expected a flat fallback does not get one (Open question 1).
- **Handler swap.** A request that started before the swap finishes on the old handler. The old handler is garbage collected when its last request ends. `Server` must stay copyable: a later milestone that adds a mutex by value to `Server` breaks `Rebuilt`; the copy test and `go vet` catch it.
- **`rest_route` and authentication.** The rewrite happens before routing, so the `/wp-json` group's authentication runs as for a pretty URL. A REST client that sends an Application Password to `/?rest_route=` is authenticated the same way. No new bypass exists, and `..` and a missing leading slash are refused.
- **`?p=` as an oracle.** The `301` versus `404` answer reveals that an id is a published row. That is already public through the site and REST. A draft's id gets `404`, unlike WordPress.
- **`/index.php`.** A post slugged `index.php` would be unreachable at its flat path. WordPress cannot have that slug either, since `index.php` is a real file at the site root.
- **Plain-permalink canonical.** On a Flat site `?p=ID` redirects to `/{slug}`, because that is grimoire's canonical for a Flat structure. WordPress keeps `?p=ID` as canonical for plain permalinks. Documented.
- **Capturing WordPress output.** No running WordPress was queried while writing this plan. The `%category%` regex and the category link shape come from reading code. Task 3.5 settles them; without it the tests rely on this document.

## Traceability

| Requirement | Design section |
|---|---|
| 1 | PR 1 tokens; `Ref`; `Canonical`; `Server.resolveSingle` |
| 2 | PR 1 `ChiPatterns`, `ParamsFromPath`, wide-shape order, `content.PostPathEnricher`, handler wiring, REST |
| 3 | PR 1 startup and CLI; `requirePathDeps`; merge order and shared work |
| 4 | PR 2 `serveQueryRedirect`, `redirectDropping`; shared items 1 and 2 |
| 5 | PR 2 `restRouteRewrite`; shared item 4 |
| 6 | PR 2 time forms |
| 7 | PR 3 `Reloadable`, `Rebuilt`, `Reconfigured`, `permalinkWatcher`, configuration |
| 8 | `tasks.md` documentation and gate tasks |

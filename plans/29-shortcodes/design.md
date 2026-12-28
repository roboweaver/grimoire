# M29 — Shortcodes: Design

## Overview

Add a compiled Go shortcode registry and a scanner that follows WordPress's grammar, run it as the priority-11 stage of the content pipeline M28 creates, and ship `caption`, `gallery`, `audio`, `video` and `embed` (link only) on top. Output of every handler is sanitized at tier B before it reaches the page. No PHP, no cgo, no new dependency, no outbound request, no schema change.

**Size:** M. **Two PRs.** PR 1: parser, registry, stage, wiring, excerpts, docs. PR 2: the core shortcodes, goldens, docs. PR 1 changes no storage code and PR 2 changes none either (Open question 9, default).

### Merge order and shared work with M28

M28 merges before M29. Both milestones touch how stored `post_content` becomes output HTML, so the work is split as follows. M28's `design.md` carries the mirror of this section; the two must agree.

| # | Shared item | Who creates it | How M29 uses it |
|---|---|---|---|
| 1 | `content.ContentPipeline`, `content.ContentStage` (`Name`, `Priority`, `Run func(ctx, string) string`), `content.NewContentPipeline()`, `(*ContentPipeline).With(stage)`, `(*ContentPipeline).Render(ctx, s) string`, and the priority constants `StagePriorityBlocks` (10), `StagePriorityShortcodes` (11), `StagePriorityImages` (12), in `internal/content/pipeline.go` | **M28 PR 1** | M29 adds one stage at priority 11 with `With`, in `cmd/grimoire/assembly.go`, and calls `Render` from the front-end `postView` path. |
| 2 | `content.HookTheContent` = `"content.the_content"` (`extensions.ApplyFilters[string]`), run last by `Render` | **M28 PR 1** | Not used by core shortcodes. They are a registry stage, so an extension's filter sees expanded text. |
| 3 | `content.FeedContext(ctx)` and `content.IsFeed(ctx)` | **M28 PR 1** | Handlers read `IsFeed`: `gallery` returns a link list, `audio` and `video` return a link, nothing returns an iframe, a script, player markup or a relative URL. |
| 4 | `content.Excerpt` and `shortcodeRE` (`internal/content/excerpt.go`) | exists; **M28 does not change it** | M29 replaces `shortcodeRE` with the registry-aware `shortcode.Strip`. Feed summaries call `content.Excerpt` only, so the change reaches feeds with no feed change. M28's `TestFeedExcerptStripsBracketedText` pins today's behavior; M29 updates it in the PR that changes `Excerpt`. |
| 5 | The protected-row gate: feed handlers never call `Render` for a locked row | **M28** | Shortcode code runs only inside `Render`, so a locked row's shortcodes never execute in a feed. On the front end the existing `Server.postViewWith` blanks `Content` before `postView`; M29 keeps that order. REST keeps its own gate in `RESTMapper.restCommon`. |
| 6 | Front-end use of the pipeline (`postView` in `internal/web/view.go`) | **M29** | M28 leaves the front end casting raw `p.Content`. M29 changes `postView`; the front end then also strips block comments, which is a visible HTML change. |
| 7 | `Server.WithContentPipeline`, `RESTMapper.WithContentPipeline`, and the one pipeline `cmd/grimoire/assembly.go` builds for both | **M28 PR 1** | M29 adds its stage to that pipeline in one place. |
| 8 | `Server.itemFor` (the single feed-item builder named in M28's Risks) | **M28 PR 1** | M29 adds two lines before `Render`: `shortcode.WithPost(ctx, p.ID)` and `shortcode.WithBaseURL(ctx, s.feedBase(r))`. |

Rules that keep the two plans consistent:

- **Stage order** follows WordPress's priorities (`the_content`: `do_shortcode` at 11, `wp_filter_content_tags` at 12): strip block comments (10), shortcodes (11), REST-only image rewrite (12), then the `content.the_content` filter. grimoire has no `wpautop` or `wptexturize`, so there is no `shortcode_unautop` stage to add.
- **Feeds and REST get the same text.** A feed's `content:encoded` and REST `content.rendered` differ only by the REST image stage.
- **M29 PR 1 branches after M28 PR 1 merges.** `internal/shortcode` and the `pkg/extensions` registration (phases 1 and 2) have no M28 dependency and can be built first. Phases 3 and 4 rebase onto `main` after M28 PR 1. M28 PR 2 and PR 3 do not depend on M29.
- **`Excerpt` signature.** Neither milestone changes `content.Excerpt(p domain.Post) string`. M29 changes its body only.

### Grounding against grimoire at `main` `a1c7a6e`

| Piece | Today | Used by M29 as |
|---|---|---|
| `content.Excerpt`, `shortcodeRE` (`internal/content/excerpt.go`) | `\[[^\]]*\]` deletes every bracketed run from an auto excerpt | Replaced by `shortcode.Strip(text, tags)` |
| `RESTMapper.renderContent` (`internal/content/rest.go`) | `StripBlockComments`, then `rewriteImages` | After M28 PR 1 it calls the pipeline; M29's stage arrives with no REST change except `shortcode.WithPost` in `restCommon` |
| `RESTMapper.sizesFromMetadata`, `sizeVariant` (`rest.go`), `php.Unserialize` (`internal/php`) | Reads image size variants from `_wp_attachment_metadata` through `domain.PostMetaRepository.AttachmentMetadata` | `gallery` extracts it into a shared `content.AttachmentSizes` (behavior-neutral, pinned by `rest_sizes_test.go`) |
| `postView`, `Server.postViewWith` (`internal/web/view.go`, `postpass.go`) | Casts raw content to `template.HTML` after `rewriteSelfURLs`; locked rows blanked first | `postView` gains a pipeline argument and runs it before `rewriteSelfURLs` |
| `Server.WithContentPolicy`, `sanitize.Policy.SanitizeAt` | The policy exists on the `Server`; `SanitizeAt` has no non-test caller | The stage's output filter |
| `domain.MediaRepository` (`List`, `Count`, `ByID`), `MediaFilter` (`ParentID`, `Type`, `Limit`) | Read-only attachment access, `post_type = 'attachment'` only | `gallery` |
| `PostService.PublishedByID` | Published-only lookup for ids from a visitor | `gallery id="N"` parent check |
| `pkg/extensions/registry.go` | `RegisterAction`, `RegisterFilter`; no errors returned; package doc says registration happens at `init()` | Template for the shortcode registry |
| `reservedRoutes`, routes | Not touched by M29 | none |

## Architecture

```
stored post_content
  └─ content.ContentPipeline.Render(ctx, s)
        10  StripBlockComments                       (M28 PR 1)
        11  shortcode stage                          (M29)
              scan  → spans: text | skipped region | call
              call  → handler(ctx, ShortcodeCall)  → out
              out   → Policy.SanitizeAt(PostContent, TierB, out)
        12  REST image rewrite                       (M28 PR 1, REST only)
        ──  content.the_content filter               (M28 PR 1)
  callers: postView (front end, M29) · RESTMapper.renderContent · Server.itemFor (feeds)
```

`internal/shortcode` imports `pkg/extensions` (types), `internal/sanitize` (the policy interface it needs) and the standard library. It does not import `internal/content`, `internal/web` or `internal/domain`, so the grammar tests run without a database. `internal/content` imports `internal/shortcode` for `Strip`. The core handlers live in `internal/shortcode/core` (PR 2), which imports `internal/domain` for the narrow readers.

## Components and Interfaces

### PR 1 — extension API, `pkg/extensions/shortcode.go` (new)

```go
// ShortcodeCall is one occurrence of a registered shortcode.
type ShortcodeCall struct {
    Tag        string
    Attrs      map[string]string // named attributes, names lower-cased
    Positional []string          // bare values, in order
    Content    string            // inner text; "" for the self-closing form
    Enclosing  bool              // [tag]…[/tag]
    Expand     func(s string) string // expands registered shortcodes in s, depth-limited
}

type ShortcodeHandler func(ctx context.Context, c ShortcodeCall) string

func RegisterShortcode(tag string, h ShortcodeHandler) error
func ShortcodeTags() []string                   // sorted
func Shortcodes() map[string]ShortcodeHandler   // copy
```

- `RegisterShortcode` is guarded by the registry's existing mutex pattern and returns an error for the cases in Requirement 3.2. A process-wide table matches `RegisterAction` and `RegisterFilter`, has no unregister, and expects `init()`.
- Types contain only standard-library types, so an external module compiles against them. The package doc (`pkg/extensions/doc.go`) gains a paragraph on shortcodes and repeats that nothing here runs PHP.
- Tests share the process-wide table, so each test registers a unique tag (`tagFor(t)` helper) and `Shortcodes()` returns a copy.

### PR 1 — grammar, `internal/shortcode/scan.go`, `atts.go` (new)

WordPress's regex (`get_shortcode_regex`, quoted here as the specification) is:

```
\[ (\[?) (TAGS) (?![\w-]) ( [^\]\/]* (?: \/(?!\]) [^\]\/]* )*? )
   (?: (\/) \] | \] (?: ( [^\[]*+ (?: \[(?!\/\2\]) [^\[]*+ )*+ ) \[\/\2\] )? )
(\]?)
```

Groups: 1 escape bracket, 2 tag, 3 attribute text, 4 self-closing slash, 5 enclosed content, 6 escape bracket. Go's RE2 cannot express the `\2` backreference or the possessive quantifiers, so the scanner implements the same language by hand:

```go
type Span struct {
    Kind  SpanKind // Text, Skip, Call
    Start, End int
    Call  *RawCall // set for Call
}
type RawCall struct {
    Tag      string
    AttrText string
    Content  string
    Enclosing bool
    Escaped  bool   // [[tag …]] form
    Raw      string
}

func Scan(s string, tags map[string]struct{}, lim Limits) []Span
func ParseAtts(text string) (named map[string]string, positional []string)
```

`Scan` algorithm (one forward pass, no backtracking):

1. **Region split.** Walk `s` and mark skipped regions: an HTML tag (`<` followed by an ASCII letter, `/`, `!` or `?`, through the matching `>`; a quote inside a tag does not end it early, mirroring `wp_html_split`), an HTML comment (`<!--` to `-->`, or to the end of input), a CDATA section, and the text between `<script …>` and `</script>`, `<style …>`/`</style>` and `<textarea …>`/`</textarea>` (matched case-insensitively; an unclosed element skips to the end). Skipped regions are copied verbatim. This is stricter than `do_shortcodes_in_html_tags` and costs one pass. `[[tag]]` text inside a region is not unescaped.
2. **Candidate.** In a text region find `[`. Read an optional second `[` (group 1). Read the longest run of characters that are not `<`, `>`, `&`, `/`, `[`, `]`, `=` or `\x00`-`\x20` (the tag-name class of `do_shortcode`'s pre-scan). If the run is not exactly a registered tag, the `[` is plain text and the scan continues at the next character. Check `(?![\w-])`: the name run already ends at a non-name character, but `[gallery-x]` and `[galleryx]` both read as longer runs that are not registered, so they fail the exact-match test.
3. **Attribute text** (group 3). Scan from the tag end up to the first `]`, treating `/` as a stop only when followed by `]` (`\/(?!\])` means other slashes are part of the text). If the text reaches a `<`-free end of input without `]`, the candidate fails.
4. **Form.** `/]` ends a self-closing call. `]` starts the enclosing attempt: search for the literal `[/tag]` with `strings.Index` from the end of the opening tag; the enclosed content is everything before the first such closer (which equals the regex, because group 5's `\[(?!\/\2\])` stops a content run exactly at the first `[/tag]`). A real difference: group 5 cannot contain `[` that begins the closer, and can contain any other `[`, which the first-closer rule reproduces. If there is no closer, the call is self-closing with no content.
5. **Group 6.** After the call, `]` immediately following (group 6) combined with a leading `[` (group 1) means the escape form: output the text with one bracket pair dropped (`substr($m[0], 1, -1)`) and do not call a handler. A `[` without a matching trailing `]` (or the reverse) is kept as written around the expansion (`$m[1] . output . $m[6]`).
6. **Linear time.** A hostile `[a][a][a]…` has no `[/a]`. For each tag the scanner remembers the largest index where `strings.Index` found no closer; any later open of that tag skips the search. A hostile `[a][/a][a][/a]…` costs one search per pair, bounded by the pair length. The 256-call and 1 MiB limits bound everything else. A `Skip`-region scan is one pass.

`ParseAtts` ports `shortcode_parse_atts` and `get_shortcode_atts_regex`. Go's RE2 handles this regex (no backreferences), so it uses one `regexp.MustCompile` with the same five alternatives, applied with `FindAllStringSubmatch` after replacing U+00A0 and U+200B by spaces:

- group 1/2: `name="value"`; 3/4: `name='value'`; 5/6: `name=value`; 7: `"value"`; 8: `'value'`; 9: `value`. Names are lower-cased; positional values keep order.
- Backslash decode: the same rule as the `$decode` closure in `shortcodes.php` (`stripcslashes`-style; a hex or octal escape that yields `<`, `>`, `"` or `'` becomes `&lt;`, `&gt;`, `&quot;` or `&#039;`).
- A value containing `<` that does not match `^[^<]*(?:<[^>]*>[^<]*)*$` becomes `""`.
- Go's `regexp` is linear time, so a hostile attribute string cannot cause catastrophic backtracking. Attribute text is bounded by the 1 MiB input limit.

```go
type Limits struct {
    MaxInput, MaxCalls, MaxDepth, MaxOutput, MaxAttachmentsPerGallery, MaxAttachmentsPerRender int
}
func DefaultLimits() Limits // 1<<20, 256, 5, 4<<20, 100, 200
```

### PR 1 — registry and stage, `internal/shortcode/registry.go`, `stage.go` (new)

```go
type Registry struct { handlers map[string]extensions.ShortcodeHandler; lim Limits; policy Sanitizer; log *slog.Logger }

type Sanitizer interface {
    SanitizeAt(k sanitize.FieldKind, t sanitize.Tier, in string) (string, error)
}

func NewRegistry(policy Sanitizer, log *slog.Logger, lim Limits) *Registry
func (r *Registry) Register(tag string, h extensions.ShortcodeHandler) error  // same checks as RegisterShortcode
func (r *Registry) AddExtensions() error // copies extensions.Shortcodes(); errors on a core-name collision
func (r *Registry) Tags() []string
func (r *Registry) Expand(ctx context.Context, s string) string
func Strip(s string, tags []string) string
func WithPost(ctx context.Context, id int64) context.Context
func PostID(ctx context.Context) int64
func WithBaseURL(ctx context.Context, base string) context.Context
func BaseURL(ctx context.Context) string
```

`internal/shortcode` must not import `internal/content` (which imports it for `Strip`), so `Registry` exposes `Run(ctx, s) string` and assembly builds the stage: `content.ContentStage{Name: "shortcodes", Priority: content.StagePriorityShortcodes, Run: reg.Expand}`.

`Expand(ctx, s)`:

1. Return `s` unchanged when it holds no `[`, when it exceeds `MaxInput` (log once, length only), or when no registered tag name occurs after a `[` (the same pre-check as `do_shortcode`, so the common case allocates nothing).
2. Create a per-render `renderState` in a context value (call count, output bytes, attachment reads, gallery instance counter, depth, a memo map). The state lives for one top-level `Expand` call; nested `Expand` calls from a handler share it, which is how the 256-call, 4 MiB and depth limits bound nesting.
3. `Scan`, then rebuild: text and skip spans copied; an escaped call yields the unescaped text; a real call is passed to its handler under `defer recover`. A panic logs `slog.Error("shortcode handler panicked", "tag", tag)` and the source text is kept.
4. The handler's output goes through `policy.SanitizeAt(sanitize.PostContent, sanitize.TierB, out)`. A sanitize error keeps the source text and logs the tag. Sanitizing happens per top-level call, **after** the handler's own nested `Expand` (whose output was already sanitized), so a `caption` that wraps an `<img>` is sanitized once more, which tier B tolerates (idempotent for allowed markup; tested).
5. Limits: when `MaxCalls`, `MaxOutput` or `ctx.Err() != nil` triggers, the remaining input is copied verbatim. `Expand` never returns an error and never returns a shorter-than-expected partial call.

`Strip(s, tags)` is `strip_shortcodes`: the same scan restricted to `tags` and the same skip regions (`do_shortcodes_in_html_tags( …, true, … )` neutralizes tags and comments, which `Scan` does by skipping), replacing a call with `$m[1] . $m[6]` (empty for a normal call; for `[[tag]]` one bracket pair is dropped and the inner text kept) **without** its inner content, matching `strip_shortcode_tag`. It uses no handler and no sanitizer. Note: WordPress's `strip_shortcodes` drops the whole enclosing call including content, because the regex match covers `[tag]…[/tag]`. `Strip` does the same.

### PR 1 — excerpts, `internal/content/excerpt.go`

`shortcodeRE` is deleted. `Excerpt` calls `shortcode.Strip(text, excerptTags())` after `StripBlockComments`, where `excerptTags()` is the core names (`caption`, `wp_caption`, `gallery`, `audio`, `video`, `playlist`, `embed`) plus `extensions.ShortcodeTags()`. Using a static core list plus the process-wide extension table keeps `Excerpt` a pure function with no registry argument, so its callers and the `internal/render` goldens need no signature change. The core names are stripped from excerpts even in PR 1, before the handlers exist, so excerpts of `[gallery]` posts do not change between PR 1 and PR 2. Order is unchanged: block comments, shortcodes, tags, whitespace.

### PR 1 — wiring

- `cmd/grimoire/assembly.go`: build `reg := shortcode.NewRegistry(policy, log, shortcode.DefaultLimits())`, `reg.AddExtensions()` (an error aborts startup), (PR 2: `core.Register(reg, deps)`), then `pipeline = pipeline.With(content.ContentStage{Name: "shortcodes", Priority: content.StagePriorityShortcodes, Run: reg.Expand})` before the pipeline goes to `Server.WithContentPipeline` and `RESTMapper.WithContentPipeline` (M28 builds both from one value, so the stage must be added before either call).
- `internal/web/view.go`: `postView(ctx, p, baseURLs, featured, pipeline)` returns `Content: template.HTML(rewriteSelfURLs(pipeline.Render(shortcode.WithPost(ctx, p.ID), p.Content), baseURLs))`. A nil pipeline is `NewContentPipeline()` (M28's nil-safe `Render`). `postViewWith` passes `s.pipeline`; it still blanks `Content` and `Excerpt` for a locked row first, so `Render` runs on `""`. The seven test calls of `postView` gain a `nil` argument. The comment above `postView` is corrected: its "no render-layer backstop" sentence stays true for stored content and gains "except shortcode output, which is sanitized at tier B at render time".
- `internal/content/rest.go`: `restCommon` sets `ctx = shortcode.WithPost(ctx, p.ID)` before `renderContent`; the revision mapper sets it to the revision's `ParentID` (so a `[gallery]` in a revision lists the parent post's attachments). Both stay behind the existing `p.Password == "" || protectedRevealed(ctx)` gate.
- `internal/web/feedhandlers.go` (M28): `itemFor` adds the `WithPost` and `WithBaseURL` lines.

### PR 2 — shared handler helpers, `internal/shortcode/core/helpers.go` (new)

```go
func attr(c extensions.ShortcodeCall, name, def string) string   // shortcode_atts for one key
func esc(s string) string                                        // html.EscapeString
func htmlClass(s string) string                                  // sanitize_html_class: [A-Za-z0-9_-] only
func safeURL(raw string) (string, bool)                          // http, https, or a rooted/relative path; <= 2048 bytes
func posInt(s string, def, max int) int                          // bounded integer
type Deps struct {
    Media    domain.MediaRepository
    Posts    postLookup            // PublishedByID
    Sizes    *content.AttachmentSizes
    Log      *slog.Logger
}
func Register(r *shortcode.Registry, d Deps) error
```

`Deps` is the only door to data. Handlers receive no `domain.Post` (Requirement 6.7).

### PR 2 — `caption` and `wp_caption`, `core/caption.go`

Port of `img_caption_shortcode`, HTML5 branch:

1. If `caption` is absent, match the content with `#((?:<a [^>]+>\s*)?<img [^>]+>(?:\s*</a>)?)(.*)#is` (RE2-compatible); group 1 becomes the content, group 2 trimmed becomes the caption. Otherwise the caption is the attribute.
2. `width` is `posInt(…)`; `width < 1` or an empty caption returns `c.Content` (expanded, as `do_shortcode( $content )` does through `c.Expand`).
3. `id` and `caption_id` pass `htmlClass`. WordPress makes ids unique with `wp_unique_prefixed_id`; the registry's `renderState` gives a per-render counter, and the `-1` suffix of the first use is removed as core does.
4. Output: `<figure id="…" aria-describedby="…" style="width: Npx" class="wp-caption alignnone EXTRA">` + expanded content + `<figcaption id="…" class="wp-caption-text">CAPTION</figcaption></figure>`. `class` is `esc` of `wp-caption ` + `htmlClass(align)` + extra class names each through `htmlClass`. The caption text is not escaped (WordPress allows markup in it) and is cleaned by the stage's tier-B pass.

Tier B keeps `figure`, `figcaption`, `id`, `class`, `aria-describedby` and a `style` attribute whose properties are in the tier-B allow-list (`width` is); the golden test asserts the width survives.

### PR 2 — `gallery`, `core/gallery.go`

1. Attributes (`shortcode_atts`): `order` (ASC), `orderby` (`menu_order ID`), `id` (current post), `columns` (3), `size` (`thumbnail`), `include`, `exclude`, `link`, `ids` (becomes `include`, order preserved). `itemtag`, `icontag` and `captiontag` are accepted and ignored (fixed HTML5 tags).
2. **Selecting attachments.** `ids` or `include`: split on commas, keep at most 100 positive integers, de-duplicate, `Media.ByID` each (memoized in `renderState`, counted against the 200-per-render budget), keep rows whose `MimeType` starts with `image/`; ordering follows the given order for `ids`, otherwise `order` on `ID`. No `ids` and no `include`: `Media.List(MediaFilter{ParentID: id, Type: "image", Limit: 100})` with `exclude` removed; `id` is `PostID(ctx)` unless the attribute names another post.
3. **Parent check.** For the `id`-based forms: when the attribute names a post other than `PostID(ctx)`, the handler calls `Posts.PublishedByID` and requires an empty `Password`; otherwise it returns `""` (core: `is_post_publicly_viewable` and `post_password_required`). For the current post the pipeline's callers have already passed the gate. For `ids=` no parent check is made: attachment files are public URLs and the REST media listing already exposes title and caption (Open question 9, risk R5).
4. **Feed.** WHEN `IsFeed(ctx)` is true, the handler returns one linked image per line (core's `wp_get_attachment_link` branch). The feed writer does not rewrite item HTML and media URLs are site-relative, so `itemFor` also sets `shortcode.WithBaseURL(ctx, base)` from `Server.feedBase(r)` (M28), and `gallery`, `audio` and `video` build absolute URLs from `shortcode.BaseURL(ctx)` under `IsFeed`. With no base URL in the context they emit nothing in a feed.
5. **HTML.** `<div id="gallery-N" class="gallery galleryid-ID gallery-columns-C gallery-size-SIZE">` then per item `<figure class="gallery-item"><div class="gallery-icon landscape|portrait"><a href="FILE-or-PAGE"><img src="SIZEURL" alt="ALT" width height loading="lazy"></a></div><figcaption class="wp-caption-text gallery-caption" id="gallery-N-ID">CAPTION</figcaption></figure>` and `<br style='clear: both' />` is **not** emitted (HTML5 form omits it in core and `br` has no `style` in tier B). `columns` is clamped to 1-9. `size` is looked up through `AttachmentSizes` (`thumbnail`, `medium`, `large`, `full`; anything else is `thumbnail`); a missing size falls back to the full file. `link` values: `file` (the file URL), `none` (no anchor), else the attachment page is **not** available (no attachment page route in grimoire), so the default links to the file. Documented deviation.
6. `N` is the render's gallery counter (core's `static $instance`), per render rather than per process.

`content.AttachmentSizes` (new, `internal/content/attachmentsizes.go`) holds the body of `sizesFromMetadata` (`meta domain.PostMetaRepository`, `php.Unserialize`, `sizeVariant`), returns `SizeURL(ctx, media domain.Media, size string) (url string, w, h int)`, and `RESTMapper.sizesFromMetadata` delegates to it. Existing REST tests pin it (task 8.2).

### PR 2 — `audio` and `video`, `core/media.go`

- Source choice: `src`, else the first present of `mp3 m4a ogg wav` (audio) or `mp4 m4v webm ogv` (video, plus `flv` and `wmv` ignored). `safeURL` rejects other schemes. No source and no content file: empty output (core would look for attached media; M29 does not).
- Output: `<audio class="wp-audio-shortcode" id="audio-POST-N" preload="none" style="width: 100%;" controls src="URL">` and `<video class="wp-video-shortcode" id="video-POST-N" width="W" height="H" preload="metadata" controls src="URL">`. `loop`, `autoplay` and `preload` accept core's values (`on`/`off`, `none`/`auto`/`metadata`); `width` and `height` clamp to 1-4096. `poster` is accepted and dropped by tier B. `<source>` is not emitted (not in tier B), so the extra source attributes are used only to pick one URL.
- Feed (`IsFeed`): `<a class="wp-embedded-audio" href="URL">URL</a>` form as `wp_audio_shortcode` uses for an unplayable type; a link, never a player element.

### PR 2 — `embed`, `core/embed.go`

`[embed]URL[/embed]` and `[embed src="URL"]`: `safeURL` of the trimmed content or `src`; on success `<a href="URL">URL</a>` (`maybe_make_link`), otherwise `""`. `width` and `height` attributes are ignored. No handler list, no discovery, no HTTP client exists in the package. A test asserts `internal/shortcode/...` imports neither `net/http` nor `net` (Requirement 7.1).

### PR 1 and 2 — documentation

`docs/compatibility.md` gets a "Shortcodes (M29)" section after "Excerpts": grammar summary, the deviations (inside tags and script text, unregistered `[[x]]`, duplicate registration, HTML5-only, no `<source>`, no attachment pages), limits, the sanitize-on-output rule, the registration API with a five-line example, and the three visible changes. It also changes the "Excerpts" sentence (strip registered shortcodes only) and the "Trusted-content boundary" paragraph on render-time sanitizing.

## Data Models

No schema change, no migration, no new option, no configuration key (Open question 13). New in-memory types: `shortcode.Registry`, `Limits`, `RawCall`, per-render `renderState`. `pkg/extensions` gains three exported types/functions and one process-wide table. Stored content never changes, so there is no backfill and rollback is a revert.

## Error Handling

- A handler panic, a sanitize error or a handler that returns an over-budget result keeps the call's source text and logs the tag. The request continues; `Expand` has no error return, matching `ContentPipeline.Render`.
- A missing attachment (`domain.ErrNotFound`) is skipped. Any other read error skips the attachment, logs the post id and attachment id once per render, and the gallery lists the rest.
- `AddExtensions` returns an error naming a colliding tag; `cmd/grimoire` startup logs it and exits non-zero, as for a bad permalink structure at `Parse` failure (a startup error, not a runtime one).
- A canceled request context stops expansion and keeps the remaining text; no partial call is emitted.
- A `nil` `Registry` (a unit test that builds a bare `Server`) is a no-op stage; `Strip` with no tags returns its input.

## Testing Strategy

- **Grammar vectors** (`internal/shortcode/scan_test.go`, `atts_test.go`): a table written from the rules in `shortcodes.php` and paraphrased, not copied, from WordPress's `tests/phpunit/tests/shortcode.php`: self-closing and enclosing; `[tag /]` and `[tag/]`; unclosed; first-closer pairing with nested same tags; different-tag nesting; `[[tag]]` and `[[tag]x[/tag]]`; `[tag]]` and `[[tag]`; name followed by a hyphen or letter; case; attribute forms (double, single, bare, positional, mixed, `a=b/c`, duplicate names, upper-case names, no-break space); the unclosed-element value rule; backslash decode; `<script>` and attribute and comment skipping; `[` at end of input; empty tag set.
- **Property and fuzz tests:** `testing/quick` with a seeded generator, as `internal/sanitize` and M22 do: `Scan` spans are contiguous and cover the input; `Expand` with no registered tags is the identity; `Strip` output never contains a registered open tag outside a skipped region. Native fuzzing `FuzzScan` and `FuzzParseAtts` assert no panic, spans cover the input, and runtime stays linear (an allocation and step budget assertion on `[a]`-repeated inputs).
- **Stage tests** (`internal/shortcode/stage_test.go`): limits (each of the five), panic recovery, sanitize backstop (a handler returning `<script>`, `<iframe>`, `onerror=` and `javascript:` is neutralized), idempotence of sanitizing, context cancellation, nested `Expand`, per-render counters.
- **Wiring tests:** `cmd/grimoire/assembly_shortcodes_test.go` through `buildHandler` on SQLite: a registered extension shortcode expands on a single post, a page, REST `content.rendered`, and a feed item; a block-commented post renders without comments on the front end.
- **Security tests** (Requirement 6.6): a `recordingHandler` for `secret-body` registered once; fixtures with a draft, private, future, trashed and protected row (and a protected row with a valid `postpass` cookie, where it **is** called); assert the handler call count per route (HTML, REST, feed) and that the secret string is absent.
- **Core shortcodes:** goldens from WordPress output (`internal/shortcode/core/testdata/wp/`, `provenance.json`); handler unit tests with fakes for `MediaRepository`; the gallery feed-mode test; embed no-network test.
- **Real-database** (read-only, gated on `GRIMOIRE_TEST_WP_DSN`): `internal/web/realdb_shortcode_test.go` scans every published post in the dev database, counts the registered tags used, expands each through the pipeline, and asserts no panic, no output over budget, and that every `<img src>` a gallery emits is a path or URL the media repository knows. It issues `SELECT`s only.
- **Gate:** `gofmt -l .` empty; `go vet ./...`, `go build ./...`, `go test ./...`; `TestBuiltinGolden` runs in every gate and a failure is a stop, not an `-update`. `go test -race ./internal/shortcode ./internal/web ./internal/content` for the shared per-render state.

## Delivery

Two PRs in the order above. Rollback of either is a revert. PR 1's visible changes for an existing site, with no extension registered: the front end no longer emits Gutenberg block comments in post content, excerpts keep unregistered bracket text, and REST `content.rendered` is unchanged unless the content holds a registered tag (no core tag is registered until PR 2, so only extension tags expand). PR 2's visible change is that `[caption]`, `[gallery]`, `[audio]`, `[video]` and `[embed]` render.

## Decisions awaiting sign-off

The thirteen open questions in `requirements.md` each have a default the tasks implement. Questions that change a task: 1 (9.1, 9.2), 2 (1.1, 1.2), 3 (2.1, 2.2), 4 (1.1, 1.2), 5 (3.1, 3.2), 6 (6.2, 7.2), 7 (4.2), 9 (8.3), 10 (4.2), 11 (4.3, 4.4), 12 (5.1), 13 (1.2, 3.2). Question 8 changes documentation only.

## Risks

- **Locked-row and non-public leaks.** The stage must never see a draft, private, future, trashed or locked row. Mitigation: callers keep the existing gates (`postViewWith` blanking, `restCommon`'s check, M28's `itemFor` branch), and the recording-handler test fails if any path starts calling `Render` for such a row. Shortcode output cannot widen access because handlers receive no `domain.Post` and `gallery id="N"` re-checks the target post.
- **Output injection.** A handler or extension emitting hostile markup. Mitigation: tier-B sanitize on every output, escaping in core handlers, URL scheme validation; an extension that needs more must propose a policy change (Open question 5).
- **Cost.** A gallery reads up to 100 attachments by id and size metadata per image (up to 200 per render). Mitigation: per-render memo and the render budget; M28's pipeline is hit once per post, and the front-end list views use `Excerpt`, not content. A bulk `ByIDs` read is the alternative (Open question 9).
- **Hand-written scanner drift from WordPress.** The grammar is subtle (first-closer pairing, escape brackets). Mitigation: the vector table, the property tests, and a capture of WordPress output for tricky inputs in task 5.1 when a plugin-free site exists.
- **Visible changes.** Front-end block-comment stripping, excerpts, REST `content.rendered`. All match WordPress. `TestBuiltinGolden` and the `internal/render` goldens are expected not to change because the fixtures have no block comments or registered tags; if one changes, the task stops and reports (never `-update`).
- **Shared process-wide registry.** Extension tags are global, like hooks. Tests use unique tags; `Registry.AddExtensions` copies the table once at startup, so a later `RegisterShortcode` has no effect (documented: register at `init()`).
- **No attachment page.** `gallery link=` default in WordPress points to the attachment page; grimoire has none, so it links the file. Documented.
- **Excerpt change.** Posts whose excerpts showed `[1]` or `[note]` stripped now show them. This is WordPress behavior and is called out in the docs.

## Traceability

| Requirement | Design section |
|---|---|
| 1 | PR 1 grammar (`Scan`, `ParseAtts`) |
| 2 | PR 1 grammar step 1; registry and stage (`Expand`, nested depth) |
| 3 | PR 1 extension API; registry (`AddExtensions`) |
| 4 | PR 1 `Limits`; registry and stage steps 1, 2, 5; PR 2 gallery |
| 5 | PR 2 helpers, `caption`, `gallery`, `audio` and `video`, `embed` |
| 6 | PR 1 wiring; excerpts; Merge order and shared work |
| 7 | PR 2 `embed`; Testing Strategy (import test) |
| 8 | Documentation; Testing Strategy; `tasks.md` documentation and gate tasks |

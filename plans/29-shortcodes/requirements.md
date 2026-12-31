# Requirements Document

M29 — Shortcodes

## Introduction

> **Status: 📝 Planned (full depth).** Written against `main` at `a1c7a6e` (M24, M25, M26 and M27 shipped, PRs #103-#121, and the configurable admin path merged) and the M28 plan at `37b1cdb`. Items that need an owner decision are under "Open questions"; the tasks implement the defaults.

A grimoire site shows `[caption]`, `[gallery]`, `[audio]`, `[video]` and `[embed]` as literal text. Classic-editor content imported from WordPress uses them heavily: an image with a caption is stored as `[caption id="attachment_5" align="alignnone" width="300"]<img …> Text[/caption]`, and a gallery as `[gallery ids="3,4,5"]`. Neither the HTML front end nor REST `content.rendered` expands them, and `content.Excerpt` removes every `[...]` run, including text that is not a shortcode.

**Size:** M. **Source:** `plans/wordpress-core-parity-roadmap/remaining-work.md`, Tier 1 item 7. **Depends on:** M28 PR 1 for the content pipeline (see "Merge order and shared work with M28" in `design.md`). M32 builds on it.

**Compatibility target** (owner decision, recorded in the roadmap): data and API clients keep working. PHP themes and plugins are an open analysis item and the project's goal is to reduce reliance on PHP, so nothing here executes PHP or assumes it can. Shortcodes are a compiled Go registry in the style of `pkg/extensions`. Templates stay Go `html/template` themes, and this milestone adds no template.

**Merge order.** M28 merges first. M28 PR 1 creates the content pipeline (`content.ContentPipeline`, `content.ContentStage`, the three stage priorities, `content.HookTheContent`, `content.FeedContext` and `content.IsFeed`) and wires it into REST and the server. M29 adds the shortcode stage at priority 11 to that pipeline, routes the front end through it, and changes the body of `content.Excerpt`. The parser package has no M28 dependency and can be built in parallel.

M29 ships as two pull requests, each a working increment:

- **PR 1, parser, registry and wiring:** `internal/shortcode` (scanner, attribute parser, limits, registry, `StripShortcodes`), `extensions.RegisterShortcode` in `pkg/extensions`, the pipeline stage, the front-end, REST and feed wiring, and the registry-aware `Excerpt`. No core shortcode ships in PR 1, so a site changes only where an extension registers one, and in the three visible changes listed under Requirement 6. Requirements 1-4, 6 and 8.
- **PR 2, core shortcodes:** `caption` (and `wp_caption`), `gallery`, `audio`, `video` and `embed` (link only), with capture-based goldens and documentation. Requirements 5 and 8.

## Corrections to the outline, from the code and WordPress core

The outline this file replaces was written before the code and WordPress core were read for this plan. These items change it.

| # | Outline said | Code and WordPress core |
|---|---|---|
| 1 | "**Depends on:** None." | M28 PR 1 creates the pipeline that M29's stage plugs into, and both change how stored `post_content` becomes output HTML. M28 merges first; the shared work is listed in `design.md`. |
| 2 | "Run expansion at render time, after the M10a-sanitized content is read." | Stored content is not always sanitized. `postView` (`internal/web/view.go`) documents that its content cast carries sanitized post-M10a writes, WordPress-imported rows, rows written before M10a, and tier-C (`unfiltered_html`) writes that `sanitize.Policy.SanitizeAt` returns byte for byte. Expansion therefore cannot assume clean input. |
| 3 | "Output is not re-sanitized by tier B, so handlers must escape their own output; document this." | Rejected. WordPress does not sanitize shortcode output, and its core handlers rely on `esc_attr` and `wp_kses`. The brief for this milestone requires that output goes through the existing sanitization policy. The stage runs every handler's output through `sanitize.Policy.SanitizeAt(sanitize.PostContent, sanitize.TierB, out)`, and handlers also escape (belt and braces). `SanitizeAt`'s doc comment says no write path calls it; M29 is its first render-time caller, and the comment in `postView` ("no render-layer backstop") gets a scoped correction. |
| 4 | Req 1.3: "WHEN a shortcode appears inside HTML attribute values or `<script>` and `<style>`, THEN the system SHALL NOT expand it." | Stricter than WordPress, and kept. `do_shortcode` (`shortcodes.php`) calls `do_shortcodes_in_html_tags`, which **does** expand a shortcode inside an attribute value and then runs `wp_kses_one_attr` on the result, and it does not skip `<script>` or `<style>` text, because `wp_html_split` treats only tags as elements. grimoire never expands inside a tag, inside an HTML comment, or inside the text of `script`, `style` and `textarea`. This is a deliberate deviation (Open question 4). |
| 5 | Req 2.1: "a typed handler `func(attrs map[string]string, content string) string`." | Not enough. WordPress passes a handler `($attr, $content, $tag)`, where `$attr` also holds **positional** values (`[x foo "bar baz"]` gives `0 => foo`, `1 => bar baz`), and a handler such as `caption` expands its inner content with `do_shortcode( $content )`. A map cannot carry position, and the handler needs `ctx` (request cancellation, `IsFeed`, the current post). The handler is `func(ctx context.Context, c extensions.ShortcodeCall) string`, where `ShortcodeCall` carries `Tag`, `Attrs`, `Positional`, `Content`, `Enclosing` and an `Expand` function. |
| 6 | Req 2.2: "Registering a name twice SHALL return an error." | Kept and stricter than WordPress, whose `add_shortcode` silently replaces. Also from `add_shortcode`: a tag containing `<`, `>`, `&`, `/`, `[`, `]`, `=`, a space or a control character is rejected (the regex in `shortcodes.php`), and an empty tag is rejected. The existing `RegisterAction` and `RegisterFilter` return no error, so `RegisterShortcode` is the first registration function in `pkg/extensions` that does. |
| 7 | Req 1.2: "WHEN a shortcode is not registered, THEN the system SHALL leave the text unchanged." | Confirmed, with a detail the outline omitted. `do_shortcode` first collects the names that appear after a `[` and intersects them with the registered names, and builds its regex from that set only. An unregistered `[[foo]]` is therefore not unescaped: it stays `[[foo]]`. Only `[[registered]]` loses one bracket pair. |
| 8 | "`embed` needs an oEmbed provider call, which adds outbound HTTP." | Only partly. `WP_Embed::shortcode` (`class-wp-embed.php`) tries registered handlers, then oEmbed discovery, and **falls back to `maybe_make_link`**, which returns `<a href="URL">URL</a>` when nothing embeds. A link is therefore what WordPress itself shows when an embed fails. Also: grimoire's tier-B policy has no `iframe` (`internal/sanitize/tables.go`), so provider HTML would be stripped even if fetched. M29 ships `embed` as the link and fetches nothing (Open question 1). |
| 9 | "`caption`, `gallery`, `audio`, `video` and `embed`." | WordPress registers `wp_caption` as an alias of `caption`, and `playlist` beside the others. `wp_caption` is added. `playlist` needs a JavaScript player and is out of scope (Open question 7); it stays in the excerpt strip list so excerpts do not regress. |
| 10 | "Shortcodes ... `content.rendered`" is not mentioned in the outline. | WordPress runs `the_content` for REST `content.rendered`, so shortcodes are expanded there (and `raw` keeps the source). grimoire's `RESTMapper.renderContent` (`internal/content/rest.go`) today strips block comments and rewrites images only. After M28 PR 1 it runs the pipeline, and M29's stage reaches REST with no REST change. Requirement 6 states it. |
| 11 | `gallery` is listed with no input description. | `[gallery]` with no `ids` lists **the current post's attachments** (`id` defaults to `get_post()->ID`). The stage has no post unless a caller supplies one, so M29 adds `shortcode.WithPost(ctx, id)` and the callers (`postView`, `restCommon`, the feed `itemFor`) set it. Without a post, a `[gallery]` with no `ids` expands to nothing, as in WordPress when there are no attachments. |
| 12 | "Port WordPress's `get_shortcode_regex` grammar into `internal/shortcode`." | The regex uses a backreference (`\2` for the closing tag) and possessive quantifiers. Go's `regexp` (RE2) supports neither, and the project allows no new dependency. The grammar is ported as a hand-written scanner (`design.md`), checked against vectors that run the same inputs through the described regex semantics. |
| 13 | "`content.Excerpt` strips shortcodes" is mentioned only as the gap's evidence. | `shortcodeRE` in `internal/content/excerpt.go` is `\[[^\]]*\]` and removes **every** bracketed run, so `[citation needed]` and `[1]` vanish from an auto excerpt. WordPress's `wp_trim_excerpt` calls `strip_shortcodes`, which removes only **registered** tags (and keeps the inner content of an unregistered one). M29 replaces the regex with a registry-aware strip. That is a visible change to excerpts and feed summaries (Requirement 6.3). |
| 14 | "Shortcode expansion does unautop work" is not mentioned. | WordPress runs `shortcode_unautop` (after `wpautop`) at the default `the_content` priority and `do_shortcode` at 11. grimoire has no `wpautop` or `wptexturize`, so there is nothing to undo, and M29 adds no unautop stage (agreed with M28). |

## Answers the code settles

Questions the task brief asked, each answered from the code at `a1c7a6e`.

| Question | Answer | Where |
|---|---|---|
| Does a shortcode parser or registry exist? | No. `grep -rn -i shortcode internal cmd pkg --include=*.go` finds only the comment and `shortcodeRE` in `internal/content/excerpt.go`. | `internal/content/excerpt.go` |
| What does a bracketed run do today? | Front end and REST: nothing, the text is emitted. Excerpts: `shortcodeRE` deletes it. | `postView`, `Excerpt` |
| Is there a `the_content`-like pipeline today? | Only inside REST: `RESTMapper.renderContent` calls `StripBlockComments`, then `rewriteImages` when an `<img>` and a metadata port exist. The front end casts raw `p.Content` in `postView` with only `rewriteSelfURLs`. M28 PR 1 creates the shared pipeline; M29 routes the front end through it. | `internal/content/rest.go`, `internal/web/view.go` |
| Who calls `postView`? | `Server.postViewWith` (`internal/web/postpass.go`), which blanks `Content` and `Excerpt` for a locked row **before** calling `postView`; `postViews` has only test callers. Seven test calls exist (`grep -rn 'postView(' internal --include=*_test.go`). | `internal/web/postpass.go`, `view.go` |
| How are protected rows kept out of REST? | `RESTMapper.restCommon` renders content only when `p.Password == ""` or `protectedRevealed(ctx)` (`internal/content/protected.go`). | `internal/content/rest.go` |
| Is a sanitizer available at render time? | Yes. `Server.WithContentPolicy` stores a `*sanitize.Policy`, and `NewServer` installs `sanitize.New()` by default. `Policy.SanitizeAt` is exported. | `internal/web/router.go`, `internal/sanitize/policy.go` |
| What does tier B allow for media? | `audio` (`autoplay controls loop muted preload src`), `video` (`autoplay controls height loop muted playsinline preload src width`), `track`, `figure`, `figcaption`, `img`, and the 19 global attributes including `class`, `id`, `aria-*`. It has **no** `iframe`, `source`, `style` element, `script`, and no `poster` attribute on `video`. | `internal/sanitize/tables.go` |
| Can a handler read attachments? | Yes. `domain.MediaRepository` has `List` (`MediaFilter.ParentID`, `Type`, `Limit`), `Count` and `ByID`; `wprepo.MediaRepo` limits all of them to `post_type = 'attachment'` rows with a `_wp_attached_file`. There is no bulk-by-id read. Image sizes come from `_wp_attachment_metadata` through `domain.PostMetaRepository.AttachmentMetadata`, parsed by `RESTMapper.sizesFromMetadata`. | `internal/domain/repository.go`, `internal/storage/wprepo/media.go` |
| Is there any outbound HTTP in the binary? | No non-test file under `internal`, `cmd` or `pkg` constructs an `http.Client` or calls `http.Get`. M29 adds none. | `grep -rn 'http.Client\|http.Get' internal cmd pkg` |
| Which hooks exist for post HTML? | `render.post_html` (`hookRenderPostHTML` in `internal/web/handlers.go`), which filters the whole rendered page of kind `single` and `page`. M28 adds `content.the_content`. Neither is used by core shortcodes. | `internal/web/handlers.go` |
| Does `pkg/extensions` have a compile-time registry? | Yes, for actions and filters: `RegisterAction`, `RegisterFilter[T]`, `DoAction`, `ApplyFilters[T]`, process-wide, no unregister, registration expected at `init()`. No shortcode registry. | `pkg/extensions/registry.go` |

## Evidence

WordPress core (trunk, `wordpress-develop`), read for this plan:

- `src/wp-includes/shortcodes.php`: `do_shortcode`, `get_shortcode_regex` (groups 1-6: escape bracket, tag, attributes, self-closing slash, enclosed content, escape bracket), `do_shortcode_tag` (the `[[tag]]` rule, `pre_do_shortcode_tag` and `do_shortcode_tag` filters), `do_shortcodes_in_html_tags`, `unescape_invalid_shortcodes`, `get_shortcode_atts_regex`, `shortcode_parse_atts` (lower-cased names, positional values, the `stripcslashes`-style decode, the unclosed-element rejection), `shortcode_atts`, `strip_shortcodes`, `strip_shortcode_tag`, `add_shortcode`.
- `src/wp-includes/media.php`: `img_caption_shortcode` (new-style content parsing, `width < 1` or empty caption returns the content, HTML5 `figure`/`figcaption`, the `style="width: Npx"`, `sanitize_html_class` on ids), `gallery_shortcode` (`ids` becomes `include` ordered `post__in`, the `is_feed()` link-list branch, the parent-post readability and password check, columns, `size`, `link`, HTML5 markup), `wp_audio_shortcode`, `wp_video_shortcode`, `wp_playlist_shortcode`.
- `src/wp-includes/class-wp-embed.php`: `WP_Embed::shortcode`, `maybe_make_link`, `autoembed`.
- `src/wp-includes/default-filters.php`: `the_content` priorities (`do_blocks` 9, `wptexturize`, `wpautop`, `shortcode_unautop`, `do_shortcode` 11, `wp_filter_content_tags` 12), and `the_excerpt`.

Not verified: no plugin-free WordPress was queried while writing this plan. The dev WordPress at `localhost:8090` runs All in One SEO and other plugins, so its rendered `[gallery]`, `[caption]` and `[embed]` output may be altered and is not a golden source. The exact whitespace of core's HTML output and `wp_get_attachment_link`'s markup come from reading code. Capture task 5.1 settles them, and the tests rely on `design.md` where no capture exists.

## Glossary

- **Pipeline:** `content.ContentPipeline`, created by M28 PR 1, an ordered list of text stages plus the `content.the_content` filter.
- **Shortcode stage:** the priority-11 stage M29 adds to the pipeline.
- **Call:** one parsed shortcode occurrence: tag, attributes, optional inner content.
- **Enclosing form:** `[tag]…[/tag]`. **Self-closing form:** `[tag]` or `[tag /]`.
- **Locked row:** a row with a non-empty `post_password` whose viewer holds no valid password and no edit capability (M26).

## Requirements

### Requirement 1: Grammar and parser

**User story:** As a reader of imported content, I want shortcodes parsed the way WordPress parses them, so that stored content renders as it did.

#### Acceptance criteria

1. The scanner SHALL recognize only registered tag names, case-sensitively, and SHALL require that the tag name is not followed by a word character or a hyphen (`[galleryx]` is not `[gallery]`, `[gallery-x]` is not `[gallery]`).
2. WHEN the text between the tag name and the closing bracket is followed by `/]`, THEN the call SHALL be self-closing with no content. WHEN it ends in `]` and a later `[/tag]` exists, THEN the call SHALL be enclosing, and its content SHALL be the text up to the **first** `[/tag]` after it (so `[a]x[a]y[/a]z[/a]` pairs the first open with the first close, as WordPress does). WHEN no `[/tag]` follows, THEN the call SHALL be self-closing.
3. WHEN a call is written `[[tag …]]` or `[[tag]…[/tag]]` (a bracket before the name and a bracket after the closing), THEN the output SHALL be the text with one bracket pair removed and the handler SHALL NOT run.
4. Attributes SHALL follow `shortcode_parse_atts`: `name="v"`, `name='v'`, `name=v`, a bare `"v"`, `'v'` or `v` as a positional value, names lower-cased, no-break space (U+00A0) and zero-width space (U+200B) treated as spaces, backslash escapes decoded as `shortcode_parse_atts` decodes them, and a value that contains a `<` without a well-formed tag after it replaced by the empty string.
5. WHEN a shortcode is unregistered, malformed or over a limit, THEN the text SHALL be left byte for byte.
6. The parser SHALL be linear in the input length for every input, including `[a][a][a]…` with no closing tag, and SHALL NOT panic on any input (fuzz-tested).

### Requirement 2: Where expansion applies

**User story:** As a site owner, I want shortcodes to expand only in text content, so that a shortcode cannot be used to inject markup into a tag or script.

#### Acceptance criteria

1. The system SHALL NOT expand a shortcode inside an HTML tag (including any attribute value), an HTML comment (`<!-- … -->`, which also covers Gutenberg block delimiters and `<!--[if IE]>`), a CDATA section, or the text of `<script>`, `<style>` and `<textarea>` (Open question 4).
2. WHEN a registered shortcode text sits in a skipped region, THEN the region SHALL be unchanged: the brackets SHALL NOT be rewritten to `&#91;` as WordPress's internal escaping would do and then restore.
3. Nested shortcodes SHALL expand through `ShortcodeCall.Expand`, which a handler calls on its content, to a depth of 5.
4. Stored content SHALL NOT change; expansion happens on read.

### Requirement 3: Registry and extension API

**User story:** As a Go extension author, I want to register a shortcode, so that I can add one without forking grimoire.

#### Acceptance criteria

1. `pkg/extensions` SHALL expose `ShortcodeCall`, `ShortcodeHandler` and `RegisterShortcode(tag string, h ShortcodeHandler) error`, with types that import nothing from `internal/`, so a module outside this repository can use them.
2. `RegisterShortcode` SHALL return an error for an empty tag, a tag containing `<`, `>`, `&`, `/`, `[`, `]`, `=`, whitespace or a control character, a nil handler, and a tag that is already registered.
3. WHEN a tag registered through `pkg/extensions` collides with a core shortcode, THEN startup SHALL fail with an error naming the tag. Core shortcodes SHALL be registered by `cmd/grimoire` assembly, not in `init()`.
4. A handler panic SHALL be recovered, logged with the tag name only (never the content or attributes), and the call SHALL be left as its source text.
5. `extensions.ShortcodeTags()` SHALL return the sorted tag set, and `content.Excerpt` SHALL use it with the core tag names (Requirement 6.3).

### Requirement 4: Limits and denial of service

**User story:** As an operator, I want expansion bounded, so that a hostile or accidental post cannot exhaust CPU or memory.

#### Acceptance criteria

1. A stage input longer than 1 MiB SHALL be returned unexpanded and logged once at `WARN` (length only).
2. A render SHALL expand at most 256 calls; further calls SHALL stay as source text. Nesting SHALL stop at depth 5.
3. A render's output SHALL NOT exceed 4 MiB; when a handler's output would pass the budget, that call and every later one SHALL stay as source text.
4. A handler SHALL receive the request's `ctx`; a canceled context SHALL stop expansion and return the text expanded so far plus the unexpanded remainder.
5. `[gallery]` SHALL list at most 100 attachments, and a render SHALL read at most 200 attachments in total.
6. Limits are fields of `shortcode.Limits` with these defaults; there is no configuration key (Open question 13).

### Requirement 5: Core shortcodes

**User story:** As a reader, I want `[caption]` and `[gallery]` and the media shortcodes to render as they do in WordPress.

#### Acceptance criteria

1. `[caption]` and `[wp_caption]` SHALL produce `<figure id class style><content><figcaption class="wp-caption-text">caption</figcaption></figure>` as `img_caption_shortcode` does for an HTML5 theme: the old-style form (`caption` attribute) and the new-style form (an `<img>`, optionally inside `<a>`, followed by the caption text); `width` less than 1 or an empty caption SHALL return the inner content unchanged; `width` SHALL be an integer rendered as `style="width: Npx"`; `align` defaults to `alignnone`; ids pass through `sanitize_html_class` rules.
2. `[gallery]` SHALL list image attachments from `ids` (in the given order), `include`, `exclude`, or the current post's attachments, with `columns` (default 3), `size` (default `thumbnail`), `link` (`file`, `none`, or the attachment page) and `orderby`/`order`, in HTML5 form (`div.gallery`, `figure.gallery-item`, `div.gallery-icon`, `figcaption.wp-caption-text.gallery-caption`). WHEN `IsFeed(ctx)` is true, THEN it SHALL return a plain list of linked images, as core does.
3. A gallery on a post other than the current one (`id` attribute) SHALL list attachments only when that post is published and has no password; otherwise it SHALL return the empty string.
4. `[audio]` and `[video]` SHALL accept `src` (and the `mp3`, `m4a`, `ogg`, `wav`, `mp4`, `m4v`, `webm`, `ogv` source attributes, using the first present), `loop`, `autoplay`, `preload`, `width`, `height` and, for video, `poster` (accepted, then dropped by tier B; Open question 6), and SHALL emit native `<audio controls>` or `<video controls>` with no JavaScript player. WHEN `IsFeed(ctx)` is true, THEN they SHALL emit a link to the file instead. A source whose scheme is not `http`, `https` or relative SHALL produce no element.
5. `[embed]` SHALL emit `<a href="URL">URL</a>` for an `http` or `https` URL taken from the content, and SHALL make no network request (Open question 1). A non-URL, a URL with another scheme or a URL over 2048 bytes SHALL expand to the empty string.
6. Every attribute value SHALL be escaped with `html.EscapeString` and every URL validated before it enters markup. Every handler's output SHALL pass `Policy.SanitizeAt(PostContent, TierB, …)` in the stage, so a handler cannot emit `<script>`, `<iframe>`, an `on*` attribute or a `javascript:` URL even if it tries (Open question 5).
7. `[playlist]` SHALL stay as source text in the body and be removed by the excerpt strip (Open question 7).

### Requirement 6: Pipeline wiring, protected rows, feeds, REST and excerpts

**User story:** As a site owner, I want shortcodes to run everywhere WordPress runs them, and nowhere they could leak a locked post.

#### Acceptance criteria

1. The shortcode stage SHALL be added in `cmd/grimoire/assembly.go` with `pipeline.With(content.ContentStage{Name: "shortcodes", Priority: content.StagePriorityShortcodes, Run: …})`, on the one pipeline M28 builds for the server and the `RESTMapper`.
2. `postView` SHALL call the pipeline, so single posts and pages expand shortcodes. For a locked row the existing order SHALL hold: `Server.postViewWith` blanks `Content` before `postView` runs, so no shortcode code sees a locked row's text. The front end therefore also strips block comments (a visible HTML change that M28 deliberately left to M29).
3. `content.Excerpt` SHALL strip only registered tags (the core names plus `extensions.ShortcodeTags()`), as `strip_shortcodes` does, keeping unregistered bracket text. Consequently an auto excerpt (and a feed summary) of `see [1] and [gallery ids="1,2"]` becomes `see [1] and`. M28's `TestFeedExcerptStripsBracketedText` is updated in the same PR.
4. REST `content.rendered` for posts, pages, custom types and revisions SHALL expand shortcodes through the same pipeline; `content.raw` SHALL stay the stored text.
5. Feeds SHALL render item content through the pipeline with `FeedContext` and the current post (the M28 `itemFor` change), and SHALL never reach the pipeline for a locked row. `description` SHALL still use `Excerpt`.
6. A shortcode SHALL NOT run, and a handler SHALL NOT be called, for a draft, private, future, trashed or locked row on any public path (HTML, REST or feed). Tests SHALL plant a registered `[secret-body]` handler that records calls and assert it is never called for those rows.
7. A handler SHALL NOT receive a `domain.Post` or a database handle from the stage; core handlers get only the narrow readers they need (`domain.MediaRepository`, `domain.PostMetaRepository`, a published-post lookup).

### Requirement 7: Out of scope behavior stays out

**User story:** As a maintainer, I want the scope boundaries explicit.

#### Acceptance criteria

1. `[embed]` SHALL NOT fetch, discover or cache anything, and no bare-URL autoembed SHALL occur (Open question 8).
2. No shortcode SHALL run in comments, widgets, menus, titles or manual excerpts.

### Requirement 8: Documentation, wiring and tests

**User story:** As a maintainer, I want the behavior documented and pinned.

#### Acceptance criteria

1. `docs/compatibility.md` SHALL describe, in the PR that ships each behavior: the grammar and its deviations from WordPress (Open questions 2, 4, 5, 6, 9, 10), the registry and `RegisterShortcode`, the escaping and sanitizing rule, the limits, the three visible changes (front-end block-comment stripping, excerpts, REST `content.rendered`), and the core shortcodes. It SHALL update the "Excerpts" section and the "REST `content.rendered` asymmetry" neighbourhood.
2. `plans/README.md` (row 29), `plans/wordpress-core-parity-roadmap/remaining-work.md` (Tier 1 item 7, and the open decision on outbound requests, which M29 resolves to "never" for oEmbed) and the comment above `postView` SHALL be updated in the PR that ships the change.
3. Each PR SHALL carry a wiring test through `cmd/grimoire` `buildHandler` on SQLite, so a stage that no assembly path wires fails a test, not production.
4. Core-shortcode goldens SHALL come from WordPress output (capture task 5.1) or, when no plugin-free capture exists, from the core source quoted in `design.md`, and the PR description SHALL say which.
5. M29 changes no storage code and adds no table, column or option, so no cross-vendor run is required beyond the standing gate. If a task adds a storage port after all (Open question 9, alternative), it adds a contract test and runs on MySQL 8.0 and PostgreSQL 16.

## Out of scope

- `[playlist]` rendering, MediaElement.js and any player script, the `wp-mediaelement` styles, and `wp_get_attachment_image` `srcset` inside galleries.
- Outbound oEmbed, oEmbed discovery, caching of embeds, the `oembed_cache` postmeta, `autoembed` of bare URLs, and the `/wp-json/oembed/1.0/` endpoints.
- Shortcodes in widgets, comments and menus, `do_shortcode` as a template function, and shortcode registration from content (no UI).
- Blocks: Gutenberg dynamic blocks (`core/gallery`, `core/audio` and the rest) are stored as HTML and render as stored.
- `wptexturize`, `wpautop`, `shortcode_unautop`, `convert_smilies`, `wp_filter_content_tags` and the non-HTML5 (`dl`/`dt`/`dd`) markup of classic themes.
- PHP shortcodes and plugin shortcodes. A plugin's shortcode stays literal until a Go extension registers it.
- The `strip_shortcodes_tagnames`, `pre_do_shortcode_tag`, `do_shortcode_tag`, `shortcode_atts_{tag}`, `post_gallery`, `img_caption_shortcode` and `use_default_gallery_style` filters.

## Open questions

Each has a default; the tasks implement it. Ask the owner before the task named, and record the answer in `tasks.md` Notes.

1. **Outbound oEmbed: allowed, allow-listed, or never?** Default: never. `[embed]` renders the link WordPress itself falls back to, and grimoire makes no outbound request. oEmbed output would also be reduced by tier B, which has no `iframe`. Alternative: an opt-in `embeds.providers` allow-list (host list, 3-second timeout, 64 KiB response cap, no redirects off-list, private and loopback addresses refused, result cached in memory) that returns the provider's link and thumbnail but never its HTML; a later milestone, after the roadmap's open decision on outbound requests. Affects tasks 9.1 and 9.2.
2. **Unknown shortcodes.** Default: left verbatim, as WordPress does. Alternative: strip them. Affects tasks 1.1 and 1.2.
3. **Duplicate registration.** Default: an error, and a core-name collision stops startup. WordPress lets a later `add_shortcode` replace an earlier one. Alternative: last registration wins, with a `WARN`. Affects tasks 2.1 and 2.2.
4. **Expansion inside HTML tags, attributes and `script`/`style`/`textarea`.** Default: never (Requirement 2.1). WordPress expands inside attribute values (then kses-filters the attribute) and inside `script` and `style` text. The default closes a class of injection and costs only content that put a shortcode in an attribute, which is rare. Alternative: copy WordPress. Affects tasks 1.1 and 1.2.
5. **Sanitizing handler output.** Default: every handler's output passes tier B, even when the post's author held `unfiltered_html`, and there is no bypass flag. Alternative: a registration option that marks a handler trusted (compiled-in code, so the trust is the author's), for an extension that must emit an `iframe` or `<script>`. Affects tasks 3.1 and 3.2.
6. **HTML5 markup only, and what tier B removes.** Default: `figure`/`figcaption` for captions and `figure.gallery-item` for galleries, always. Classic WordPress themes without `html5` support emit `dl`/`dt`/`dd` and an inline `<style>`, and tier B has no `style` element. `<source>` and `poster` are also outside tier B, so `[audio]` and `[video]` use the `src` attribute and drop fallbacks and posters. Alternative: widen tier B (a policy change for every write path) or add a render-only tier. Affects tasks 6.2 and 7.2.
7. **`[playlist]`.** Default: stays literal in the body, and is stripped from excerpts so excerpts do not regress. Alternative: expand to a list of links to the tracks. Affects tasks 4.2 and docs.
8. **Autoembed of a bare URL on its own line.** Default: no. WordPress turns it into an embed at priority 8. Without a fetch it would only make a link, which the text already is. Affects docs only.
9. **How `[gallery ids=…]` reads attachments.** Default: `MediaRepository.ByID` per id, at most 100 per gallery and 200 per render, memoized per render, so M29 changes no storage code. Alternative: a `MediaRepository.ByIDs` bulk read (storage port, contract tests on three vendors), one query per gallery. Affects task 8.3.
10. **Excerpts and bracketed text.** Default: strip only registered tags (Requirement 6.3). That keeps `[1]` and `[citation needed]` in excerpts and feed summaries, as WordPress does, and changes today's output. Alternative: keep today's strip-all regex. Affects task 4.2.
11. **REST `content.rendered` and the front end change.** Default: both change as in Requirement 6 (REST expands; the front end also strips block comments). Both match WordPress. Alternative: ship the stage behind a `content.shortcodes` configuration key, off by default for one release. Affects tasks 4.3 and 4.4.
12. **Real WordPress capture.** Task 5.1 needs a plugin-free WordPress 6.x or 7.x site and no secrets. Default: if none is available when PR 2 opens, the PR description says so and the goldens are derived from the core source quoted in `design.md`. The dev site cannot supply them (Evidence).
13. **Limit values.** Default: 1 MiB input, 256 calls, depth 5, 4 MiB output, 100 and 200 attachments. WordPress has no limits. Alternative: configuration keys under `content.shortcodes`. Affects tasks 1.2 and 3.2.

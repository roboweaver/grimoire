# REST parity: `wp/v2` routes

Every `wp/v2` route grimoire serves, with its methods and status, so gaps are
visible without reading code. The patterns below are the keys of `restRoutes()`
in `internal/web/rest_router.go` (the registered post-type and taxonomy routes
are described after the table). A route marked "when wired" is registered, and
listed in `/wp-json/` and `/wp-json/wp/v2/`, only when its service is wired;
`buildHandler` wires all of them.

Status: **served** (the WordPress methods are answered), **partial** (some
methods or parameters are missing), **missing** (not served). The last column
names the milestone that owns the gap.

| Route pattern | Methods served | Status | Gap and owner |
|---|---|---|---|
| `/wp/v2/posts` | `GET`, `POST` | served | `context`, `_fields`, `OPTIONS` not applied to existing routes (unscheduled). Protected rows: see the note below the table (M26) |
| `/wp/v2/posts/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | |
| `/wp/v2/pages` | `GET`, `POST` | served | as posts |
| `/wp/v2/pages/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | as posts |
| `/wp/v2/comments` | `GET`, `POST` | served | |
| `/wp/v2/comments/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `POST`, `DELETE` | served | when the comment edit port is wired (M25) |
| `/wp/v2/media` | `GET`, `POST` | served | |
| `/wp/v2/media/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | image sub-sizes (M33) |
| `/wp/v2/users` | `GET`, `POST` | served | |
| `/wp/v2/users/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | |
| `/wp/v2/users/me` | `GET` | partial | `?context=view` honored; `POST`, `PUT`, `PATCH`, `DELETE` answer `404 rest_user_invalid_id` (unscheduled) |
| `/wp/v2/users/me/application-passwords` | `GET`, `POST` | partial | `DELETE` of the whole set, `GET` and `PUT` of one password are missing (unscheduled) |
| `/wp/v2/users/me/application-passwords/(?P<uuid>[\w-]+)` | `DELETE` | partial | as above |
| `/wp/v2/categories` | `GET`, `POST` | served | |
| `/wp/v2/categories/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | |
| `/wp/v2/tags` | `GET`, `POST` | served | |
| `/wp/v2/tags/(?P<id>[\d]+)` | `GET`, `PUT`, `PATCH`, `DELETE` | served | |
| `/wp/v2/types` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/types/(?P<type>[\w-]+)` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/taxonomies` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/taxonomies/(?P<taxonomy>[\w-]+)` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/statuses` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/statuses/(?P<status>[\w-]+)` | `GET`, `OPTIONS` | served | M24 |
| `/wp/v2/settings` (when wired) | `GET`, `POST`, `PUT`, `PATCH`, `OPTIONS` | served | 20 core settings; `page_for_privacy_policy` not exposed |
| `/wp/v2/search` (when wired) | `GET`, `OPTIONS` | served | `post-format` answers `[]`; `_embed` not populated |
| `/wp/v2/{posts,pages,rest_base}/(?P<parent>[\d]+)/revisions` (when wired) | `GET` | served | autosave rows excluded; no `Link` headers (M25) |
| `/wp/v2/{posts,pages,rest_base}/(?P<parent>[\d]+)/revisions/(?P<id>[\d]+)` (when wired) | `GET`, `DELETE` | served | `DELETE` needs `force=true` (M25) |
| `/wp/v2/{posts,pages,rest_base}/(?P<id>[\d]+)/autosaves` (when wired) | `GET`, `POST` | served | parent never updated; `preview_link` omitted (M25) |
| `/wp/v2/{posts,pages,rest_base}/(?P<parent>[\d]+)/autosaves/(?P<id>[\d]+)` (when wired) | `GET` | served | (M25) |

**Registered post types and taxonomies.** Each registered post type serves
`/wp/v2/{rest_base}` and `/wp/v2/{rest_base}/(?P<id>[\d]+)`, and each registered
taxonomy the same pair, with the methods of posts and categories when the write
service is wired and `GET` only otherwise. They are listed in the indexes from
the registry (`restRouteIndex`). They answer `405` for `OPTIONS`.
**Protected rows (M26).** On the posts, pages and registered-type routes, a row
with a `post_password` answers `content.rendered` and `excerpt.rendered` as `""`
and `content.protected` as `true`, unless the caller can edit the row (any
context) or sends `?password=` equal to the password. A wrong non-empty
`password` on an item (`/{id}` or `?slug=`) answers `403
rest_post_incorrect_password`; on a collection the row stays blank. An anonymous
`?search=` skips protected rows. The media `_embedded.up` follows the same rule.
WordPress also sends `excerpt.protected`; grimoire does not. See
`docs/compatibility.md`.

## Routes WordPress serves that grimoire does not

| WordPress route | Status | Owner |
|---|---|---|
| `/wp/v2/block-types`, `/blocks`, `/block-renderer`, `/block-directory`, `/pattern-directory`, `/block-patterns` | missing | M32, M40 |
| `/wp/v2/themes`, `/plugins`, `/sidebars`, `/widgets`, `/widget-types`, `/menus`, `/menu-items`, `/menu-locations`, `/templates`, `/template-parts`, `/global-styles`, `/navigation` | missing | M32, M40 |
| `/wp/v2/search` for `post-format` results | served as `[]` | M24 |
| `OPTIONS` on every route not listed with `OPTIONS` above | missing (`405`) | unscheduled |
| Other namespaces (`oembed/1.0`, `wp-site-health/v1`, `wp-block-editor/v1`, `batch/v1`) | missing | M32, M40 |

Differences in the shape of served routes (term results in `search`, the
`OPTIONS` `Allow` header, the types schema) are listed in
[compatibility.md](./compatibility.md).

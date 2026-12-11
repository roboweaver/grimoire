package domain

import (
	"context"
	"time"
)

// PostRepository reads posts and pages from the backing store. Implementations
// live under internal/storage and must return ErrNotFound when a single record
// is missing.
type PostRepository interface {
	// RecentPosts returns published posts (post_type "post") newest first.
	RecentPosts(ctx context.Context, limit, offset int) ([]Post, error)
	// BySlug returns a single published post/page by its slug (post_name).
	// When types is empty, implementations default to {"post", "page"}.
	BySlug(ctx context.Context, slug string, types ...string) (Post, error)
	// PublishedByID returns a single published post/page by primary key, or
	// ErrNotFound. When types is empty, implementations default to
	// {"post", "page"}.
	//
	// Named for its filter rather than called ByID, for two reasons. The
	// concrete adapter satisfies both this port and PostWriter, whose
	// ByID(ctx, id) returns a row *regardless of status* for editing, so the
	// names would collide outright. More importantly the published filter is
	// the entire point: this backs the %post_id% permalink token, where the id
	// arrives from a visitor's URL, so a status-blind lookup would disclose
	// drafts, private and trashed posts at a trivially guessable address. A
	// method named ByID sitting next to one that ignores status is a trap; this
	// name makes the difference unmissable at every call site.
	PublishedByID(ctx context.Context, id int64, types ...string) (Post, error)
	// PublishedArchive returns published posts matching f, newest first
	// (post_date DESC, ID DESC). It is the descendant-inclusive archive read
	// backing the category, tag, author and date archives: the caller resolves
	// a category's descendant set and passes the whole set in
	// ArchiveFilter.TermIDs, so this method does not walk the taxonomy itself
	// (Req 1.6, 3.1).
	//
	// A post matching more than one of f.TermIDs -- one filed under both a
	// parent and a child -- appears exactly once (Req 3.3).
	PublishedArchive(ctx context.Context, f ArchiveFilter, limit, offset int) ([]Post, error)
	// CountPublishedArchive returns the number of published posts matching f,
	// ignoring limit/offset. It counts the same set PublishedArchive lists,
	// distinct on post ID, so M8's Page.Total and Page.TotalPages describe the
	// rows actually listed (Req 3.2, 3.3).
	CountPublishedArchive(ctx context.Context, f ArchiveFilter) (int, error)
}

// ArchiveFilter selects published posts for an archive listing. One filter type
// covers all four archive kinds (category, tag, author, date), following
// AdminPostFilter/MediaFilter's established zero-value-means-unfiltered
// convention.
//
// post_status='publish' is deliberately NOT a field. It is applied
// unconditionally by every implementation, so no caller can turn it off: these
// reads serve anonymous visitors, and the public read guarantee in
// docs/compatibility.md holds by construction rather than by every call site
// remembering to ask for it (Req 3.4).
type ArchiveFilter struct {
	// Taxonomy and TermIDs select by term. TermIDs is a set -- a category plus
	// its descendants -- so an empty TermIDs with a non-empty Taxonomy means
	// "no terms" and matches nothing; it is NOT unfiltered. Degrading an empty
	// descendant set to unfiltered would serve the whole site at a category
	// URL. Both empty means unfiltered by term.
	Taxonomy string
	TermIDs  []int64

	// AuthorID selects by post_author; 0 means unfiltered.
	AuthorID int64

	// Start and End are a half-open range on post_date: [Start, End). A zero
	// value means unbounded on that side.
	//
	// They are deliberately NOT named After/Before. MediaFilter, in this same
	// package, already carries After/Before, and its Before is an inclusive
	// *day-end*: mediaWhere compares against formatTS(f.Before.AddDate(0, 0, 1))
	// (internal/storage/wprepo/media.go:79-83, with a comment saying so), which
	// makes MediaFilter's convention [After, Before+1day). Two filter types in
	// internal/domain whose identically-named date fields meant opposite things
	// would be a trap for whoever writes the third, so this one names its bounds
	// for what they are. MediaFilter is left alone: renaming its fields would
	// churn a tested read path for no behavioral gain (Req 6.4).
	Start time.Time
	End   time.Time

	// Types selects by post_type. Empty defaults to {"post"}, matching
	// RecentPosts and WordPress's own archive queries, so a published page
	// assigned to a category does not appear in that category's archive
	// (Req 3.5).
	Types []string
}

// TermRepository resolves taxonomy terms.
type TermRepository interface {
	// BySlug returns the term for a taxonomy/slug pair, or ErrNotFound.
	BySlug(ctx context.Context, taxonomy, slug string) (Term, error)
}

// PostTermsRepository resolves the taxonomy terms related to a post. It is
// additive and read-only: no schema change beyond the {prefix}posts columns
// added by the 0004 migration is required, since it reads the existing
// {prefix}term_relationships/{prefix}term_taxonomy/{prefix}terms tables.
type PostTermsRepository interface {
	// TermsForPost returns the term IDs related to postID under taxonomy
	// (e.g. "category" or "post_tag"), in name-ascending order (not insertion
	// order), so REST responses are deterministic across vendors. A post with
	// no matching terms, or a nonexistent post ID, returns an empty slice and
	// a nil error.
	TermsForPost(ctx context.Context, postID int64, taxonomy string) ([]int64, error)
}

// AdminPostFilter selects content for the read-only admin list. Unlike the
// public read path it is not limited to published posts, so it can surface
// drafts and pages. All fields are additive read filters; nothing here alters
// schema, so the existing-WordPress-DB overlay is unaffected.
type AdminPostFilter struct {
	Types    []string // e.g. {"post","page"}; empty = both post and page
	Statuses []string // e.g. {"publish","draft","pending","private"}; empty = every status except trash; {"trash"} = only trashed rows
	Limit    int      // page size; <=0 means "no limit"
	Offset   int      // rows to skip

	// Search, when non-empty, restricts results to posts whose title or
	// content contains the term (case-insensitive substring match).
	Search string
	Author int64 // 0 means unfiltered (Req 4.5)
	// OrderBy selects the sort column: "date" (default) or "id".
	OrderBy string
	// Order selects sort direction: "desc" (default) or "asc".
	Order string
}

// AuthorOption is a minimal, privacy-conscious author identity for admin
// filter UIs: an ID plus a display name only (no email, login, or role).
type AuthorOption struct {
	ID          int64
	DisplayName string
}

// AdminPostRepository lists and counts content for the admin, including drafts
// and pages. Both methods are pure reads (SELECT / COUNT); neither writes.
type AdminPostRepository interface {
	// ListForAdmin returns posts matching the filter ordered newest first
	// (post_date DESC, ID DESC).
	ListForAdmin(ctx context.Context, f AdminPostFilter) ([]Post, error)
	// CountForAdmin returns the total number of posts matching the filter,
	// ignoring Limit/Offset (used for pagination totals).
	CountForAdmin(ctx context.Context, f AdminPostFilter) (int, error)
	// Authors returns the distinct set of users who have authored at least
	// one post or page, ordered by display name. It never returns users with
	// no authored content, so it cannot be used as a general user directory.
	Authors(ctx context.Context) ([]AuthorOption, error)
}

// PostCounter counts posts for the dashboard. Additive; pure COUNT(*).
type PostCounter interface {
	// CountByStatus counts posts of the given post_type and post_status. An
	// empty typ matches any type; an empty status matches every status
	// except trash (count the trash with status "trash").
	CountByStatus(ctx context.Context, typ, status string) (int, error)
}

// UserCounter counts user rows for the dashboard. Additive; pure COUNT(*).
type UserCounter interface {
	// CountUsers returns the number of rows in {prefix}users.
	CountUsers(ctx context.Context) (int, error)
}

// TermCounter counts taxonomy terms for the dashboard. Additive; pure COUNT(*).
type TermCounter interface {
	// CountTerms returns the number of terms in the given taxonomy (e.g.
	// "category").
	CountTerms(ctx context.Context, taxonomy string) (int, error)
}

// CommentFilter selects comments for the public list or admin queue. Empty
// Statuses means every status except post-trashed (name it to list those);
// PostID 0 means across all posts.
type CommentFilter struct {
	PostID   int64
	Statuses []string
	Limit    int
	Offset   int
}

// CommentRepository reads comments from {prefix}comments.
type CommentRepository interface {
	List(ctx context.Context, f CommentFilter) ([]Comment, error)
	Count(ctx context.Context, f CommentFilter) (int, error)
	ByID(ctx context.Context, id int64) (Comment, error)
}

// CommentWriter inserts and moderates comments.
type CommentWriter interface {
	Create(ctx context.Context, c Comment) (int64, error)
	UpdateStatus(ctx context.Context, id int64, status string) error
}

// CommentEditor edits and deletes comments. It is separate from CommentWriter
// so existing fakes of that interface keep compiling.
type CommentEditor interface {
	// Update writes comment_post_ID, comment_author, comment_author_email,
	// comment_author_url, comment_author_IP, comment_date, comment_date_gmt,
	// comment_content, comment_agent, comment_parent and user_id of c.ID and
	// nothing else. ErrNotFound when no row has that ID.
	Update(ctx context.Context, c Comment) error
	// Delete removes the comment, re-pointing its replies at its own parent and
	// deleting its commentmeta, in one transaction. ErrNotFound when absent.
	Delete(ctx context.Context, id int64) error
}

// CommentMetaRepository reads and writes {prefix}commentmeta.
type CommentMetaRepository interface {
	Get(ctx context.Context, commentID int64, key string) (string, error)
	Set(ctx context.Context, commentID int64, key, value string) error
	ByComment(ctx context.Context, commentID int64) (map[string]string, error)
	Delete(ctx context.Context, commentID int64, key string) error
}

// MediaFilter selects attachments for the media library. ParentID 0 means any.
type MediaFilter struct {
	ParentID int64
	Search   string
	Type     string // "", "image", "video", "audio", or "document"
	After    time.Time
	Before   time.Time
	Limit    int
	Offset   int
}

// MediaRepository lists and reads attachments.
type MediaRepository interface {
	List(ctx context.Context, f MediaFilter) ([]Media, error)
	Count(ctx context.Context, f MediaFilter) (int, error)
	ByID(ctx context.Context, id int64) (Media, error)
}

// MediaWriter creates attachments and updates attachment parents and metadata.
type MediaWriter interface {
	// Create inserts an attachment and returns its generated ID. m.AuthorID is
	// written to post_author (0 for callers that do not set it -- the pre-10.B
	// behavior; the author seam is threaded one layer up through
	// content.MediaUpload, so no signature change is needed here, Req 3.6).
	Create(ctx context.Context, m Media) (int64, error)
	// SetParent sets the attachment's post_parent, or ErrNotFound when no
	// attachment has the given ID.
	SetParent(ctx context.Context, id, parentID int64) error
	// UpdateMeta persists an attachment's editable metadata to its existing
	// storage locations: title -> post_title, caption -> post_excerpt, and
	// description -> post_content on the attachment's {prefix}posts row, and
	// alt_text -> the _wp_attachment_image_alt {prefix}postmeta row (Req 3.1,
	// 3.2). It returns ErrNotFound when no attachment has the given ID, matching
	// the SetParent contract (Req 3.4). The parent (post) is NOT updated here;
	// it continues to flow through SetParent rather than being folded into this
	// method (Req 3.5, D2).
	UpdateMeta(ctx context.Context, id int64, m MediaMeta) error
	// Delete hard-deletes an attachment and its dependents in one transaction
	// (deepest-dependency-first so no orphan survives a partial failure):
	// nav_menu_item rows pointing at it, _thumbnail_id postmeta on other posts
	// that reference it, its comments and commentmeta, its term_relationships
	// (except NonPostObjectTaxonomies, with term_taxonomy counts recomputed),
	// its postmeta, and finally its posts row. It returns ErrNotFound, rolling
	// everything back, when no row with the given ID has post_type
	// 'attachment' (a post or page ID is never deleted here). It does NOT touch
	// the on-disk file or the post_parent of child attachments -- the unlink is
	// content.MediaWriteService's job, because the storage layer has no
	// knowledge of UploadsDir.
	Delete(ctx context.Context, id int64) error
}

// NavMenuRepository reads menus and their items.
type NavMenuRepository interface {
	Menus(ctx context.Context) ([]NavMenu, error)
	MenuBySlug(ctx context.Context, slug string) (NavMenu, error)
	MenuByID(ctx context.Context, id int64) (NavMenu, error)
	MenuByLocation(ctx context.Context, theme, location string) (NavMenu, error)
}

// NavMenuWriter creates, updates, and deletes nav_menu terms and their
// nav_menu_item posts. It is the write counterpart of the read-only
// NavMenuRepository; wprepo.NavMenuRepo implements both. Every method writes the
// same {prefix}terms / {prefix}term_taxonomy / {prefix}posts / {prefix}postmeta /
// {prefix}term_relationships layout the read path assembles, so a written menu
// round-trips through Menus/MenuByID unchanged (Req 3.2, 6.1).
type NavMenuWriter interface {
	// CreateMenu inserts one nav_menu term (a {prefix}terms row plus a
	// {prefix}term_taxonomy row, taxonomy="nav_menu") and returns its term_id.
	// name and slug are already sanitized/normalized by the service; slug is
	// already collision-resolved (CreateMenu does the final uniqueness check in
	// its transaction to close the create/create race). (Req 1.1)
	CreateMenu(ctx context.Context, name, slug string) (int64, error)

	// UpdateMenu applies a partial update to an existing nav_menu term's
	// name/slug. A nil field is left unchanged (Req 1.2). Returns
	// domain.ErrNotFound when id is not a nav_menu term (Req 1.4).
	UpdateMenu(ctx context.Context, id int64, patch NavMenuPatch) error

	// DeleteMenu removes the menu term, its term_taxonomy row, every linked
	// nav_menu_item post, those items' _menu_item_* postmeta rows, and the
	// term_relationships rows for the menu term, in one transaction, leaving no
	// orphan (Req 6.3). Returns domain.ErrNotFound when id is not a nav_menu
	// term (Req 1.4).
	DeleteMenu(ctx context.Context, id int64) error

	// CreateItem inserts one nav_menu_item post linked to menuID's term, writes
	// its _menu_item_* postmeta, and returns the new item's post ID. The item's
	// fields are fully specified (the service has sanitized label, validated a
	// custom URL, and validated the type and parent). Returns domain.ErrNotFound
	// when menuID is not a nav_menu term (Req 2.1, 2.4).
	CreateItem(ctx context.Context, menuID int64, item NavMenuItemInput) (int64, error)

	// UpdateItem applies a partial update to itemID (which must be a
	// nav_menu_item linked to menuID). A nil field is left unchanged (Req 2.2).
	// Returns domain.ErrNotFound when itemID is not an item of menuID (Req 2.4).
	UpdateItem(ctx context.Context, menuID, itemID int64, patch NavMenuItemPatch) error

	// DeleteItem removes itemID's {prefix}posts row, its postmeta and its
	// term_relationships rows (Req 2.3, 6.3). Children of itemID are
	// re-parented to itemID's own menu parent (top level when it had none) and
	// the affected term counts are recomputed. Returns domain.ErrNotFound when
	// itemID is not an item of menuID (Req 2.4).
	DeleteItem(ctx context.Context, menuID, itemID int64) error

	// ItemBelongsToMenu reports whether itemID is a nav_menu_item linked to
	// menuID's term. The service uses it for the parent-item validation of
	// Req 5.4 (a non-zero parent must be another item of the same menu) without
	// a second round-trip through the read port, which reads whole menus only.
	ItemBelongsToMenu(ctx context.Context, menuID, itemID int64) (bool, error)
}

// CommentSpamFilter classifies anonymous comment submissions before persistence.
type CommentSpamFilter interface {
	Evaluate(ctx context.Context, c Comment, post Post) (string, error)
}

// OptionRepository reads site options.
type OptionRepository interface {
	// Get returns an option value by name, or ErrNotFound.
	Get(ctx context.Context, name string) (string, error)
}

// PostMetaRepository reads REST-relevant single-valued postmeta ({prefix}postmeta)
// used to populate a post's featured_media and media_details fields. It is
// additive and read-only: no schema change beyond 0004 is required, since it
// reads the existing postmeta table.
type PostMetaRepository interface {
	// FeaturedMediaID returns the post's featured image attachment ID from
	// its "_thumbnail_id" postmeta value, or 0 if unset or unparsable.
	FeaturedMediaID(ctx context.Context, postID int64) (int64, error)
	// AttachmentMetadata returns the raw (PHP-serialized) value of an
	// attachment post's "_wp_attachment_metadata" postmeta, or "" if unset.
	AttachmentMetadata(ctx context.Context, postID int64) (string, error)
	// BackupSizes returns the raw (PHP-serialized) value of an attachment
	// post's "_wp_attachment_backup_sizes" postmeta, or "" if unset. When the
	// key is duplicated the row with the lowest meta_id wins.
	BackupSizes(ctx context.Context, postID int64) (string, error)
}

// PageTemplateReader reads the _wp_page_template postmeta of a row. It is
// separate from PostMetaRepository so existing fakes of that interface keep
// compiling.
type PageTemplateReader interface {
	// PageTemplate returns the value of the row's _wp_page_template meta, or ""
	// when the key is absent. When the key appears more than once the row with
	// the lowest meta_id wins, as get_post_meta( $id, $key, true ) returns it.
	PageTemplate(ctx context.Context, postID int64) (string, error)
}

// UserRepository reads and writes users ({prefix}users).
type UserRepository interface {
	// ByLogin returns a user by user_login, or ErrNotFound.
	ByLogin(ctx context.Context, login string) (User, error)
	// ByNicename returns a user by user_nicename, or ErrNotFound. It backs the
	// author archive route, which is why it lives on this interface rather than
	// on a narrower one. When more than one row shares the nicename it resolves
	// deterministically to the lowest ID — schema-legal duplicates are not an
	// error; see the implementation's doc comment for the divergence from
	// WordPress this entails.
	ByNicename(ctx context.Context, nicename string) (User, error)
	// ByID returns a user by ID, or ErrNotFound.
	ByID(ctx context.Context, id int64) (User, error)
	// Create inserts a new user and returns its generated ID.
	Create(ctx context.Context, u User) (int64, error)
	// UpdatePass replaces the stored password hash for a user. It returns
	// ErrNotFound when no user has the given ID.
	UpdatePass(ctx context.Context, id int64, passHash string) error
	// UpdateProfile writes only the non-nil fields of f to the user's
	// {prefix}users row (display_name/user_email/user_url/user_nicename),
	// leaving every nil field's column untouched. It returns ErrNotFound when
	// no user has the given ID, matching the UpdatePass contract. It never
	// touches description (usermeta, Req 3.4) or the password (that flows
	// through UpdatePass, Req 3.5).
	UpdateProfile(ctx context.Context, id int64, f UserProfileFields) error
	// ByEmail returns a user by user_email, or ErrNotFound when no user has
	// that email, mirroring ByLogin.
	ByEmail(ctx context.Context, email string) (User, error)
	// List returns users ordered by ID ascending, for REST /users pagination.
	List(ctx context.Context, limit, offset int) ([]User, error)
	// Count returns the total number of users, ignoring limit/offset (used
	// for pagination totals).
	Count(ctx context.Context) (int64, error)
	// Delete removes a user and reassigns-or-deletes their authored content in
	// one transaction. reassignTo == 0 deletes the user's authored
	// {prefix}posts rows (and those posts' postmeta and term_relationships, so
	// no orphan survives); a positive reassignTo sets post_author = reassignTo
	// on them instead. In both cases the authored-content step runs BEFORE the
	// user's {prefix}usermeta and {prefix}users rows are removed. It returns
	// ErrNotFound when no user has the given ID, matching the
	// UpdatePass/UpdateProfile contract.
	Delete(ctx context.Context, id int64, reassignTo int64) error
}

// NicenameConflict is one duplicated user_nicename: the value, how many rows
// share it, and the ID UserRepository.ByNicename resolves it to (Req 7.8).
type NicenameConflict struct {
	Nicename string
	Count    int   // rows sharing it, always >= 2
	WinnerID int64 // the ID ByNicename resolves to (the lowest of them)
}

// NicenameAuditor is the operator-only duplicate-nicename read, declared as its
// own narrow interface rather than added to UserRepository — following this
// package's established opt-in pattern (TermReader, PostCounter and MediaWriter
// are all declared alongside the wide interface they narrow).
//
// UserRepository is held by auth.Sessions, auth.ApplicationPasswords,
// content.UserService and the REST users path — every request path. Putting an
// operator-only diagnostic there would force both existing fakes
// (internal/auth/session_test.go:30, internal/content/userservice_test.go:22) to
// grow a method neither ever calls, to satisfy an interface neither needs it
// from. ByNicename stays on UserRepository because it has a request-path caller
// (the author archive route); this does not.
//
// The only consumer is "grimoire-cli migrate -check", so the only thing that
// needs to name this method is the interface that command depends on. No request
// path calls it: a per-request duplicate check would add a COUNT to every author
// archive hit for a condition that is nearly always absent, and the handler must
// still serve one of the two colliding authors either way.
//
// *wprepo.UserRepo satisfies both this and UserRepository, so the split costs no
// new concrete type — it only narrows what each caller has to know.
type NicenameAuditor interface {
	// DuplicateNicenames reports every user_nicename shared by more than one
	// row, ordered by nicename. Read-only, one aggregate query, called once by
	// "grimoire-cli migrate -check" and by nothing on the request path. No
	// duplicates is the common case and yields an empty result, not an error.
	DuplicateNicenames(ctx context.Context) ([]NicenameConflict, error)
}

// UserMetaRepository reads and writes user metadata ({prefix}usermeta). It
// models single-valued meta (the last write for a key wins), which is how
// grimoire stores {prefix}capabilities and {prefix}user_level.
type UserMetaRepository interface {
	// Get returns the value for a user's meta key, or ErrNotFound.
	Get(ctx context.Context, userID int64, key string) (string, error)
	// Set upserts a single-valued meta row for the user/key pair.
	Set(ctx context.Context, userID int64, key, value string) error
	// ByUser returns all single-valued meta for a user keyed by meta_key.
	ByUser(ctx context.Context, userID int64) (map[string]string, error)
}

// SessionRepository persists server-side sessions ({prefix}sessions).
type SessionRepository interface {
	// Create inserts a new session row.
	Create(ctx context.Context, s Session) error
	// ByID returns a session by its ID (hashed token), or ErrNotFound.
	ByID(ctx context.Context, id string) (Session, error)
	// Touch extends a session's expiry (rolling refresh). It returns
	// ErrNotFound when no session has the given ID.
	Touch(ctx context.Context, id string, expires time.Time) error
	// Delete removes a single session (logout).
	Delete(ctx context.Context, id string) error
	// DeleteByUser removes all of a user's sessions (revoke-all) and returns
	// the number of rows deleted.
	DeleteByUser(ctx context.Context, userID int64) (int64, error)
	// DeleteExpired removes sessions whose expiry is before the given time
	// (garbage collection) and returns the number of rows deleted.
	DeleteExpired(ctx context.Context, before time.Time) (int64, error)
}

// PostWriter creates, updates, and deletes posts and pages ({prefix}posts). It
// also reads a single post by ID so write services can authorize against the
// authoritative stored record rather than caller-supplied fields.
type PostWriter interface {
	// ByID returns the stored post/page by primary key regardless of status or
	// type, or ErrNotFound. Used to load the authoritative record for authz.
	ByID(ctx context.Context, id int64) (Post, error)
	// Create inserts a new post and returns its generated ID.
	Create(ctx context.Context, p Post) (int64, error)
	// Update replaces an existing post's fields by ID, or ErrNotFound.
	Update(ctx context.Context, p Post) error
	// Delete removes a post by ID, or ErrNotFound.
	Delete(ctx context.Context, id int64) error
}

// PostContentRow is the minimal projection the M14 backfill reads per row: just
// the primary key, the type (for the report and the targeting sanity of the
// walk), and the two content fields the sweep sanitizes. It is NOT domain.Post
// -- the backfill never needs post_author/date/status/etc. (Req 3.5).
type PostContentRow struct {
	ID      int64
	Type    string // post_type: one of post, page, revision
	Content string // post_content
	Excerpt string // post_excerpt
}

// PostContentBackfill streams the rows the M14 sanitization backfill targets:
// {prefix}posts rows whose post_type is one of the supplied types, across ALL
// post_status values, ordered by ID ascending so pagination is stable. It is a
// read-only port added for the backfill; it alters no existing PostRepo read
// (Req 8.4).
type PostContentBackfill interface {
	// BackfillPage returns up to limit targeted rows with ID strictly greater
	// than afterID, ordered by ID ascending. afterID == 0 starts the walk. The
	// returned rows carry only the fields the backfill needs (ID, post_type,
	// post_content, post_excerpt), never a full post row (Req 3.5). A page
	// shorter than limit (or empty) signals the walk is complete. The same row
	// is never returned twice and no targeted row is skipped, because the keyset
	// cursor is the monotonically increasing primary key (Req 3.4).
	BackfillPage(ctx context.Context, afterID int64, limit int, types []string) ([]PostContentRow, error)
}

// PostContentUpdater performs the M14 narrow write: it sets ONLY post_content
// and post_excerpt on one {prefix}posts row by ID. It MUST NOT be confused with
// PostWriter.Update, which replaces the whole row and unconditionally bumps
// post_modified/post_modified_gmt (internal/storage/wprepo/writers.go:63-104);
// this port exists so the backfill does neither (Req 4.2-4.4).
type PostContentUpdater interface {
	// UpdateContentFields sets post_content and post_excerpt on the row with the
	// given ID and changes NO other column -- notably not post_modified or
	// post_modified_gmt (Req 4.4). Both clean values are written even when only
	// one field changed, since each is a tier-B fixed point so rewriting the
	// unchanged one is a no-op in value (Req 4.5). Returns domain.ErrNotFound
	// when no row has the given ID, matching the PostWriter.Delete contract.
	UpdateContentFields(ctx context.Context, id int64, content, excerpt string) error
}

// PageNode is the lean M15 projection the page-ancestry walk is built on: the
// four {prefix}posts fields the walk needs and nothing more. It is NOT
// domain.Post -- the walk never reads the body columns, so a large pages table
// indexes cheaply (Req 7.1, 7.2).
type PageNode struct {
	ID       int64  // ID
	Slug     string // post_name
	ParentID int64  // post_parent (0 == top-level)
	Status   string // post_status
}

// PageReader streams the page graph the M15 hierarchical-page-URL walk is built
// on: {prefix}posts rows with post_type = 'page', across ALL post_status
// values, ordered by ID ascending so a keyset-paginated read returns every page
// exactly once. It is additive to the existing PostRepo reads and alters none
// of them (Req 7.4, 8.4).
type PageReader interface {
	// ListPages returns up to limit page rows with ID strictly greater than
	// afterID, ordered by ID ascending. afterID == 0 starts the walk. Every
	// page row is in scope regardless of status (NO post_status filter), because
	// an ancestry may have to climb through a non-published ancestor to reach a
	// published leaf (Req 7.1, 3.4). The returned rows carry only the projection
	// in PageNode, never a full post row (Req 7.2). A page shorter than limit
	// (or empty) signals the walk is complete. The same row is never returned
	// twice and no page is skipped, because the keyset cursor is the
	// monotonically increasing primary key (Req 7.3).
	ListPages(ctx context.Context, afterID int64, limit int) ([]PageNode, error)
}

// PostNode is the lean M12 projection of a post row of any type. It is the
// same shape as PageNode (ID, post_name, post_parent, post_status), so the M15
// ancestry walk can consume it unchanged (Req 2.5).
type PostNode = PageNode

// PostNodeReader is the post-type-parameterized sibling of PageReader: the
// keyset-paginated node read behind hierarchical custom-post-type URLs
// (M12 Req 2.5). It is additive and alters no existing read.
type PostNodeReader interface {
	// ListPostNodes returns up to limit rows of post_type == postType with ID
	// strictly greater than afterID, ordered by ID ascending. afterID == 0
	// starts the walk. Every post_status is in scope (NO status filter) so an
	// ancestry can climb through a non-published ancestor. A page shorter than
	// limit (or empty) signals the walk is complete (Req 2.5).
	ListPostNodes(ctx context.Context, postType string, afterID int64, limit int) ([]PostNode, error)
}

// AuthorTypeReader is the type-parameterized sibling of AdminPostRepository.Authors
// (M12 Req 2.3; D9). It is additive and alters no existing read.
type AuthorTypeReader interface {
	// AuthorsOfTypes returns the distinct users who authored at least one row
	// of any of the given post types, ordered by display name. An empty types
	// slice yields an empty result; storage never substitutes a default.
	AuthorsOfTypes(ctx context.Context, types []string) ([]AuthorOption, error)
}

// TypeCount is a name with a row count. It carries no content (M12 Req 11.3).
type TypeCount struct {
	Name  string
	Count int
}

// PostTypeAuditor is the operator-only diagnostic read behind `migrate -check`
// (M12 Req 11.1, 14.1; D9).
type PostTypeAuditor interface {
	// DistinctPostTypes returns every post_type with its row count across all
	// post_status values, ordered by name.
	DistinctPostTypes(ctx context.Context) ([]TypeCount, error)
}

// TaxonomyAuditor is the taxonomy twin of PostTypeAuditor (M12 Req 11.2, 14.1; D9).
type TaxonomyAuditor interface {
	// DistinctTaxonomies returns every term_taxonomy.taxonomy with its row
	// count, ordered by name.
	DistinctTaxonomies(ctx context.Context) ([]TypeCount, error)
}

// RevisionWriter is the storage port used by content.RevisionWriteService and
// content.AutosaveService. Revisions and autosave rows are ordinary rows in
// the same {prefix}posts table PostWriter already owns (post_type
// "revision"), so no separate repository type exists for them.
type RevisionWriter interface {
	// CreateRevision inserts a snapshot of a post as a new revision row
	// (post_type='revision', post_parent=parentID, post_status='inherit'),
	// attributed to authorID, and returns its generated ID. When autosave is
	// true the row is named/marked so AutosaveFor can find it later.
	CreateRevision(ctx context.Context, parentID, authorID int64, snapshot Post, autosave bool) (int64, error)
	// ListRevisions returns newest-first summaries (no content body) of every
	// non-autosave revision belonging to parentID.
	ListRevisions(ctx context.Context, parentID int64) ([]RevisionMeta, error)
	// RevisionByID returns the full content/title/excerpt for a single
	// revision (or autosave) row by its own ID, or ErrNotFound.
	RevisionByID(ctx context.Context, id int64) (Post, error)
	// AutosaveFor returns the single autosave row for (parentID, authorID),
	// or (Post{}, false, nil) when none exists yet.
	AutosaveFor(ctx context.Context, parentID, authorID int64) (Post, bool, error)
	// UpdateAutosave overwrites an existing autosave row's snapshot fields in
	// place by its revision ID, or ErrNotFound.
	UpdateAutosave(ctx context.Context, revisionID int64, snapshot Post) error
	// PruneRevisions deletes the oldest non-autosave revisions for parentID
	// beyond the newest `keep`, never touching the autosave row.
	PruneRevisions(ctx context.Context, parentID int64, keep int) error
	// DeleteRevisionsOf deletes every revision row (including the autosave,
	// if present) for parentID. Used on post delete (Req 1.6).
	DeleteRevisionsOf(ctx context.Context, parentID int64) error
}

// RevisionBrowser reads and deletes revision rows with their full content. It
// is separate from RevisionWriter so existing fakes keep compiling.
type RevisionBrowser interface {
	// ListRevisionPosts returns every revision row of parentID with all
	// columns, newest first (post_date DESC, ID DESC). Autosave rows are
	// included only when includeAutosaves is true.
	ListRevisionPosts(ctx context.Context, parentID int64, includeAutosaves bool) ([]Post, error)
	// AutosavesOf returns every autosave row of parentID, any author, newest
	// first. An empty result is an empty slice, not an error.
	AutosavesOf(ctx context.Context, parentID int64) ([]Post, error)
	// DeleteRevision deletes revision row id, only when its post_type is
	// 'revision' and its post_parent is parentID, with its postmeta rows, in
	// one transaction. ErrNotFound otherwise; nothing is deleted then.
	DeleteRevision(ctx context.Context, parentID, id int64) error
}

// ScheduledPostFinder is the read port the scheduler polls for due
// scheduled posts.
type ScheduledPostFinder interface {
	// DueScheduled returns every post with status="future" whose post_date
	// has already passed asOf.
	DueScheduled(ctx context.Context, asOf time.Time) ([]Post, error)
}

// TermWriter creates, updates, and deletes taxonomy terms ({prefix}terms +
// {prefix}term_taxonomy).
type TermWriter interface {
	// Create inserts a term and its taxonomy row, returning the term_id.
	Create(ctx context.Context, t Term) (int64, error)
	// Update renames an existing term's name/slug by term_id, or ErrNotFound.
	Update(ctx context.Context, t Term) error
	// Delete removes a term and its taxonomy rows by term_id, or ErrNotFound.
	Delete(ctx context.Context, id int64) error
}

// TermReader lists and bulk-resolves taxonomy terms. It is additive and
// read-only, added by M6 to serve the admin editor's term picker (Req 2.4)
// and post-detail term resolution (Req 4.1) — neither of which
// TermRepository.BySlug (single term by slug) can serve.
type TermReader interface {
	// ListByTaxonomy returns every term of the given taxonomy (e.g.
	// "category", "post_tag"), ordered by name.
	ListByTaxonomy(ctx context.Context, taxonomy string) ([]Term, error)
	// TermsByIDs bulk-resolves term IDs to full {ID, Name, Slug, Taxonomy}
	// objects. Unknown IDs are silently omitted from the result, not an
	// error. An empty ids slice returns an empty result and a nil error.
	TermsByIDs(ctx context.Context, ids []int64) ([]Term, error)
}

// PostTermsWriter replaces a post's taxonomy term relationships
// ({prefix}term_relationships). It is additive: no write path for
// term_relationships existed before M6 (PostTermsRepository, M5, is
// read-only).
type PostTermsWriter interface {
	// SetPostTerms replaces postID's term relationships for taxonomy with
	// exactly termIDs (an empty slice clears that taxonomy's terms from the
	// post), maintaining each affected term_taxonomy.count. Other taxonomies'
	// relationships for the same post are left untouched.
	SetPostTerms(ctx context.Context, postID int64, taxonomy string, termIDs []int64) error
}

// OptionWriter sets and deletes site options ({prefix}options).
type OptionWriter interface {
	// Set upserts an option value by name.
	Set(ctx context.Context, name, value string) error
	// Delete removes an option by name, or ErrNotFound.
	Delete(ctx context.Context, name string) error
}

// ThemeModCleaner removes theme mods and options that reference a specific
// attachment, mirroring WordPress's _delete_attachment_theme_mod() and
// WP_Site_Icon::delete_attachment_data(). It is additive: no existing port
// gains a method.
type ThemeModCleaner interface {
	// CleanAttachmentReferences removes, in one transaction:
	//  - the custom_logo and header_text keys of theme_mods_{stylesheet}
	//    when custom_logo's numeric value equals attachmentID;
	//  - the header_image and header_image_data keys when header_image's
	//    value has the same URL path as attachmentURL (scheme and host are
	//    ignored, so a stored absolute URL matches a relative attachmentURL);
	//  - the background_image key when background_image's value has the
	//    same URL path as attachmentURL;
	//  - option site_logo when its numeric value equals attachmentID;
	//  - option site_icon when its numeric value equals attachmentID.
	// When removing keys leaves theme_mods_{stylesheet} with none, the
	// option row is deleted rather than written back empty. Every other byte
	// of the stored value is preserved. A no-match, an absent option, or a
	// value that is not a well-formed serialized array is not an error.
	// stylesheet is the current "stylesheet" option's value; an empty one
	// skips the theme mods.
	CleanAttachmentReferences(ctx context.Context, attachmentID int64, attachmentURL string, stylesheet string) error
}

// PostDependentsPurger removes the rows that depend on a post and re-points the
// rows that name it as their parent, mirroring the parts of wp_delete_post that
// the existing ports cannot reach. It never deletes the post row itself.
type PostDependentsPurger interface {
	// PurgePostDependents, in one transaction:
	//  1. when reparentType != "": UPDATE posts SET post_parent = parentID
	//     WHERE post_parent = postID AND post_type = reparentType;
	//  2. UPDATE posts SET post_parent = parentID
	//     WHERE post_parent = postID AND post_type = 'attachment';
	//  3. DELETE commentmeta rows of comments with comment_post_ID = postID;
	//  4. DELETE comments with comment_post_ID = postID (every comment_approved state);
	//  5. DELETE postmeta with post_id = postID.
	// Neither update touches post_modified. No dependents is not an error and
	// the post row need not exist.
	PurgePostDependents(ctx context.Context, postID, parentID int64, reparentType string) error
}

// NonPostObjectTaxonomies lists taxonomies whose term_relationships rows name objects that are
// not posts, so a delete keyed on a post id must not remove them. In WordPress core this is
// link_category (object ids are wp_links ids).
var NonPostObjectTaxonomies = []string{"link_category"}

// PostTermRelationshipPurger removes the term relationships of a deleted post that the
// managed-taxonomy detach does not reach, mirroring wp_delete_object_term_relationships
// for taxonomies grimoire does not manage. It never deletes the post row itself.
type PostTermRelationshipPurger interface {
	// PurgeTermRelationshipsOf, in one transaction, deletes every term_relationships row whose
	// object_id is postID and whose taxonomy is not in NonPostObjectTaxonomies, then recounts
	// term_taxonomy.count of every term_taxonomy_id it removed a row from. No relationships is not
	// an error and the post row need not exist. It never changes terms, term_taxonomy rows other
	// than their count, or another object's relationships.
	PurgeTermRelationshipsOf(ctx context.Context, postID int64) error
}

// PostMenuItemPurger deletes the nav-menu items that point at a post,
// mirroring WordPress's _wp_delete_post_menu_item for the parts the existing
// ports cannot reach. It never deletes the post row itself.
type PostMenuItemPurger interface {
	// PurgeMenuItemsOf, in one transaction, deletes every nav_menu_item row whose
	// _menu_item_type is "post_type", _menu_item_object equals objectType and
	// _menu_item_object_id equals postID, together with each item's postmeta and
	// term_relationships rows, then recomputes term_taxonomy.count of every
	// nav_menu term taxonomy the items belonged to. No matching items is not an
	// error and the post row need not exist. Children of a deleted item get the
	// deleted item's menu parent (0 when it had none, or when that parent is
	// itself deleted, the nearest surviving ancestor); nothing else changes.
	PurgeMenuItemsOf(ctx context.Context, postID int64, objectType string) error
}

// TrashInfo is what WordPress recorded when it trashed a row. Each Has flag
// reports whether the corresponding meta row exists.
type TrashInfo struct {
	PreviousStatus    string
	HasPreviousStatus bool
	TrashedAt         time.Time
	HasTrashedAt      bool
	DesiredSlug       string
	HasDesiredSlug    bool
}

// RestoreRequest parameterizes PostTrasher.RestorePost.
type RestoreRequest struct {
	Status            string    // new post_status; never "trash"
	Slug              string    // explicit post_name; "" restores the stored desired name
	HierarchicalScope bool      // uniqueness is scoped to post_parent (pages, hierarchical types)
	At                time.Time // post_modified for the restore
}

// PostTrasher moves a row to and from the trash in the representation
// WordPress writes (wp_trash_post, wp_untrash_post, wp_trash_post_comments,
// wp_untrash_post_comments), so a WordPress sharing the database reads the
// result natively. Each method is one transaction. It never deletes a row, a
// revision, a term, a menu item or a child.
type PostTrasher interface {
	// TrashPost trashes id at the given time and returns the status the row
	// had. It returns ErrNotFound for a missing id and ErrAlreadyTrashed for a
	// row already in the trash.
	TrashPost(ctx context.Context, id int64, at time.Time) (previousStatus string, err error)
	// RestorePost takes id out of the trash. It returns ErrNotFound for a
	// missing id and ErrNotTrashed for a row that is not in the trash.
	RestorePost(ctx context.Context, id int64, req RestoreRequest) error
	// TrashInfo reads the trash meta of id (the first row by meta_id per key).
	// It returns ErrNotFound when the post row is missing.
	TrashInfo(ctx context.Context, id int64) (TrashInfo, error)
}

// TrashedPost is a trashed row with the time WordPress recorded when it was
// trashed. HasTrashedAt is false when _wp_trash_meta_time is missing or is not
// a number; such a row is never purged.
type TrashedPost struct {
	Post         Post
	TrashedAt    time.Time
	HasTrashedAt bool
}

// TrashedPostLister lists trashed rows for the scheduled purge.
type TrashedPostLister interface {
	// TrashedPosts returns up to limit rows whose post_status is trash and
	// whose post_type is in types, ordered by ID ascending, with ID greater than
	// afterID. Empty types returns no rows. TrashedAt comes from the lowest
	// meta_id _wp_trash_meta_time row, parsed in Go.
	TrashedPosts(ctx context.Context, types []string, afterID int64, limit int) ([]TrashedPost, error)
}

// SearchTerm is one parsed search word or phrase (M24 PR 3).
type SearchTerm struct {
	Text    string
	Exclude bool // WordPress "-word"
}

// PostSearchFilter selects published rows by keyword (M24 PR 3). Types must be
// non-empty.
type PostSearchFilter struct {
	Types            []string
	Terms            []SearchTerm
	Sentence         string // the whole query, for relevance ordering; "" disables it
	QueryTermCount   int    // number of raw tokens, for relevance ordering
	Include, Exclude []int64
	ExcludeProtected bool // post_password = '' only
	Limit, Offset    int
}

// PostSearcher searches published posts, pages and registered-type rows by
// keyword. Both methods are pure reads. post_status = 'publish' is applied
// unconditionally, so no caller can widen the result to drafts.
type PostSearcher interface {
	// SearchPublished returns matching rows ordered by relevance when
	// f.Sentence is set, then post_date DESC, ID DESC.
	SearchPublished(ctx context.Context, f PostSearchFilter) ([]Post, error)
	// CountSearchPublished counts the rows SearchPublished would return with
	// no Limit or Offset.
	CountSearchPublished(ctx context.Context, f PostSearchFilter) (int, error)
}

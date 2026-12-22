// Package storage wires vendor adapters to the domain repository ports. New
// selects the adapter set for the configured vendor; OpenSQL and MigrationsFS
// are shared with the grimoire-cli migrate/seed commands.
package storage

import (
	"database/sql"
	"fmt"
	"io/fs"

	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/domain"
	mysqlmig "github.com/roboweaver/grimoire/internal/storage/migrations/mysql"
	overlaymig "github.com/roboweaver/grimoire/internal/storage/migrations/overlay"
	postgresmig "github.com/roboweaver/grimoire/internal/storage/migrations/postgres"
	sqlitemig "github.com/roboweaver/grimoire/internal/storage/migrations/sqlite"
	"github.com/roboweaver/grimoire/internal/storage/mysql"
	"github.com/roboweaver/grimoire/internal/storage/postgres"
	"github.com/roboweaver/grimoire/internal/storage/sqlite"
	"github.com/roboweaver/grimoire/internal/storage/wprepo"
	"github.com/uptrace/bun"
)

// Set bundles the repository ports for a single backend: the M1 read ports plus
// the M2 user/session ports and content writer ports.
type Set struct {
	Posts   domain.PostRepository
	Terms   domain.TermRepository
	Options domain.OptionRepository

	Users    domain.UserRepository
	UserMeta domain.UserMetaRepository
	Sessions domain.SessionRepository

	PostWriter   domain.PostWriter
	TermWriter   domain.TermWriter
	OptionWriter domain.OptionWriter

	// M6 additive write/read ports backing the admin CRUD editor.
	PostTermsWriter domain.PostTermsWriter
	TermReader      domain.TermReader

	Comments      domain.CommentRepository
	CommentWriter domain.CommentWriter
	CommentEditor domain.CommentEditor
	CommentMeta   domain.CommentMetaRepository
	Media         domain.MediaRepository
	MediaWriter   domain.MediaWriter
	NavMenus      domain.NavMenuRepository

	// M3 additive read/count ports backing the read-only admin.
	AdminPosts  domain.AdminPostRepository
	PostSearch  domain.PostSearcher
	PostCounter domain.PostCounter
	UserCounter domain.UserCounter
	TermCounter domain.TermCounter

	// M5 additive read ports backing REST responses.
	PostTerms domain.PostTermsRepository
	PostMeta  domain.PostMetaRepository
	// PageTemplate reads _wp_page_template postmeta (the same PostMetaRepo).
	PageTemplate domain.PageTemplateReader

	// M7 additive ports backing revisions/autosave and the scheduler poll.
	Revisions       domain.RevisionWriter
	RevisionBrowser domain.RevisionBrowser
	Scheduled       domain.ScheduledPostFinder

	// M14 additive ports backing the opt-in sanitization backfill CLI.
	PostContentBackfill domain.PostContentBackfill // paginated read
	PostContentUpdater  domain.PostContentUpdater  // narrow content-only write

	// M15 additive read port backing the hierarchical-page-URL walk.
	PageReader domain.PageReader // paginated page-graph read
	// M12 additive post-type-parameterized node read port.
	PostNodeReader domain.PostNodeReader
	// Plan 18 additive port: deletes a post's comments/meta and re-points children.
	PostDependents domain.PostDependentsPurger
	// Plan 19 additive port: deletes the nav-menu items that point at a post.
	PostMenuItems domain.PostMenuItemPurger
	// Plan 20 additive port: removes a post's term relationships outside the managed taxonomies.
	PostRelationships domain.PostTermRelationshipPurger
	// Plan 22 additive port: moves a post to and from the trash in WordPress's representation.
	PostTrash domain.PostTrasher
	// Plan 22 additive port: lists trashed rows for the scheduled purge.
	TrashedPosts domain.TrashedPostLister
	// Plan 23 additive port: clears theme mods and options that reference a deleted attachment.
	ThemeMods domain.ThemeModCleaner
}

// Repositories owns the underlying database handles and exposes the repository
// Set. Close releases the database connection.
type Repositories struct {
	Set
	db    *sql.DB
	bunDB *bun.DB
}

// DB returns the underlying *sql.DB (used by migrate/seed tooling).
func (r *Repositories) DB() *sql.DB { return r.db }

// Close closes the underlying database connection.
func (r *Repositories) Close() error { return r.db.Close() }

// OpenSQL opens a *sql.DB for the configured vendor without building repos.
// It is shared with the grimoire-cli migrate and seed commands.
func OpenSQL(cfg config.DatabaseConfig) (*sql.DB, error) {
	switch cfg.Vendor {
	case "sqlite":
		return sqlite.Open(cfg)
	case "postgres":
		return postgres.Open(cfg)
	case "mysql":
		return mysql.Open(cfg)
	default:
		return nil, fmt.Errorf("storage: unsupported vendor %q", cfg.Vendor)
	}
}

// NewBunDB wraps an already-open *sql.DB with the vendor's Bun dialect.
func NewBunDB(vendor string, db *sql.DB) (*bun.DB, error) {
	switch vendor {
	case "sqlite":
		return sqlite.NewBunDB(db), nil
	case "postgres":
		return postgres.NewBunDB(db), nil
	case "mysql":
		return mysql.NewBunDB(db), nil
	default:
		return nil, fmt.Errorf("storage: unsupported vendor %q", vendor)
	}
}

// MigrationsFS returns the embedded greenfield migration files for the given
// vendor: the full WordPress-compatible schema built up from nothing. Because
// MySQL and SQLite have no portable ADD COLUMN IF NOT EXISTS, this set is only
// valid against a database grimoire provisioned itself. To adopt an existing
// WordPress database, use OverlayMigrationsFS instead.
func MigrationsFS(vendor string) (fs.FS, error) {
	switch vendor {
	case "sqlite":
		return sqlitemig.FS(), nil
	case "postgres":
		return postgresmig.FS(), nil
	case "mysql":
		return mysqlmig.FS(), nil
	default:
		return nil, fmt.Errorf("storage: unsupported vendor %q", vendor)
	}
}

// OverlayMigrationsFS returns the embedded overlay migration files for the given
// vendor: only the grimoire-owned schema objects that WordPress never creates,
// all guarded with IF NOT EXISTS and containing no ALTER TABLE. This is the set
// to apply when overlaying an existing, populated WordPress database.
func OverlayMigrationsFS(vendor string) (fs.FS, error) {
	return overlaymig.FS(vendor)
}

// New opens the configured vendor, wraps it with the vendor Bun dialect, and
// builds wprepo-backed repositories.
func New(cfg config.DatabaseConfig) (*Repositories, error) {
	db, err := OpenSQL(cfg)
	if err != nil {
		return nil, err
	}
	bunDB, err := NewBunDB(cfg.Vendor, db)
	if err != nil {
		db.Close()
		return nil, err
	}
	prefix := cfg.TablePrefix
	// The content writers are additional methods on the same concrete read
	// repos, so each backing repo is constructed once and exposed under both
	// its read port and its writer port.
	posts := wprepo.NewPostRepo(bunDB, prefix)
	terms := wprepo.NewTermRepo(bunDB, prefix)
	options := wprepo.NewOptionRepo(bunDB, prefix)
	users := wprepo.NewUserRepo(bunDB, prefix)
	comments := wprepo.NewCommentRepo(bunDB, prefix)
	commentMeta := wprepo.NewCommentMetaRepo(bunDB, prefix)
	media := wprepo.NewMediaRepo(bunDB, prefix)
	menus := wprepo.NewNavMenuRepo(bunDB, prefix)
	postTerms := wprepo.NewPostTermsRepo(bunDB, prefix)
	postMeta := wprepo.NewPostMetaRepo(bunDB, prefix)
	return &Repositories{
		Set: Set{
			Posts:   posts,
			Terms:   terms,
			Options: options,

			Users:    users,
			UserMeta: wprepo.NewUserMetaRepo(bunDB, prefix),
			Sessions: wprepo.NewSessionRepo(bunDB, prefix),

			PostWriter:   posts,
			TermWriter:   terms,
			OptionWriter: options,

			PostTermsWriter: postTerms,
			TermReader:      terms,

			Comments:      comments,
			CommentWriter: comments,
			CommentEditor: comments,
			CommentMeta:   commentMeta,
			Media:         media,
			MediaWriter:   media,
			NavMenus:      menus,

			AdminPosts:  posts,
			PostSearch:  posts,
			PostCounter: posts,
			UserCounter: users,
			TermCounter: terms,

			PostTerms:    postTerms,
			PostMeta:     postMeta,
			PageTemplate: postMeta,

			Revisions:       posts,
			RevisionBrowser: posts,
			Scheduled:       posts,

			PostContentBackfill: posts,
			PostContentUpdater:  posts,

			PageReader:        posts,
			PostNodeReader:    posts,
			PostDependents:    posts,
			PostMenuItems:     posts,
			PostRelationships: posts,
			PostTrash:         posts,
			TrashedPosts:      posts,
			ThemeMods:         options,
		},
		db:    db,
		bunDB: bunDB,
	}, nil
}

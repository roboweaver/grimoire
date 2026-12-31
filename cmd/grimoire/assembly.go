package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/roboweaver/grimoire/internal/admin"
	"github.com/roboweaver/grimoire/internal/auth"
	"github.com/roboweaver/grimoire/internal/config"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/registry"
	"github.com/roboweaver/grimoire/internal/render"
	"github.com/roboweaver/grimoire/internal/routing"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/internal/scheduler"
	"github.com/roboweaver/grimoire/internal/storage"
	"github.com/roboweaver/grimoire/internal/web"
)

// serverDeps is the process-level state main() resolves before the HTTP server
// is assembled. buildHandler turns it into the routed handler so a test can
// drive the exact wiring the binary serves (the M15 PR #74 lesson).
type serverDeps struct {
	Repos         *storage.Repositories
	Config        config.Config
	Log           *slog.Logger
	Permalinks    routing.Structure
	Sessions      *auth.SessionManager
	ContentPolicy *sanitize.Policy
	Engine        *render.Engine
	ThemesDir     string
	// Registry is the custom post type/taxonomy registry (M12). A nil Registry
	// behaves as no content: section: no custom routes are registered.
	Registry *registry.Registry
	// Pipeline is the shared content pipeline (M28). nil builds the default
	// pipeline; tests and M29 pass one carrying extra stages.
	Pipeline *content.ContentPipeline
}

// buildHandler is buildServer plus Routes: the routed handler and the
// PostWriteService the Server's admin writes use. Tests drive it; main uses
// buildServer so the permalink watcher can rebuild the handler.
func buildHandler(deps serverDeps) (http.Handler, *content.PostWriteService, error) {
	srv, postWrite, err := buildServer(deps)
	if err != nil {
		return nil, nil, err
	}
	return srv.Routes(), postWrite, nil
}

// buildServer constructs every content service, the REST mapper and the web
// Server from deps, and returns the Server before Routes plus the
// PostWriteService its admin writes use (main hands the same instance to the
// scheduler).
//
// Everything built here is long-lived and is built exactly once per process. A
// permalink reload calls Server.Rebuilt, which copies the Server and the REST
// mapper with the new Structure and shares every service, the session manager,
// the enricher and the PostWriteService, so a reload creates no second
// scheduler input, no second session store and no leaked state.
func buildServer(deps serverDeps) (*web.Server, *content.PostWriteService, error) {
	repos := deps.Repos
	cfg := deps.Config
	log := deps.Log
	// One Structure, derived once from the raw parsed permalinks plus the
	// registry's public routes, feeds both the web Server and the REST mapper so
	// the served URL and any advertised link cannot drift. Routes is nil-safe.
	customTypes, customTaxes := deps.Registry.Routes()
	permalinks := deps.Permalinks.WithCustomTypes(customTypes, customTaxes)
	// An unset admin.path (a hand-built Config; config.Load always defaults it)
	// leaves the web server's own default mount.
	if cfg.Admin.Path != "" {
		if err := config.ValidateAdminPath(cfg.Admin.Path); err != nil {
			return nil, nil, err
		}
		if err := checkAdminPath(cfg.Admin.Path, permalinks, customTypes, customTaxes); err != nil {
			return nil, nil, err
		}
	}
	sm := deps.Sessions
	contentPolicy := deps.ContentPolicy
	eng := deps.Engine

	navMenuWriter, ok := repos.NavMenus.(domain.NavMenuWriter)
	if !ok {
		return nil, nil, fmt.Errorf("nav menu repository %T does not implement domain.NavMenuWriter", repos.NavMenus)
	}

	authorReader, ok := repos.AdminPosts.(domain.AuthorTypeReader)
	if !ok {
		return nil, nil, fmt.Errorf("admin post repository %T does not implement domain.AuthorTypeReader", repos.AdminPosts)
	}

	options := content.NewOptionService(repos.Options)
	comments := content.NewCommentService(repos.Comments, repos.CommentWriter, repos.CommentMeta, repos.PostWriter, content.NewBasicCommentSpamFilter(content.BasicCommentSpamFilterConfig{}), contentPolicy).WithEditor(repos.CommentEditor)
	menus := content.NewNavMenuService(repos.NavMenus, cfg.Theme)
	// One source of truth for the uploads base URL (Finding 3): both the media
	// endpoint's BaseURL and the REST mapper's srcset fallback anchor read this
	// same value, so they can never drift apart.
	const uploadsBaseURL = "/wp-content/uploads"
	media := content.NewMediaService(repos.Media, repos.MediaWriter, content.MediaConfig{UploadsDir: cfg.Media.UploadsDir, BaseURL: uploadsBaseURL, AllowedMIMEs: cfg.Media.AllowedMIMEs, MaxUploadSize: cfg.Media.MaxUploadSize, Theme: cfg.Theme})

	// One PageService serves both the web handlers (the nested /{slug}/* route and
	// the flat-leaf 301) and the REST mapper (a page's nested "link"), so the
	// served URL and the advertised link come from one ancestry computation
	// (M15 Req 3.5, 4.4). Without these WithPages calls the nested route is not
	// registered at all and a nested page 404s in the real binary, however well
	// the handler tests pass: they build their own Server.
	pageSvc := content.NewPageService(repos.PageReader, repos.Posts)
	// One pipeline serves the REST mapper and the web Server, so feeds, REST and
	// (with M29) the front end render post content identically.
	pipeline := deps.Pipeline
	if pipeline == nil {
		pipeline = content.NewContentPipeline()
	}
	// One enricher serves the web handlers and the REST mapper, so a
	// %category% or %author% permalink is built from one lookup (M27 Req 2.5).
	postPaths := content.NewPostPathEnricher(repos.PostTerms, repos.TermReader, repos.Users, options)
	restMapper := content.NewRESTMapper(repos.PostTerms, repos.PostMeta, repos.UserMeta, cfg.Database.TablePrefix).WithPermalinks(permalinks).WithUploadsBaseURL(uploadsBaseURL).WithPages(pageSvc).WithRegistry(deps.Registry).WithPostPaths(postPaths).WithContentPipeline(pipeline)
	featured := content.NewFeaturedImageService(repos.PostMeta, repos.Media)
	appPasswords := &auth.ApplicationPasswords{
		Users:  repos.Users,
		Meta:   repos.UserMeta,
		Prefix: cfg.Database.TablePrefix,
	}

	// termReadWriter combines the storage factory's separate TermWriter and
	// TermReader ports (both backed by the same concrete wprepo.TermRepo,
	// per factory.go's comment) into the single value
	// content.NewTermWriteService requires, without touching Phase 1's
	// already-committed factory.go Set shape.
	termRW := termReadWriter{TermWriter: repos.TermWriter, TermReader: repos.TermReader}
	// revisionWrite snapshots a post's pre-edit state on every update/delete
	// (Req 1, 5) and backs the admin revision-history routes (Req 2).
	// maxPerPost is -1 (unlimited retention) since M7 adds no config knob
	// for Requirement 5.1's "configurable maximum" -- operators wanting a
	// cap can be served by a future config field without changing this
	// wiring shape.
	revisionWrite := content.NewRevisionWriteService(repos.Revisions, repos.PostWriter, -1,
		content.WithRevisionRegistry(deps.Registry), content.WithRevisionBrowser(repos.RevisionBrowser), content.WithRevisionPolicy(contentPolicy))
	autosave := content.NewAutosaveService(repos.Revisions, repos.PostWriter,
		content.WithAutosaveRegistry(deps.Registry), content.WithAutosavePolicy(contentPolicy), content.WithAutosaveBrowser(repos.RevisionBrowser))
	// trashDays is the retention window, in days, before a trashed post is
	// eligible for purge (content.trash_days; 0 turns Trash off). It reaches
	// buildHandler through deps.Config like the rest of the content settings.
	trashDays := cfg.Content.EffectiveTrashDays()
	postWrite := content.NewPostWriteService(repos.PostWriter, content.WithRevisionSnapshotter(revisionWrite), content.WithContentPolicy(contentPolicy),
		content.WithPostRegistry(deps.Registry),
		content.WithPostNodeReader(repos.PostNodeReader),
		content.WithTermDetacher(repos.PostTermsWriter),
		content.WithPostDependentsPurger(repos.PostDependents),
		content.WithPostMenuItemPurger(repos.PostMenuItems),
		content.WithPostRelationshipPurger(repos.PostRelationships),
		content.WithStickyOptions(repos.Options, repos.OptionWriter),
		content.WithPostTrasher(repos.PostTrash),
		content.WithTrashDays(trashDays))
	// mediaWrite backs the REST media write surface (POST/PATCH
	// /wp-json/wp/v2/media). It layers capability-checked create/update over the
	// existing media read/write service and the Media reader / MediaWriter ports,
	// sharing the process-wide contentPolicy so metadata fields sanitize at the
	// write boundary like every other write path (Req 8.3, 11.1).
	mediaWrite := content.NewMediaWriteService(media, repos.Media, repos.MediaWriter, content.WithMediaContentPolicy(contentPolicy), content.WithMediaMetaReader(repos.PostMeta), content.WithMediaLogger(log), content.WithMediaThemeModCleaner(repos.ThemeMods))
	// userWrite backs the REST user write surface (POST/PATCH/DELETE
	// /wp-json/wp/v2/users and .../users/me). It layers capability-checked
	// profile writes over the Users / UserMeta ports and the table prefix,
	// sharing the process-wide contentPolicy so the user description field
	// sanitizes at the write boundary like every other write path -- one
	// *sanitize.Policy now also governs the user description surface
	// (Req 9.3, 11.1).
	userWrite := content.NewUserService(repos.Users, repos.UserMeta, cfg.Database.TablePrefix, content.WithUserContentPolicy(contentPolicy))
	termWrite := content.NewTermWriteService(termRW, content.WithTermRegistry(deps.Registry), content.WithTermContentPolicy(contentPolicy))
	postTermsWrite := content.NewPostTermsWriteService(repos.PostWriter, repos.PostTermsWriter,
		content.WithPostTermsRegistry(deps.Registry),
		content.WithPostTermsReader(repos.TermReader))
	// navMenuWrite backs the admin-API menu write surface (POST/PUT/DELETE on
	// /admin/api/menus and /menus/{id}/items). The factory's repos.NavMenus is a
	// concrete *wprepo.NavMenuRepo, which implements BOTH domain.NavMenuRepository
	// (read) and domain.NavMenuWriter (write); the type assertion recovers the
	// write view of that same instance so the writer (arg 1) and the read-back
	// reader (arg 2) are one object -- a write round-trips through the existing
	// read path -- without widening the factory Set shape, exactly as the
	// termReadWriter adapter does for terms. It shares the process-wide
	// contentPolicy so menu name/label fields sanitize at the write boundary like
	// every other write path (Req 3.1, 4, 9.1).
	navMenuWrite := content.NewNavMenuWriteService(navMenuWriter, repos.NavMenus, content.WithNavMenuContentPolicy(contentPolicy))

	// The archive routes M9b registers need two opt-in dependencies beyond the
	// M8 counter: WithHierarchy supplies the taxonomy read CategoryArchive's
	// segment walk, ancestry and descendant set all derive from (Req 1.6), and
	// WithAuthors supplies the user_nicename resolution AuthorArchive needs
	// (Req 7.2). Both panic when unwired -- matching RecentPage's posture for a
	// missing PostCounter -- and both are now reachable from a request, so this
	// is where they get supplied.
	posts := content.NewPostService(repos.Posts).WithCounter(repos.PostCounter).WithAuthors(repos.Users)
	terms := content.NewTermService(repos.Terms, repos.Posts).WithHierarchy(repos.TermReader)
	customPosts := content.NewCustomPostService(repos.PostNodeReader, repos.Posts)
	// One search service backs both the REST search and the front-end search.
	search := content.NewSearchService(repos.PostSearch, repos.TermReader, deps.Registry)
	srv := web.NewServer(
		posts,
		terms,
		options,
		eng,
		log,
	).WithPermalinks(permalinks).WithContentPipeline(pipeline).WithPostPaths(postPaths).WithFeeds(web.FeedDeps{Users: repos.Users, PostTerms: repos.PostTerms, Terms: repos.TermReader, Comments: repos.Comments}).WithPages(pageSvc).WithRegistry(deps.Registry, customPosts).WithThemeStatic(deps.ThemesDir, cfg.Theme).WithContentFeatures(comments, media, menus).WithMediaWrites(mediaWrite).WithUserWrites(userWrite).WithNavMenuWrites(navMenuWrite).WithContentPolicy(contentPolicy).WithFeaturedImages(featured).WithPageTemplates(repos.PageTemplate).WithAuth(sm, web.AuthConfig{
		CookieName: cfg.Session.CookieName,
		Secure:     cfg.Session.CookieSecure,
		MaxAge:     cfg.Session.TTLHours * 3600,
	}).WithAdminPath(cfg.Admin.Path, cfg.Admin.LegacyRedirectEnabled()).WithAdmin(admin.Handler(adminMountPath(cfg.Admin.Path)), content.NewAdminService(
		repos.AdminPosts, repos.PostWriter, repos.PostCounter,
		repos.UserCounter, repos.TermCounter, repos.Users,
	).WithAuthorTypes(authorReader, registeredTypeNames(deps.Registry))).WithAdminWrites(
		postWrite, termWrite, postTermsWrite, repos.PostTerms,
	).WithAdminRevisions(
		revisionWrite, autosave,
	).WithRESTRevisions(revisionWrite, autosave).WithREST(
		restMapper, repos.AdminPosts, repos.PostWriter, repos.Posts, repos.Media, repos.Users,
		cfg.REST.PerPageMax,
	).WithRESTSettings(content.NewSettingsService(repos.Options, repos.OptionWriter)).WithRESTSearch(search).WithFrontSearch(search).WithPostTrash(postWrite).WithApplicationPasswords(
		appPasswords, cfg.REST.RequireTLSForApplicationPasswords, cfg.REST.TrustedProxyHeader,
	)

	return srv, postWrite, nil
}

// termReadWriter combines domain.TermWriter and domain.TermReader into the
// single value content.NewTermWriteService requires. Both storage.Set fields
// are backed by the same concrete wprepo.TermRepo, but Set exposes them as
// separate interface-typed fields, so buildHandler wires them together here
// rather than widening Set's shape.
type termReadWriter struct {
	domain.TermWriter
	domain.TermReader
}

// registeredTypeNames returns the post types the admin author filter spans:
// the built-in post and page plus every registered custom type, in declaration
// order. A nil registry yields just post and page.
func registeredTypeNames(reg *registry.Registry) []string {
	names := []string{"post", "page"}
	for _, pt := range reg.PostTypes() {
		names = append(names, pt.Name)
	}
	return names
}

// registeredSuffixes returns the capability suffix of every registered post
// type, in declaration order, without duplicates.
func registeredSuffixes(reg *registry.Registry) []string {
	var out []string
	seen := map[string]bool{}
	for _, pt := range reg.PostTypes() {
		suffix := auth.CapabilitySuffix(pt.CapabilityType)
		if !seen[suffix] {
			seen[suffix] = true
			out = append(out, suffix)
		}
	}
	return out
}

// buildScheduler constructs the publish scheduler over the same PostWriteService
// the server uses, granting it the capabilities of every registered custom type
// so due custom-type rows publish (Req 7.6, 17.2). It also enables the trash
// purge over the built-in and registered types (M22 Req 23.1).
func buildScheduler(deps serverDeps, posts *content.PostWriteService) *scheduler.Scheduler {
	suffixes := registeredSuffixes(deps.Registry)
	return scheduler.New(deps.Repos.Scheduled, posts, deps.Config.Scheduler.Interval(), deps.Log,
		scheduler.WithCapabilitySuffixes(suffixes...),
		scheduler.WithDeleteCapabilitySuffixes(suffixes...),
		scheduler.WithTrashPurge(deps.Repos.TrashedPosts, posts, deps.Config.Content.EffectiveTrashDays(), registeredTypeNames(deps.Registry), deps.Config.Scheduler.EffectiveTrashPurgeInterval()))
}

// adminMountPath is the path the admin handler serves under: the configured
// admin.path, or the legacy /admin the web server falls back to when it is unset.
func adminMountPath(p string) string {
	if p == "" {
		return config.LegacyAdminPath
	}
	return p
}

// checkAdminPath refuses an admin.path whose first segment is also the first
// segment of the active permalink structure's literal prefix, a category, tag or
// author archive base, or a registered post type or taxonomy slug: the admin
// mount would answer those URLs instead of the content. Syntax and reserved
// prefixes are config.ValidateAdminPath's job. An %author% structure with an
// author nicename equal to the path's first segment cannot be seen here; that is
// why the default is not /admin.
func checkAdminPath(path string, st routing.Structure, types []routing.TypeRoute, taxes []routing.TaxRoute) error {
	first := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 2)[0]
	clash := func(what string, segs []string) error {
		if len(segs) > 0 && segs[0] == first {
			return fmt.Errorf("config: admin.path %q collides with the %s %q; choose another path", path, what, "/"+strings.Join(segs, "/"))
		}
		return nil
	}
	if err := clash("permalink structure's literal prefix", st.Front()); err != nil {
		return err
	}
	for i, name := range []string{"category base", "tag base", "author base"} {
		if err := clash(name, st.ReservedBases()[i]); err != nil {
			return err
		}
	}
	for _, t := range types {
		if err := clash("post type "+t.Name+" rewrite slug", st.CustomBase(t.Slug, t.WithFront)); err != nil {
			return err
		}
		if t.ArchiveSlug != "" {
			if err := clash("post type "+t.Name+" archive slug", st.CustomBase(t.ArchiveSlug, t.WithFront)); err != nil {
				return err
			}
		}
	}
	for _, t := range taxes {
		if err := clash("taxonomy "+t.Name+" rewrite slug", st.CustomBase(t.Slug, t.WithFront)); err != nil {
			return err
		}
	}
	return nil
}

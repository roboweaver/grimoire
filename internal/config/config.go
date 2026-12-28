package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SupportedVendors lists the database backends grimoire can talk to.
var SupportedVendors = []string{"mysql", "postgres", "sqlite"}

// Config is the top-level grimoire configuration.
type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Theme      string           `yaml:"theme"`
	Database   DatabaseConfig   `yaml:"database"`
	Session    SessionConfig    `yaml:"session"`
	Media      MediaConfig      `yaml:"media"`
	REST       RESTConfig       `yaml:"rest"`
	Scheduler  SchedulerConfig  `yaml:"scheduler"`
	Content    ContentConfig    `yaml:"content"`
	Admin      AdminConfig      `yaml:"admin"`
	Permalinks PermalinksConfig `yaml:"permalinks"`
}

// PermalinksConfig configures how the running server follows changes to the
// WordPress permalink options (M27 PR 3).
type PermalinksConfig struct {
	// ReloadIntervalSeconds is how often the server re-reads permalink_structure,
	// category_base and tag_base. nil means the default (60); 0 turns polling off
	// (SIGHUP still reloads).
	ReloadIntervalSeconds *int `yaml:"reload_interval_seconds"`
}

// DefaultReloadIntervalSeconds is the permalink poll cadence used when
// permalinks.reload_interval_seconds is unset.
const DefaultReloadIntervalSeconds = 60

// EffectiveReloadInterval returns the configured poll cadence, the default when
// unset, or 0 when polling is turned off.
func (p PermalinksConfig) EffectiveReloadInterval() time.Duration {
	if p.ReloadIntervalSeconds == nil {
		return DefaultReloadIntervalSeconds * time.Second
	}
	return time.Duration(*p.ReloadIntervalSeconds) * time.Second
}

// DefaultAdminPath is where the admin app is mounted when admin.path is unset.
// "grimoire-admin" is grimoire-specific on purpose: it is not /admin (the
// WordPress default author's nicename, which shadowed %author% posts) and not
// /wp-admin (which M35 will serve as a redirect to this path). It is also
// unlikely to be a user's nicename, category or post slug, unlike "grimoire".
const DefaultAdminPath = "/grimoire-admin"

// LegacyAdminPath is where the admin lived before admin.path existed.
const LegacyAdminPath = "/admin"

// AdminConfig configures where the admin app is mounted.
type AdminConfig struct {
	// Path is the URL path of the admin app and its /api (default
	// DefaultAdminPath). One or more lowercase segments, no trailing slash.
	Path string `yaml:"path"`
	// LegacyRedirect keeps old /admin bookmarks and clients working by
	// redirecting the SPA's own entry points (/admin, /admin/, /admin/assets/*,
	// /admin/api/*) to Path. nil means unset, which is on. It has no effect
	// when Path is /admin.
	LegacyRedirect *bool `yaml:"legacy_redirect"`
}

// LegacyRedirectEnabled reports whether the /admin alias is on (default true).
func (a AdminConfig) LegacyRedirectEnabled() bool {
	return a.LegacyRedirect == nil || *a.LegacyRedirect
}

// adminReservedSegments are first path segments the router or the content
// surface already owns, so the admin cannot be mounted at or under them.
var adminReservedSegments = []string{
	"wp-json", "login", "logout", "wp-login.php", "wp-admin", "wp-content",
	"wp-includes", "feed", "search", "page", "comment", "xmlrpc.php",
	"healthz", "assets", "theme", "favicon.ico",
}

var adminSegmentRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// ValidateAdminPath checks the syntax of an admin mount path and rejects the
// reserved prefixes. Collisions that depend on the permalink structure and the
// registered content types are checked at assembly, where those are known.
func ValidateAdminPath(p string) error {
	if p == "" || p[0] != '/' || p == "/" {
		return fmt.Errorf("config: admin.path %q must start with a single \"/\" and name at least one segment (for example %q)", p, DefaultAdminPath)
	}
	if strings.HasSuffix(p, "/") {
		return fmt.Errorf("config: admin.path %q must not end with \"/\"", p)
	}
	segs := strings.Split(p[1:], "/")
	for _, seg := range segs {
		if !adminSegmentRE.MatchString(seg) {
			return fmt.Errorf("config: admin.path %q has an invalid segment %q (use lowercase letters, digits, \"-\" and \"_\"; no empty segments)", p, seg)
		}
	}
	for _, r := range adminReservedSegments {
		if segs[0] == r {
			return fmt.Errorf("config: admin.path %q starts with %q, which grimoire already serves", p, "/"+r)
		}
	}
	return nil
}

type MediaConfig struct {
	// UploadsDir is where uploaded media files are read from/written to,
	// resolved relative to the process's working directory if not absolute.
	// Defaults to "wp-content/uploads" (see applyDefaults). When pointing
	// grimoire at an existing external WordPress database, this must be set
	// explicitly to that site's real uploads directory on disk, or
	// /wp-content/uploads/* requests will 404 even though the DB rows for
	// those media items resolve fine.
	UploadsDir    string   `yaml:"uploads_dir"`
	MaxUploadSize int64    `yaml:"max_upload_size"`
	AllowedMIMEs  []string `yaml:"allowed_mime_types"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// SessionConfig configures authenticated session cookies. No signing secret is
// needed: the cookie holds an opaque random token and the server stores only
// its hash (see internal/auth.SessionManager).
type SessionConfig struct {
	// CookieName is the session cookie name (default "grimoire_session").
	CookieName string `yaml:"cookie_name"`
	// CookieSecure sets the Secure attribute; enable when serving over TLS.
	CookieSecure bool `yaml:"cookie_secure"`
	// TTLHours is the rolling session lifetime in hours (default 336 = 14 days).
	TTLHours int `yaml:"ttl_hours"`
}

// TTL returns the rolling session lifetime as a time.Duration.
func (s SessionConfig) TTL() time.Duration {
	return time.Duration(s.TTLHours) * time.Hour
}

// RESTConfig configures the /wp-json/wp/v2 REST API surface (Req 8, 10, 12).
type RESTConfig struct {
	// RequireTLSForApplicationPasswords gates HTTP Basic Application
	// Password authentication behind a TLS (or loopback) transport check,
	// matching real WordPress's default refusal to accept Application
	// Passwords over a plain, non-local connection (Req 8.9). Defaults to
	// true; set false only for local development or when TLS is verified
	// to terminate elsewhere in a way this process cannot observe.
	// Note: this defaults to true (see Load, which pre-populates this
	// field before unmarshaling), unlike every other bool in this
	// config which defaults to false.
	RequireTLSForApplicationPasswords bool `yaml:"require_tls_for_application_passwords"`
	// TrustedProxyHeader, if non-empty, names a request header (e.g.
	// "X-Forwarded-Proto") that this operator has configured their
	// TLS-terminating reverse proxy to set reliably; its presence with a
	// value of "https" is treated as an additional "request arrived over
	// TLS" signal for the Application Password transport check. This is
	// an operator-declared-trust setting (same posture as
	// SessionConfig.CookieSecure) and must only be enabled behind a proxy
	// that strips/overwrites this header from untrusted clients.
	TrustedProxyHeader string `yaml:"trusted_proxy_header"`
	// PerPageMax caps the REST "per_page" query parameter (default 100,
	// matching WordPress core's own ceiling).
	PerPageMax int `yaml:"per_page_max"`
}

// DatabaseConfig selects and configures the storage backend.
type DatabaseConfig struct {
	Vendor      string `yaml:"vendor"`
	DSN         string `yaml:"dsn"`
	TablePrefix string `yaml:"table_prefix"`
}

// SchedulerConfig configures the publish scheduler (Requirement 4) that
// polls for "future" posts whose post_date has passed and flips them to
// "publish".
type SchedulerConfig struct {
	// IntervalSeconds is how often the scheduler polls for due posts
	// (default 60, Req 4.2).
	IntervalSeconds int `yaml:"interval_seconds"`
	// TrashPurgeIntervalSeconds is how often the automatic trash purge scan
	// runs. nil means unset (default 3600); a non-nil value must be > 0.
	TrashPurgeIntervalSeconds *int `yaml:"trash_purge_interval_seconds"`
}

// DefaultTrashPurgeIntervalSeconds is the trash purge cadence used when
// scheduler.trash_purge_interval_seconds is unset.
const DefaultTrashPurgeIntervalSeconds = 3600

// EffectiveTrashPurgeInterval returns the configured trash purge cadence,
// or the default when unset. Zero is rejected at load, so it is never
// a valid effective value.
func (s SchedulerConfig) EffectiveTrashPurgeInterval() time.Duration {
	if s.TrashPurgeIntervalSeconds == nil {
		return DefaultTrashPurgeIntervalSeconds * time.Second
	}
	return time.Duration(*s.TrashPurgeIntervalSeconds) * time.Second
}

// Interval returns the scheduler poll interval as a time.Duration.
func (s SchedulerConfig) Interval() time.Duration {
	return time.Duration(s.IntervalSeconds) * time.Second
}

// Load reads a YAML config file, applies environment overrides and defaults,
// then validates the result.
func Load(path string) (Config, error) {
	var cfg Config
	// RequireTLSForApplicationPasswords defaults to true, unlike every
	// other bool in this config (which default to false). Since
	// yaml.Unmarshal only overwrites fields actually present in the
	// document, pre-setting it here means a config file that simply
	// omits "rest.require_tls_for_application_passwords" keeps the
	// secure default, while a document that explicitly sets it to
	// false is still honored.
	cfg.REST.RequireTLSForApplicationPasswords = true
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: read %s: %w", path, err)
	}
	if err := checkTrashPurgeIntervalYAML(raw); err != nil {
		return Config{}, err
	}
	if err := checkReloadIntervalYAML(raw); err != nil {
		return Config{}, err
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("config: parse %s: %w", path, err)
	}

	cfg.applyEnv()
	cfg.applyDefaults()

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// checkTrashPurgeIntervalYAML rejects a scheduler.trash_purge_interval_seconds
// file value that is not a plain YAML integer (e.g. 7.5, "30", abc). yaml.v3
// would otherwise truncate a fractional float into the int field silently, and
// report a type mismatch that does not name the key.
func checkTrashPurgeIntervalYAML(raw []byte) error {
	var probe struct {
		Scheduler struct {
			V yaml.Node `yaml:"trash_purge_interval_seconds"`
		} `yaml:"scheduler"`
	}
	if err := yaml.Unmarshal(raw, &probe); err != nil {
		return nil // structural errors are reported by the main parse
	}
	n := probe.Scheduler.V
	if n.Kind == 0 || n.Tag == "!!null" || n.Tag == "!!int" {
		return nil
	}
	return fmt.Errorf("config: scheduler.trash_purge_interval_seconds must be a positive integer, got %q", n.Value)
}

// checkReloadIntervalYAML rejects a permalinks.reload_interval_seconds file value
// that is not a plain YAML integer, for the reasons checkTrashPurgeIntervalYAML
// gives.
func checkReloadIntervalYAML(raw []byte) error {
	var probe struct {
		Permalinks struct {
			V yaml.Node `yaml:"reload_interval_seconds"`
		} `yaml:"permalinks"`
	}
	if err := yaml.Unmarshal(raw, &probe); err != nil {
		return nil // structural errors are reported by the main parse
	}
	n := probe.Permalinks.V
	if n.Kind == 0 || n.Tag == "!!null" || n.Tag == "!!int" {
		return nil
	}
	return fmt.Errorf("config: permalinks.reload_interval_seconds must be zero or a positive integer, got %q", n.Value)
}

func (c *Config) applyEnv() {
	if v, ok := os.LookupEnv("GRIMOIRE_SERVER_ADDR"); ok {
		c.Server.Addr = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_THEME"); ok {
		c.Theme = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_DATABASE_VENDOR"); ok {
		c.Database.Vendor = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_DATABASE_DSN"); ok {
		c.Database.DSN = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_DATABASE_TABLE_PREFIX"); ok {
		c.Database.TablePrefix = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_SESSION_COOKIE_NAME"); ok {
		c.Session.CookieName = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_SESSION_COOKIE_SECURE"); ok {
		c.Session.CookieSecure = v == "1" || strings.EqualFold(v, "true")
	}
	if v, ok := os.LookupEnv("GRIMOIRE_SESSION_TTL_HOURS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.Session.TTLHours = n
		}
	}
	if v, ok := os.LookupEnv("GRIMOIRE_REST_REQUIRE_TLS_FOR_APPLICATION_PASSWORDS"); ok {
		c.REST.RequireTLSForApplicationPasswords = v == "1" || strings.EqualFold(v, "true")
	}
	if v, ok := os.LookupEnv("GRIMOIRE_REST_TRUSTED_PROXY_HEADER"); ok {
		c.REST.TrustedProxyHeader = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_REST_PER_PAGE_MAX"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.REST.PerPageMax = n
		}
	}
	if v, ok := os.LookupEnv("GRIMOIRE_SCHEDULER_INTERVAL_SECONDS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.Scheduler.IntervalSeconds = n
		}
	}
	if v, ok := os.LookupEnv("GRIMOIRE_SCHEDULER_TRASH_PURGE_INTERVAL_SECONDS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.Scheduler.TrashPurgeIntervalSeconds = &n
		}
	}
	if v, ok := os.LookupEnv("GRIMOIRE_ADMIN_PATH"); ok {
		c.Admin.Path = v
	}
	if v, ok := os.LookupEnv("GRIMOIRE_ADMIN_LEGACY_REDIRECT"); ok {
		b := v == "1" || strings.EqualFold(v, "true")
		c.Admin.LegacyRedirect = &b
	}
	if v, ok := os.LookupEnv("GRIMOIRE_CONTENT_TRASH_DAYS"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			c.Content.TrashDays = &n
		}
	}
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Theme == "" {
		c.Theme = "default"
	}
	if c.Database.TablePrefix == "" {
		c.Database.TablePrefix = "wp_"
	}
	if c.Session.CookieName == "" {
		c.Session.CookieName = "grimoire_session"
	}
	if c.Session.TTLHours <= 0 {
		c.Session.TTLHours = 24 * 14
	}
	if c.Media.UploadsDir == "" {
		c.Media.UploadsDir = "wp-content/uploads"
	}
	if c.Media.MaxUploadSize <= 0 {
		c.Media.MaxUploadSize = 10 << 20
	}
	if len(c.Media.AllowedMIMEs) == 0 {
		c.Media.AllowedMIMEs = []string{"image/png", "image/jpeg", "image/gif", "text/plain"}
	}
	if c.REST.PerPageMax <= 0 {
		c.REST.PerPageMax = 100
	}
	if c.Scheduler.IntervalSeconds <= 0 {
		c.Scheduler.IntervalSeconds = 60
	}
	if c.Admin.Path == "" {
		c.Admin.Path = DefaultAdminPath
	}
	c.Content.applyDefaults()
}

// Validate ensures required fields are present and the vendor is supported.
func (c Config) Validate() error {
	if c.Database.Vendor == "" {
		return fmt.Errorf("config: database.vendor is required (one of %s)", strings.Join(SupportedVendors, ", "))
	}
	if !isSupportedVendor(c.Database.Vendor) {
		return fmt.Errorf("config: unsupported database.vendor %q (supported: %s)", c.Database.Vendor, strings.Join(SupportedVendors, ", "))
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return fmt.Errorf("config: database.dsn is required for vendor %q", c.Database.Vendor)
	}
	if c.Content.TrashDays != nil && *c.Content.TrashDays < 0 {
		return fmt.Errorf("config: content.trash_days must be a non-negative integer, got %d", *c.Content.TrashDays)
	}
	if c.Scheduler.TrashPurgeIntervalSeconds != nil && *c.Scheduler.TrashPurgeIntervalSeconds <= 0 {
		return fmt.Errorf("config: scheduler.trash_purge_interval_seconds must be a positive integer, got %d", *c.Scheduler.TrashPurgeIntervalSeconds)
	}
	if c.Permalinks.ReloadIntervalSeconds != nil && *c.Permalinks.ReloadIntervalSeconds < 0 {
		return fmt.Errorf("config: permalinks.reload_interval_seconds must be zero or a positive integer, got %d", *c.Permalinks.ReloadIntervalSeconds)
	}
	// Empty means unset: Load defaults it before validating.
	if c.Admin.Path != "" {
		if err := ValidateAdminPath(c.Admin.Path); err != nil {
			return err
		}
	}
	return nil
}

// CheckUploadsDir reports whether dir exists and is a directory. Relative
// paths are resolved against the process's current working directory,
// matching how internal/content.MediaService and the /wp-content/uploads/*
// static handler (internal/web/uploads.go) resolve MediaConfig.UploadsDir.
//
// A non-nil result is intentionally not treated as fatal by callers: a
// fresh install may not have any uploads yet. It exists so operators
// pointing grimoire at an existing external WordPress database (where
// media.uploads_dir must be set explicitly, see MediaConfig.UploadsDir) get
// a clear startup diagnostic instead of silent 404s on every image.
func CheckUploadsDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("uploads_dir is empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			abs, absErr := filepath.Abs(dir)
			if absErr != nil {
				abs = dir
			}
			return fmt.Errorf("uploads_dir %q does not exist (resolved to %q); set media.uploads_dir to the site's real WordPress uploads directory or /wp-content/uploads/* requests will 404", dir, abs)
		}
		return fmt.Errorf("uploads_dir %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("uploads_dir %q is not a directory", dir)
	}
	return nil
}

func isSupportedVendor(v string) bool {
	for _, s := range SupportedVendors {
		if s == v {
			return true
		}
	}
	return false
}

var mysqlCredRE = regexp.MustCompile(`^[^:/@]+:[^@]*@`)

// libpqPasswordRE matches the password token in a libpq keyword-style DSN
// (e.g. "host=... password=secret dbname=..."), including single- or
// double-quoted values.
var libpqPasswordRE = regexp.MustCompile(`(?i)(password\s*=\s*)('[^']*'|"[^"]*"|\S+)`)

// RedactDSN returns a copy of the DSN safe for logging, with any embedded
// credentials removed.
func RedactDSN(vendor, dsn string) string {
	if dsn == "" {
		return ""
	}
	// URL-style DSNs (postgres://user:pass@host/db, mysql://...).
	if strings.Contains(dsn, "://") {
		if u, err := url.Parse(dsn); err == nil && u.User != nil {
			u.User = url.User("***")
			return u.String()
		}
	}
	// Go MySQL DSN: user:pass@tcp(host:port)/db
	if mysqlCredRE.MatchString(dsn) {
		return mysqlCredRE.ReplaceAllString(dsn, "***@")
	}
	// libpq keyword DSN: host=... password=secret dbname=...
	if libpqPasswordRE.MatchString(dsn) {
		return libpqPasswordRE.ReplaceAllString(dsn, "${1}***")
	}
	return dsn
}

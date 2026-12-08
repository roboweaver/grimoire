package web

import (
	"context"
	"crypto/md5" //nolint:gosec // WordPress COOKIEHASH is md5(siteurl); not a security primitive
	"encoding/hex"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/roboweaver/grimoire/internal/auth/phpass"
	"github.com/roboweaver/grimoire/internal/content"
	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/render"
)

// postPassCookieMaxAge is how long WordPress keeps the postpass cookie: ten days.
const postPassCookieMaxAge = 10 * 24 * time.Hour

// postPassBodyLimit bounds the postpass form body.
const postPassBodyLimit = 64 << 10

// postPassHashPrefix is the only cookie format WordPress accepts: a portable
// phpass hash with cost character 'B', as phpass.Hash produces.
const postPassHashPrefix = "$P$B"

// postPassCookieName is WordPress's cookie name for a site: "wp-postpass_" plus
// the hex md5 of the siteurl option (COOKIEHASH). An unset option gives the
// empty hash.
func postPassCookieName(siteURL string) string {
	if siteURL == "" {
		return "wp-postpass_"
	}
	sum := md5.Sum([]byte(siteURL)) //nolint:gosec // WordPress COOKIEHASH
	return "wp-postpass_" + hex.EncodeToString(sum[:])
}

// safeLocalRedirect returns raw when it is a same-site path and "/" otherwise.
// A same-site path starts with exactly one "/" (not "//" or "/\", which
// browsers read as a host) and carries no control character, so it cannot
// become an absolute URL or inject a header.
func safeLocalRedirect(raw string) string {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `/\`) {
		return "/"
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	return raw
}

// postPassChecker decides, once per request, whether the visitor holds a valid
// postpass cookie for a row. It reads the siteurl option and the cookie lazily
// and memoizes phpass.Verify per distinct post_password.
type postPassChecker struct {
	r          *http.Request
	s          *Server
	loaded     bool
	cookie     string
	haveCookie bool
	memo       map[string]bool
}

func (s *Server) newPostPassChecker(r *http.Request) *postPassChecker {
	return &postPassChecker{r: r, s: s, memo: map[string]bool{}}
}

func (c *postPassChecker) load() {
	if c.loaded {
		return
	}
	c.loaded = true
	if c.r == nil {
		return
	}
	name := postPassCookieName(c.s.options.Get(c.r.Context(), content.OptionSiteURL))
	if ck, err := c.r.Cookie(name); err == nil {
		// PHP URL-decodes cookie values and WordPress URL-encodes this one ($ is
		// sent as %24), so decode to accept a cookie WordPress issued.
		v := ck.Value
		if dec, err := url.QueryUnescape(v); err == nil {
			v = dec
		}
		c.cookie, c.haveCookie = v, true
	}
}

// valid reports whether the cookie is a phpass hash of password. Only a $P$B
// hash is accepted, as WordPress's post_password_required requires.
func (c *postPassChecker) valid(password string) bool {
	c.load()
	if !c.haveCookie || !strings.HasPrefix(c.cookie, postPassHashPrefix) {
		return false
	}
	ok, seen := c.memo[password]
	if !seen {
		ok = phpass.Verify(password, c.cookie)
		c.memo[password] = ok
	}
	return ok
}

// Locked reports whether p is protected and the visitor has not unlocked it.
func (c *postPassChecker) Locked(p domain.Post) bool {
	return p.Password != "" && !c.valid(p.Password)
}

// Invalid reports whether the visitor sent a postpass cookie that does not
// unlock p.
func (c *postPassChecker) Invalid(p domain.Post) bool {
	if p.Password == "" {
		return false
	}
	c.load()
	return c.haveCookie && !c.valid(p.Password)
}

// postViewFor is where the public gate sits. For a protected row it sets
// Protected. If the row is locked it first blanks Content and Excerpt on the
// copy it was given, then builds the view (so content.Excerpt derives nothing),
// then sets Locked and the protected-excerpt text. Blanking before the view is
// built is what makes the gate fail closed.
func (s *Server) postViewFor(ctx context.Context, c *postPassChecker, p domain.Post) render.PostView {
	return s.postViewWith(ctx, c, p, s.options.BaseURLs(ctx))
}

func (s *Server) postViewsFor(ctx context.Context, c *postPassChecker, ps []domain.Post) []render.PostView {
	baseURLs := s.options.BaseURLs(ctx)
	out := make([]render.PostView, 0, len(ps))
	for _, p := range ps {
		out = append(out, s.postViewWith(ctx, c, p, baseURLs))
	}
	return out
}

func (s *Server) postViewWith(ctx context.Context, c *postPassChecker, p domain.Post, baseURLs []string) render.PostView {
	locked := c.Locked(p)
	if locked {
		p.Content, p.Excerpt = "", ""
	}
	v := postView(ctx, p, baseURLs, s.featured)
	v.Protected = p.Password != ""
	if locked {
		v.Locked = true
		v.Excerpt = template.HTML(html.EscapeString(content.ProtectedExcerpt)) // constant text, escaped
	}
	return v
}

// postPassSubmit serves POST /wp-login.php?action=postpass, the one use of
// that URL: it sets WordPress's postpass cookie to a phpass hash of the
// submitted password and redirects to the sanitized redirect_to. It does not
// check the password; the gate does, on the next request. Any other action is
// the 404 this URL answered before M26.
func (s *Server) postPassSubmit(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("action") != "postpass" {
		return domain.ErrNotFound
	}
	r.Body = http.MaxBytesReader(w, r.Body, postPassBodyLimit)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return nil
	}
	if vals, ok := r.PostForm["post_password"]; ok && len(vals) > 0 {
		hash, err := phpass.Hash(vals[0])
		if err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{
			Name:     postPassCookieName(s.options.Get(r.Context(), content.OptionSiteURL)),
			Value:    hash,
			Path:     "/",
			Expires:  time.Now().Add(postPassCookieMaxAge),
			MaxAge:   int(postPassCookieMaxAge.Seconds()),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   s.authCfg.Secure || r.TLS != nil,
		})
	}
	http.Redirect(w, r, safeLocalRedirect(r.PostForm.Get("redirect_to")), http.StatusFound)
	return nil
}

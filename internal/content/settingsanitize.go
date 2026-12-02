package content

import (
	"encoding/json"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	// Embed the IANA time zone database so timezone validation does not depend
	// on zoneinfo being present in the host or container image (M24 design
	// Decision 2). Stdlib; adds about 450 KB to the binary.
	_ "time/tzdata"
)

// This file ports the parts of WordPress's sanitize_option() and the REST
// settings schema validation that the 20 allow-listed settings need (M24
// Requirements 5-6). The functions are pure so they can be property-tested.

// entityRE matches a character reference that escHTML must not double-encode:
// a numeric reference or a named one (named ones are checked against the HTML
// entity table by the caller).
var entityRE = regexp.MustCompile(`^&(#[0-9]+|#[xX][0-9a-fA-F]+|[A-Za-z][A-Za-z0-9]*);`)

// escHTML is the Go equivalent of WordPress's esc_html(): & < > " ' become
// &amp; &lt; &gt; &quot; &#039;, and a valid existing entity is not encoded
// again. ok is false for invalid UTF-8 (WordPress returns an empty string and
// sanitize_option keeps the stored value).
func escHTML(s string) (string, bool) {
	if !utf8.ValidString(s) {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '&':
			if m := entityRE.FindString(s[i:]); m != "" && validEntity(m) {
				b.WriteString(m)
				i += len(m) - 1
				continue
			}
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#039;")
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// validEntity reports whether m (a match of entityRE) is a real character
// reference: any numeric one, or a named one the HTML table knows.
func validEntity(m string) bool {
	if m[1] == '#' {
		return true
	}
	return html.UnescapeString(m) != m
}

var (
	emailLocalRE = regexp.MustCompile("^[a-zA-Z0-9!#$%&'*+/=?^_`{|}~.-]+$")
	emailLabelRE = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)
)

// isEmail follows WordPress's is_email(): at least 6 characters, a local part
// from a fixed character set, and a dotted domain whose labels are letters,
// digits and hyphens that neither start nor end with a hyphen.
func isEmail(s string) bool {
	if len(s) < 6 {
		return false
	}
	at := strings.IndexByte(s, '@')
	if at < 1 || strings.Count(s, "@") != 1 {
		return false
	}
	local, domain := s[:at], s[at+1:]
	if !emailLocalRE.MatchString(local) || domain == "" || strings.Contains(domain, "..") {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if l == "" || !emailLabelRE.MatchString(l) || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return false
		}
	}
	return true
}

var (
	urlDisallowedRE = regexp.MustCompile(`[^a-zA-Z0-9\-~+_.?#=!&;,/:%@$|*'()\[\]\\\x{80}-\x{10FFFF}]`)
	urlCtrlEncRE    = regexp.MustCompile(`(?i)%0[da]`)
)

// cleanURL is the Go equivalent of esc_url_raw() for the siteurl option: it
// removes characters outside the URL set (spaces among them), strips %0d and
// %0a, and requires an http, https, ftp or ftps scheme followed by "://". It
// returns "" for anything else, such as "javascript:alert(1)".
func cleanURL(s string) string {
	s = urlDisallowedRE.ReplaceAllString(strings.TrimSpace(s), "")
	for {
		next := urlCtrlEncRE.ReplaceAllString(s, "")
		if next == s {
			break
		}
		s = next
	}
	scheme, rest, found := strings.Cut(s, "://")
	if !found || rest == "" {
		return ""
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "ftp", "ftps":
		return s
	}
	return ""
}

// stripTags removes everything from "<" to the next ">" (to the end when
// there is no ">"), the effect of strip_tags() followed by wp_kses_data() with
// no allowed elements.
func stripTags(s string) string {
	var b strings.Builder
	depth := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '<':
			depth = true
		case s[i] == '>' && depth:
			depth = false
		case !depth:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// absInt is absint(): the absolute value, saturating at the int64 maximum.
func absInt(n int64) int64 {
	if n == math.MinInt64 {
		return math.MaxInt64
	}
	if n < 0 {
		return -n
	}
	return n
}

// sanitizePostsPerPage follows sanitize_option('posts_per_page'): 0 becomes 1
// and a value below -1 becomes its absolute value.
func sanitizePostsPerPage(n int64) int64 {
	if n == 0 {
		return 1
	}
	if n < -1 {
		return absInt(n)
	}
	return n
}

// sanitizeShowOnFront keeps "page" and turns anything else into "posts".
func sanitizeShowOnFront(s string) string {
	if s == "page" {
		return "page"
	}
	return "posts"
}

var tzNameRE = regexp.MustCompile(`^[A-Za-z0-9_+/-]+$`)

// validTimezone accepts the empty string and any IANA zone name the time
// package can load. The match is case-sensitive and "Local" is refused.
func validTimezone(s string) bool {
	if s == "" {
		return true
	}
	if strings.EqualFold(s, "local") || !tzNameRE.MatchString(s) || strings.HasPrefix(s, "/") {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

// parseSettingInt reads an integer setting value as it arrives from a decoded
// JSON body: a number or a numeric string. 5, "5" and 5.0 are accepted; 5.5
// and "x" are not.
func parseSettingInt(v any) (int64, bool) {
	var s string
	switch x := v.(type) {
	case json.Number:
		s = x.String()
	case string:
		s = strings.TrimSpace(x)
	case float64:
		return floatToInt(x)
	default:
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return floatToInt(f)
}

func floatToInt(f float64) (int64, bool) {
	if f != math.Trunc(f) || math.Abs(f) >= 1<<53 {
		return 0, false
	}
	return int64(f), true
}

// parseSettingBool reads a boolean setting value: true, false, "true",
// "false", 0, 1, "0" and "1".
func parseSettingBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		return boolFromWord(x)
	case json.Number:
		return boolFromWord(x.String())
	case float64:
		if x == 0 || x == 1 {
			return x == 1, true
		}
	}
	return false, false
}

func boolFromWord(s string) (bool, bool) {
	switch s {
	case "1", "true":
		return true, true
	case "0", "false":
		return false, true
	}
	return false, false
}

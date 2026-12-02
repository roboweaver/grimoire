package content

import (
	"encoding/json"
	"math"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"
)

// M24 task 7.1: sanitize rules and parsers behind the settings table.

func TestSanitizeSettingEscHTML(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"it's", "it&#039;s", true},
		{`say "hi"`, "say &quot;hi&quot;", true},
		{"a < b", "a &lt; b", true},
		{"a > b", "a &gt; b", true},
		{"A & B", "A &amp; B", true},
		{"A &amp; B", "A &amp; B", true},
		{"&#039; &#x27; &eacute;", "&#039; &#x27; &eacute;", true},
		{"&bogusname; x", "&amp;bogusname; x", true},
		{"", "", true},
		{"bad \xff utf8", "", false},
	}
	for _, tt := range tests {
		got, ok := escHTML(tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("escHTML(%q) = (%q, %v), want (%q, %v)", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestSanitizeSettingIsEmail(t *testing.T) {
	good := []string{"a@b.co", "first.last+tag@sub.example.org", "x_y@a-b.io"}
	bad := []string{"a@b", "@b.co", "a b@c.de", "a@-b.co", "a@b-.co", "a@b..co", "nope", "", "a@b@c.de", "a@.co"}
	for _, s := range good {
		if !isEmail(s) {
			t.Errorf("isEmail(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if isEmail(s) {
			t.Errorf("isEmail(%q) = true, want false", s)
		}
	}
}

func TestSanitizeSettingCleanURL(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://example.test", "https://example.test"},
		{"HTTP://Example.test/a b", "HTTP://Example.test/ab"},
		{"https://example.test/%0d%0aX", "https://example.test/X"},
		{"https://example.test/?a=1&b=2", "https://example.test/?a=1&b=2"},
		{"ftp://files.test/x", "ftp://files.test/x"},
		{"javascript:alert(1)", ""},
		{"example.test", ""},
		{"//example.test", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := cleanURL(tt.in); got != tt.want {
			t.Errorf("cleanURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSanitizeSettingStripTags(t *testing.T) {
	tests := []struct{ in, want string }{
		{"F j, Y", "F j, Y"},
		{"<b>F</b> j", "F j"},
		{"g:i a<script>alert(1)</script>", "g:i aalert(1)"},
		{"Y <unterminated", "Y "},
	}
	for _, tt := range tests {
		if got := stripTags(tt.in); got != tt.want {
			t.Errorf("stripTags(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSanitizeSettingPostsPerPage(t *testing.T) {
	tests := []struct{ in, want int64 }{{0, 1}, {-5, 5}, {-1, -1}, {7, 7}, {math.MinInt64, math.MaxInt64}}
	for _, tt := range tests {
		if got := sanitizePostsPerPage(tt.in); got != tt.want {
			t.Errorf("sanitizePostsPerPage(%d) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestSanitizeSettingShowOnFront(t *testing.T) {
	for in, want := range map[string]string{"page": "page", "posts": "posts", "": "posts", "other": "posts", "PAGE": "posts"} {
		if got := sanitizeShowOnFront(in); got != want {
			t.Errorf("sanitizeShowOnFront(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeSettingTimezone(t *testing.T) {
	for in, want := range map[string]bool{
		"Europe/Paris": true, "UTC": true, "": true, "America/Argentina/Buenos_Aires": true,
		"Mars/Base": false, "local": false, "Local": false, "../etc/passwd": false, "/etc/localtime": false,
	} {
		if got := validTimezone(in); got != want {
			t.Errorf("validTimezone(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSanitizeSettingParseInt(t *testing.T) {
	good := map[any]int64{
		"5": 5, json.Number("5"): 5, json.Number("5.0"): 5, float64(5): 5, "-3": -3, "5.0": 5,
	}
	for in, want := range good {
		if got, ok := parseSettingInt(in); !ok || got != want {
			t.Errorf("parseSettingInt(%#v) = (%d, %v), want (%d, true)", in, got, ok, want)
		}
	}
	for _, in := range []any{json.Number("5.5"), "x", "", 5.5, true, nil, json.Number("1e30")} {
		if _, ok := parseSettingInt(in); ok {
			t.Errorf("parseSettingInt(%#v) ok, want rejected", in)
		}
	}
}

func TestSanitizeSettingParseBool(t *testing.T) {
	good := map[any]bool{
		true: true, false: false, "true": true, "false": false, "0": false, "1": true,
		json.Number("0"): false, json.Number("1"): true, float64(1): true, float64(0): false,
	}
	for in, want := range good {
		if got, ok := parseSettingBool(in); !ok || got != want {
			t.Errorf("parseSettingBool(%#v) = (%v, %v), want (%v, true)", in, got, ok, want)
		}
	}
	for _, in := range []any{"yes", "2", json.Number("2"), "", nil, float64(0.5)} {
		if _, ok := parseSettingBool(in); ok {
			t.Errorf("parseSettingBool(%#v) ok, want rejected", in)
		}
	}
}

func TestSanitizeSettingReadCoercion(t *testing.T) {
	boolDef, _ := settingByName("use_smilies")
	intDef, _ := settingByName("posts_per_page")
	enumDef, _ := settingByName("default_comment_status")
	strDef, _ := settingByName("title")
	for _, s := range []string{"", "0", "false"} {
		if got := boolDef.read(s); got != false {
			t.Errorf("use_smilies read(%q) = %v, want false", s, got)
		}
	}
	for _, s := range []string{"1", "true", "yes"} {
		if got := boolDef.read(s); got != true {
			t.Errorf("use_smilies read(%q) = %v, want true", s, got)
		}
	}
	if got := intDef.read("12"); got != int64(12) {
		t.Errorf("posts_per_page read(12) = %#v, want int64(12)", got)
	}
	if got := intDef.read("abc"); got != nil {
		t.Errorf("posts_per_page read(abc) = %#v, want nil", got)
	}
	if got := enumDef.read("open"); got != "open" {
		t.Errorf("default_comment_status read(open) = %#v", got)
	}
	if got := enumDef.read("weird"); got != nil {
		t.Errorf("default_comment_status read(weird) = %#v, want nil", got)
	}
	if got := strDef.read("A &amp; B"); got != "A &amp; B" {
		t.Errorf("title read = %#v, want stored form", got)
	}
}

// Property P4: the sanitized posts_per_page is never 0 and never below -1.
func TestPropertySettingsPostsPerPage(t *testing.T) {
	f := func(n int64) bool {
		got := sanitizePostsPerPage(n)
		return got != 0 && got >= -1
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 2000, Rand: rand.New(rand.NewSource(24))}); err != nil {
		t.Error(err)
	}
}

// Property P6: escHTML is idempotent on every valid UTF-8 input.
func TestPropertySettingsEscHTMLIdempotent(t *testing.T) {
	alphabet := []rune("ab &<>\"'#;x0123456789amplt")
	gen := func(vals []reflect.Value, r *rand.Rand) {
		n := r.Intn(24)
		rs := make([]rune, n)
		for i := range rs {
			rs[i] = alphabet[r.Intn(len(alphabet))]
		}
		vals[0] = reflect.ValueOf(string(rs))
	}
	f := func(s string) bool {
		once, ok := escHTML(s)
		if !ok {
			return false
		}
		twice, ok := escHTML(once)
		return ok && twice == once
	}
	if err := quick.Check(f, &quick.Config{MaxCount: 2000, Rand: rand.New(rand.NewSource(24)), Values: gen}); err != nil {
		t.Error(err)
	}
}

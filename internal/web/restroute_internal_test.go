package web

import (
	"math/rand"
	"strings"
	"testing"
	"testing/quick"
)

// M27 PR 2: for any route string the rewrite either refuses it or yields a path
// under /wp-json with no ".." segment, so it cannot reach /admin, /login or any
// other route.
func TestRestRoutePathProperty(t *testing.T) {
	alphabet := []string{"/", "/", "a", "wp", "v2", "..", ".", "%2e%2e", "\\", " ", "?", "#", "posts", "//", "\x00"}
	prop := func(seed int64) bool {
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		for i, n := 0, r.Intn(10); i < n; i++ {
			b.WriteString(alphabet[r.Intn(len(alphabet))])
		}
		path, ok := restRoutePath(b.String())
		if !ok {
			return true
		}
		if path != "/wp-json" && !strings.HasPrefix(path, "/wp-json/") {
			return false
		}
		for _, seg := range strings.Split(path, "/") {
			if seg == ".." {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 1000, Rand: rand.New(rand.NewSource(27))}); err != nil {
		t.Error(err)
	}
}

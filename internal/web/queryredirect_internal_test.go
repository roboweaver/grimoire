package web

import (
	"math/rand"
	"net/url"
	"strings"
	"testing"
	"testing/quick"
)

// M27 PR 2: the raw-query filter shared by the ?p= redirect and the rest_route
// rewrite keeps every byte of every piece it does not drop, in order.
func TestDropRawQueryKeysProperty(t *testing.T) {
	pool := []string{
		"p=1", "p", "p=", "post_type=book", "page_id=7", "a=1", "b=%20x", "c", "%70=2",
		"rest_route=%2Fwp%2Fv2%2Fposts", "s=caf%C3%A9%20au%20lait", "x=%ZZ", "%ZZ=1", "q=a+b", "",
	}
	drop := []string{"p", "post_type", "page_id", "rest_route"}
	prop := func(seed int64) bool {
		r := rand.New(rand.NewSource(seed))
		n := r.Intn(8)
		pieces := make([]string, n)
		for i := range pieces {
			pieces[i] = pool[r.Intn(len(pool))]
		}
		// A random subset of the drop set.
		var set []string
		for _, k := range drop {
			if r.Intn(2) == 0 {
				set = append(set, k)
			}
		}
		var want []string
		for _, piece := range pieces {
			if piece == "" {
				continue // an empty piece is not a key=value pair; the filter drops it
			}
			key, _, _ := strings.Cut(piece, "=")
			if dk, err := url.QueryUnescape(key); err == nil {
				key = dk
			}
			skip := false
			for _, k := range set {
				if key == k {
					skip = true
				}
			}
			if !skip {
				want = append(want, piece)
			}
		}
		got := dropRawQueryKeys(strings.Join(pieces, "&"), set...)
		return got == strings.Join(want, "&")
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 500, Rand: rand.New(rand.NewSource(27))}); err != nil {
		t.Error(err)
	}
}

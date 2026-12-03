package content

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"testing/quick"

	"github.com/roboweaver/grimoire/internal/domain"
)

// M24 task 11.1: ParseSearchTerms ports WP_Query::parse_search.
func TestParseSearchTerms(t *testing.T) {
	pos := func(s ...string) []domain.SearchTerm {
		out := make([]domain.SearchTerm, 0, len(s))
		for _, x := range s {
			out = append(out, domain.SearchTerm{Text: x})
		}
		return out
	}
	tests := []struct {
		name  string
		in    string
		want  []domain.SearchTerm
		count int
	}{
		{"two words", "hello world", pos("hello", "world"), 2},
		{"quoted phrase", `"hello world"`, pos("hello world"), 1},
		{"exclusion", "hello -world", []domain.SearchTerm{{Text: "hello"}, {Text: "world", Exclude: true}}, 2},
		{"single letters fall back to whole string", "a b", pos("a b"), 2},
		{"stopword only falls back", "the", pos("the"), 1},
		{"stopword dropped among words", "go the end", pos("go", "end"), 3},
		{"ten words fall back", "w1 w2 w3 w4 w5 w6 w7 w8 w9 w10", pos("w1 w2 w3 w4 w5 w6 w7 w8 w9 w10"), 10},
		{"nine words kept", "w1 w2 w3 w4 w5 w6 w7 w8 w9", pos("w1", "w2", "w3", "w4", "w5", "w6", "w7", "w8", "w9"), 9},
		{"comma and plus separate", "a,b+c", pos("a,b+c"), 3},
		{"crlf removed", "hel\r\nlo", pos("hello"), 1},
		{"empty", "", nil, 0},
		{"single quotes trimmed", "'quoted'", pos("quoted"), 1},
		{"lone hyphen dropped beside a word", "hello -", pos("hello"), 2},
		{"unterminated quote runs to end", `"hello world`, pos("hello world"), 1},
		{"upper-case stopword dropped", "The Rain", pos("Rain"), 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := ParseSearchTerms(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("terms = %#v, want %#v", got, tt.want)
			}
			if count != tt.count {
				t.Fatalf("rawCount = %d, want %d", count, tt.count)
			}
		})
	}
}

func TestParseSearchTermsSplitsOnCommaAndPlus(t *testing.T) {
	got, count := ParseSearchTerms("foo,bar+baz")
	want := []domain.SearchTerm{{Text: "foo"}, {Text: "bar"}, {Text: "baz"}}
	if !reflect.DeepEqual(got, want) || count != 3 {
		t.Fatalf("got %#v (%d), want %#v (3)", got, count, want)
	}
}

// Feature: rest-site-endpoints, Property 5: a parsed term is never empty, and
// a stopword or one-letter term appears only as the whole-string fallback.
func TestPropertyParseSearchTerms(t *testing.T) {
	alphabet := []string{"a", "b", "the", "of", "Go", "word", "-", "-x", `"`, "'", " ", ",", "+", "\r", "\n", "é", "hello", "www"}
	gen := func(vals []reflect.Value, r *rand.Rand) {
		var b strings.Builder
		for i, n := 0, r.Intn(14); i < n; i++ {
			b.WriteString(alphabet[r.Intn(len(alphabet))])
		}
		vals[0] = reflect.ValueOf(b.String())
	}
	f := func(in string) bool {
		terms, _ := ParseSearchTerms(in)
		cleaned := strings.NewReplacer("\r", "", "\n", "").Replace(in)
		for _, tm := range terms {
			if tm.Text == "" {
				return false
			}
		}
		for _, tm := range terms {
			if tm.Exclude {
				continue // "-x" is two characters before the hyphen is stripped
			}
			low := strings.ToLower(tm.Text)
			_, stop := searchStopwords[low]
			single := len(tm.Text) == 1 && (tm.Text == "-" || (low[0] >= 'a' && low[0] <= 'z'))
			if (stop || single) && !(len(terms) == 1 && tm.Text == cleaned) {
				return false
			}
		}
		return true
	}
	cfg := &quick.Config{MaxCount: 500, Rand: rand.New(rand.NewSource(24)), Values: gen}
	if err := quick.Check(f, cfg); err != nil {
		t.Fatal(err)
	}
}

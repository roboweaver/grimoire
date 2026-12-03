package content

import (
	"strings"

	"github.com/roboweaver/grimoire/internal/domain"
)

// searchStopwords is WordPress's English default for wp_search_stopwords as
// used by WP_Query::parse_search_terms (the locale filter is not ported).
var searchStopwords = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields("about an are as at be by com for from how in is it of on or that the this to was what when where who will with www") {
		m[w] = struct{}{}
	}
	return m
}()

// searchTermMaxCount is the most parsed terms kept; more falls back to the
// whole query as one term (WordPress's "count > 9").
const searchTermMaxCount = 9

func isSearchSeparator(c byte) bool {
	return c == '\t' || c == ' ' || c == '"' || c == ',' || c == '+'
}

// tokenizeSearch is the hand scanner for the regex
// `".*?("|$)|((?<=[\t ",+])|^)[^\t ",+]+`: a double-quoted run (to the next
// quote or the end), or a maximal run of non-separator bytes. RE2 has no
// lookbehind, and a maximal run always starts at the beginning or after a
// separator, so the lookbehind is implied.
func tokenizeSearch(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		switch {
		case s[i] == '"':
			end := strings.IndexByte(s[i+1:], '"')
			if end < 0 {
				out = append(out, s[i:])
				i = len(s)
			} else {
				out = append(out, s[i:i+1+end+1])
				i += end + 2
			}
		case isSearchSeparator(s[i]):
			i++
		default:
			j := i
			for j < len(s) && !isSearchSeparator(s[j]) {
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}

// ParseSearchTerms ports WP_Query::parse_search and parse_search_terms. It
// returns the terms to match and the raw token count (WordPress's
// search_terms_count), which relevance ordering needs. When no term survives
// or more than nine do, the whole cleaned query is one (positive) term. An
// empty query returns no terms.
func ParseSearchTerms(q string) (terms []domain.SearchTerm, rawCount int) {
	q = strings.NewReplacer("\r", "", "\n", "").Replace(q)
	if q == "" {
		return nil, 0
	}
	tokens := tokenizeSearch(q)
	rawCount = len(tokens)
	for _, tok := range tokens {
		if len(tok) >= 3 && tok[0] == '"' && tok[len(tok)-1] == '"' {
			tok = strings.Trim(tok, `"'`)
		} else {
			tok = strings.Trim(tok, `"' `)
		}
		if tok == "" {
			continue
		}
		if len(tok) == 1 && (tok[0] == '-' || (tok[0]|0x20 >= 'a' && tok[0]|0x20 <= 'z')) {
			continue
		}
		if _, stop := searchStopwords[strings.ToLower(tok)]; stop {
			continue
		}
		st := domain.SearchTerm{Text: tok}
		if tok[0] == '-' {
			st.Text, st.Exclude = tok[1:], true
		}
		terms = append(terms, st)
	}
	if len(terms) == 0 || len(terms) > searchTermMaxCount {
		return []domain.SearchTerm{{Text: q}}, rawCount
	}
	return terms, rawCount
}

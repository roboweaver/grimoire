package storagetest

import (
	"context"
	"database/sql"
	"reflect"
	"strconv"
	"testing"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/storage/rebind"
)

// Fixture ids for the post-search contract, above SeedFixtures and the other
// contracts' ranges. Every searched keyword is unique to this contract.
const (
	psTitleOnly   int64 = 9701 // published post, keyword only in the title
	psExcerptOnly int64 = 9702 // published post, keyword only in the excerpt
	psContentOnly int64 = 9703 // published page, keyword only in the content
	psMixedCase   int64 = 9704 // published post, "PSKEYWORD" upper case
	psDraft       int64 = 9705
	psPrivate     int64 = 9706
	psTrash       int64 = 9707
	psFuture      int64 = 9708
	psProtected   int64 = 9709 // published, post_password set
	psHandbook    int64 = 9710 // registered type
	psAttachment  int64 = 9711 // published attachment row

	psPercent    int64 = 9712 // title "psdisc 100% off"
	psThousand   int64 = 9713 // title "psdisc 1000 items"
	psUnderscore int64 = 9714 // title "psdisc a_b"
	psWildcard   int64 = 9715 // title "psdisc axb"
	psBang       int64 = 9716 // title "psdisc x!y"
	psBangNo     int64 = 9717 // title "psdisc xzy"

	psRank1Old  int64 = 9720 // title "psred psapple pie": full phrase in title
	psRank1New  int64 = 9725 // title "psred psapple tart": full phrase in title, newer
	psRank2     int64 = 9721 // title "psapple psred": every word in title
	psRank3     int64 = 9724 // title "psred cat", content has psapple: one word in title
	psRank4     int64 = 9723 // excerpt holds the phrase
	psRank5     int64 = 9722 // content holds the phrase, newest of all
	psBothWords int64 = 9726 // psfoo and psbar, in different columns
	psOnlyFoo   int64 = 9727 // psfoo only
)

type psRow struct {
	id                                int64
	typ, status, title, excerpt, body string
	password, date                    string
}

func psRows() []psRow {
	return []psRow{
		{id: psTitleOnly, typ: "post", status: "publish", title: "Has pskeyword here", body: "plain", date: "2020-01-05 00:00:00"},
		{id: psExcerptOnly, typ: "post", status: "publish", title: "Plain", excerpt: "an excerpt with pskeyword", body: "plain", date: "2020-01-04 00:00:00"},
		{id: psContentOnly, typ: "page", status: "publish", title: "Plain", body: "body pskeyword body", date: "2020-01-03 00:00:00"},
		{id: psMixedCase, typ: "post", status: "publish", title: "PSKEYWORD Mixed Case", body: "plain", date: "2020-01-02 00:00:00"},
		{id: psDraft, typ: "post", status: "draft", title: "pskeyword draft", date: "2020-01-07 00:00:00"},
		{id: psPrivate, typ: "post", status: "private", title: "pskeyword private", date: "2020-01-07 00:00:00"},
		{id: psTrash, typ: "post", status: "trash", title: "pskeyword trash", date: "2020-01-07 00:00:00"},
		{id: psFuture, typ: "post", status: "future", title: "pskeyword future", date: "2030-01-07 00:00:00"},
		{id: psProtected, typ: "post", status: "publish", title: "Protected pskeyword", body: "plain", password: "secret", date: "2020-01-06 00:00:00"},
		{id: psHandbook, typ: "handbook", status: "publish", title: "Handbook pskeyword", body: "plain", date: "2020-01-01 00:00:00"},
		{id: psAttachment, typ: "attachment", status: "publish", title: "Attachment", body: "pskeyword", date: "2020-01-01 00:00:00"},

		{id: psPercent, typ: "post", status: "publish", title: "psdisc 100% off", date: "2020-02-01 00:00:00"},
		{id: psThousand, typ: "post", status: "publish", title: "psdisc 1000 items", date: "2020-02-02 00:00:00"},
		{id: psUnderscore, typ: "post", status: "publish", title: "psdisc a_b", date: "2020-02-03 00:00:00"},
		{id: psWildcard, typ: "post", status: "publish", title: "psdisc axb", date: "2020-02-04 00:00:00"},
		{id: psBang, typ: "post", status: "publish", title: "psdisc x!y", date: "2020-02-05 00:00:00"},
		{id: psBangNo, typ: "post", status: "publish", title: "psdisc xzy", date: "2020-02-06 00:00:00"},

		{id: psRank1Old, typ: "post", status: "publish", title: "psred psapple pie", date: "2020-03-01 00:00:00"},
		{id: psRank1New, typ: "post", status: "publish", title: "psred psapple tart", date: "2020-03-02 00:00:00"},
		{id: psRank2, typ: "post", status: "publish", title: "psapple psred", date: "2020-03-03 00:00:00"},
		{id: psRank3, typ: "post", status: "publish", title: "psred cat", body: "psapple", date: "2020-03-04 00:00:00"},
		{id: psRank4, typ: "post", status: "publish", title: "Nothing", excerpt: "psred psapple", date: "2020-03-05 00:00:00"},
		{id: psRank5, typ: "post", status: "publish", title: "Nothing", body: "psred psapple", date: "2020-03-06 00:00:00"},
		{id: psBothWords, typ: "post", status: "publish", title: "psfoo", body: "psbar", date: "2020-04-01 00:00:00"},
		{id: psOnlyFoo, typ: "post", status: "publish", title: "psfoo alone", date: "2020-04-02 00:00:00"},
	}
}

func psSeed(ctx context.Context, t *testing.T, db *sql.DB, vendor, prefix string) {
	t.Helper()
	cols := []string{"ID", "post_author", "post_date", "post_content", "post_title", "post_excerpt", "post_status", "post_name", "post_type", "comment_status", "post_parent", "post_password", "post_mime_type", "menu_order"}
	q := rebind.Rebind(vendor, `INSERT INTO `+prefix+`posts (`+rebind.IdentList(vendor, cols)+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	for _, r := range psRows() {
		if _, err := db.ExecContext(ctx, q, r.id, 1, r.date, r.body, r.title, r.excerpt, r.status,
			"ps-"+strconv.FormatInt(r.id, 10), r.typ, "open", 0, r.password, "", 0); err != nil {
			t.Fatalf("seed post %d: %v", r.id, err)
		}
	}
}

func psTerms(words ...string) []domain.SearchTerm {
	out := make([]domain.SearchTerm, 0, len(words))
	for _, w := range words {
		out = append(out, domain.SearchTerm{Text: w})
	}
	return out
}

// RunPostSearchContract covers domain.PostSearcher: published rows only,
// keyword match over title, excerpt and content, case-insensitive and
// literal for % _ and the ! escape, protected-row filtering, type, include and
// exclude filters, excluded terms, relevance ordering, paging, and a count that
// equals the unpaged result length. The vendor and prefix come from newRepos;
// the contract holds no literal prefix or placeholder.
func RunPostSearchContract(t *testing.T, newRepos NewReposWithPrefixFunc) {
	t.Helper()
	ctx := context.Background()
	postPage := []string{"post", "page"}

	setup := func(t *testing.T) (domain.PostSearcher, func()) {
		t.Helper()
		repos, vendor, prefix, cleanup := newRepos(t)
		psSeed(ctx, t, repos.DB(), vendor, prefix)
		return repos.PostSearch, cleanup
	}
	search := func(t *testing.T, s domain.PostSearcher, f domain.PostSearchFilter) []int64 {
		t.Helper()
		rows, err := s.SearchPublished(ctx, f)
		if err != nil {
			t.Fatalf("SearchPublished: %v", err)
		}
		ids := make([]int64, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}
	same := func(t *testing.T, got, want []int64) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}

	t.Run("each column matches, newest first", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		got := search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword"), ExcludeProtected: true})
		same(t, got, []int64{psTitleOnly, psExcerptOnly, psContentOnly, psMixedCase})
	})

	t.Run("only publish rows, never draft private trash or future", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		got := search(t, s, domain.PostSearchFilter{Types: []string{"post", "page", "handbook", "attachment"}, Terms: psTerms("pskeyword")})
		for _, id := range got {
			switch id {
			case psDraft, psPrivate, psTrash, psFuture:
				t.Fatalf("non-publish row %d returned in %v", id, got)
			}
		}
	})

	t.Run("case-insensitive", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		got := search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("PsKeyWord"), ExcludeProtected: true})
		same(t, got, []int64{psTitleOnly, psExcerptOnly, psContentOnly, psMixedCase})
	})

	t.Run("percent underscore and bang match literally", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("100%")}), []int64{psPercent})
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("a_b")}), []int64{psUnderscore})
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("x!y")}), []int64{psBang})
		// "%" alone must not behave as a wildcard over the psdisc rows.
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("psdisc", "%")}), []int64{psPercent})
	})

	t.Run("ExcludeProtected hides the protected row, off shows it", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		off := search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword")})
		same(t, off, []int64{psProtected, psTitleOnly, psExcerptOnly, psContentOnly, psMixedCase})
		on := search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword"), ExcludeProtected: true})
		for _, id := range on {
			if id == psProtected {
				t.Fatalf("protected row returned with ExcludeProtected: %v", on)
			}
		}
	})

	t.Run("Types filters", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		same(t, search(t, s, domain.PostSearchFilter{Types: []string{"page"}, Terms: psTerms("pskeyword")}), []int64{psContentOnly})
		same(t, search(t, s, domain.PostSearchFilter{Types: []string{"handbook"}, Terms: psTerms("pskeyword")}), []int64{psHandbook})
		same(t, search(t, s, domain.PostSearchFilter{Types: []string{"attachment"}, Terms: psTerms("pskeyword")}), []int64{psAttachment})
	})

	t.Run("Include and Exclude", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword"), ExcludeProtected: true, Include: []int64{psExcerptOnly, psMixedCase, psDraft}}),
			[]int64{psExcerptOnly, psMixedCase})
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword"), ExcludeProtected: true, Exclude: []int64{psTitleOnly, psMixedCase}}),
			[]int64{psExcerptOnly, psContentOnly})
	})

	t.Run("excluded term removes matches", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		got := search(t, s, domain.PostSearchFilter{Types: postPage, ExcludeProtected: true,
			Terms: []domain.SearchTerm{{Text: "pskeyword"}, {Text: "excerpt", Exclude: true}}})
		same(t, got, []int64{psTitleOnly, psContentOnly, psMixedCase})
	})

	t.Run("two terms AND together across columns", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("psfoo", "psbar")}), []int64{psBothWords})
		same(t, search(t, s, domain.PostSearchFilter{Types: postPage, Terms: psTerms("psfoo")}), []int64{psOnlyFoo, psBothWords})
	})

	t.Run("relevance orders title phrase, all words, one word, excerpt, content", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		f := domain.PostSearchFilter{Types: postPage, Terms: psTerms("psred", "psapple"), Sentence: "psred psapple", QueryTermCount: 2}
		// Equal relevance (the two phrase titles) falls back to post_date DESC, ID DESC.
		same(t, search(t, s, f), []int64{psRank1New, psRank1Old, psRank2, psRank3, psRank4, psRank5})
	})

	t.Run("single term puts title matches first", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		f := domain.PostSearchFilter{Types: postPage, Terms: psTerms("pskeyword"), ExcludeProtected: true, Sentence: "pskeyword", QueryTermCount: 1}
		same(t, search(t, s, f), []int64{psTitleOnly, psMixedCase, psExcerptOnly, psContentOnly})
	})

	t.Run("Limit and Offset page a stable order", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		base := domain.PostSearchFilter{Types: postPage, Terms: psTerms("psred", "psapple"), Sentence: "psred psapple", QueryTermCount: 2}
		all := search(t, s, base)
		var paged []int64
		for off := 0; off < len(all); off += 4 {
			f := base
			f.Limit, f.Offset = 4, off
			paged = append(paged, search(t, s, f)...)
		}
		same(t, paged, all)
	})

	t.Run("CountSearchPublished equals the unpaged result length", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		f := domain.PostSearchFilter{Types: postPage, Terms: psTerms("psred", "psapple"), Sentence: "psred psapple", QueryTermCount: 2, Limit: 2, Offset: 2}
		n, err := s.CountSearchPublished(ctx, f)
		if err != nil {
			t.Fatalf("CountSearchPublished: %v", err)
		}
		f.Limit, f.Offset = 0, 0
		if want := len(search(t, s, f)); n != want {
			t.Fatalf("count = %d, want %d", n, want)
		}
	})

	t.Run("no terms returns every published row of the types, newest first", func(t *testing.T) {
		s, cleanup := setup(t)
		defer cleanup()
		got := search(t, s, domain.PostSearchFilter{Types: []string{"handbook"}})
		same(t, got, []int64{psHandbook})
	})
}

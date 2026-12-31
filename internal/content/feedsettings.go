package content

import (
	"context"
	"strconv"
	"strings"
)

// defaultPerFeed is WordPress's posts_per_rss default.
const defaultPerFeed = 10

// FeedSettings are the options that shape a feed (M28).
type FeedSettings struct {
	PerFeed    int    // posts_per_rss, 1..MaxPerPage, default 10
	UseExcerpt bool   // rss_use_excerpt == "1": summary-only items
	Language   string // WPLANG with "_" as "-"; "en-US" when empty
}

// Feed reads posts_per_rss, rss_use_excerpt and WPLANG. A missing,
// non-numeric or non-positive posts_per_rss reads as 10 and a value above
// MaxPerPage as MaxPerPage.
func (s *OptionService) Feed(ctx context.Context) FeedSettings {
	out := FeedSettings{PerFeed: defaultPerFeed, Language: "en-US"}
	if n, err := strconv.Atoi(strings.TrimSpace(s.Get(ctx, OptionPostsPerRSS))); err == nil && n >= 1 {
		out.PerFeed = min(n, MaxPerPage)
	}
	out.UseExcerpt = strings.TrimSpace(s.Get(ctx, OptionRSSUseExcerpt)) == "1"
	if lang := strings.TrimSpace(s.Get(ctx, OptionWPLang)); lang != "" {
		out.Language = strings.ReplaceAll(lang, "_", "-")
	}
	return out
}

// Public reports whether the site asks search engines to index it
// (blog_public). It follows PHP's (bool) of the stored string: "" and "0" are
// false and anything else is true, and an absent option is false, as in
// WordPress. A read error is returned with false and never read as "not
// public" by the caller.
func (s *OptionService) Public(ctx context.Context) (bool, error) {
	v, err := s.GetErr(ctx, OptionBlogPublic)
	if err != nil {
		return false, err
	}
	return v != "" && v != "0", nil
}

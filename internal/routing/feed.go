package routing

import "strings"

// Feed types a feed URL can name. "feed" in the type position is an alias for
// rss2, as in WordPress.
const (
	FeedRSS2 = "rss2"
	FeedAtom = "atom"
)

// SplitFeedSuffix peels a trailing "feed/" or "feed/{type}/" from path, where
// type is one of feed, rss2 or atom (case-sensitive). The returned base keeps
// its leading slash and has no trailing slash ("" for the site). feedType is
// FeedRSS2 or FeedAtom. A one-segment "/feed" matches with an empty base; the
// caller decides the 301 for a missing trailing slash. rss, rdf and bare
// "atom" or "rss2" last segments are not feed suffixes.
//
// It reads the last two segments only, allocates nothing and runs in time
// proportional to those two segments plus one scan for the last slashes.
func SplitFeedSuffix(path string) (base, feedType string, ok bool) {
	t := strings.TrimSuffix(path, "/")
	i := strings.LastIndexByte(t, '/')
	if i < 0 {
		return "", "", false
	}
	last := t[i+1:]
	head := t[:i]
	if j := strings.LastIndexByte(head, '/'); j >= 0 && head[j+1:] == "feed" {
		switch last {
		case "feed", FeedRSS2:
			return finishFeedBase(head[:j], FeedRSS2)
		case FeedAtom:
			return finishFeedBase(head[:j], FeedAtom)
		}
	}
	if last == "feed" {
		return finishFeedBase(head, FeedRSS2)
	}
	return "", "", false
}

// finishFeedBase rejects a base that would end in a slash (an empty segment).
func finishFeedBase(base, feedType string) (string, string, bool) {
	if strings.HasSuffix(base, "/") {
		return "", "", false
	}
	return base, feedType, true
}

// FeedPath returns base + "/feed/" for rss2 and base + "/feed/atom/" for atom.
// base has no trailing slash ("" for the site).
func FeedPath(base, feedType string) string {
	if feedType == FeedAtom {
		return base + "/feed/atom/"
	}
	return base + "/feed/"
}

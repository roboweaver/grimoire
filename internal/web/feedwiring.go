package web

import (
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
)

// FeedDeps are the reads a feed item needs beyond the post list itself (M28):
// the author's display name, the category and tag names, and the approved
// comment count. Servers built without WithFeeds serve no feed routes.
type FeedDeps struct {
	Users     domain.UserRepository
	PostTerms domain.PostTermsRepository
	Terms     domain.TermReader
	Comments  domain.CommentRepository
}

// WithFeeds enables the site feeds (/feed/, /feed/atom/, ?feed=). It returns
// the same Server for chaining. Feeds have no configuration key; a Server that
// never calls this serves none, as before M28.
func (s *Server) WithFeeds(d FeedDeps) *Server {
	s.feeds = &d
	return s
}

// WithFeedClock sets the clock a feed uses when it lists no post (lastBuildDate
// and Last-Modified are then "now"). Tests inject a fixed one.
func (s *Server) WithFeedClock(now func() time.Time) *Server {
	s.feedNow = now
	return s
}

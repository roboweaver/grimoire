package web

import "time"

// feedNotModified is core's 304 rule. RED stub: implemented with task 4.2.
func feedNotModified(ifNoneMatch, ifModifiedSince, etag string, lastMod time.Time) bool {
	return false
}

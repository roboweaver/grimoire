// Package feed holds the XML model and the RSS 2.0 and Atom 1.0 writers for
// site, archive and comment feeds.
//
// The writers take plain strings, not database rows, so the package imports
// only the standard library and cannot reach a protected body: the caller
// decides what text goes in. All XML is produced by encoding/xml; text passes
// through cleanXML first, and CDATA content has "]]>" written as "]]&gt;".
// Times are written in UTC. No generator element is written.
package feed

import (
	"encoding/xml"
	"io"
	"strings"
	"time"
)

const (
	rssTimeLayout  = "Mon, 02 Jan 2006 15:04:05 +0000"
	atomTimeLayout = "2006-01-02T15:04:05Z"
)

func rssTime(t time.Time) string  { return t.UTC().Format(rssTimeLayout) }
func atomTime(t time.Time) string { return t.UTC().Format(atomTimeLayout) }

// cdata is an element body written as a CDATA section.
type cdata struct {
	S string `xml:",cdata"`
}

// cd cleans s and makes it safe to put in a CDATA section: "]]>" becomes
// "]]&gt;" (core's rule), so content can never close the section.
func cd(s string) *cdata {
	return &cdata{S: strings.ReplaceAll(cleanXML(s), "]]>", "]]&gt;")}
}

// encode writes the XML declaration, v, and a final newline. Callers pass a
// writer that is a buffer; the only error is a writer failure.
func encode(w io.Writer, v any) error {
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "\t")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

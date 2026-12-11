package render

import (
	"strconv"
	"strings"
)

// safeSegment reports whether s can be embedded in a candidate name without
// addressing a subdirectory of templates/ by accident.
func safeSegment(s string) bool {
	return s != "" && !strings.ContainsAny(s, `/\`)
}

// appendNamed appends prefix+"-"+slug when slug is usable.
func appendNamed(out []string, prefix, slug string) []string {
	if safeSegment(slug) {
		out = append(out, prefix+"-"+slug)
	}
	return out
}

// appendID appends prefix+"-"+id when id is positive.
func appendID(out []string, prefix string, id int64) []string {
	if id > 0 {
		out = append(out, prefix+"-"+strconv.FormatInt(id, 10))
	}
	return out
}

// SingularCandidates returns the candidate template names for a single post or
// page, most specific first. kind is "single" or "page"; templateValue is the
// row's _wp_page_template meta value ("" when absent).
func SingularCandidates(kind, postType, slug string, id int64, templateValue string) []string {
	var out []string
	if name, ok := PageTemplateName(templateValue); ok {
		out = append(out, name)
	}
	if kind == "page" {
		out = appendNamed(out, "page", slug)
		return appendID(out, "page", id)
	}
	if !safeSegment(postType) {
		return out
	}
	out = appendNamed(out, "single-"+postType, slug)
	return append(out, "single-"+postType)
}

// TermCandidates returns {kind}-{slug} and {kind}-{id} for kind "category" or "tag".
func TermCandidates(kind, slug string, id int64) []string {
	out := appendNamed(nil, kind, slug)
	return appendID(out, kind, id)
}

// AuthorCandidates returns author-{nicename} and author-{id}.
func AuthorCandidates(nicename string, id int64) []string {
	out := appendNamed(nil, "author", nicename)
	return appendID(out, "author", id)
}

// CustomArchiveCandidates returns archive-{type}.
func CustomArchiveCandidates(postType string) []string {
	return appendNamed(nil, "archive", postType)
}

// CustomTermCandidates returns taxonomy-{tax}-{slug}, taxonomy-{tax} and taxonomy.
func CustomTermCandidates(taxonomy, slug string) []string {
	var out []string
	if safeSegment(taxonomy) {
		out = appendNamed(out, "taxonomy-"+taxonomy, slug)
		out = append(out, "taxonomy-"+taxonomy)
	}
	return append(out, "taxonomy")
}

// PageTemplateName maps a _wp_page_template value to a template name. It
// returns "", false for "", "default" and any value that could escape the
// templates directory.
func PageTemplateName(value string) (string, bool) {
	v := strings.TrimSpace(value)
	if v == "" || v == "default" || strings.HasPrefix(v, "/") ||
		strings.ContainsAny(v, `:\`) || strings.Contains(v, "..") {
		return "", false
	}
	if s, ok := strings.CutSuffix(v, ".php"); ok {
		v = s
	} else if s, ok := strings.CutSuffix(v, ".tmpl"); ok {
		v = s
	}
	v = strings.TrimPrefix(v, "templates/")
	if v == "" || strings.HasPrefix(v, "/") || strings.Contains(v, "//") || strings.HasSuffix(v, "/") {
		return "", false
	}
	return v, true
}

package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

// restCtx is the WordPress REST "context" query parameter (Req 1.1-1.3). It
// is distinct from content.RESTContext, which only the users mapper uses and
// which has no embed value.
type restCtx string

const (
	restCtxView  restCtx = "view"
	restCtxEmbed restCtx = "embed"
	restCtxEdit  restCtx = "edit"
)

// parseRESTContext reads ?context=. Absent means view (Req 1.2). A value
// outside allowed writes 400 rest_invalid_param ("Invalid parameter(s):
// context") and returns ok=false, so the caller returns without running its
// handler (Req 1.1).
func parseRESTContext(w http.ResponseWriter, r *http.Request, allowed ...restCtx) (restCtx, bool) {
	raw := r.URL.Query().Get("context")
	if raw == "" {
		return restCtxView, true
	}
	for _, a := range allowed {
		if restCtx(raw) == a {
			return a, true
		}
	}
	writeRESTError(w, http.StatusBadRequest, "rest_invalid_param", "Invalid parameter(s): context")
	return "", false
}

// restAuthStatus is 401 for a request with no principal and 403 when one is
// present: WordPress's rest_authorization_required_code() (Req 1.5).
func restAuthStatus(r *http.Request) int {
	if _, ok := PrincipalFrom(r.Context()); ok {
		return http.StatusForbidden
	}
	return http.StatusUnauthorized
}

// writeRESTDenied writes a REST error whose status follows restAuthStatus
// (Req 1.5).
func writeRESTDenied(w http.ResponseWriter, r *http.Request, code, msg string) {
	writeRESTError(w, restAuthStatus(r), code, msg)
}

// filterRESTFields applies ?_fields= to a built response object, following
// WordPress's rest_filter_response_fields (Req 1.4): a comma-separated list
// of top-level names; a dotted name ("capabilities.edit_posts") keeps only
// that key of an object property; unknown names are ignored; _links and
// _embedded survive only when listed. With no _fields the input is returned
// unchanged.
func filterRESTFields(r *http.Request, obj map[string]any) map[string]any {
	vals := r.URL.Query()["_fields"]
	if len(vals) == 0 {
		return obj
	}
	whole := map[string]bool{}
	nested := map[string][]string{}
	sawField := false
	for _, v := range vals {
		for _, f := range strings.Split(v, ",") {
			f = strings.TrimSpace(f)
			if f == "" {
				continue
			}
			sawField = true
			top, sub, dotted := strings.Cut(f, ".")
			if dotted && sub != "" {
				nested[top] = append(nested[top], sub)
			} else {
				whole[top] = true
			}
		}
	}
	if !sawField {
		return obj
	}
	out := make(map[string]any, len(whole)+len(nested))
	for k, v := range obj {
		if whole[k] {
			out[k] = v
			continue
		}
		subs, ok := nested[k]
		if !ok {
			continue
		}
		m, isMap := v.(map[string]any)
		if !isMap {
			continue
		}
		kept := map[string]any{}
		for _, s := range subs {
			if sv, has := m[s]; has {
				kept[s] = sv
			}
		}
		out[k] = kept
	}
	return out
}

// restOrderedMap is a JSON-object-marshaling map that keeps insertion order.
// WordPress returns the types, taxonomies and statuses collections in
// registration order and encoding/json would sort map keys (design
// "Decisions awaiting sign-off" 1; Req 1.7). A rest.response filter receives
// it by value.
type restOrderedMap struct {
	keys []string
	vals map[string]any
}

// Set stores v under key. A new key is appended; an existing key keeps its
// position.
func (m *restOrderedMap) Set(key string, v any) {
	if m.vals == nil {
		m.vals = map[string]any{}
	}
	if _, ok := m.vals[key]; !ok {
		m.keys = append(m.keys, key)
	}
	m.vals[key] = v
}

// Get returns the value stored under key.
func (m restOrderedMap) Get(key string) (any, bool) {
	v, ok := m.vals[key]
	return v, ok
}

// Keys returns the keys in insertion order.
func (m restOrderedMap) Keys() []string {
	return append([]string(nil), m.keys...)
}

// MarshalJSON writes the entries as one JSON object in insertion order. An
// empty map is "{}" (never "null" or "[]", Req 3.1).
func (m restOrderedMap) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(m.vals[k])
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

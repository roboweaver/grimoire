package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"
)

// M24 task 15.1: grimoire's search and OPTIONS output compared with responses
// captured from WordPress 6.9.4 (provenance in testdata/wp/provenance.json).
// The comparison covers key sets, JSON types, _links relations and schema
// property names, never values (ids, titles and URLs are site-specific).

func wpGolden(t *testing.T, name string, v any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "wp", name))
	if err != nil {
		t.Fatalf("read capture %s: %v", name, err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("decode capture %s: %v", name, err)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func decodeArray(t *testing.T, e *searchEnv, path string) []map[string]any {
	t.Helper()
	rec := e.get(path, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
	}
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return out
}

func TestRESTWPGolden(t *testing.T) {
	e := newSearchRouterWith(t, "", true, true)

	t.Run("search post result shape", func(t *testing.T) {
		var wp []map[string]any
		wpGolden(t, "search_post.json", &wp)
		ours := decodeArray(t, e, "/wp-json/wp/v2/search?search=zebra")
		if len(wp) == 0 || len(ours) == 0 {
			t.Fatalf("empty result: wp=%d ours=%d", len(wp), len(ours))
		}
		if !reflect.DeepEqual(sortedKeys(wp[0]), sortedKeys(ours[0])) {
			t.Fatalf("keys: WordPress %v, ours %v", sortedKeys(wp[0]), sortedKeys(ours[0]))
		}
		for k, wv := range wp[0] {
			if reflect.TypeOf(wv) != reflect.TypeOf(ours[0][k]) {
				t.Errorf("%s: WordPress type %T, ours %T", k, wv, ours[0][k])
			}
		}
		wl, ol := wp[0]["_links"].(map[string]any), ours[0]["_links"].(map[string]any)
		if !reflect.DeepEqual(sortedKeys(wl), sortedKeys(ol)) {
			t.Errorf("_links rels: WordPress %v, ours %v", sortedKeys(wl), sortedKeys(ol))
		}
		wSelf := wl["self"].([]any)[0].(map[string]any)
		oSelf := ol["self"].([]any)[0].(map[string]any)
		if wSelf["embeddable"] != oSelf["embeddable"] {
			t.Errorf("self.embeddable: WordPress %v, ours %v", wSelf["embeddable"], oSelf["embeddable"])
		}
	})

	t.Run("search term result shape", func(t *testing.T) {
		// Recorded difference: WordPress 6.9.4 answers a term result with
		// type = the taxonomy name and no subtype key. grimoire follows
		// Requirement 8.4 (type "term", subtype = the taxonomy), so its only
		// extra key is subtype and the type value differs.
		var wp []map[string]any
		wpGolden(t, "search_term.json", &wp)
		ours := decodeArray(t, e, "/wp-json/wp/v2/search?type=term&search=zebra")
		if len(wp) == 0 || len(ours) == 0 {
			t.Fatalf("empty result: wp=%d ours=%d", len(wp), len(ours))
		}
		for k, wv := range wp[0] {
			ov, ok := ours[0][k]
			if !ok {
				t.Errorf("key %q is in the WordPress capture but not in the response", k)
				continue
			}
			if reflect.TypeOf(wv) != reflect.TypeOf(ov) {
				t.Errorf("%s: WordPress type %T, ours %T", k, wv, ov)
			}
		}
		for k := range ours[0] {
			if _, ok := wp[0][k]; !ok && k != "subtype" {
				t.Errorf("unexpected extra key %q", k)
			}
		}
		wl, ol := wp[0]["_links"].(map[string]any), ours[0]["_links"].(map[string]any)
		if !reflect.DeepEqual(sortedKeys(wl), sortedKeys(ol)) {
			t.Errorf("_links rels: WordPress %v, ours %v", sortedKeys(wl), sortedKeys(ol))
		}
	})

	t.Run("search post-format", func(t *testing.T) {
		// WordPress returns formats only when post_format terms exist; the
		// capture site has none, as grimoire never does.
		var wp []any
		wpGolden(t, "search_post_format.json", &wp)
		if len(wp) != 0 {
			t.Fatalf("capture is not empty: %v", wp)
		}
		if got := decodeArray(t, e, "/wp-json/wp/v2/search?type=post-format"); len(got) != 0 {
			t.Errorf("ours = %v, want []", got)
		}
	})

	for _, name := range []string{"types", "settings", "search"} {
		t.Run("options "+name, func(t *testing.T) {
			var wp optionsBody
			wpGolden(t, "options_"+name+".json", &wp)
			rec := optionsReq(e, "/wp-json/wp/v2/"+name, false)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			var ours optionsBody
			if err := json.Unmarshal(rec.Body.Bytes(), &ours); err != nil {
				t.Fatal(err)
			}
			if wp.Namespace != ours.Namespace || !slices.Equal(wp.Methods, ours.Methods) {
				t.Errorf("namespace/methods: WordPress %q %v, ours %q %v", wp.Namespace, wp.Methods, ours.Namespace, ours.Methods)
			}
			if len(wp.Endpoints) != len(ours.Endpoints) {
				t.Fatalf("endpoint groups: WordPress %d, ours %d", len(wp.Endpoints), len(ours.Endpoints))
			}
			for i := range wp.Endpoints {
				if !slices.Equal(wp.Endpoints[i].Methods, ours.Endpoints[i].Methods) {
					t.Errorf("group %d methods: WordPress %v, ours %v", i, wp.Endpoints[i].Methods, ours.Endpoints[i].Methods)
				}
				if !reflect.DeepEqual(sortedKeys(wp.Endpoints[i].Args), sortedKeys(ours.Endpoints[i].Args)) {
					t.Errorf("group %d args: WordPress %v, ours %v", i, sortedKeys(wp.Endpoints[i].Args), sortedKeys(ours.Endpoints[i].Args))
				}
				for arg, wa := range wp.Endpoints[i].Args {
					if oa, ok := ours.Endpoints[i].Args[arg]; ok && !reflect.DeepEqual(wa["type"], oa["type"]) {
						t.Errorf("arg %s type: WordPress %v, ours %v", arg, wa["type"], oa["type"])
					}
				}
			}
			// Recorded difference: WordPress prints block-template properties
			// on the types schema that grimoire's table does not carry.
			extra := map[string]bool{}
			if name == "types" {
				extra["template"], extra["template_lock"] = true, true
			}
			for prop, wpProp := range wp.Schema.Properties {
				op, ok := ours.Schema.Properties[prop]
				if !ok {
					if !extra[prop] {
						t.Errorf("schema property %q is in the capture but not in ours", prop)
					}
					continue
				}
				if len(wpProp.Context) == 0 {
					// Recorded difference: WordPress prints no context for the
					// settings properties; grimoire prints the schema table's
					// ["view","edit"].
					continue
				}
				w, o := slices.Clone(wpProp.Context), slices.Clone(op.Context)
				slices.Sort(w)
				slices.Sort(o)
				if !slices.Equal(w, o) {
					t.Errorf("schema %s context: WordPress %v, ours %v", prop, w, o)
				}
			}
			for prop := range ours.Schema.Properties {
				if _, ok := wp.Schema.Properties[prop]; !ok {
					t.Errorf("schema property %q is in ours but not in the capture", prop)
				}
			}
		})
	}
}

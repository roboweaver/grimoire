package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// M24 task 14.1: OPTIONS on the new routes.

// optArgs is an endpoint "args" object. WordPress prints an empty one as [].
type optArgs map[string]map[string]any

func (a *optArgs) UnmarshalJSON(b []byte) error {
	if strings.TrimSpace(string(b)) == "[]" {
		*a = optArgs{}
		return nil
	}
	return json.Unmarshal(b, (*map[string]map[string]any)(a))
}

type optionsBody struct {
	Namespace string   `json:"namespace"`
	Methods   []string `json:"methods"`
	Endpoints []struct {
		Methods []string `json:"methods"`
		Args    optArgs  `json:"args"`
	} `json:"endpoints"`
	Schema struct {
		Schema     string `json:"$schema"`
		Title      string `json:"title"`
		Type       string `json:"type"`
		Properties map[string]struct {
			Type    any      `json:"type"`
			Context []string `json:"context"`
		} `json:"properties"`
	} `json:"schema"`
}

func optionsReq(e *searchEnv, path string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodOptions, path, nil)
	req.Host = "example.test"
	if signedIn {
		req.AddCookie(&http.Cookie{Name: "grimoire_session", Value: "anything"})
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

var (
	optTypeProps   = []string{"capabilities", "description", "hierarchical", "viewable", "labels", "name", "slug", "supports", "has_archive", "taxonomies", "rest_base", "rest_namespace", "visibility", "icon"}
	optTaxProps    = []string{"capabilities", "description", "hierarchical", "labels", "name", "slug", "show_cloud", "types", "rest_base", "rest_namespace", "visibility"}
	optStatusProps = []string{"name", "private", "protected", "public", "queryable", "show_in_list", "slug", "date_floating"}
	optSearchProps = []string{"id", "title", "url", "type", "subtype"}
)

func TestRESTOptionsNewRoutes(t *testing.T) {
	e := newSearchRouterWith(t, "", true, true)
	tests := []struct {
		path    string
		methods []string
		args    []string
		props   []string
		title   string
	}{
		{"/wp-json/wp/v2/types", []string{"GET"}, []string{"context"}, optTypeProps, "type"},
		{"/wp-json/wp/v2/types/post", []string{"GET"}, []string{"context", "type"}, optTypeProps, "type"},
		{"/wp-json/wp/v2/taxonomies", []string{"GET"}, []string{"context", "type"}, optTaxProps, "taxonomy"},
		{"/wp-json/wp/v2/taxonomies/category", []string{"GET"}, []string{"context", "taxonomy"}, optTaxProps, "taxonomy"},
		{"/wp-json/wp/v2/statuses", []string{"GET"}, []string{"context"}, optStatusProps, "status"},
		{"/wp-json/wp/v2/statuses/publish", []string{"GET"}, []string{"context", "status"}, optStatusProps, "status"},
		{"/wp-json/wp/v2/settings", []string{"GET", "POST", "PUT", "PATCH"}, settingsKeys, settingsKeys, "settings"},
		{"/wp-json/wp/v2/search", []string{"GET"}, []string{"context", "page", "per_page", "search", "type", "subtype", "include", "exclude"}, optSearchProps, "search-result"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := optionsReq(e, tt.path, false) // no authentication
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			allow := strings.Split(strings.ReplaceAll(rec.Header().Get("Allow"), " ", ""), ",")
			for _, m := range append(slices.Clone(tt.methods), "OPTIONS") {
				if !slices.Contains(allow, m) {
					t.Errorf("Allow = %q, missing %s", rec.Header().Get("Allow"), m)
				}
			}
			var b optionsBody
			if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if b.Namespace != "wp/v2" || !slices.Equal(b.Methods, tt.methods) {
				t.Errorf("namespace=%q methods=%v, want wp/v2 %v", b.Namespace, b.Methods, tt.methods)
			}
			args := map[string]bool{}
			for _, ep := range b.Endpoints {
				for name := range ep.Args {
					args[name] = true
				}
			}
			for _, a := range tt.args {
				if !args[a] {
					t.Errorf("endpoints args miss %q (have %v)", a, args)
				}
			}
			if b.Schema.Schema != "http://json-schema.org/draft-04/schema#" || b.Schema.Type != "object" || b.Schema.Title != tt.title {
				t.Errorf("schema header = %+v", b.Schema)
			}
			got := make([]string, 0, len(b.Schema.Properties))
			for name, p := range b.Schema.Properties {
				got = append(got, name)
				if len(p.Context) == 0 || p.Type == nil {
					t.Errorf("property %s lacks type or context: %+v", name, p)
				}
			}
			want := slices.Clone(tt.props)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("schema properties = %v, want %v", got, want)
			}
		})
	}
}

func TestRESTOptionsArgsDescribeQueryParameters(t *testing.T) {
	e := newSearchRouter(t, "", true)
	var b optionsBody
	if err := json.Unmarshal(optionsReq(e, "/wp-json/wp/v2/search", false).Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	args := b.Endpoints[0].Args
	if args["type"]["default"] != "post" || !slices.Equal(anyStrings(args["type"]["enum"]), []string{"post", "term", "post-format"}) {
		t.Errorf("type arg = %v", args["type"])
	}
	if args["context"]["default"] != "view" || !slices.Equal(anyStrings(args["context"]["enum"]), []string{"view", "embed"}) {
		t.Errorf("context arg = %v", args["context"])
	}
	if args["page"]["type"] != "integer" || args["page"]["default"] != float64(1) {
		t.Errorf("page arg = %v", args["page"])
	}
	if args["per_page"]["default"] != float64(10) {
		t.Errorf("per_page arg = %v", args["per_page"])
	}
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, x.(string))
	}
	return out
}

func TestRESTOptionsSettingsUnwiredIs404(t *testing.T) {
	e := newSearchRouterWith(t, "", true, false)
	if code := siteErrCode(t, optionsReq(e, "/wp-json/wp/v2/settings", false), http.StatusNotFound); code != "rest_no_route" {
		t.Errorf("code = %q", code)
	}
}

func TestRESTOptionsSearchUnwiredIs404(t *testing.T) {
	e := newSearchRouter(t, "", false)
	if code := siteErrCode(t, optionsReq(e, "/wp-json/wp/v2/search", false), http.StatusNotFound); code != "rest_no_route" {
		t.Errorf("code = %q", code)
	}
}

func TestRESTOptionsOtherRoutesStillMethodNotAllowed(t *testing.T) {
	e := newSearchRouter(t, "", true)
	for _, p := range []string{"/wp-json/wp/v2/posts", "/wp-json/wp/v2/users", "/wp-json/wp/v2/pages/1"} {
		rec := optionsReq(e, p, false)
		if code := siteErrCode(t, rec, http.StatusMethodNotAllowed); code != "rest_no_route" {
			t.Errorf("%s: code = %q", p, code)
		}
	}
}

func TestRESTOptionsIndexListsOptions(t *testing.T) {
	e := newSearchRouterWith(t, "", true, true)
	routes := siteObject(t, e.get("/wp-json/wp/v2/", false), http.StatusOK)["routes"].(map[string]any)
	for _, p := range []string{"/wp/v2/types", "/wp/v2/types/(?P<type>[\\w-]+)", "/wp/v2/taxonomies", "/wp/v2/taxonomies/(?P<taxonomy>[\\w-]+)",
		"/wp/v2/statuses", "/wp/v2/statuses/(?P<status>[\\w-]+)", "/wp/v2/settings", "/wp/v2/search"} {
		entry, ok := routes[p].(map[string]any)
		if !ok {
			t.Errorf("route %s missing", p)
			continue
		}
		if !slices.Contains(anyStrings(entry["methods"]), "OPTIONS") {
			t.Errorf("route %s methods = %v, want OPTIONS listed", p, entry["methods"])
		}
	}
	if m := anyStrings(routes["/wp/v2/posts"].(map[string]any)["methods"]); slices.Contains(m, "OPTIONS") {
		t.Errorf("/wp/v2/posts lists OPTIONS: %v", m)
	}
}

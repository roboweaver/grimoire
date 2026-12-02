package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/roboweaver/grimoire/internal/auth"
)

func TestParseRESTContext(t *testing.T) {
	cases := []struct {
		name, query string
		allowed     []restCtx
		want        restCtx
		ok          bool
	}{
		{"absent is view", "", []restCtx{restCtxView, restCtxEdit}, restCtxView, true},
		{"view", "context=view", []restCtx{restCtxView, restCtxEdit}, restCtxView, true},
		{"embed", "context=embed", []restCtx{restCtxView, restCtxEmbed}, restCtxEmbed, true},
		{"edit", "context=edit", []restCtx{restCtxView, restCtxEdit}, restCtxEdit, true},
		{"outside allowed set", "context=edit", []restCtx{restCtxView, restCtxEmbed}, "", false},
		{"bogus", "context=bogus", []restCtx{restCtxView, restCtxEmbed, restCtxEdit}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			got, ok := parseRESTContext(rec, httptest.NewRequest(http.MethodGet, "/x?"+c.query, nil), c.allowed...)
			if got != c.want || ok != c.ok {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, c.want, c.ok)
			}
			if c.ok {
				return
			}
			var e struct {
				Code, Message string
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &e)
			if e.Code != "rest_invalid_param" || e.Message != "Invalid parameter(s): context" {
				t.Fatalf("error = %+v", e)
			}
		})
	}
}

func TestRESTAuthStatus(t *testing.T) {
	anon := httptest.NewRequest(http.MethodGet, "/x", nil)
	if got := restAuthStatus(anon); got != http.StatusUnauthorized {
		t.Errorf("anonymous = %d, want 401", got)
	}
	signed := anon.WithContext(context.WithValue(anon.Context(), principalKey, auth.NewPrincipal(1, "u", []string{"subscriber"})))
	if got := restAuthStatus(signed); got != http.StatusForbidden {
		t.Errorf("principal = %d, want 403", got)
	}
	rec := httptest.NewRecorder()
	writeRESTDenied(rec, signed, "rest_x", "no")
	if rec.Code != http.StatusForbidden {
		t.Errorf("writeRESTDenied status = %d, want 403", rec.Code)
	}
}

func TestFilterRESTFields(t *testing.T) {
	obj := func() map[string]any {
		return map[string]any{
			"id": 1, "name": "n",
			"capabilities": map[string]any{"edit_posts": "a", "read": "b"},
			"_links":       map[string]any{"self": 1},
		}
	}
	run := func(q string) map[string]any {
		return filterRESTFields(httptest.NewRequest(http.MethodGet, "/x?"+q, nil), obj())
	}
	if got := run(""); !reflect.DeepEqual(got, obj()) {
		t.Errorf("no _fields changed the object: %v", got)
	}
	if got := run("_fields=id,name"); !reflect.DeepEqual(got, map[string]any{"id": 1, "name": "n"}) {
		t.Errorf("id,name = %v", got)
	}
	got := run("_fields=capabilities.edit_posts")
	if !reflect.DeepEqual(got, map[string]any{"capabilities": map[string]any{"edit_posts": "a"}}) {
		t.Errorf("dotted = %v", got)
	}
	if got := run("_fields=id,nope"); !reflect.DeepEqual(got, map[string]any{"id": 1}) {
		t.Errorf("unknown name = %v", got)
	}
	if got := run("_fields=id,_links"); len(got) != 2 || got["_links"] == nil {
		t.Errorf("_links listed = %v", got)
	}
	if got := run("_fields=id"); got["_links"] != nil {
		t.Errorf("_links survived without being listed: %v", got)
	}
}

func TestFilterRESTContext(t *testing.T) {
	def := restSchemaDef{Title: "t", Props: []restProp{
		{Name: "a", Type: "string", Contexts: []restCtx{restCtxView, restCtxEdit}},
		{Name: "b", Type: "string", Contexts: []restCtx{restCtxEdit}},
	}}
	obj := map[string]any{"a": 1, "b": 2, "extra": 3}
	if got := filterRESTContext(def, restCtxView, obj); !reflect.DeepEqual(got, map[string]any{"a": 1}) {
		t.Errorf("view = %v", got)
	}
	if got := filterRESTContext(def, restCtxEdit, obj); !reflect.DeepEqual(got, map[string]any{"a": 1, "b": 2}) {
		t.Errorf("edit = %v", got)
	}
}

func TestRESTSchemaEveryPropertyHasContext(t *testing.T) {
	for _, def := range restSchemas() {
		for _, p := range def.Props {
			if len(p.Contexts) == 0 {
				t.Errorf("%s.%s has no context", def.Title, p.Name)
			}
			if p.Description == "" || p.Type == nil {
				t.Errorf("%s.%s lacks a description or type", def.Title, p.Name)
			}
		}
	}
}

func TestRESTOrderedMap(t *testing.T) {
	var m restOrderedMap
	if b, _ := json.Marshal(m); string(b) != "{}" {
		t.Fatalf("empty = %s, want {}", b)
	}
	m.Set("z", 1)
	m.Set("a", map[string]any{"k": true})
	m.Set("z", 2) // replace keeps position
	b, err := json.Marshal(m)
	if err != nil || string(b) != `{"z":2,"a":{"k":true}}` {
		t.Fatalf("marshal = %s, %v", b, err)
	}
	if !reflect.DeepEqual(m.Keys(), []string{"z", "a"}) {
		t.Errorf("Keys = %v", m.Keys())
	}
	if v, ok := m.Get("z"); !ok || v != 2 {
		t.Errorf("Get(z) = %v, %v", v, ok)
	}
	if _, ok := m.Get("nope"); ok {
		t.Errorf("Get(nope) ok")
	}
}

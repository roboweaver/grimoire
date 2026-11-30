package web_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const siteTaxPath = "/wp-json/wp/v2/taxonomies"

func TestRESTTaxonomiesAnonymousView(t *testing.T) {
	h := newSiteRouter(t, "")
	rec := siteGet(h, siteTaxPath, false)
	got := siteObject(t, rec, http.StatusOK)
	if want := []string{"category", "post_tag", "topic"}; !reflect.DeepEqual(siteKeyOrder(t, rec.Body.Bytes()), want) {
		t.Fatalf("key order = %v, want %v", siteKeyOrder(t, rec.Body.Bytes()), want)
	}
	for name, v := range got {
		e := v.(map[string]any)
		if m := siteHas(e, "name", "slug", "rest_base", "rest_namespace", "description", "hierarchical", "types", "_links"); len(m) > 0 {
			t.Errorf("%s lacks %v", name, m)
		}
		for _, k := range []string{"visibility", "capabilities", "labels", "show_cloud"} {
			if _, ok := e[k]; ok {
				t.Errorf("%s has edit-only key %q in view context", name, k)
			}
		}
	}
	if !reflect.DeepEqual(got["category"].(map[string]any)["types"], []any{"post"}) {
		t.Errorf("category.types = %v", got["category"].(map[string]any)["types"])
	}
	if !reflect.DeepEqual(got["topic"].(map[string]any)["types"], []any{"handbook"}) {
		t.Errorf("topic.types = %v", got["topic"].(map[string]any)["types"])
	}
	links := got["post_tag"].(map[string]any)["_links"].(map[string]any)
	if links["wp:items"].([]any)[0].(map[string]any)["href"] != "http://example.test/wp-json/wp/v2/tags" ||
		links["collection"].([]any)[0].(map[string]any)["href"] != "http://example.test/wp-json/wp/v2/taxonomies" {
		t.Errorf("post_tag links = %v", links)
	}
}

func TestRESTTaxonomiesTypeFilter(t *testing.T) {
	h := newSiteRouter(t, "")
	rec := siteGet(h, siteTaxPath+"?type=handbook", false)
	siteObject(t, rec, http.StatusOK)
	if got := siteKeyOrder(t, rec.Body.Bytes()); !reflect.DeepEqual(got, []string{"topic"}) {
		t.Fatalf("type=handbook keys = %v", got)
	}
	rec = siteGet(h, siteTaxPath+"?type=page", false)
	if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || body != "{}" {
		t.Fatalf("type=page = %d %q, want 200 {}", rec.Code, body)
	}
	rec = siteGet(h, siteTaxPath+"?type=post", false)
	siteObject(t, rec, http.StatusOK)
	if got := siteKeyOrder(t, rec.Body.Bytes()); !reflect.DeepEqual(got, []string{"category", "post_tag"}) {
		t.Fatalf("type=post keys = %v", got)
	}
}

func TestRESTTaxonomiesEditContext(t *testing.T) {
	if c := siteErrCode(t, siteGet(newSiteRouter(t, ""), siteTaxPath+"?context=edit", false), http.StatusUnauthorized); c != "rest_cannot_view" {
		t.Errorf("anonymous code = %q", c)
	}
	if c := siteErrCode(t, siteGet(newSiteRouter(t, "subscriber"), siteTaxPath+"?context=edit", true), http.StatusForbidden); c != "rest_cannot_view" {
		t.Errorf("subscriber code = %q", c)
	}
	got := siteObject(t, siteGet(newSiteRouter(t, "contributor"), siteTaxPath+"?context=edit", true), http.StatusOK)
	cat := got["category"].(map[string]any)
	if m := siteHas(cat, "visibility", "capabilities", "labels", "show_cloud"); len(m) > 0 {
		t.Fatalf("edit entry lacks %v", m)
	}
	if cat["capabilities"].(map[string]any)["assign_terms"] != "edit_posts" {
		t.Errorf("capabilities = %v", cat["capabilities"])
	}
	if got["post_tag"].(map[string]any)["show_cloud"] != true {
		t.Errorf("post_tag show_cloud = %v", got["post_tag"].(map[string]any)["show_cloud"])
	}
	if got["topic"].(map[string]any)["labels"].(map[string]any)["name"] != "Topic" {
		t.Errorf("topic labels = %v", got["topic"].(map[string]any)["labels"])
	}
}

func TestRESTTaxonomySingle(t *testing.T) {
	anon := newSiteRouter(t, "")
	cat := siteObject(t, siteGet(anon, siteTaxPath+"/category", false), http.StatusOK)
	if cat["rest_base"] != "categories" || cat["hierarchical"] != true {
		t.Fatalf("category = %v", cat)
	}
	if c := siteErrCode(t, siteGet(anon, siteTaxPath+"/nope", false), http.StatusNotFound); c != "rest_taxonomy_invalid" {
		t.Errorf("code = %q", c)
	}
	if c := siteErrCode(t, siteGet(anon, siteTaxPath+"/category?context=edit", false), http.StatusUnauthorized); c != "rest_forbidden_context" {
		t.Errorf("anonymous edit code = %q", c)
	}
	sub := newSiteRouter(t, "subscriber")
	if c := siteErrCode(t, siteGet(sub, siteTaxPath+"/category?context=edit", true), http.StatusForbidden); c != "rest_forbidden_context" {
		t.Errorf("subscriber edit code = %q", c)
	}
	contrib := newSiteRouter(t, "contributor")
	siteObject(t, siteGet(contrib, siteTaxPath+"/topic?context=edit", true), http.StatusOK)
	if c := siteErrCode(t, siteGet(contrib, siteTaxPath+"?context=bogus", true), http.StatusBadRequest); c != "rest_invalid_param" {
		t.Errorf("bogus code = %q", c)
	}
}

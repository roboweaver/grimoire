package web_test

import (
	"net/http"
	"reflect"
	"sort"
	"testing"
)

const siteTypesPath = "/wp-json/wp/v2/types"

func TestRESTTypesAnonymousViewOrderAndShape(t *testing.T) {
	h := newSiteRouter(t, "")
	rec := siteGet(h, siteTypesPath, false)
	got := siteObject(t, rec, http.StatusOK)
	if want := []string{"post", "page", "attachment", "handbook", "secret"}; !reflect.DeepEqual(siteKeyOrder(t, rec.Body.Bytes()), want) {
		t.Fatalf("key order = %v, want %v", siteKeyOrder(t, rec.Body.Bytes()), want)
	}
	for name, v := range got {
		e := v.(map[string]any)
		if m := siteHas(e, "name", "slug", "rest_base", "rest_namespace", "description", "hierarchical", "has_archive", "taxonomies", "icon", "_links"); len(m) > 0 {
			t.Errorf("%s lacks %v", name, m)
		}
		for _, k := range []string{"capabilities", "labels", "supports", "viewable", "visibility"} {
			if _, ok := e[k]; ok {
				t.Errorf("%s has edit-only key %q in view context", name, k)
			}
		}
	}
	post := got["post"].(map[string]any)
	if !reflect.DeepEqual(post["taxonomies"], []any{"category", "post_tag"}) {
		t.Errorf("post.taxonomies = %v", post["taxonomies"])
	}
	handbook := got["handbook"].(map[string]any)
	if tax, _ := handbook["taxonomies"].([]any); len(tax) != 1 || tax[0] != "topic" {
		t.Errorf("handbook.taxonomies = %v, want [topic]", handbook["taxonomies"])
	}
	if handbook["hierarchical"] != true || handbook["name"] != "Handbook" || handbook["icon"] != nil {
		t.Errorf("handbook = %v", handbook)
	}
	if got["secret"].(map[string]any)["has_archive"] != false {
		t.Errorf("secret has_archive = %v, want false", got["secret"].(map[string]any)["has_archive"])
	}
	wantLinks := map[string]string{
		"post": "/wp-json/wp/v2/posts", "page": "/wp-json/wp/v2/pages",
		"attachment": "/wp-json/wp/v2/media", "handbook": "/wp-json/wp/v2/handbook",
	}
	for name, items := range wantLinks {
		links := got[name].(map[string]any)["_links"].(map[string]any)
		coll := links["collection"].([]any)[0].(map[string]any)["href"]
		it := links["wp:items"].([]any)[0].(map[string]any)["href"]
		if coll != "http://example.test/wp-json/wp/v2/types" || it != "http://example.test"+items {
			t.Errorf("%s links = %v / %v", name, coll, it)
		}
	}
}

func TestRESTTypesEmbedContext(t *testing.T) {
	h := newSiteRouter(t, "")
	got := siteObject(t, siteGet(h, siteTypesPath+"?context=embed", false), http.StatusOK)
	e := got["post"].(map[string]any)
	keys := siteKeys(e)
	sort.Strings(keys)
	want := []string{"_links", "icon", "name", "rest_base", "rest_namespace", "slug"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("embed keys = %v, want %v", keys, want)
	}
}

func TestRESTTypesEditContextCapabilityMatrix(t *testing.T) {
	t.Run("anonymous is 401", func(t *testing.T) {
		rec := siteGet(newSiteRouter(t, ""), siteTypesPath+"?context=edit", false)
		if c := siteErrCode(t, rec, http.StatusUnauthorized); c != "rest_cannot_view" {
			t.Fatalf("code = %q", c)
		}
	})
	t.Run("subscriber is 403", func(t *testing.T) {
		rec := siteGet(newSiteRouter(t, "subscriber"), siteTypesPath+"?context=edit", true)
		if c := siteErrCode(t, rec, http.StatusForbidden); c != "rest_cannot_view" {
			t.Fatalf("code = %q", c)
		}
	})
	t.Run("contributor sees post and attachment only", func(t *testing.T) {
		rec := siteGet(newSiteRouter(t, "contributor"), siteTypesPath+"?context=edit", true)
		siteObject(t, rec, http.StatusOK)
		if got, want := siteKeyOrder(t, rec.Body.Bytes()), []string{"post", "attachment"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	})
	t.Run("editor without registered-type caps sees built-ins only", func(t *testing.T) {
		rec := siteGet(newSiteRouter(t, "editor"), siteTypesPath+"?context=edit", true)
		siteObject(t, rec, http.StatusOK)
		if got, want := siteKeyOrder(t, rec.Body.Bytes()), []string{"post", "page", "attachment"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("keys = %v, want %v", got, want)
		}
	})
	t.Run("editor sees all with edit fields", func(t *testing.T) {
		rec := siteGet(newSiteRouter(t, "editor+edit_handbooks+edit_secrets"), siteTypesPath+"?context=edit", true)
		got := siteObject(t, rec, http.StatusOK)
		if want := []string{"post", "page", "attachment", "handbook", "secret"}; !reflect.DeepEqual(siteKeyOrder(t, rec.Body.Bytes()), want) {
			t.Fatalf("keys = %v, want %v", siteKeyOrder(t, rec.Body.Bytes()), want)
		}
		for name, v := range got {
			if m := siteHas(v.(map[string]any), "capabilities", "labels", "supports", "viewable", "visibility"); len(m) > 0 {
				t.Errorf("%s edit entry lacks %v", name, m)
			}
		}
		if hc := got["handbook"].(map[string]any)["capabilities"].(map[string]any); hc["edit_posts"] != "edit_handbooks" || hc["edit_post"] != "edit_handbook" {
			t.Errorf("handbook capabilities = %v", hc)
		}
		caps := got["page"].(map[string]any)["capabilities"].(map[string]any)
		if caps["edit_posts"] != "edit_pages" || caps["create_posts"] != "edit_pages" {
			t.Errorf("page capabilities = %v", caps)
		}
		if got["attachment"].(map[string]any)["capabilities"].(map[string]any)["create_posts"] != "upload_files" {
			t.Errorf("attachment create_posts is not upload_files")
		}
		sup := got["handbook"].(map[string]any)["supports"].(map[string]any)
		if sup["page-attributes"] != true || sup["title"] != true {
			t.Errorf("handbook supports = %v", sup)
		}
		if got["secret"].(map[string]any)["viewable"] != false {
			t.Errorf("secret viewable = %v, want false", got["secret"].(map[string]any)["viewable"])
		}
	})
}

func TestRESTTypesInvalidContext(t *testing.T) {
	rec := siteGet(newSiteRouter(t, ""), siteTypesPath+"?context=bogus", false)
	if c := siteErrCode(t, rec, http.StatusBadRequest); c != "rest_invalid_param" {
		t.Fatalf("code = %q", c)
	}
}

func TestRESTTypesFields(t *testing.T) {
	h := newSiteRouter(t, "editor")
	got := siteObject(t, siteGet(h, siteTypesPath+"?_fields=slug", true), http.StatusOK)
	post := got["post"].(map[string]any)
	if !reflect.DeepEqual(siteKeys(post), []string{"slug"}) {
		t.Fatalf("_fields=slug keys = %v, want [slug] and no _links", siteKeys(post))
	}
	got = siteObject(t, siteGet(h, siteTypesPath+"?context=edit&_fields=slug,capabilities.edit_posts,_links", true), http.StatusOK)
	post = got["post"].(map[string]any)
	caps := post["capabilities"].(map[string]any)
	if len(caps) != 1 || caps["edit_posts"] != "edit_posts" {
		t.Fatalf("dotted _fields capabilities = %v", caps)
	}
	if _, ok := post["_links"]; !ok {
		t.Fatalf("_links listed in _fields but missing")
	}
}

func TestRESTTypeSingle(t *testing.T) {
	h := newSiteRouter(t, "contributor")
	post := siteObject(t, siteGet(h, siteTypesPath+"/post", true), http.StatusOK)
	if post["slug"] != "post" || post["rest_base"] != "posts" {
		t.Fatalf("post = %v", post)
	}
	if c := siteErrCode(t, siteGet(h, siteTypesPath+"/nope", true), http.StatusNotFound); c != "rest_type_invalid" {
		t.Fatalf("code = %q", c)
	}
	if c := siteErrCode(t, siteGet(h, siteTypesPath+"/page?context=edit", true), http.StatusForbidden); c != "rest_forbidden_context" {
		t.Fatalf("code = %q", c)
	}
	anon := newSiteRouter(t, "")
	if c := siteErrCode(t, siteGet(anon, siteTypesPath+"/post?context=edit", false), http.StatusUnauthorized); c != "rest_forbidden_context" {
		t.Fatalf("anonymous single edit code = %q", c)
	}
	siteObject(t, siteGet(anon, siteTypesPath+"/handbook", false), http.StatusOK)
}

func TestRESTTypesRejectWrites(t *testing.T) {
	h := newSiteRouter(t, "administrator")
	req := newSiteRequest(http.MethodPost, siteTypesPath)
	rec := serve(h, req)
	if c := siteErrCode(t, rec, http.StatusMethodNotAllowed); c != "rest_no_route" {
		t.Fatalf("code = %q", c)
	}
}

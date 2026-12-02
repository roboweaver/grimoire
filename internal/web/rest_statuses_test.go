package web_test

import (
	"net/http"
	"reflect"
	"sort"
	"testing"
)

const siteStatusPath = "/wp-json/wp/v2/statuses"

func TestRESTStatusesAnonymous(t *testing.T) {
	h := newSiteRouter(t, "")
	rec := siteGet(h, siteStatusPath, false)
	got := siteObject(t, rec, http.StatusOK)
	if keys := siteKeyOrder(t, rec.Body.Bytes()); !reflect.DeepEqual(keys, []string{"publish"}) {
		t.Fatalf("anonymous keys = %v, want [publish]", keys)
	}
	pub := got["publish"].(map[string]any)
	if pub["name"] != "Published" || pub["slug"] != "publish" || pub["public"] != true || pub["queryable"] != true || pub["date_floating"] != false {
		t.Fatalf("publish = %v", pub)
	}
	for _, k := range []string{"private", "protected", "show_in_list"} {
		if _, ok := pub[k]; ok {
			t.Errorf("view context carries %q", k)
		}
	}
}

func TestRESTStatusesContributorTable(t *testing.T) {
	h := newSiteRouter(t, "contributor")
	rec := siteGet(h, siteStatusPath+"?context=edit", true)
	got := siteObject(t, rec, http.StatusOK)
	if keys := siteKeyOrder(t, rec.Body.Bytes()); !reflect.DeepEqual(keys, []string{"publish", "future", "draft", "pending", "private", "trash"}) {
		t.Fatalf("keys = %v", keys)
	}
	// name, public, private, protected, queryable, show_in_list, date_floating
	want := map[string][7]any{
		"publish": {"Published", true, false, false, true, true, false},
		"future":  {"Scheduled", false, false, true, false, true, false},
		"draft":   {"Draft", false, false, true, false, true, true},
		"pending": {"Pending", false, false, true, false, true, true},
		"private": {"Private", false, true, false, false, true, false},
		"trash":   {"Trash", false, false, false, false, false, false},
	}
	for slug, w := range want {
		e := got[slug].(map[string]any)
		have := [7]any{e["name"], e["public"], e["private"], e["protected"], e["queryable"], e["show_in_list"], e["date_floating"]}
		if have != w {
			t.Errorf("%s = %v, want %v", slug, have, w)
		}
		keys := siteKeys(e)
		sort.Strings(keys)
		if wantKeys := []string{"_links", "date_floating", "name", "private", "protected", "public", "queryable", "show_in_list", "slug"}; !reflect.DeepEqual(keys, wantKeys) {
			t.Errorf("%s edit keys = %v", slug, keys)
		}
	}
}

func TestRESTStatusesEditDenied(t *testing.T) {
	if c := siteErrCode(t, siteGet(newSiteRouter(t, ""), siteStatusPath+"?context=edit", false), http.StatusUnauthorized); c != "rest_cannot_view" {
		t.Errorf("anonymous code = %q", c)
	}
	if c := siteErrCode(t, siteGet(newSiteRouter(t, "subscriber"), siteStatusPath+"?context=edit", true), http.StatusForbidden); c != "rest_cannot_view" {
		t.Errorf("subscriber code = %q", c)
	}
	rec := siteGet(newSiteRouter(t, "subscriber"), siteStatusPath, true)
	siteObject(t, rec, http.StatusOK)
	if keys := siteKeyOrder(t, rec.Body.Bytes()); !reflect.DeepEqual(keys, []string{"publish"}) {
		t.Errorf("subscriber keys = %v, want [publish]", keys)
	}
	if c := siteErrCode(t, siteGet(newSiteRouter(t, ""), siteStatusPath+"?context=bogus", false), http.StatusBadRequest); c != "rest_invalid_param" {
		t.Errorf("bogus code = %q", c)
	}
}

func TestRESTStatusSingle(t *testing.T) {
	anon := newSiteRouter(t, "")
	if c := siteErrCode(t, siteGet(anon, siteStatusPath+"/draft", false), http.StatusUnauthorized); c != "rest_cannot_read_status" {
		t.Errorf("anonymous draft code = %q", c)
	}
	if c := siteErrCode(t, siteGet(newSiteRouter(t, "subscriber"), siteStatusPath+"/draft", true), http.StatusForbidden); c != "rest_cannot_read_status" {
		t.Errorf("subscriber draft code = %q", c)
	}
	pub := siteObject(t, siteGet(anon, siteStatusPath+"/publish", false), http.StatusOK)
	href := func(m map[string]any) any {
		return m["_links"].(map[string]any)["archives"].([]any)[0].(map[string]any)["href"]
	}
	if href(pub) != "http://example.test/wp-json/wp/v2/posts" {
		t.Errorf("publish archives = %v", href(pub))
	}
	draft := siteObject(t, siteGet(newSiteRouter(t, "contributor"), siteStatusPath+"/draft", true), http.StatusOK)
	if href(draft) != "http://example.test/wp-json/wp/v2/posts?status=draft" || draft["slug"] != "draft" {
		t.Errorf("draft = %v", draft)
	}
	for _, slug := range []string{"auto-draft", "inherit", "nope"} {
		if c := siteErrCode(t, siteGet(anon, siteStatusPath+"/"+slug, false), http.StatusNotFound); c != "rest_status_invalid" {
			t.Errorf("%s code = %q", slug, c)
		}
	}
}

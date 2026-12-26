package content

import (
	"context"
	"testing"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/routing"
)

func newPathMapper(t *testing.T, structure string, f *pathFixture) *RESTMapper {
	t.Helper()
	st, err := routing.Parse(structure, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return NewRESTMapper(&fakeRESTPostTerms{}, &fakeRESTPostMeta{}, nil, "wp_").
		WithPermalinks(st).WithPostPaths(f.enr)
}

func TestRESTLinkUsesEnricher(t *testing.T) {
	f := newPathFixture(map[int64][]int64{1: {2}}, catTerm(1, 0, "news"), catTerm(2, 1, "local"))
	p := domain.Post{ID: 1, Type: "post", Slug: "hello", Author: 7, Date: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)}
	for structure, want := range map[string]string{
		"/%category%/%postname%/":          "/news/local/hello/",
		"/%author%/%postname%/":            "/rob-w/hello/",
		"/%author%/%category%/%postname%/": "/rob-w/news/local/hello/",
		"/%year%/%postname%/":              "/2024/hello/",
	} {
		if got := newPathMapper(t, structure, f).postLink(context.Background(), p); got != want {
			t.Errorf("%s: link = %q, want %q", structure, got, want)
		}
	}
}

func TestRESTLinkDegradesOnEnricherError(t *testing.T) {
	f := newPathFixture(map[int64][]int64{1: {1}}, catTerm(1, 0, "news"))
	f.users.err = context.DeadlineExceeded
	p := domain.Post{ID: 1, Type: "post", Slug: "hello", Author: 7}
	got := newPathMapper(t, "/%author%/%category%/%postname%/", f).postLink(context.Background(), p)
	if got != "/hello/" {
		t.Errorf("link = %q, want /hello/ (every enriched segment omitted, no failure)", got)
	}
}

func TestRESTLinkPagesIgnoreWideStructure(t *testing.T) {
	f := newPathFixture(map[int64][]int64{1: {1}}, catTerm(1, 0, "news"))
	p := domain.Post{ID: 1, Type: "page", Slug: "about"}
	got := newPathMapper(t, "/%category%/%postname%/", f).postLink(context.Background(), p)
	if got != "/about/" && got != "/about" {
		t.Errorf("page link = %q", got)
	}
	if f.terms.calls != 0 {
		t.Error("a page cost a category lookup")
	}
}

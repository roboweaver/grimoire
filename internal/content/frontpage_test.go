package content

import (
	"context"
	"testing"
)

func TestOptionServiceFrontPage(t *testing.T) {
	cases := []struct {
		name string
		opts map[string]string
		want FrontPageSetting
	}{
		{"absent", map[string]string{}, FrontPageSetting{}},
		{"posts", map[string]string{OptionShowOnFront: "posts", OptionPageOnFront: "7"}, FrontPageSetting{FrontID: 7}},
		{"page with ids", map[string]string{OptionShowOnFront: "page", OptionPageOnFront: "7", OptionPageForPosts: "9"},
			FrontPageSetting{Static: true, FrontID: 7, PostsPageID: 9}},
		{"page without ids", map[string]string{OptionShowOnFront: "page"}, FrontPageSetting{Static: true}},
		{"non numeric", map[string]string{OptionShowOnFront: "page", OptionPageOnFront: "abc", OptionPageForPosts: "1x"}, FrontPageSetting{Static: true}},
		{"negative and zero", map[string]string{OptionShowOnFront: "page", OptionPageOnFront: "-3", OptionPageForPosts: "0"}, FrontPageSetting{Static: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewOptionService(&fakeOptionRepo{values: tc.opts}).FrontPage(context.Background())
			if got != tc.want {
				t.Fatalf("FrontPage = %+v, want %+v", got, tc.want)
			}
		})
	}
}

package content

import (
	"context"
	"testing"
)

func TestRESTMapperBlanksProtected(t *testing.T) {
	mapper, _, _, _ := newTestMapper()
	cm, reg, _, _ := restCustomFixture(t)

	protected := samplePost()
	protected.Password = "secret"
	protected.Content = "<p>body text</p>"
	protected.Excerpt = "manual excerpt"

	type view struct {
		content, excerpt string
		protected        bool
	}
	read := func(ctx context.Context, p func(context.Context) (restItemCommon, error)) view {
		t.Helper()
		c, err := p(ctx)
		if err != nil {
			t.Fatalf("map: %v", err)
		}
		return view{c.Content.Rendered, c.Excerpt.Rendered, c.Content.Protected}
	}
	post := func(ctx context.Context) (restItemCommon, error) {
		r, err := mapper.Post(ctx, protected)
		return r.restItemCommon, err
	}
	page := func(ctx context.Context) (restItemCommon, error) {
		r, err := mapper.Page(ctx, protected)
		return r.restItemCommon, err
	}
	custom := func(ctx context.Context) (restItemCommon, error) {
		row := restCustomRow("book", "dune", 7)
		row.Password, row.Content, row.Excerpt = "secret", "<p>body text</p>", "manual excerpt"
		r, err := cm.CustomPost(ctx, row, restCustomPT(t, reg, "book"), []string{"dune"})
		return r.restItemCommon, err
	}
	for name, fn := range map[string]func(context.Context) (restItemCommon, error){"post": post, "page": page, "custom": custom} {
		t.Run(name, func(t *testing.T) {
			got := read(context.Background(), fn)
			if got.content != "" || got.excerpt != "" || !got.protected {
				t.Errorf("plain context = %+v, want blank body and excerpt, protected true", got)
			}
			got = read(RevealProtected(context.Background()), fn)
			if got.content == "" || got.excerpt == "" || !got.protected {
				t.Errorf("revealed context = %+v, want body and excerpt kept, protected true", got)
			}
		})
	}

	t.Run("unprotected unchanged", func(t *testing.T) {
		p := samplePost()
		p.Content = "<p>body text</p>"
		a, err := mapper.Post(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		b, err := mapper.Post(RevealProtected(context.Background()), p)
		if err != nil {
			t.Fatal(err)
		}
		if a.Content.Rendered == "" || a.Content != b.Content || a.Excerpt != b.Excerpt {
			t.Errorf("unprotected row changed: %+v vs %+v", a.Content, b.Content)
		}
	})
}

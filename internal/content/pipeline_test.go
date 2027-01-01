package content

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/roboweaver/grimoire/pkg/extensions"
)

// The extensions registry is process-wide and has no unregister, so every
// filter these tests register acts only on a context carrying its own marker
// key and is a no-op for every other test in the package.
type pipelineTestKey string

func marked(ctx context.Context, k pipelineTestKey) bool {
	v, _ := ctx.Value(k).(bool)
	return v
}

func mark(ctx context.Context, k pipelineTestKey) context.Context {
	return context.WithValue(ctx, k, true)
}

func appendStage(name string, prio int, suffix string) ContentStage {
	return ContentStage{Name: name, Priority: prio, Run: func(_ context.Context, s string) string { return s + suffix }}
}

func TestPipelineDefaultStripsBlockComments(t *testing.T) {
	in := `<!-- wp:paragraph --><p>x</p><!-- /wp:paragraph -->`
	if got := NewContentPipeline().Render(context.Background(), in); got != `<p>x</p>` {
		t.Fatalf("Render = %q, want <p>x</p>", got)
	}
}

func TestPipelineStageOrder(t *testing.T) {
	p := NewContentPipeline().
		With(appendStage("c", 12, "c")).
		With(appendStage("a", 10, "a")).
		With(appendStage("b", 11, "b"))
	if got := p.Render(context.Background(), ""); got != "abc" {
		t.Fatalf("priority order = %q, want abc", got)
	}
	q := NewContentPipeline().
		With(appendStage("1", 11, "1")).
		With(appendStage("2", 11, "2")).
		With(appendStage("3", 11, "3"))
	if got := q.Render(context.Background(), ""); got != "123" {
		t.Fatalf("equal priorities = %q, want registration order 123", got)
	}
}

func TestPipelineWithCopies(t *testing.T) {
	base := NewContentPipeline()
	derived := base.With(appendStage("x", 11, "X"))
	if got := base.Render(context.Background(), "a"); got != "a" {
		t.Fatalf("base changed by With: %q", got)
	}
	if got := derived.Render(context.Background(), "a"); got != "aX" {
		t.Fatalf("derived = %q, want aX", got)
	}
	// Two pipelines from one base must not share a stage slice.
	d1 := base.With(appendStage("1", 11, "1"))
	d2 := base.With(appendStage("2", 11, "2"))
	if d1.Render(context.Background(), "") != "1" || d2.Render(context.Background(), "") != "2" {
		t.Fatal("pipelines built from one base share state")
	}
}

func TestPipelineNilReceiver(t *testing.T) {
	var p *ContentPipeline
	in := `<!-- wp:a --><p>y</p><!-- /wp:a -->`
	if got, want := p.Render(context.Background(), in), NewContentPipeline().Render(context.Background(), in); got != want {
		t.Fatalf("nil Render = %q, want %q", got, want)
	}
}

var hookOnce, errOnce, panicOnce sync.Once

func TestPipelineFilterHook(t *testing.T) {
	const k pipelineTestKey = "hook"
	// The registry is process-global: register once so -count=N does not stack filters.
	hookOnce.Do(func() {
		extensions.RegisterFilter(HookTheContent, func(ctx context.Context, s string) (string, error) {
			if !marked(ctx, k) {
				return s, nil
			}
			return s + "|filter", nil
		})
	})
	p := NewContentPipeline().With(appendStage("s", 11, "|stage"))
	got := p.Render(mark(context.Background(), k), `<!-- wp:a -->t<!-- /wp:a -->`)
	if got != "t|stage|filter" {
		t.Fatalf("Render = %q, want t|stage|filter (filter last, sees staged output)", got)
	}
}

func TestPipelineFilterError(t *testing.T) {
	const k pipelineTestKey = "err"
	errOnce.Do(func() {
		extensions.RegisterFilter(HookTheContent, func(ctx context.Context, s string) (string, error) {
			if !marked(ctx, k) {
				return s, nil
			}
			return "", errors.New("boom")
		})
	})
	if got := NewContentPipeline().Render(mark(context.Background(), k), "text"); got != "text" {
		t.Fatalf("Render = %q, want pre-error text", got)
	}
}

func TestPipelineFilterPanic(t *testing.T) {
	const k pipelineTestKey = "panic"
	panicOnce.Do(func() {
		extensions.RegisterFilter(HookTheContent, func(ctx context.Context, s string) (string, error) {
			if marked(ctx, k) {
				panic("kaboom")
			}
			return s, nil
		})
	})
	if got := NewContentPipeline().Render(mark(context.Background(), k), "text"); got != "text" {
		t.Fatalf("Render = %q, want pre-panic text", got)
	}
}

func TestFeedContext(t *testing.T) {
	ctx := context.Background()
	if IsFeed(ctx) {
		t.Fatal("plain context reports IsFeed")
	}
	fc := FeedContext(ctx)
	if !IsFeed(fc) {
		t.Fatal("FeedContext not reported by IsFeed")
	}
	if protectedRevealed(fc) {
		t.Fatal("FeedContext revealed protected content")
	}
	rc := RevealProtected(ctx)
	if IsFeed(rc) || !protectedRevealed(rc) {
		t.Fatal("RevealProtected context affected by feed flag")
	}
	if !IsFeed(RevealProtected(fc)) || !protectedRevealed(RevealProtected(fc)) {
		t.Fatal("flags do not compose")
	}
}

func TestStageConstants(t *testing.T) {
	if StagePriorityBlocks != 10 || StagePriorityShortcodes != 11 || StagePriorityImages != 12 {
		t.Fatalf("priorities = %d %d %d", StagePriorityBlocks, StagePriorityShortcodes, StagePriorityImages)
	}
	if HookTheContent != "content.the_content" {
		t.Fatalf("HookTheContent = %q", HookTheContent)
	}
}

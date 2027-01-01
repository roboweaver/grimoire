package content

import (
	"context"
	"log/slog"
	"sort"

	"github.com/roboweaver/grimoire/pkg/extensions"
)

// Stage priorities follow WordPress's the_content filter priorities
// (do_shortcode 11, wp_filter_content_tags 12).
const (
	StagePriorityBlocks     = 10 // strip Gutenberg block comments
	StagePriorityShortcodes = 11 // M29
	StagePriorityImages     = 12 // REST-only today
)

// HookTheContent is the extension filter Render applies after every stage.
const HookTheContent = "content.the_content"

// ContentStage is one step of the_content. Lower Priority runs first. Run must
// be safe for concurrent use.
type ContentStage struct {
	Name     string
	Priority int
	Run      func(ctx context.Context, s string) string
}

// ContentPipeline turns stored post_content into output HTML. It is immutable
// once built: With returns a copy.
type ContentPipeline struct{ stages []ContentStage }

// NewContentPipeline returns the default pipeline: block-comment stripping only.
func NewContentPipeline() *ContentPipeline {
	return &ContentPipeline{stages: []ContentStage{{
		Name:     "blocks",
		Priority: StagePriorityBlocks,
		Run:      func(_ context.Context, s string) string { return StripBlockComments(s) },
	}}}
}

// With returns a copy of p with st added. Stages are ordered by Priority;
// equal priorities keep registration order. A nil p is the default pipeline.
func (p *ContentPipeline) With(st ContentStage) *ContentPipeline {
	if p == nil {
		p = NewContentPipeline()
	}
	stages := make([]ContentStage, len(p.stages), len(p.stages)+1)
	copy(stages, p.stages)
	stages = append(stages, st)
	sort.SliceStable(stages, func(i, j int) bool { return stages[i].Priority < stages[j].Priority })
	return &ContentPipeline{stages: stages}
}

// Render runs s through every stage and then the content.the_content filter.
// It never fails: a filter error or panic is logged (hook name only, never the
// content) and the value from before the failing filter is returned. A nil p
// behaves as NewContentPipeline().
func (p *ContentPipeline) Render(ctx context.Context, s string) string {
	if p == nil {
		p = NewContentPipeline()
	}
	for _, st := range p.stages {
		s = st.Run(ctx, s)
	}
	out, err := extensions.ApplyFilters(ctx, HookTheContent, s)
	if err != nil {
		slog.Warn("content: the_content filter failed", "hook", HookTheContent, "err", err)
	}
	return out
}

type feedContextKey struct{}

// FeedContext marks ctx as rendering for a feed, so shortcodes can emit markup
// that is safe for a feed reader.
func FeedContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, feedContextKey{}, true)
}

// IsFeed reports whether ctx was marked by FeedContext.
func IsFeed(ctx context.Context) bool {
	v, _ := ctx.Value(feedContextKey{}).(bool)
	return v
}

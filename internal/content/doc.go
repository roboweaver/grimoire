// Package content holds the application services (Post, Term/Taxonomy, Option)
// that orchestrate domain repositories to satisfy web requests.
//
// ContentPipeline (pipeline.go) is the one definition of how stored
// post_content becomes output HTML. M29 adds the shortcode expander as a stage
// at StagePriorityShortcodes (11), between block stripping and the REST image
// rewrite.
package content

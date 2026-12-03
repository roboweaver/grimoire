package wprepo

import (
	"context"
	"regexp"
	"strings"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/uptrace/bun"
)

// searchEscaper prefixes the LIKE metacharacters and the escape character
// itself with "!". "!" is the escape character (ESCAPE '!') because a
// backslash needs different quoting in MySQL string literals than in SQLite
// and PostgreSQL, while ESCAPE '!' is the same SQL text on all three.
var searchEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// searchPattern is the lower-cased, escaped, %-wrapped LIKE pattern for text.
func searchPattern(text string) string {
	return "%" + searchEscaper.Replace(strings.ToLower(text)) + "%"
}

var searchColumns = []string{"post_title", "post_excerpt", "post_content"}

// searchClause matches (or, for exclude, rejects) one pattern across the
// title, excerpt and content columns.
func searchClause(exclude bool) (string, int) {
	op, join := " LIKE ? ESCAPE '!'", " OR "
	if exclude {
		op, join = " NOT LIKE ? ESCAPE '!'", " AND "
	}
	parts := make([]string, len(searchColumns))
	for i, c := range searchColumns {
		parts[i] = "LOWER(" + c + ")" + op
	}
	return "(" + strings.Join(parts, join) + ")", len(parts)
}

// applySearchFilter adds the WHERE clauses of f to a posts query.
func applySearchFilter(q *bun.SelectQuery, f domain.PostSearchFilter) *bun.SelectQuery {
	q = q.Where("post_type IN (?)", bun.In(f.Types)).Where("post_status = 'publish'")
	if f.ExcludeProtected {
		q = q.Where("post_password = ''")
	}
	if len(f.Include) > 0 {
		q = q.Where("? IN (?)", bun.Ident("ID"), bun.In(f.Include))
	}
	if len(f.Exclude) > 0 {
		q = q.Where("? NOT IN (?)", bun.Ident("ID"), bun.In(f.Exclude))
	}
	for _, t := range f.Terms {
		clause, n := searchClause(t.Exclude)
		args := make([]any, n)
		for i := range args {
			args[i] = searchPattern(t.Text)
		}
		q = q.Where(clause, args...)
	}
	return q
}

var searchExclusionAtWordStart = regexp.MustCompile(`(^|\s)-`)

// searchRelevance builds the ORDER BY relevance expression of
// WP_Query::parse_search_order, with bound parameters, or "" when relevance
// ordering does not apply.
func searchRelevance(f domain.PostSearchFilter) (string, []any) {
	if f.Sentence == "" {
		return "", nil
	}
	var positive []string
	for _, t := range f.Terms {
		if !t.Exclude {
			positive = append(positive, t.Text)
		}
	}
	if len(positive) == 0 {
		return "", nil
	}
	const title = "LOWER(post_title) LIKE ? ESCAPE '!'"
	if f.QueryTermCount <= 1 {
		return "CASE WHEN " + title + " THEN 0 ELSE 1 END", []any{searchPattern(positive[0])}
	}
	sentence := !searchExclusionAtWordStart.MatchString(f.Sentence)
	var (
		sb   strings.Builder
		args []any
	)
	sb.WriteString("CASE ")
	if sentence {
		sb.WriteString("WHEN " + title + " THEN 1 ")
		args = append(args, searchPattern(f.Sentence))
	}
	if len(positive) < 7 {
		conds := make([]string, len(positive))
		wordArgs := make([]any, len(positive))
		for i, w := range positive {
			conds[i] = title
			wordArgs[i] = searchPattern(w)
		}
		sb.WriteString("WHEN " + strings.Join(conds, " AND ") + " THEN 2 ")
		args = append(args, wordArgs...)
		if len(positive) > 1 {
			sb.WriteString("WHEN " + strings.Join(conds, " OR ") + " THEN 3 ")
			args = append(args, wordArgs...)
		}
	}
	if sentence {
		sb.WriteString("WHEN LOWER(post_excerpt) LIKE ? ESCAPE '!' THEN 4 ")
		sb.WriteString("WHEN LOWER(post_content) LIKE ? ESCAPE '!' THEN 5 ")
		args = append(args, searchPattern(f.Sentence), searchPattern(f.Sentence))
	}
	sb.WriteString("ELSE 6 END")
	return sb.String(), args
}

// SearchPublished returns published rows matching f: every positive term must
// match the title, excerpt or content (case-insensitive, literal), no excluded
// term may, ordered by relevance (when f.Sentence is set), then post_date DESC,
// ID DESC. Pure SELECT.
func (r *PostRepo) SearchPublished(ctx context.Context, f domain.PostSearchFilter) ([]domain.Post, error) {
	if len(f.Types) == 0 {
		return []domain.Post{}, nil
	}
	var rows []postRow
	q := r.db.NewSelect().
		TableExpr("?", bun.Ident(r.prefix+"posts")).
		Column(postColumns...)
	q = applySearchFilter(q, f)
	if expr, args := searchRelevance(f); expr != "" {
		q = q.OrderExpr(expr, args...)
	}
	q = q.OrderExpr("post_date DESC, ? DESC", bun.Ident("ID"))
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	if err := q.Scan(ctx, &rows); err != nil {
		return nil, err
	}
	return toDomainPosts(rows), nil
}

// CountSearchPublished counts the rows SearchPublished would return with no
// Limit or Offset. Pure COUNT(*).
func (r *PostRepo) CountSearchPublished(ctx context.Context, f domain.PostSearchFilter) (int, error) {
	if len(f.Types) == 0 {
		return 0, nil
	}
	q := r.db.NewSelect().TableExpr("?", bun.Ident(r.prefix+"posts"))
	return applySearchFilter(q, f).Count(ctx)
}

var _ domain.PostSearcher = (*PostRepo)(nil)

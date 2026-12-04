package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/roboweaver/grimoire/internal/domain"
	"github.com/roboweaver/grimoire/internal/sanitize"
	"github.com/roboweaver/grimoire/pkg/extensions"
)

const (
	commentStatusHold  = "0"
	commentStatusOK    = "1"
	commentStatusSpam  = "spam"
	commentStatusTrash = "trash"

	spamVerdictApprove = "approve"
	spamVerdictHold    = "hold"
	spamVerdictSpam    = "spam"

	wpTrashMetaStatus = "_wp_trash_meta_status"
	wpTrashMetaTime   = "_wp_trash_meta_time"

	// HookCommentSubmitted fires (as a DoAction) after CommentService.Create
	// persists a new comment, regardless of the resulting moderation status
	// (Req 11.2).
	HookCommentSubmitted = "comment.submitted"
)

// CommentSubmittedPayload is the "comment.submitted" action payload: the
// persisted comment (with its assigned ID and resolved Status) and the post
// it was submitted against.
type CommentSubmittedPayload struct {
	Comment domain.Comment
	Post    domain.Post
}

var ErrCommentsClosed = errors.New("content: comments closed")

// ErrCommentEmpty is returned by CommentService.Create when the Policy's output
// for the comment content is empty although the submitted value was not -- a body
// consisting entirely of markup tier A strips. The Policy does not reject content
// (Req 4.4); Requirement 4.8's required-field check is evaluated here against the
// sanitized value, so such a submission is handled exactly as an empty submission.
var ErrCommentEmpty = errors.New("content: comment content empty after sanitization")

type commentPostReader interface {
	ByID(ctx context.Context, id int64) (domain.Post, error)
}

type CommentService struct {
	repo   domain.CommentRepository
	writer domain.CommentWriter
	editor domain.CommentEditor
	meta   domain.CommentMetaRepository
	posts  commentPostReader
	spam   domain.CommentSpamFilter
	policy *sanitize.Policy
	now    func() time.Time
}

func NewCommentService(repo domain.CommentRepository, writer domain.CommentWriter, meta domain.CommentMetaRepository, posts commentPostReader, spam domain.CommentSpamFilter, policy *sanitize.Policy) *CommentService {
	// Fail closed on a nil policy: an unwired service sanitizes rather than
	// nil-panicking in Create, matching PostWriteService and web.Server, both of
	// which default to sanitize.New() rather than trusting the caller to pass one
	// (Req 1.8). Production always injects the shared process-wide instance from
	// main.go; this default is defense-in-depth for a construction mistake.
	if policy == nil {
		policy = sanitize.New()
	}
	return &CommentService{repo: repo, writer: writer, meta: meta, posts: posts, spam: spam, policy: policy, now: time.Now}
}

func (s *CommentService) List(ctx context.Context, filter domain.CommentFilter) ([]domain.Comment, int, error) {
	items, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.repo.Count(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ByID returns a single comment by primary key, regardless of status. It is
// an additive read over the existing domain.CommentRepository.ByID port
// (Req 3.4) exposed for the REST single-comment endpoint, which applies its
// own capability-gated status-visibility check on the result.
func (s *CommentService) ByID(ctx context.Context, id int64) (domain.Comment, error) {
	return s.repo.ByID(ctx, id)
}

func (s *CommentService) Create(ctx context.Context, actor sanitize.Writer, c domain.Comment) (domain.Comment, domain.Post, error) {
	post, err := s.posts.ByID(ctx, c.PostID)
	if err != nil {
		return domain.Comment{}, domain.Post{}, err
	}
	if post.Status != "publish" {
		return domain.Comment{}, domain.Post{}, domain.ErrNotFound
	}
	if strings.EqualFold(post.CommentStatus, "closed") {
		return domain.Comment{}, domain.Post{}, ErrCommentsClosed
	}
	// Req 4.1: sanitize before the spam evaluation and before persistence, so
	// the spam filter scores the text that will actually be stored and the
	// "comment.submitted" payload carries the stored value. This mirrors
	// WordPress's order (pre_comment_content runs ahead of wp_allow_comment).
	clean, err := s.policy.Sanitize(sanitize.CommentContent, actor, c.Content)
	if err != nil {
		return domain.Comment{}, domain.Post{}, err
	}
	if clean == "" {
		return domain.Comment{}, domain.Post{}, ErrCommentEmpty
	}
	c.Content = clean
	// Req 2.2: every anonymous comment defaults to held-for-moderation; only
	// an explicit spam-filter "approve" verdict publishes immediately.
	status := commentStatusHold
	if s.spam != nil {
		verdict, err := s.spam.Evaluate(ctx, c, post)
		if err != nil {
			return domain.Comment{}, domain.Post{}, err
		}
		switch verdict {
		case spamVerdictApprove:
			status = commentStatusOK
		case spamVerdictHold, "":
			status = commentStatusHold
		case spamVerdictSpam:
			status = commentStatusSpam
		default:
			status = commentStatusHold
		}
	}
	c.Status = status
	now := s.now()
	c.Date = now
	c.DateGMT = now.UTC()
	id, err := s.writer.Create(ctx, c)
	if err != nil {
		return domain.Comment{}, domain.Post{}, err
	}
	c.ID = id
	// Req 11.2: fire "comment.submitted" after successful persistence,
	// regardless of the resulting moderation status (including "spam") —
	// extensions decide for themselves whether/how to react to each status,
	// this hook only reports that persistence succeeded.
	extensions.DoAction(ctx, HookCommentSubmitted, &CommentSubmittedPayload{Comment: c, Post: post})
	return c, post, nil
}

func (s *CommentService) Approve(ctx context.Context, id int64) error {
	return s.setStatus(ctx, id, commentStatusOK)
}
func (s *CommentService) Unapprove(ctx context.Context, id int64) error {
	return s.setStatus(ctx, id, commentStatusHold)
}
func (s *CommentService) MarkSpam(ctx context.Context, id int64) error {
	return s.setStatus(ctx, id, commentStatusSpam)
}
func (s *CommentService) NotSpam(ctx context.Context, id int64) error {
	return s.setStatus(ctx, id, commentStatusHold)
}

func (s *CommentService) Trash(ctx context.Context, id int64) error {
	comment, err := s.repo.ByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.meta.Set(ctx, id, wpTrashMetaStatus, comment.Status); err != nil {
		return err
	}
	if err := s.meta.Set(ctx, id, wpTrashMetaTime, fmt.Sprintf("%d", s.now().Unix())); err != nil {
		return err
	}
	return s.writer.UpdateStatus(ctx, id, commentStatusTrash)
}

func (s *CommentService) Untrash(ctx context.Context, id int64) error {
	if _, err := s.repo.ByID(ctx, id); err != nil {
		return err
	}
	status, err := s.meta.Get(ctx, id, wpTrashMetaStatus)
	if errors.Is(err, domain.ErrNotFound) || status == "" {
		status = commentStatusHold
	} else if err != nil {
		return err
	}
	if err := s.writer.UpdateStatus(ctx, id, status); err != nil {
		return err
	}
	if err := s.meta.Delete(ctx, id, wpTrashMetaStatus); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if err := s.meta.Delete(ctx, id, wpTrashMetaTime); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

func (s *CommentService) setStatus(ctx context.Context, id int64, status string) error {
	if _, err := s.repo.ByID(ctx, id); err != nil {
		return err
	}
	return s.writer.UpdateStatus(ctx, id, status)
}

// Errors returned by CommentService.Update and Delete.
var (
	// ErrCommentEditorUnavailable is returned when the service has no edit port.
	ErrCommentEditorUnavailable = errors.New("content: comment editor unavailable")
	// ErrCommentParentInvalid is returned for a parent that is missing, on
	// another post, the comment itself, or one of its descendants.
	ErrCommentParentInvalid = errors.New("content: invalid comment parent")
	// ErrCommentPostInvalid is returned when the target post does not exist.
	ErrCommentPostInvalid = errors.New("content: invalid comment post")
)

// Column byte limits, as wp_get_comment_fields_max_lengths returns them.
const (
	commentMaxAuthor  = 245
	commentMaxEmail   = 100
	commentMaxURL     = 200
	commentMaxContent = 65525

	// commentParentWalkMax bounds the ancestor walk of the cycle check.
	commentParentWalkMax = 1000
)

// CommentLengthError reports a field over its column limit. Code is one of the
// four WordPress REST error codes for the case.
type CommentLengthError struct{ Code string }

func (e *CommentLengthError) Error() string {
	return "content: comment field exceeds maximum length (" + e.Code + ")"
}

// CommentPatch is a partial comment update. A nil field is left unchanged.
type CommentPatch struct {
	PostID      *int64
	Parent      *int64
	UserID      *int64 // the caller fills Author, AuthorEmail and AuthorURL from the user row
	Author      *string
	AuthorEmail *string
	AuthorURL   *string
	AuthorIP    *string
	Agent       *string
	Content     *string
	Date        *time.Time // sets Date and DateGMT (UTC)
}

// WithEditor attaches the edit port. Update and Delete return
// ErrCommentEditorUnavailable without it.
func (s *CommentService) WithEditor(e domain.CommentEditor) *CommentService {
	s.editor = e
	return s
}

// HasEditor reports whether the edit port is attached.
func (s *CommentService) HasEditor() bool { return s != nil && s.editor != nil }

// Update validates and applies patch to comment id and returns the stored row.
// Nothing is written until every check has passed. The status is never touched;
// use SetStatus.
func (s *CommentService) Update(ctx context.Context, actor sanitize.Writer, id int64, patch CommentPatch) (domain.Comment, error) {
	if s.editor == nil {
		return domain.Comment{}, ErrCommentEditorUnavailable
	}
	c, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.Comment{}, err
	}
	stored := c
	if patch.PostID != nil {
		c.PostID = *patch.PostID
		if c.PostID != stored.PostID {
			if _, err := s.posts.ByID(ctx, c.PostID); err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					return domain.Comment{}, ErrCommentPostInvalid
				}
				return domain.Comment{}, err
			}
		}
	}
	if patch.Parent != nil {
		c.Parent = *patch.Parent
		if c.Parent > 0 && c.Parent != stored.Parent {
			if err := s.checkParent(ctx, c); err != nil {
				return domain.Comment{}, err
			}
		}
	}
	if patch.UserID != nil {
		c.UserID = *patch.UserID
	}
	if patch.Author != nil {
		c.Author = *patch.Author
	}
	if patch.AuthorEmail != nil {
		c.AuthorEmail = *patch.AuthorEmail
	}
	if patch.AuthorURL != nil {
		c.AuthorURL = *patch.AuthorURL
	}
	if patch.AuthorIP != nil {
		c.AuthorIP = *patch.AuthorIP
	}
	if patch.Agent != nil {
		c.Agent = *patch.Agent
	}
	if patch.Date != nil {
		c.Date = *patch.Date
		c.DateGMT = patch.Date.UTC()
	}
	if patch.Content != nil {
		clean, err := s.policy.Sanitize(sanitize.CommentContent, actor, strings.TrimSpace(*patch.Content))
		if err != nil {
			return domain.Comment{}, err
		}
		if clean == "" {
			return domain.Comment{}, ErrCommentEmpty
		}
		c.Content = clean
	}
	if patch.Author != nil && len(c.Author) > commentMaxAuthor {
		return domain.Comment{}, &CommentLengthError{Code: "comment_author_column_length"}
	}
	if patch.AuthorEmail != nil && len(c.AuthorEmail) > commentMaxEmail {
		return domain.Comment{}, &CommentLengthError{Code: "comment_author_email_column_length"}
	}
	if patch.AuthorURL != nil && len(c.AuthorURL) > commentMaxURL {
		return domain.Comment{}, &CommentLengthError{Code: "comment_author_url_column_length"}
	}
	if patch.Content != nil && len(c.Content) > commentMaxContent {
		return domain.Comment{}, &CommentLengthError{Code: "comment_content_column_length"}
	}
	if err := s.editor.Update(ctx, c); err != nil {
		return domain.Comment{}, err
	}
	return s.repo.ByID(ctx, id)
}

// checkParent verifies c.Parent exists, is on c's post, is not c, and does not
// have c on its ancestor chain.
func (s *CommentService) checkParent(ctx context.Context, c domain.Comment) error {
	parent, err := s.repo.ByID(ctx, c.Parent)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return ErrCommentParentInvalid
		}
		return err
	}
	if parent.ID == c.ID || parent.PostID != c.PostID {
		return ErrCommentParentInvalid
	}
	for hops, cur := 0, parent; cur.Parent != 0; hops++ {
		if hops >= commentParentWalkMax || cur.Parent == c.ID {
			return ErrCommentParentInvalid
		}
		cur, err = s.repo.ByID(ctx, cur.Parent)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil // a broken chain above the parent cannot reach c
			}
			return err
		}
	}
	return nil
}

// Delete removes comment id permanently and returns the row as it was.
func (s *CommentService) Delete(ctx context.Context, id int64) (domain.Comment, error) {
	if s.editor == nil {
		return domain.Comment{}, ErrCommentEditorUnavailable
	}
	c, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.Comment{}, err
	}
	if err := s.editor.Delete(ctx, id); err != nil {
		return domain.Comment{}, err
	}
	return c, nil
}

// SetStatus applies a REST status value with WordPress's handle_status_param
// semantics. changed is false for a value that equals the current status, or
// is unrecognized; neither is an error. "unspam" and "untrash" always run.
func (s *CommentService) SetStatus(ctx context.Context, id int64, status string) (changed bool, err error) {
	c, err := s.repo.ByID(ctx, id)
	if err != nil {
		return false, err
	}
	var (
		target string
		apply  func(context.Context, int64) error
	)
	switch status {
	case "approved", "approve", "1":
		target, apply = commentStatusOK, s.Approve
	case "hold", "0":
		target, apply = commentStatusHold, s.Unapprove
	case "spam":
		target, apply = commentStatusSpam, s.MarkSpam
	case "trash":
		target, apply = commentStatusTrash, s.Trash
	case "unspam":
		err = s.NotSpam(ctx, id)
		return err == nil, err
	case "untrash":
		err = s.Untrash(ctx, id)
		return err == nil, err
	default:
		return false, nil
	}
	if c.Status == target {
		return false, nil
	}
	if err := apply(ctx, id); err != nil {
		return false, err
	}
	return true, nil
}

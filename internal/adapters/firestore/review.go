package firestore

import (
	"context"
	"fmt"
	"slices"

	fs "cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// Collections of the review schema (M2-28). Threads and suggestions are one
// document each; a thread's comments and a suggestion's revisions are
// documents of their own, so a comment or revision is read, written, and
// checked for a duplicate id without loading its thread. Every document
// carries body, and no document holds an account id (author pseudonym and
// author key only).
//
//	review_threads/<id>       body Thread; id, version_key, ccount (comments so far)
//	review_comments/<id>      body Comment; thread_id, seq (1 for the root comment)
//	review_suggestions/<id>   body Suggestion at its latest revision; id, version_key
//	review_revisions/<id|n>   body SuggestionRevision; suggestion_id, revision
const (
	colThreads     = "review_threads"
	colComments    = "review_comments"
	colSuggestions = "review_suggestions"
	colRevisions   = "review_revisions"

	// reviewFirstRevision is the number of a suggestion's first revision.
	reviewFirstRevision = 1
	// fieldVersionKey names the stored field that holds the anchored version of a thread or suggestion.
	fieldVersionKey = "version_key"
	// allPage is the size of one read when a method returns every document.
	allPage = 500
)

var _ data.ReviewReader = (*Store)(nil)

// revisionID is the document id of one revision; fixed width so ids sort as revisions.
func revisionID(suggestionID string, rev int) string {
	return docID(suggestionID, fmt.Sprintf("%08d", rev))
}

// threadFields returns the stored fields of a thread next to its body.
func threadFields(t data.Thread, comments int) (map[string]any, error) {
	return encode(t, map[string]any{"id": t.ID, fieldVersionKey: t.Anchor.Version.String(), "ccount": comments})
}

// suggestionFields returns the stored fields of a suggestion next to its body.
func suggestionFields(sg data.Suggestion) (map[string]any, error) {
	return encode(sg, map[string]any{"id": sg.ID, fieldVersionKey: sg.Anchor.Version.String()})
}

// bodyUpdate returns the update of the body field alone, leaving the query fields as they are.
func bodyUpdate(v any) ([]fs.Update, error) {
	b, err := encode(v, nil)
	if err != nil {
		return nil, err
	}
	return []fs.Update{{Path: fieldBody, Value: b[fieldBody]}}, nil
}

// GetThread returns one thread; ErrNotFound if none.
func (s *Store) GetThread(ctx context.Context, id string) (data.Thread, error) {
	var t data.Thread
	if err := s.read(ctx, colThreads, docID(id), &t); err != nil {
		return data.Thread{}, fmt.Errorf("get thread %q: %w", id, err)
	}
	return t, nil
}

// GetComment returns one comment by id; ErrNotFound if none.
func (s *Store) GetComment(ctx context.Context, id string) (data.Comment, error) {
	var c data.Comment
	if err := s.read(ctx, colComments, docID(id), &c); err != nil {
		return data.Comment{}, fmt.Errorf("get comment %q: %w", id, err)
	}
	return c, nil
}

// GetSuggestion returns one suggestion at its latest revision.
func (s *Store) GetSuggestion(ctx context.Context, id string) (data.Suggestion, error) {
	var sg data.Suggestion
	if err := s.read(ctx, colSuggestions, docID(id), &sg); err != nil {
		return data.Suggestion{}, fmt.Errorf("get suggestion %q: %w", id, err)
	}
	return sg, nil
}

// listVersion pages through the documents of col anchored to v, by id.
func listVersion[T any](
	ctx context.Context, s *Store, col string, v data.VersionRef, p data.Page,
) (data.Paged[T], error) {
	empty := data.Paged[T]{}
	limit, err := limitOf(p)
	if err != nil {
		return empty, err
	}
	q := s.client.Collection(col).Where(fieldVersionKey, "==", v.String()).OrderBy("id", fs.Asc)
	if p.Cursor != "" {
		var after string
		if err := decodeCursor(p.Cursor, &after); err != nil {
			return empty, err
		}
		q = q.StartAfter(after)
	}
	snaps, err := q.Limit(limit + 1).Documents(ctx).GetAll()
	if err != nil {
		return empty, mapErr("list "+col, err)
	}
	return pageOf[T](snaps, limit, "id")
}

// pageOf decodes the first limit documents of snaps (fetched with limit+1)
// into a page. When more follow, Next is the cursor of the stored field
// cursorField of the last document returned.
func pageOf[T any](snaps []*fs.DocumentSnapshot, limit int, cursorField string) (data.Paged[T], error) {
	empty := data.Paged[T]{}
	out := data.Paged[T]{Items: make([]T, 0, min(len(snaps), limit))}
	for _, snap := range snaps[:min(len(snaps), limit)] {
		var x T
		if err := decode(snap, &x); err != nil {
			return empty, err
		}
		out.Items = append(out.Items, x)
	}
	if len(snaps) > limit {
		last, err := snaps[limit-1].DataAt(cursorField)
		if err != nil {
			return empty, fmt.Errorf("%s: %w: %w", snaps[limit-1].Ref.Path, data.ErrUnavailable, err)
		}
		if out.Next, err = encodeCursor(last); err != nil {
			return empty, err
		}
	}
	return out, nil
}

// ListThreads pages through the threads of one version, by id.
func (s *Store) ListThreads(ctx context.Context, v data.VersionRef, p data.Page) (data.Paged[data.Thread], error) {
	out, err := listVersion[data.Thread](ctx, s, colThreads, v, p)
	if err != nil {
		return out, fmt.Errorf("list threads: %w", err)
	}
	return out, nil
}

// ListSuggestions pages through the suggestions of one version, by id.
func (s *Store) ListSuggestions(
	ctx context.Context, v data.VersionRef, p data.Page,
) (data.Paged[data.Suggestion], error) {
	out, err := listVersion[data.Suggestion](ctx, s, colSuggestions, v, p)
	if err != nil {
		return out, fmt.Errorf("list suggestions: %w", err)
	}
	return out, nil
}

// ListComments pages through the comments of one thread, oldest first;
// ErrNotFound if the thread does not exist. The cursor is the sequence number
// of the last comment returned.
func (s *Store) ListComments(ctx context.Context, threadID string, p data.Page) (data.Paged[data.Comment], error) {
	empty := data.Paged[data.Comment]{}
	limit, err := limitOf(p)
	if err != nil {
		return empty, fmt.Errorf("list comments: %w", err)
	}
	if _, err := s.doc(colThreads, docID(threadID)).Get(ctx); err != nil {
		return empty, mapErr(fmt.Sprintf("list comments %q", threadID), err)
	}
	q := s.client.Collection(colComments).Where("thread_id", "==", threadID).OrderBy("seq", fs.Asc)
	if p.Cursor != "" {
		var after int64
		if err := decodeCursor(p.Cursor, &after); err != nil {
			return empty, fmt.Errorf("list comments: %w", err)
		}
		q = q.StartAfter(after)
	}
	snaps, err := q.Limit(limit + 1).Documents(ctx).GetAll()
	if err != nil {
		return empty, mapErr("list comments", err)
	}
	out, err := pageOf[data.Comment](snaps, limit, "seq")
	if err != nil {
		return empty, fmt.Errorf("list comments: %w", err)
	}
	return out, nil
}

// ListRevisions returns every revision of a suggestion, oldest first;
// ErrNotFound if the suggestion does not exist.
func (s *Store) ListRevisions(ctx context.Context, suggestionID string) ([]data.SuggestionRevision, error) {
	if _, err := s.doc(colSuggestions, docID(suggestionID)).Get(ctx); err != nil {
		return nil, mapErr(fmt.Sprintf("list revisions %q", suggestionID), err)
	}
	snaps, err := s.client.Collection(colRevisions).Where("suggestion_id", "==", suggestionID).
		OrderBy("revision", fs.Asc).Documents(ctx).GetAll()
	if err != nil {
		return nil, mapErr("list revisions", err)
	}
	out := make([]data.SuggestionRevision, 0, len(snaps))
	for _, snap := range snaps {
		var r data.SuggestionRevision
		if err := decode(snap, &r); err != nil {
			return nil, fmt.Errorf("list revisions: %w", err)
		}
		out = append(out, r)
	}
	return out, nil
}

// exists reports whether the document is there, inside tx.
func exists(tx *fs.Transaction, ref *fs.DocumentRef) (bool, error) {
	_, err := tx.Get(ref)
	switch {
	case err == nil:
		return true, nil
	case status.Code(err) == codes.NotFound:
		return false, nil
	default:
		return false, err //nolint:wrapcheck // mapped by the caller of RunTransaction
	}
}

// getInTx reads the document of ref into v inside tx; a missing document is ErrNotFound.
func getInTx(tx *fs.Transaction, ref *fs.DocumentRef, v any) error {
	snap, err := tx.Get(ref)
	if err != nil {
		return mapErr("read "+ref.Path, err)
	}
	return decode(snap, v)
}

// CreateThread stores a thread and its root comment together. ErrConflict if
// either id exists; ErrInvalid for a bad anchor, empty ids, or an empty body.
func (s *Store) CreateThread(ctx context.Context, t data.Thread, root data.Comment) error {
	if err := reviewValidateThread(t, root); err != nil {
		return err
	}
	t.Anchor.Section = slices.Clone(t.Anchor.Section)
	t.State = reviewDefaultState(t.State)
	root.State = reviewDefaultState(root.State)
	tf, err := threadFields(t, 1)
	if err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	cf, err := commentFields(root, 1)
	if err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	tref, cref := s.doc(colThreads, docID(t.ID)), s.doc(colComments, docID(root.ID))
	err = s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		for _, ref := range []*fs.DocumentRef{tref, cref} {
			found, err := exists(tx, ref)
			if err != nil {
				return err
			}
			if found {
				return fmt.Errorf("%s: %w", ref.Path, data.ErrConflict)
			}
		}
		if err := tx.Create(tref, tf); err != nil {
			return fmt.Errorf("write thread: %w", err)
		}
		if err := tx.Create(cref, cf); err != nil {
			return fmt.Errorf("write comment: %w", err)
		}
		return nil
	})
	if err != nil {
		return mapErr(fmt.Sprintf("create thread %q", t.ID), err)
	}
	return nil
}

// commentFields returns the stored fields of a comment next to its body.
func commentFields(c data.Comment, seq int) (map[string]any, error) {
	return encode(c, map[string]any{"thread_id": c.ThreadID, "seq": seq})
}

// reviewValidateThread checks the input of CreateThread.
func reviewValidateThread(t data.Thread, root data.Comment) error {
	if t.ID == "" || root.ID == "" {
		return fmt.Errorf("create thread %q: empty id: %w", t.ID, data.ErrInvalid)
	}
	if err := t.Anchor.Validate(); err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	if root.Body == "" || root.ThreadID != t.ID {
		return fmt.Errorf("create thread %q: root comment %q: %w", t.ID, root.ID, data.ErrInvalid)
	}
	if err := reviewCheckState(t.State); err != nil {
		return fmt.Errorf("create thread %q: %w", t.ID, err)
	}
	return reviewCheckState(root.State)
}

// AddComment appends a reply. ErrNotFound if the thread does not exist,
// ErrConflict if the comment id exists, ErrInvalid for an empty id or body.
func (s *Store) AddComment(ctx context.Context, c data.Comment) error {
	if c.ID == "" || c.Body == "" {
		return fmt.Errorf("add comment %q: empty id or body: %w", c.ID, data.ErrInvalid)
	}
	if err := reviewCheckState(c.State); err != nil {
		return fmt.Errorf("add comment %q: %w", c.ID, err)
	}
	c.State = reviewDefaultState(c.State)
	err := s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		return s.addCommentTx(tx, c)
	})
	if err != nil {
		return mapErr(fmt.Sprintf("add comment %q", c.ID), err)
	}
	return nil
}

// addCommentTx is the body of the AddComment transaction: the thread must
// exist and the comment id must be free; the comment takes the next sequence
// number of the thread.
func (s *Store) addCommentTx(tx *fs.Transaction, c data.Comment) error {
	tref, cref := s.doc(colThreads, docID(c.ThreadID)), s.doc(colComments, docID(c.ID))
	snap, err := tx.Get(tref)
	if err != nil {
		return mapErr("read thread "+c.ThreadID, err)
	}
	found, err := exists(tx, cref)
	if err != nil {
		return err
	}
	if found {
		return fmt.Errorf("comment %q: %w", c.ID, data.ErrConflict)
	}
	n, err := intField(snap, "ccount")
	if err != nil {
		return err
	}
	cf, err := commentFields(c, n+1)
	if err != nil {
		return err
	}
	if err := tx.Create(cref, cf); err != nil {
		return fmt.Errorf("write comment: %w", err)
	}
	if err := tx.Update(tref, []fs.Update{{Path: "ccount", Value: n + 1}}); err != nil {
		return fmt.Errorf("write thread: %w", err)
	}
	return nil
}

// intField reads an integer field of a snapshot.
func intField(snap *fs.DocumentSnapshot, path string) (int, error) {
	v, err := snap.DataAt(path)
	if err != nil {
		return 0, fmt.Errorf("%s: %s: %w: %w", snap.Ref.Path, path, data.ErrUnavailable, err)
	}
	n, ok := v.(int64)
	if !ok {
		return 0, fmt.Errorf("%s: %s is not a number: %w", snap.Ref.Path, path, data.ErrUnavailable)
	}
	return int(n), nil
}

// SetCommentState changes a comment's moderation state. ErrNotFound if the
// comment does not exist; ErrInvalid for a state other than visible or removed.
func (s *Store) SetCommentState(ctx context.Context, commentID string, st data.ModerationState) error {
	if err := reviewCheckState(st); err != nil {
		return fmt.Errorf("set comment state %q: %w", commentID, err)
	}
	ref := s.doc(colComments, docID(commentID))
	return modify(ctx, s, "set comment state "+commentID, ref, func(c *data.Comment) error {
		c.State = st
		return nil
	})
}

// modify reads the document of ref inside a transaction, applies change to
// its decoded body, and writes the body back; the query fields stay as they
// are unless change sets them through modifyFields.
func modify[T any](
	ctx context.Context, s *Store, op string, ref *fs.DocumentRef, change func(*T) error,
) error {
	return modifyFields(ctx, s, op, ref, func(v *T) ([]fs.Update, error) {
		return nil, change(v)
	})
}

// modifyFields is modify where change may return updates to other fields.
func modifyFields[T any](
	ctx context.Context, s *Store, op string, ref *fs.DocumentRef, change func(*T) ([]fs.Update, error),
) error {
	err := s.client.RunTransaction(ctx, func(_ context.Context, tx *fs.Transaction) error {
		var v T
		if err := getInTx(tx, ref, &v); err != nil {
			return err
		}
		more, err := change(&v)
		if err != nil {
			return err
		}
		up, err := bodyUpdate(v)
		if err != nil {
			return err
		}
		if err := tx.Update(ref, append(up, more...)); err != nil {
			return fmt.Errorf("write %s: %w", ref.Path, err)
		}
		return nil
	})
	if err != nil {
		return mapErr(op, err)
	}
	return nil
}

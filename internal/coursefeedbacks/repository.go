package coursefeedbacks

import (
	"context"
	"database/sql"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

// selectFeedbacks counts the published quotes before each one, so staff see
// which of them the website leaves out. $1 is MaxPublic.
const selectFeedbacks = `
	SELECT f.id, f.quote, f.signature, f.course, f.consent_given_on, f.consent_form, f.consent_confirmed_at,
		f.position, f.published_at,
		f.published_at IS NOT NULL AND (
			SELECT COUNT(*) FROM course_feedbacks e
			WHERE e.published_at IS NOT NULL AND (e.position, e.id) < (f.position, f.id)
		) < $1,
		f.created_at, f.updated_at
	FROM course_feedbacks f
`

const orderFeedbacks = ` ORDER BY f.position ASC, f.id ASC`

// List returns the drafts and published quotes in the order set by staff,
// never nil.
func (r *Repository) List(ctx context.Context, q database.Querier) ([]*Feedback, error) {
	rows, err := q.QueryContext(ctx, selectFeedbacks+orderFeedbacks, MaxPublic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Feedback{}
	for rows.Next() {
		f, err := scanFeedback(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// ListPublic returns the ID and the texts of the first MaxPublic published
// quotes; nothing else about them is read.
func (r *Repository) ListPublic(ctx context.Context, q database.Querier) ([]*Feedback, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT f.id, f.quote, f.signature, f.course FROM course_feedbacks f WHERE f.published_at IS NOT NULL
	`+orderFeedbacks+` LIMIT $1`, MaxPublic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Feedback{}
	for rows.Next() {
		f := &Feedback{}
		if err := rows.Scan(&f.ID, &f.Quote, &f.Signature, &f.Course); err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// GetByID returns sql.ErrNoRows for a missing quote.
func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*Feedback, error) {
	return scanFeedback(q.QueryRowContext(ctx, selectFeedbacks+` WHERE f.id = $2`, MaxPublic, id))
}

// GetByIDForUpdate locks the row until the transaction ends.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, id int) (*Feedback, error) {
	return scanFeedback(tx.QueryRowContext(ctx, selectFeedbacks+` WHERE f.id = $2 FOR UPDATE OF f`, MaxPublic, id))
}

// Create inserts a draft at the end and returns its ID. Two concurrent
// writes may share a position; id then breaks the tie.
func (r *Repository) Create(ctx context.Context, q database.Querier, authorID int, in Input) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO course_feedbacks (author_id, quote, signature, course, consent_given_on, consent_form, consent_confirmed_at, position)
		VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $7::boolean THEN NOW() END,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM course_feedbacks))
		RETURNING id
	`, authorID, in.Quote, in.Signature, in.Course, dateArg(in), formArg(in), in.confirmsConsent()).Scan(&id)
	return id, err
}

// Update replaces the texts and the consent. The caller calls it only for a
// change. Only a confirmation in the request itself gets the time of now; one
// that still holds keeps its own.
func (r *Repository) Update(ctx context.Context, q database.Querier, id int, in Input, consentConfirmed bool) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE course_feedbacks
		SET quote = $2, signature = $3, course = $4, consent_given_on = $5, consent_form = $6,
			consent_confirmed_at = CASE WHEN NOT $7::boolean THEN NULL WHEN $8::boolean THEN NOW() ELSE consent_confirmed_at END,
			updated_at = NOW()
		WHERE id = $1
	`, id, in.Quote, in.Signature, in.Course, dateArg(in), formArg(in), consentConfirmed, in.confirmsConsent()))
}

// dateArg sends the date as text: a time.Time could move by a day with the
// time zone of the session.
func dateArg(in Input) any {
	if in.ConsentGivenOn == nil {
		return nil
	}
	return formatDate(in.ConsentGivenOn)
}

func formArg(in Input) any {
	if in.ConsentForm == nil {
		return nil
	}
	return string(*in.ConsentForm)
}

// SetPublished publishes the quote now or turns it back into a draft.
func (r *Repository) SetPublished(ctx context.Context, q database.Querier, id int, published bool) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE course_feedbacks SET published_at = CASE WHEN $2::boolean THEN NOW() END, updated_at = NOW() WHERE id = $1
	`, id, published))
}

// Delete removes the row for good; there is no soft delete here.
func (r *Repository) Delete(ctx context.Context, q database.Querier, id int) error {
	return requireOneRow(q.ExecContext(ctx, `DELETE FROM course_feedbacks WHERE id = $1`, id))
}

// LockIDs locks every quote and returns the IDs.
func (r *Repository) LockIDs(ctx context.Context, tx *sql.Tx) (map[int]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM course_feedbacks ORDER BY id FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// SetOrder sets position to the index of each quote in ids. updated_at is
// kept: the order is not part of the content.
func (r *Repository) SetOrder(ctx context.Context, q database.Querier, ids []int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE course_feedbacks
		SET position = o.idx - 1
		FROM unnest($1::int[]) WITH ORDINALITY AS o(id, idx)
		WHERE course_feedbacks.id = o.id
	`, pq.Array(ids))
	return err
}

func requireOneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanFeedback(row scanner) (*Feedback, error) {
	f := &Feedback{}
	if err := row.Scan(&f.ID, &f.Quote, &f.Signature, &f.Course, &f.ConsentGivenOn, &f.ConsentForm, &f.ConsentConfirmedAt,
		&f.Position, &f.PublishedAt, &f.IsOnWebsite, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	return f, nil
}

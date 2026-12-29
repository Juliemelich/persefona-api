package mediaitems

import (
	"context"
	"database/sql"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

// The date is read and written as text: a time.Time could move by a day with
// the time zone of the session.
const selectItems = `
	SELECT id, outlet, title, to_char(published_on, 'YYYY-MM-DD'), kind, url, published_at, created_at, updated_at
	FROM media_items
	WHERE deleted_at IS NULL
`

// orderItems puts the newest item first; there is no manual order.
const orderItems = ` ORDER BY published_on DESC, id DESC`

// List returns the drafts and published items, newest first, never nil.
func (r *Repository) List(ctx context.Context, q database.Querier) ([]*Item, error) {
	return queryItems(ctx, q, selectItems+orderItems)
}

// ListPublished is List without drafts.
func (r *Repository) ListPublished(ctx context.Context, q database.Querier) ([]*Item, error) {
	return queryItems(ctx, q, selectItems+` AND published_at IS NOT NULL`+orderItems)
}

// GetByID returns sql.ErrNoRows for missing and deleted items.
func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*Item, error) {
	return scanItem(q.QueryRowContext(ctx, selectItems+` AND id = $1`, id))
}

// GetByIDForUpdate locks the row until the transaction ends.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, id int) (*Item, error) {
	return scanItem(tx.QueryRowContext(ctx, selectItems+` AND id = $1 FOR UPDATE`, id))
}

// Create inserts a draft and returns its ID.
func (r *Repository) Create(ctx context.Context, q database.Querier, authorID int, c Content) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO media_items (author_id, outlet, title, published_on, kind, url)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, authorID, c.Outlet, c.Title, c.Date, c.Kind, c.URL).Scan(&id)
	return id, err
}

// Update replaces the content. The caller calls it only for a change.
func (r *Repository) Update(ctx context.Context, q database.Querier, id int, c Content) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE media_items
		SET outlet = $2, title = $3, published_on = $4, kind = $5, url = $6, updated_at = NOW()
		WHERE id = $1
	`, id, c.Outlet, c.Title, c.Date, c.Kind, c.URL))
}

// SetPublished publishes the item now or turns it back into a draft.
func (r *Repository) SetPublished(ctx context.Context, q database.Querier, id int, published bool) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE media_items SET published_at = CASE WHEN $2::boolean THEN NOW() END, updated_at = NOW() WHERE id = $1
	`, id, published))
}

// SoftDelete hides the item everywhere and frees its address.
func (r *Repository) SoftDelete(ctx context.Context, q database.Querier, id int) error {
	return requireOneRow(q.ExecContext(ctx, `UPDATE media_items SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id))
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

func queryItems(ctx context.Context, q database.Querier, query string) ([]*Item, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanItem(row scanner) (*Item, error) {
	i := &Item{}
	if err := row.Scan(&i.ID, &i.Outlet, &i.Title, &i.Date, &i.Kind, &i.URL, &i.PublishedAt, &i.CreatedAt, &i.UpdatedAt); err != nil {
		return nil, err
	}
	return i, nil
}

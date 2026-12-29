package educationpage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

const selectEducationPage = `
	SELECT steps, photo_key, photo_alt, published_at, created_at, updated_at
	FROM education_page
	WHERE id = $1
`

// Get reads the page row; sql.ErrNoRows means the migration did not run.
func (r *Repository) Get(ctx context.Context, q database.Querier) (*EducationPage, error) {
	return scanPage(q.QueryRowContext(ctx, selectEducationPage, ID))
}

// GetForUpdate locks the page row until the transaction ends, so concurrent
// edits and photo changes are serialized.
func (r *Repository) GetForUpdate(ctx context.Context, tx *sql.Tx) (*EducationPage, error) {
	return scanPage(tx.QueryRowContext(ctx, selectEducationPage+" FOR UPDATE", ID))
}

// UpdateContent writes the texts of the page and moves updated_at. The
// caller merges the sent fields into the locked row first.
func (r *Repository) UpdateContent(ctx context.Context, q database.Querier, p *EducationPage) error {
	steps := p.Steps
	if steps == nil {
		steps = []Step{}
	}
	// A string (not []byte) keeps lib/pq from sending it as bytea.
	b, err := json.Marshal(steps)
	if err != nil {
		return fmt.Errorf("encode steps: %w", err)
	}
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE education_page SET steps = $2, photo_alt = $3, updated_at = NOW() WHERE id = $1
	`, ID, string(b), p.PhotoAlt))
}

// SetPhoto stores the photo base key with its alt text; a nil key and an
// empty alt remove the photo.
func (r *Repository) SetPhoto(ctx context.Context, q database.Querier, key *string, alt string) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE education_page SET photo_key = $2, photo_alt = $3, updated_at = NOW() WHERE id = $1
	`, ID, key, alt))
}

// SetPublished publishes the page now or turns it back into a draft.
func (r *Repository) SetPublished(ctx context.Context, q database.Querier, published bool) error {
	return requireOneRow(q.ExecContext(ctx, `
		UPDATE education_page SET published_at = CASE WHEN $2::boolean THEN NOW() END, updated_at = NOW() WHERE id = $1
	`, ID, published))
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

func scanPage(row *sql.Row) (*EducationPage, error) {
	p := &EducationPage{}
	var steps []byte
	if err := row.Scan(&steps, &p.PhotoKey, &p.PhotoAlt, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(steps, &p.Steps); err != nil {
		return nil, fmt.Errorf("decode education page steps: %w", err)
	}
	return p, nil
}

package aboutpage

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

const selectAboutPage = `
	SELECT text_html, stats_year, stats, photo_key, photo_alt, created_at, updated_at
	FROM about_page
	WHERE id = $1
`

// Get reads the page row; sql.ErrNoRows means the migration did not run.
func (r *Repository) Get(ctx context.Context, q database.Querier) (*AboutPage, error) {
	return scanAboutPage(q.QueryRowContext(ctx, selectAboutPage, ID))
}

// GetForUpdate locks the page row until the transaction ends, so concurrent
// edits and photo changes are serialized.
func (r *Repository) GetForUpdate(ctx context.Context, tx *sql.Tx) (*AboutPage, error) {
	return scanAboutPage(tx.QueryRowContext(ctx, selectAboutPage+" FOR UPDATE", ID))
}

// UpdateContent writes the editable text fields of the page and moves
// updated_at. The caller merges the sent fields into the locked row first,
// so unsent fields are written back unchanged.
func (r *Repository) UpdateContent(ctx context.Context, q database.Querier, p *AboutPage) error {
	stats, err := encodeStats(p.Stats)
	if err != nil {
		return err
	}
	res, err := q.ExecContext(ctx, `
		UPDATE about_page
		SET text_html = $2, stats_year = $3, stats = $4, photo_alt = $5, updated_at = NOW()
		WHERE id = $1
	`, ID, p.TextHTML, p.StatsYear, stats, p.PhotoAlt)
	return requireOneRow(res, err)
}

// SetPhoto points the page at a photo base key (nil removes it) and, when alt
// is not nil, stores the alt text in the same statement.
func (r *Repository) SetPhoto(ctx context.Context, q database.Querier, key, alt *string) error {
	res, err := q.ExecContext(ctx, `
		UPDATE about_page
		SET photo_key = $2, photo_alt = COALESCE($3, photo_alt), updated_at = NOW()
		WHERE id = $1
	`, ID, key, alt)
	return requireOneRow(res, err)
}

// encodeStats renders the figures as JSON text for the JSONB column. A string
// (not []byte) keeps lib/pq from sending it as bytea.
func encodeStats(stats []Stat) (string, error) {
	if stats == nil {
		stats = []Stat{}
	}
	b, err := json.Marshal(stats)
	if err != nil {
		return "", fmt.Errorf("encode stats: %w", err)
	}
	return string(b), nil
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

func scanAboutPage(row scanner) (*AboutPage, error) {
	p := &AboutPage{}
	var stats []byte
	var year sql.NullInt32
	if err := row.Scan(&p.TextHTML, &year, &stats, &p.PhotoKey, &p.PhotoAlt, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if year.Valid {
		y := int(year.Int32)
		p.StatsYear = &y
	}
	if err := json.Unmarshal(stats, &p.Stats); err != nil {
		return nil, fmt.Errorf("decode about page stats: %w", err)
	}
	if p.Stats == nil {
		p.Stats = []Stat{}
	}
	return p, nil
}

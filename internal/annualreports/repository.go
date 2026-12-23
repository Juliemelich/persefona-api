package annualreports

import (
	"context"
	"database/sql"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

const selectReport = `
	SELECT id, author_id, year, file_key, file_size_bytes, file_sha256, published_at, created_at, updated_at
	FROM annual_reports
`

// ListPublished returns published, non-deleted reports, newest year first.
// It never returns a nil slice.
func (r *Repository) ListPublished(ctx context.Context, q database.Querier) ([]*AnnualReport, error) {
	return r.list(ctx, q, selectReport+`
		WHERE published_at IS NOT NULL AND deleted_at IS NULL
		ORDER BY year DESC
	`)
}

// List returns every non-deleted report, newest year first.
func (r *Repository) List(ctx context.Context, q database.Querier) ([]*AnnualReport, error) {
	return r.list(ctx, q, selectReport+`
		WHERE deleted_at IS NULL
		ORDER BY year DESC
	`)
}

func (r *Repository) list(ctx context.Context, q database.Querier, query string) ([]*AnnualReport, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*AnnualReport{}
	for rows.Next() {
		report, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, report)
	}
	return list, rows.Err()
}

// GetByID returns sql.ErrNoRows for missing and soft-deleted reports.
func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*AnnualReport, error) {
	return scanReport(q.QueryRowContext(ctx, selectReport+`WHERE id = $1 AND deleted_at IS NULL`, id))
}

// GetByIDForUpdate locks the non-deleted report row until the transaction
// ends.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, id int) (*AnnualReport, error) {
	return scanReport(tx.QueryRowContext(ctx, selectReport+`WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id))
}

// YearTaken reports whether a non-deleted report other than excludeID has
// the year. uq_annual_reports_year still guards concurrent writes.
func (r *Repository) YearTaken(ctx context.Context, q database.Querier, year, excludeID int) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM annual_reports WHERE year = $1 AND id <> $2 AND deleted_at IS NULL)
	`, year, excludeID).Scan(&taken)
	return taken, err
}

// Create inserts a draft without a file and returns its ID.
func (r *Repository) Create(ctx context.Context, q database.Querier, authorID, year int) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO annual_reports (author_id, year) VALUES ($1, $2) RETURNING id
	`, authorID, year).Scan(&id)
	return id, err
}

func (r *Repository) SetYear(ctx context.Context, q database.Querier, id, year int) error {
	res, err := q.ExecContext(ctx, `UPDATE annual_reports SET year = $2, updated_at = NOW() WHERE id = $1`, id, year)
	return requireOneRow(res, err)
}

// SetFile points the report at a newly stored file.
func (r *Repository) SetFile(ctx context.Context, q database.Querier, id int, key string, size int64, sha256 string) error {
	res, err := q.ExecContext(ctx, `
		UPDATE annual_reports
		SET file_key = $2, file_size_bytes = $3, file_sha256 = $4, updated_at = NOW()
		WHERE id = $1
	`, id, key, size, sha256)
	return requireOneRow(res, err)
}

func (r *Repository) Publish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE annual_reports SET published_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

func (r *Repository) Unpublish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE annual_reports SET published_at = NULL, updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// SoftDelete marks the report deleted; its year becomes free again.
func (r *Repository) SoftDelete(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE annual_reports SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// FindPublishedByFileKey returns the year and SHA-256 of the published,
// non-deleted report whose current file is key, or sql.ErrNoRows.
func (r *Repository) FindPublishedByFileKey(ctx context.Context, q database.Querier, key string) (int, string, error) {
	var year int
	var sha sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT year, file_sha256 FROM annual_reports
		WHERE file_key = $1 AND published_at IS NOT NULL AND deleted_at IS NULL
	`, key).Scan(&year, &sha)
	return year, sha.String, err
}

// requireOneRow maps an UPDATE that matched no row to sql.ErrNoRows.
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

func scanReport(row scanner) (*AnnualReport, error) {
	r := &AnnualReport{}
	var key, sha sql.NullString
	var size sql.NullInt64
	if err := row.Scan(&r.ID, &r.AuthorID, &r.Year, &key, &size, &sha, &r.PublishedAt, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	if key.Valid {
		r.FileKey = &key.String
	}
	if size.Valid {
		r.FileSizeBytes = &size.Int64
	}
	if sha.Valid {
		r.FileSHA256 = &sha.String
	}
	return r, nil
}

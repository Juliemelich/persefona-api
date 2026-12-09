package staff

import (
	"context"
	"database/sql"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetByEmail(ctx context.Context, q database.Querier, email string) (*Staff, error) {
	query := `
	  SELECT id, full_name, email, password, session_version, created_at, updated_at, deleted_at
		FROM staff
		WHERE email = $1 AND deleted_at IS NULL
	`
	row := q.QueryRowContext(ctx, query, email)
	return scan(row)
}

func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*Staff, error) {
	query := `
	  SELECT id, full_name, email, password, session_version, created_at, updated_at, deleted_at
		FROM staff
		WHERE id = $1 AND deleted_at IS NULL
	`
	row := q.QueryRowContext(ctx, query, id)
	return scan(row)
}

// CreateInitial inserts a staff account only when the table is empty.
// It returns sql.ErrNoRows when any staff account already exists.
//
// It requires a transaction: the EXCLUSIVE lock (held until commit or
// rollback) conflicts with itself and with concurrent INSERTs, so two seeders
// cannot both observe an empty table. Reads are not blocked.
func (r *Repository) CreateInitial(ctx context.Context, tx *sql.Tx, fullName, email, passwordHash string) (*Staff, error) {
	if _, err := tx.ExecContext(ctx, `LOCK TABLE staff IN EXCLUSIVE MODE`); err != nil {
		return nil, err
	}

	query := `
	  INSERT INTO staff (full_name, email, password)
		SELECT $1, $2, $3
		WHERE NOT EXISTS (SELECT 1 FROM staff)
		RETURNING id, full_name, email, password, session_version, created_at, updated_at, deleted_at
	`
	row := tx.QueryRowContext(ctx, query, fullName, email, passwordHash)
	return scan(row)
}

// UpdateEmail sets a new email only while the account still matches the
// verified credential snapshot. It returns sql.ErrNoRows otherwise.
func (r *Repository) UpdateEmail(ctx context.Context, q database.Querier, current Credentials, email string) (*Staff, error) {
	query := `
	  UPDATE staff
		SET email = $1, updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND email = $3 AND password = $4 AND session_version = $5
		RETURNING id, full_name, email, password, session_version, created_at, updated_at, deleted_at
	`
	row := q.QueryRowContext(ctx, query, email, current.ID, current.Email, current.PasswordHash, current.SessionVersion)
	return scan(row)
}

// UpdatePassword sets a new password hash and increments session_version
// only while the account still matches the verified password hash and
// session version. It returns sql.ErrNoRows otherwise.
func (r *Repository) UpdatePassword(ctx context.Context, q database.Querier, current Credentials, passwordHash string) (*Staff, error) {
	query := `
	  UPDATE staff
		SET password = $1, session_version = session_version + 1, updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND password = $3 AND session_version = $4
		RETURNING id, full_name, email, password, session_version, created_at, updated_at, deleted_at
	`
	row := q.QueryRowContext(ctx, query, passwordHash, current.ID, current.PasswordHash, current.SessionVersion)
	return scan(row)
}

func scan(row *sql.Row) (*Staff, error) {
	staff := &Staff{}
	err := row.Scan(
		&staff.ID,
		&staff.FullName,
		&staff.Email,
		&staff.Password,
		&staff.SessionVersion,
		&staff.CreatedAt,
		&staff.UpdatedAt,
		&staff.DeletedAt,
	)
	return staff, err
}

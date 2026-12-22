package courses

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// listPublishedQuery selects only the list fields of published, non-deleted
// courses. The filter applies before LIMIT/OFFSET, and position ASC, id ASC
// matches idx_courses_public_order.
const listPublishedQuery = `
	SELECT slug, field, title, lead, hours
	FROM courses
	WHERE published_at IS NOT NULL AND deleted_at IS NULL
	ORDER BY position ASC, id ASC
	LIMIT $1 OFFSET $2
`

// ListPublished returns published, non-deleted courses in public order. It
// never returns a nil slice.
func (r *Repository) ListPublished(ctx context.Context, q database.Querier, limit, offset int) ([]*CourseMinimal, error) {
	rows, err := q.QueryContext(ctx, listPublishedQuery, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*CourseMinimal{}
	for rows.Next() {
		c := &CourseMinimal{}
		if err := rows.Scan(&c.Slug, &c.Field, &c.Title, &c.Lead, &c.Hours); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// getPublishedBySlugQuery matches the exact slug ($1) of a published,
// non-deleted course.
const getPublishedBySlugQuery = `
	SELECT slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor
	FROM courses
	WHERE slug = $1 AND published_at IS NOT NULL AND deleted_at IS NULL
`

// GetPublishedBySlug returns sql.ErrNoRows when no published, non-deleted
// course has the slug. Empty arrays may come back as nil slices.
func (r *Repository) GetPublishedBySlug(ctx context.Context, q database.Querier, slug string) (*Course, error) {
	c := &Course{}
	var meta, forWhom, outcome pq.StringArray
	var program []byte
	err := q.QueryRowContext(ctx, getPublishedBySlugQuery, slug).Scan(
		&c.Slug, &c.Field, &c.Title, &c.Lead, &c.Hours,
		&meta, &c.DetailLead, &forWhom, &outcome, &program, &c.Lektor,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(program, &c.Program); err != nil {
		return nil, fmt.Errorf("decode program: %w", err)
	}
	c.Meta, c.ForWhom, c.Outcome = meta, forWhom, outcome
	return c, nil
}

// selectAdminCourse reads every staff-visible column of a course.
const selectAdminCourse = `
	SELECT id, author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor,
		position, published_at, first_published_at, created_at, updated_at
	FROM courses
`

// List returns non-deleted courses for staff in public order (position ASC,
// id ASC), optionally only drafts or only published courses. It never
// returns a nil slice.
func (r *Repository) List(ctx context.Context, q database.Querier, f ListFilters) ([]*AdminCourse, error) {
	where := "WHERE deleted_at IS NULL"
	if f.Status != nil {
		switch *f.Status {
		case StatusDraft:
			where += " AND published_at IS NULL"
		case StatusPublished:
			where += " AND published_at IS NOT NULL"
		}
	}
	query := selectAdminCourse + where + `
		ORDER BY position ASC, id ASC
		LIMIT $1 OFFSET $2
	`
	rows, err := q.QueryContext(ctx, query, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*AdminCourse{}
	for rows.Next() {
		c, err := scanAdminCourse(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// GetByID returns sql.ErrNoRows for missing and soft-deleted courses.
func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*AdminCourse, error) {
	query := selectAdminCourse + `
		WHERE id = $1 AND deleted_at IS NULL
	`
	return scanAdminCourse(q.QueryRowContext(ctx, query, id))
}

// GetByIDForUpdate locks the non-deleted course row until the transaction
// ends, so concurrent mutations of the same course are serialized.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, id int) (*AdminCourse, error) {
	query := selectAdminCourse + `
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE
	`
	return scanAdminCourse(tx.QueryRowContext(ctx, query, id))
}

// TakenSlugs returns every course slug, including those of soft-deleted
// courses, that equals base or starts with "base-", ignoring course
// excludeID. base only contains [a-z0-9-], so it has no LIKE wildcards.
func (r *Repository) TakenSlugs(ctx context.Context, q database.Querier, base string, excludeID int) ([]string, error) {
	query := `
		SELECT slug FROM courses
		WHERE (slug = $1 OR slug LIKE $2) AND id <> $3
	`
	rows, err := q.QueryContext(ctx, query, base, base+"-%", excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	slugs := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		slugs = append(slugs, s)
	}
	return slugs, rows.Err()
}

// Create inserts a draft at the end of the order (max position among
// non-deleted courses + 1, or 0) and returns its ID. Two concurrent creates
// may share a position; id then breaks the tie.
func (r *Repository) Create(ctx context.Context, q database.Querier, authorID int, slug string, c courseContent) (int, error) {
	program, err := encodeProgram(c.Program)
	if err != nil {
		return 0, err
	}
	query := `
		INSERT INTO courses (author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
			(SELECT COALESCE(MAX(position) + 1, 0) FROM courses WHERE deleted_at IS NULL))
		RETURNING id
	`
	var id int
	err = q.QueryRowContext(ctx, query,
		authorID, slug, c.Field, c.Title, c.Lead, c.Hours, pq.StringArray(c.Meta), c.DetailLead,
		pq.StringArray(c.ForWhom), pq.StringArray(c.Outcome), program, c.Lektor,
	).Scan(&id)
	return id, err
}

// orderState is the course order as seen under lock: the non-deleted course
// IDs and which of the requested IDs belong to soft-deleted courses.
type orderState struct {
	current map[int]struct{}
	deleted map[int]struct{}
}

// LockOrder locks every non-deleted course and every requested course row
// until the transaction ends, and reports which of them are deleted.
// Requested IDs that never existed appear in neither set.
func (r *Repository) LockOrder(ctx context.Context, tx *sql.Tx, ids []int) (orderState, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, deleted_at IS NOT NULL
		FROM courses
		WHERE deleted_at IS NULL OR id = ANY($1)
		ORDER BY id
		FOR UPDATE
	`, pq.Array(ids))
	if err != nil {
		return orderState{}, err
	}
	defer rows.Close()

	state := orderState{current: map[int]struct{}{}, deleted: map[int]struct{}{}}
	for rows.Next() {
		var id int
		var deleted bool
		if err := rows.Scan(&id, &deleted); err != nil {
			return orderState{}, err
		}
		if deleted {
			state.deleted[id] = struct{}{}
		} else {
			state.current[id] = struct{}{}
		}
	}
	return state, rows.Err()
}

// SetOrder sets position to the index of each course in ids. updated_at is
// kept: the order is not part of a course's content.
func (r *Repository) SetOrder(ctx context.Context, q database.Querier, ids []int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE courses
		SET position = o.idx - 1
		FROM unnest($1::int[]) WITH ORDINALITY AS o(id, idx)
		WHERE courses.id = o.id
	`, pq.Array(ids))
	return err
}

// Update replaces the editable content and slug of a course; its position is
// kept.
func (r *Repository) Update(ctx context.Context, q database.Querier, id int, slug string, c courseContent) error {
	program, err := encodeProgram(c.Program)
	if err != nil {
		return err
	}
	query := `
		UPDATE courses
		SET slug = $2, field = $3, title = $4, lead = $5, hours = $6, meta = $7, detail_lead = $8, for_whom = $9,
			outcome = $10, program = $11, lektor = $12, updated_at = NOW()
		WHERE id = $1
	`
	res, err := q.ExecContext(ctx, query,
		id, slug, c.Field, c.Title, c.Lead, c.Hours, pq.StringArray(c.Meta), c.DetailLead,
		pq.StringArray(c.ForWhom), pq.StringArray(c.Outcome), program, c.Lektor,
	)
	return requireOneRow(res, err)
}

// Publish sets published_at to now and first_published_at only on the first
// publication, which fixes the slug from then on.
func (r *Repository) Publish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `
		UPDATE courses
		SET published_at = NOW(), first_published_at = COALESCE(first_published_at, NOW()), updated_at = NOW()
		WHERE id = $1
	`, id)
	return requireOneRow(res, err)
}

// Unpublish clears published_at only; first_published_at is kept.
func (r *Repository) Unpublish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE courses SET published_at = NULL, updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// SoftDelete marks the course deleted. Its slug stays reserved.
func (r *Repository) SoftDelete(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE courses SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// encodeProgram renders the program as JSON text for the JSONB column. A
// string (not []byte) keeps lib/pq from sending it as bytea.
func encodeProgram(blocks []ProgramBlock) (string, error) {
	if blocks == nil {
		blocks = []ProgramBlock{}
	}
	b, err := json.Marshal(blocks)
	if err != nil {
		return "", fmt.Errorf("encode program: %w", err)
	}
	return string(b), nil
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

func scanAdminCourse(row scanner) (*AdminCourse, error) {
	c := &AdminCourse{}
	var meta, forWhom, outcome pq.StringArray
	var program []byte
	err := row.Scan(
		&c.ID, &c.AuthorID, &c.Slug, &c.Field, &c.Title, &c.Lead, &c.Hours,
		&meta, &c.DetailLead, &forWhom, &outcome, &program, &c.Lektor,
		&c.Position, &c.PublishedAt, &c.FirstPublishedAt, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(program, &c.Program); err != nil {
		return nil, fmt.Errorf("decode program of course %d: %w", c.ID, err)
	}
	c.Meta, c.ForWhom, c.Outcome = meta, forWhom, outcome
	return c, nil
}

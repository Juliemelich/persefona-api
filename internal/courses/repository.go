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

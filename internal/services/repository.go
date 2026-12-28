package services

import (
	"context"
	"database/sql"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

const selectServices = `
	SELECT id, author_id, group_key, title, eyebrow, description, tags, detail_html, position, published_at, created_at, updated_at
	FROM services
	WHERE deleted_at IS NULL
`

// orderServices puts the violence group first, as the tabs of the website.
const orderServices = ` ORDER BY group_key DESC, position ASC, id ASC`

const selectTranslations = `
	SELECT service_id, language, title, eyebrow, description, tags, detail_html, source_hash, published_at, created_at, updated_at
	FROM service_translations
`

// List returns the non-deleted services of both groups in the order of the
// website, never nil.
func (r *Repository) List(ctx context.Context, q database.Querier) ([]*HelpService, error) {
	return queryServices(ctx, q, selectServices+orderServices)
}

// ListPublished is List without drafts.
func (r *Repository) ListPublished(ctx context.Context, q database.Querier) ([]*HelpService, error) {
	return queryServices(ctx, q, selectServices+` AND published_at IS NOT NULL`+orderServices)
}

// ListGroup returns the non-deleted services of one group in order.
func (r *Repository) ListGroup(ctx context.Context, q database.Querier, group Group) ([]*HelpService, error) {
	return queryServices(ctx, q, selectServices+` AND group_key = $1`+orderServices, group)
}

// GetByID returns sql.ErrNoRows for missing and deleted services.
func (r *Repository) GetByID(ctx context.Context, q database.Querier, id int) (*HelpService, error) {
	return scanService(q.QueryRowContext(ctx, selectServices+` AND id = $1`, id))
}

// GetByIDForUpdate locks the row until the transaction ends, so concurrent
// changes of a service and its translations are serialized.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, id int) (*HelpService, error) {
	return scanService(tx.QueryRowContext(ctx, selectServices+` AND id = $1 FOR UPDATE`, id))
}

// nextPosition is the end of group $1. Two concurrent writes may share it; id
// then breaks the tie.
const nextPosition = `(SELECT COALESCE(MAX(position) + 1, 0) FROM services WHERE group_key = $1 AND deleted_at IS NULL)`

// Create inserts a draft at the end of its group and returns its ID.
func (r *Repository) Create(ctx context.Context, q database.Querier, authorID int, in Input) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO services (group_key, author_id, title, eyebrow, description, tags, detail_html, position)
		VALUES ($1, $2, $3, $4, $5, $6, $7, `+nextPosition+`)
		RETURNING id
	`, in.Group, authorID, in.Title, in.Eyebrow, in.Description, pq.StringArray(in.Tags), in.DetailHTML).Scan(&id)
	return id, err
}

// Update replaces the texts and the group. A service that changes its group
// goes to the end of the new one, otherwise its position is kept.
func (r *Repository) Update(ctx context.Context, q database.Querier, id int, in Input) error {
	res, err := q.ExecContext(ctx, `
		UPDATE services
		SET position = CASE WHEN group_key = $1 THEN position ELSE `+nextPosition+` END,
			group_key = $1, title = $3, eyebrow = $4, description = $5, tags = $6, detail_html = $7, updated_at = NOW()
		WHERE id = $2
	`, in.Group, id, in.Title, in.Eyebrow, in.Description, pq.StringArray(in.Tags), in.DetailHTML)
	return requireOneRow(res, err)
}

// SetPublished publishes the service now or turns it back into a draft.
func (r *Repository) SetPublished(ctx context.Context, q database.Querier, id int, published bool) error {
	res, err := q.ExecContext(ctx, `
		UPDATE services SET published_at = CASE WHEN $2::boolean THEN NOW() END, updated_at = NOW() WHERE id = $1
	`, id, published)
	return requireOneRow(res, err)
}

func (r *Repository) SoftDelete(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE services SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// LockOrder locks the services of the group and every requested one. current
// holds the group; known holds each requested ID that exists at all, also
// deleted or in the other group.
func (r *Repository) LockOrder(ctx context.Context, tx *sql.Tx, group Group, ids []int) (current, known map[int]bool, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, group_key = $1 AND deleted_at IS NULL
		FROM services
		WHERE (group_key = $1 AND deleted_at IS NULL) OR id = ANY($2)
		ORDER BY id
		FOR UPDATE
	`, group, pq.Array(ids))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	current, known = map[int]bool{}, map[int]bool{}
	for rows.Next() {
		var id int
		var inGroup bool
		if err := rows.Scan(&id, &inGroup); err != nil {
			return nil, nil, err
		}
		known[id] = true
		if inGroup {
			current[id] = true
		}
	}
	return current, known, rows.Err()
}

// SetOrder sets position to the index of each service in ids. updated_at is
// kept: the order is not part of the content.
func (r *Repository) SetOrder(ctx context.Context, q database.Querier, ids []int) error {
	_, err := q.ExecContext(ctx, `
		UPDATE services
		SET position = o.idx - 1
		FROM unnest($1::int[]) WITH ORDINALITY AS o(id, idx)
		WHERE services.id = o.id
	`, pq.Array(ids))
	return err
}

// GetTranslation returns sql.ErrNoRows when the service has none in lang.
func (r *Repository) GetTranslation(ctx context.Context, q database.Querier, serviceID int, lang translation.Language) (*Translation, error) {
	_, tr, err := scanTranslation(q.QueryRowContext(ctx, selectTranslations+` WHERE service_id = $1 AND language = $2`, serviceID, lang))
	return tr, err
}

// LoadTranslations fills Translations of every service in list.
func (r *Repository) LoadTranslations(ctx context.Context, q database.Querier, list []*HelpService) error {
	byID := make(map[int]*HelpService, len(list))
	ids := make([]int, 0, len(list))
	for _, s := range list {
		s.Translations = map[translation.Language]*Translation{}
		byID[s.ID] = s
		ids = append(ids, s.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.QueryContext(ctx, selectTranslations+` WHERE service_id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		id, tr, err := scanTranslation(rows)
		if err != nil {
			return err
		}
		byID[id].Translations[tr.Language] = tr
	}
	return rows.Err()
}

// UpsertTranslation writes the texts of tr. The publication state of an
// existing row is kept; a new row is a draft.
func (r *Repository) UpsertTranslation(ctx context.Context, q database.Querier, serviceID int, tr *Translation) error {
	res, err := q.ExecContext(ctx, `
		INSERT INTO service_translations (service_id, language, title, eyebrow, description, tags, detail_html, source_hash)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (service_id, language) DO UPDATE
		SET title = EXCLUDED.title, eyebrow = EXCLUDED.eyebrow, description = EXCLUDED.description, tags = EXCLUDED.tags,
			detail_html = EXCLUDED.detail_html, source_hash = EXCLUDED.source_hash, updated_at = NOW()
	`, serviceID, tr.Language, tr.Title, tr.Eyebrow, tr.Description, pq.StringArray(tr.Tags), tr.DetailHTML, tr.SourceHash)
	return requireOneRow(res, err)
}

// SetTranslationPublished publishes the translation now or unpublishes it.
func (r *Repository) SetTranslationPublished(ctx context.Context, q database.Querier, serviceID int, lang translation.Language, published bool) error {
	res, err := q.ExecContext(ctx, `
		UPDATE service_translations
		SET published_at = CASE WHEN $3::boolean THEN NOW() END, updated_at = NOW()
		WHERE service_id = $1 AND language = $2
	`, serviceID, lang, published)
	return requireOneRow(res, err)
}

func (r *Repository) DeleteTranslation(ctx context.Context, q database.Querier, serviceID int, lang translation.Language) error {
	res, err := q.ExecContext(ctx, `DELETE FROM service_translations WHERE service_id = $1 AND language = $2`, serviceID, lang)
	return requireOneRow(res, err)
}

func queryServices(ctx context.Context, q database.Querier, query string, args ...any) ([]*HelpService, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []*HelpService{}
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, s)
	}
	return list, rows.Err()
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

func scanService(row scanner) (*HelpService, error) {
	s := &HelpService{}
	var tags pq.StringArray
	if err := row.Scan(&s.ID, &s.AuthorID, &s.Group, &s.Title, &s.Eyebrow, &s.Description, &tags, &s.DetailHTML,
		&s.Position, &s.PublishedAt, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	s.Tags = append([]string{}, tags...)
	return s, nil
}

func scanTranslation(row scanner) (int, *Translation, error) {
	var serviceID int
	tr := &Translation{}
	var tags pq.StringArray
	if err := row.Scan(&serviceID, &tr.Language, &tr.Title, &tr.Eyebrow, &tr.Description, &tags, &tr.DetailHTML,
		&tr.SourceHash, &tr.PublishedAt, &tr.CreatedAt, &tr.UpdatedAt); err != nil {
		return 0, nil, err
	}
	tr.Tags = append([]string{}, tags...)
	return serviceID, tr, nil
}

package articles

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

// selectArticle joins each article with its translation in language $1.
const selectArticle = `
	SELECT a.id, a.author_id, a.published_at, a.created_at, a.updated_at, a.deleted_at, a.cover_image_key,
		t.id, t.language, t.title, t.perex, t.slug, t.content_html, t.reading_minutes,
		t.is_machine_translated, t.cover_image_alt, t.created_at, t.updated_at
	FROM articles a
	JOIN article_translations t ON t.article_id = a.id AND t.language = $1
`

// ListPublished returns published, non-deleted articles, newest first.
func (r *Repository) ListPublished(ctx context.Context, q database.Querier, lang Language, limit, offset int) ([]*Article, error) {
	query := selectArticle + `
		WHERE a.deleted_at IS NULL AND a.published_at IS NOT NULL
		ORDER BY a.published_at DESC, a.id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := q.QueryContext(ctx, query, lang, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMultiple(rows)
}

func (r *Repository) GetPublishedBySlug(ctx context.Context, q database.Querier, lang Language, slug string) (*Article, error) {
	query := selectArticle + `
		WHERE t.slug = $2 AND a.deleted_at IS NULL AND a.published_at IS NOT NULL
	`
	return scan(q.QueryRowContext(ctx, query, lang, slug))
}

// List returns non-deleted articles for the admin: drafts first, then
// published articles newest first.
func (r *Repository) List(ctx context.Context, q database.Querier, lang Language, f ListFilters) ([]*Article, error) {
	where := "WHERE a.deleted_at IS NULL"
	if f.Status != nil {
		switch *f.Status {
		case StatusDraft:
			where += " AND a.published_at IS NULL"
		case StatusPublished:
			where += " AND a.published_at IS NOT NULL"
		}
	}
	query := selectArticle + where + `
		ORDER BY a.published_at DESC NULLS FIRST, a.id DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := q.QueryContext(ctx, query, lang, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMultiple(rows)
}

func (r *Repository) GetByID(ctx context.Context, q database.Querier, lang Language, id int) (*Article, error) {
	query := selectArticle + `
		WHERE a.id = $2 AND a.deleted_at IS NULL
	`
	return scan(q.QueryRowContext(ctx, query, lang, id))
}

// GetByIDForUpdate locks the article row until the transaction ends, so
// concurrent mutations of the same article are serialized.
func (r *Repository) GetByIDForUpdate(ctx context.Context, tx *sql.Tx, lang Language, id int) (*Article, error) {
	query := selectArticle + `
		WHERE a.id = $2 AND a.deleted_at IS NULL
		FOR UPDATE OF a
	`
	return scan(tx.QueryRowContext(ctx, query, lang, id))
}

func (r *Repository) CreateArticle(ctx context.Context, q database.Querier, authorID int) (int, error) {
	query := `
		INSERT INTO articles (author_id)
		VALUES ($1)
		RETURNING id
	`
	var id int
	err := q.QueryRowContext(ctx, query, authorID).Scan(&id)
	return id, err
}

func (r *Repository) CreateTranslation(ctx context.Context, q database.Querier, articleID int, t Translation) error {
	query := `
		INSERT INTO article_translations (article_id, language, title, perex, slug, content_html, reading_minutes, cover_image_alt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`
	_, err := q.ExecContext(ctx, query, articleID, t.Language, t.Title, t.Perex, t.Slug, t.ContentHTML, t.ReadingMinutes, t.CoverImageAlt)
	return err
}

func (r *Repository) UpdateTranslation(ctx context.Context, q database.Querier, t Translation) error {
	query := `
		UPDATE article_translations
		SET title = $2, perex = $3, slug = $4, content_html = $5, reading_minutes = $6, cover_image_alt = $7, updated_at = NOW()
		WHERE id = $1
	`
	res, err := q.ExecContext(ctx, query, t.ID, t.Title, t.Perex, t.Slug, t.ContentHTML, t.ReadingMinutes, t.CoverImageAlt)
	return requireOneRow(res, err)
}

// TakenSlugs returns every slug, across all translations and languages, that
// equals base or starts with "base-", ignoring the translation excludeID.
// base only contains [a-z0-9-], so it has no LIKE wildcards to escape.
func (r *Repository) TakenSlugs(ctx context.Context, q database.Querier, base string, excludeID int) ([]string, error) {
	query := `
		SELECT slug FROM article_translations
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

func (r *Repository) Touch(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE articles SET updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

func (r *Repository) Publish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE articles SET published_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

func (r *Repository) Unpublish(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE articles SET published_at = NULL, updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// SetCoverImageKey sets the internal cover base key; nil removes the cover.
func (r *Repository) SetCoverImageKey(ctx context.Context, q database.Querier, id int, key *string) error {
	res, err := q.ExecContext(ctx, `UPDATE articles SET cover_image_key = $2, updated_at = NOW() WHERE id = $1`, id, key)
	return requireOneRow(res, err)
}

func (r *Repository) SoftDelete(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE articles SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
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

func scan(row scanner) (*Article, error) {
	a := &Article{}
	err := row.Scan(
		&a.ID,
		&a.AuthorID,
		&a.PublishedAt,
		&a.CreatedAt,
		&a.UpdatedAt,
		&a.DeletedAt,
		&a.CoverImageKey,
		&a.Translation.ID,
		&a.Translation.Language,
		&a.Translation.Title,
		&a.Translation.Perex,
		&a.Translation.Slug,
		&a.Translation.ContentHTML,
		&a.Translation.ReadingMinutes,
		&a.Translation.IsMachineTranslated,
		&a.Translation.CoverImageAlt,
		&a.Translation.CreatedAt,
		&a.Translation.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func scanMultiple(rows *sql.Rows) ([]*Article, error) {
	articles := []*Article{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, err
		}
		articles = append(articles, a)
	}
	return articles, rows.Err()
}

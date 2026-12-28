package aboutpage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const selectTranslations = `
	SELECT language, text_html, stats_labels, photo_alt, source_hash, published_at, created_at, updated_at
	FROM about_page_translations
	WHERE about_page_id = $1
`

// GetTranslation returns sql.ErrNoRows when the page has none in lang.
func (r *Repository) GetTranslation(ctx context.Context, q database.Querier, lang translation.Language) (*Translation, error) {
	return scanTranslation(q.QueryRowContext(ctx, selectTranslations+" AND language = $2", ID, lang))
}

// ListTranslations returns every stored translation by its language.
func (r *Repository) ListTranslations(ctx context.Context, q database.Querier) (map[translation.Language]*Translation, error) {
	rows, err := q.QueryContext(ctx, selectTranslations, ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[translation.Language]*Translation{}
	for rows.Next() {
		tr, err := scanTranslation(rows)
		if err != nil {
			return nil, err
		}
		out[tr.Language] = tr
	}
	return out, rows.Err()
}

// UpsertTranslation writes the content of tr. The publication state of an
// existing row is kept; a new row is a draft.
func (r *Repository) UpsertTranslation(ctx context.Context, q database.Querier, tr *Translation) error {
	// A string (not []byte) keeps lib/pq from sending the JSON as bytea.
	labels, err := json.Marshal(tr.StatsLabels)
	if err != nil {
		return fmt.Errorf("encode stats labels: %w", err)
	}
	res, err := q.ExecContext(ctx, `
		INSERT INTO about_page_translations (about_page_id, language, text_html, stats_labels, photo_alt, source_hash)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (about_page_id, language) DO UPDATE
		SET text_html = EXCLUDED.text_html, stats_labels = EXCLUDED.stats_labels, photo_alt = EXCLUDED.photo_alt,
			source_hash = EXCLUDED.source_hash, updated_at = NOW()
	`, ID, tr.Language, tr.TextHTML, string(labels), tr.PhotoAlt, tr.SourceHash)
	return requireOneRow(res, err)
}

// SetTranslationPublished publishes the translation now or unpublishes it.
func (r *Repository) SetTranslationPublished(ctx context.Context, q database.Querier, lang translation.Language, published bool) error {
	res, err := q.ExecContext(ctx, `
		UPDATE about_page_translations
		SET published_at = CASE WHEN $3::boolean THEN NOW() END, updated_at = NOW()
		WHERE about_page_id = $1 AND language = $2
	`, ID, lang, published)
	return requireOneRow(res, err)
}

func (r *Repository) DeleteTranslation(ctx context.Context, q database.Querier, lang translation.Language) error {
	res, err := q.ExecContext(ctx, `DELETE FROM about_page_translations WHERE about_page_id = $1 AND language = $2`, ID, lang)
	return requireOneRow(res, err)
}

// ClearTranslatedAlts empties the translated alt texts and returns the
// languages that had one.
func (r *Repository) ClearTranslatedAlts(ctx context.Context, q database.Querier) ([]translation.Language, error) {
	rows, err := q.QueryContext(ctx, `
		UPDATE about_page_translations
		SET photo_alt = '', updated_at = NOW()
		WHERE about_page_id = $1 AND photo_alt <> ''
		RETURNING language
	`, ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var langs []translation.Language
	for rows.Next() {
		var lang translation.Language
		if err := rows.Scan(&lang); err != nil {
			return nil, err
		}
		langs = append(langs, lang)
	}
	return langs, rows.Err()
}

func scanTranslation(row scanner) (*Translation, error) {
	tr := &Translation{}
	var labels []byte
	if err := row.Scan(&tr.Language, &tr.TextHTML, &labels, &tr.PhotoAlt, &tr.SourceHash, &tr.PublishedAt, &tr.CreatedAt, &tr.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(labels, &tr.StatsLabels); err != nil {
		return nil, fmt.Errorf("decode about page stats labels: %w", err)
	}
	if tr.StatsLabels == nil {
		tr.StatsLabels = []StatLabel{}
	}
	return tr, nil
}

package contactspage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

const selectContactsPage = `
	SELECT office_hours, office_note, directions_html, outreach_html, created_at, updated_at
	FROM contacts_page
	WHERE id = $1
`

const selectTranslations = `
	SELECT language, office_note, directions_html, outreach_html, source_hash, published_at, created_at, updated_at
	FROM contacts_page_translations
	WHERE contacts_page_id = $1
`

// Get reads the page row; sql.ErrNoRows means the migration did not run.
func (r *Repository) Get(ctx context.Context, q database.Querier) (*ContactsPage, error) {
	return scanContactsPage(q.QueryRowContext(ctx, selectContactsPage, ID))
}

// GetForUpdate locks the page row until the transaction ends, so concurrent
// edits of the page and its translations are serialized.
func (r *Repository) GetForUpdate(ctx context.Context, tx *sql.Tx) (*ContactsPage, error) {
	return scanContactsPage(tx.QueryRowContext(ctx, selectContactsPage+" FOR UPDATE", ID))
}

// Update writes the editable fields of the page and moves updated_at. The
// caller merges the sent fields into the locked row first, so unsent fields
// are written back unchanged.
func (r *Repository) Update(ctx context.Context, q database.Querier, p *ContactsPage) error {
	// A string (not []byte) keeps lib/pq from sending the JSON as bytea.
	hours, err := json.Marshal(p.OfficeHours)
	if err != nil {
		return fmt.Errorf("encode office hours: %w", err)
	}
	res, err := q.ExecContext(ctx, `
		UPDATE contacts_page
		SET office_hours = $2, office_note = $3, directions_html = $4, outreach_html = $5, updated_at = NOW()
		WHERE id = $1
	`, ID, string(hours), p.OfficeNote, p.DirectionsHTML, p.OutreachHTML)
	return requireOneRow(res, err)
}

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
	res, err := q.ExecContext(ctx, `
		INSERT INTO contacts_page_translations (contacts_page_id, language, office_note, directions_html, outreach_html, source_hash)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (contacts_page_id, language) DO UPDATE
		SET office_note = EXCLUDED.office_note, directions_html = EXCLUDED.directions_html, outreach_html = EXCLUDED.outreach_html,
			source_hash = EXCLUDED.source_hash, updated_at = NOW()
	`, ID, tr.Language, tr.OfficeNote, tr.DirectionsHTML, tr.OutreachHTML, tr.SourceHash)
	return requireOneRow(res, err)
}

// SetTranslationPublished publishes the translation now or unpublishes it.
func (r *Repository) SetTranslationPublished(ctx context.Context, q database.Querier, lang translation.Language, published bool) error {
	res, err := q.ExecContext(ctx, `
		UPDATE contacts_page_translations
		SET published_at = CASE WHEN $3::boolean THEN NOW() END, updated_at = NOW()
		WHERE contacts_page_id = $1 AND language = $2
	`, ID, lang, published)
	return requireOneRow(res, err)
}

func (r *Repository) DeleteTranslation(ctx context.Context, q database.Querier, lang translation.Language) error {
	res, err := q.ExecContext(ctx, `DELETE FROM contacts_page_translations WHERE contacts_page_id = $1 AND language = $2`, ID, lang)
	return requireOneRow(res, err)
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

func scanContactsPage(row scanner) (*ContactsPage, error) {
	p := &ContactsPage{NoteLanguage: translation.Czech}
	var hours []byte
	if err := row.Scan(&hours, &p.OfficeNote, &p.DirectionsHTML, &p.OutreachHTML, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(hours, &p.OfficeHours); err != nil {
		return nil, fmt.Errorf("decode office hours: %w", err)
	}
	if p.OfficeHours == nil {
		p.OfficeHours = []OfficeHours{}
	}
	return p, nil
}

func scanTranslation(row scanner) (*Translation, error) {
	tr := &Translation{}
	if err := row.Scan(&tr.Language, &tr.OfficeNote, &tr.DirectionsHTML, &tr.OutreachHTML, &tr.SourceHash, &tr.PublishedAt, &tr.CreatedAt, &tr.UpdatedAt); err != nil {
		return nil, err
	}
	return tr, nil
}

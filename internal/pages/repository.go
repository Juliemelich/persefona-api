package pages

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

// ------------------------------------------------------------------ pages

const pageColumns = `
	p.id, p.system_key, p.slug, p.title, p.lead, p.content_html, p.effective_on,
	ARRAY(SELECT i.placement FROM placement_items i WHERE i.page_id = p.id ORDER BY i.placement),
	p.published_at, p.first_published_at, p.created_at, p.updated_at
`

const selectPage = `SELECT ` + pageColumns + ` FROM pages p `

// ListPages returns every non-deleted page by title.
func (r *Repository) ListPages(ctx context.Context, q database.Querier) ([]*Page, error) {
	return collect(ctx, q, scanPage, selectPage+`WHERE p.deleted_at IS NULL ORDER BY lower(p.title), p.id`)
}

// ListPublishedPages returns every published page by title.
func (r *Repository) ListPublishedPages(ctx context.Context, q database.Querier) ([]*Page, error) {
	return collect(ctx, q, scanPage, selectPage+`
		WHERE p.deleted_at IS NULL AND p.published_at IS NOT NULL ORDER BY lower(p.title), p.id
	`)
}

// GetPage returns sql.ErrNoRows for missing and soft-deleted pages.
func (r *Repository) GetPage(ctx context.Context, q database.Querier, id int) (*Page, error) {
	return r.withDocuments(ctx, q, selectPage+`WHERE p.id = $1 AND p.deleted_at IS NULL`, id)
}

func (r *Repository) GetPublishedPage(ctx context.Context, q database.Querier, slug string) (*Page, error) {
	return r.withDocuments(ctx, q, selectPage+`WHERE p.slug = $1 AND p.deleted_at IS NULL AND p.published_at IS NOT NULL`, slug)
}

// LockPage locks the non-deleted page row until the transaction ends. The
// placements and attachments are read after the lock is granted, so they
// include changes committed while it was awaited.
func (r *Repository) LockPage(ctx context.Context, tx *sql.Tx, id int) (*Page, error) {
	if err := tx.QueryRowContext(ctx, `SELECT id FROM pages WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&id); err != nil {
		return nil, err
	}
	return r.GetPage(ctx, tx, id)
}

func (r *Repository) withDocuments(ctx context.Context, q database.Querier, query string, arg any) (*Page, error) {
	page, err := scanPage(q.QueryRowContext(ctx, query, arg))
	if err != nil {
		return nil, err
	}
	page.Documents, err = collect(ctx, q, scanDocument, `
		SELECT `+documentColumns+`
		FROM page_documents pd JOIN documents d ON d.id = pd.document_id
		WHERE pd.page_id = $1 AND d.deleted_at IS NULL
		ORDER BY pd.position
	`, page.ID)
	return page, err
}

func (r *Repository) CreatePage(ctx context.Context, q database.Querier, authorID int, slug string, in PageInput) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO pages (author_id, slug, title, lead, content_html, effective_on)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id
	`, authorID, slug, in.Title, in.Lead, in.ContentHTML, in.EffectiveOn).Scan(&id)
	return id, err
}

func (r *Repository) UpdatePage(ctx context.Context, q database.Querier, id int, slug string, in PageInput) error {
	return updateOne(ctx, q, `
		UPDATE pages SET slug = $2, title = $3, lead = $4, content_html = $5, effective_on = $6, updated_at = NOW()
		WHERE id = $1
	`, id, slug, in.Title, in.Lead, in.ContentHTML, in.EffectiveOn)
}

func (r *Repository) PublishPage(ctx context.Context, q database.Querier, id int) error {
	return updateOne(ctx, q, `
		UPDATE pages SET published_at = NOW(), first_published_at = COALESCE(first_published_at, NOW()), updated_at = NOW()
		WHERE id = $1
	`, id)
}

func (r *Repository) UnpublishPage(ctx context.Context, q database.Querier, id int) error {
	return updateOne(ctx, q, `UPDATE pages SET published_at = NULL, updated_at = NOW() WHERE id = $1`, id)
}

// DeletePage soft-deletes a page and releases its attachments, so the
// documents do not stay in use by a page nobody can see.
func (r *Repository) DeletePage(ctx context.Context, q database.Querier, id int) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM page_documents WHERE page_id = $1`, id); err != nil {
		return err
	}
	return updateOne(ctx, q, `UPDATE pages SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
}

// TakenSlugs returns every slug, deleted pages included, that equals base or
// starts with "base-", ignoring the page excludeID. base only contains
// [a-z0-9-], so it has no LIKE wildcards to escape.
func (r *Repository) TakenSlugs(ctx context.Context, q database.Querier, base string, excludeID int) ([]string, error) {
	return collect(ctx, q, func(row scanner) (string, error) {
		var slug string
		err := row.Scan(&slug)
		return slug, err
	}, `SELECT slug FROM pages WHERE (slug = $1 OR slug LIKE $2) AND id <> $3`, base, base+"-%", excludeID)
}

// SetPageDocuments makes ids the attachments of the page in this order. The
// unique position is checked at commit, so positions can be swapped.
func (r *Repository) SetPageDocuments(ctx context.Context, q database.Querier, pageID int, ids []int) error {
	if _, err := q.ExecContext(ctx, `
		DELETE FROM page_documents WHERE page_id = $1 AND NOT (document_id = ANY($2))
	`, pageID, pq.Array(ids)); err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `
		INSERT INTO page_documents (page_id, document_id, position)
		SELECT $1, ids.id, ids.ord - 1 FROM unnest($2::int[]) WITH ORDINALITY AS ids (id, ord)
		ON CONFLICT (page_id, document_id) DO UPDATE SET position = EXCLUDED.position
	`, pageID, pq.Array(ids)); err != nil {
		return err
	}
	return updateOne(ctx, q, `UPDATE pages SET updated_at = NOW() WHERE id = $1`, pageID)
}

// ShareLockPages returns which of ids are non-deleted pages and keeps them
// from being deleted until the transaction ends.
func (r *Repository) ShareLockPages(ctx context.Context, tx *sql.Tx, ids []int) ([]int, error) {
	return collect(ctx, tx, scanID, `
		SELECT id FROM pages WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY id FOR SHARE
	`, pq.Array(ids))
}

// -------------------------------------------------------------- documents

const documentColumns = `
	d.id, d.title, d.language, d.file_key, d.file_size_bytes, d.file_sha256,
	ARRAY(SELECT i.placement FROM placement_items i WHERE i.document_id = d.id ORDER BY i.placement),
	d.published_at, d.created_at, d.updated_at
`

const selectDocument = `SELECT ` + documentColumns + ` FROM documents d `

// ListDocuments returns every non-deleted document by title with the pages
// it is attached to.
func (r *Repository) ListDocuments(ctx context.Context, q database.Querier) ([]*Document, error) {
	list, err := collect(ctx, q, scanDocument, selectDocument+`WHERE d.deleted_at IS NULL ORDER BY lower(d.title), d.id`)
	if err != nil {
		return nil, err
	}
	return list, r.loadUsage(ctx, q, list)
}

// GetDocument returns sql.ErrNoRows for missing and soft-deleted documents.
func (r *Repository) GetDocument(ctx context.Context, q database.Querier, id int) (*Document, error) {
	doc, err := scanDocument(q.QueryRowContext(ctx, selectDocument+`WHERE d.id = $1 AND d.deleted_at IS NULL`, id))
	if err != nil {
		return nil, err
	}
	return doc, r.loadUsage(ctx, q, []*Document{doc})
}

// LockDocument is LockPage for documents.
func (r *Repository) LockDocument(ctx context.Context, tx *sql.Tx, id int) (*Document, error) {
	if err := tx.QueryRowContext(ctx, `SELECT id FROM documents WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&id); err != nil {
		return nil, err
	}
	return r.GetDocument(ctx, tx, id)
}

// loadUsage fills UsedInPages of list.
func (r *Repository) loadUsage(ctx context.Context, q database.Querier, list []*Document) error {
	byID := make(map[int]*Document, len(list))
	ids := make([]int, 0, len(list))
	for _, doc := range list {
		byID[doc.ID] = doc
		ids = append(ids, doc.ID)
	}
	type usage struct {
		documentID int
		page       PageRef
	}
	used, err := collect(ctx, q, func(row scanner) (usage, error) {
		var u usage
		var publishedAt *time.Time
		err := row.Scan(&u.documentID, &u.page.ID, &u.page.Title, &publishedAt)
		u.page.Status = statusOf(publishedAt)
		return u, err
	}, `
		SELECT pd.document_id, p.id, p.title, p.published_at
		FROM page_documents pd JOIN pages p ON p.id = pd.page_id
		WHERE pd.document_id = ANY($1) AND p.deleted_at IS NULL
		ORDER BY lower(p.title), p.id
	`, pq.Array(ids))
	if err != nil {
		return err
	}
	for _, u := range used {
		byID[u.documentID].UsedInPages = append(byID[u.documentID].UsedInPages, u.page)
	}
	return nil
}

func (r *Repository) CreateDocument(ctx context.Context, q database.Querier, authorID int, in DocumentInput) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO documents (author_id, title, language) VALUES ($1, $2, $3) RETURNING id
	`, authorID, in.Title, in.Language).Scan(&id)
	return id, err
}

func (r *Repository) UpdateDocument(ctx context.Context, q database.Querier, id int, in DocumentInput) error {
	return updateOne(ctx, q, `UPDATE documents SET title = $2, language = $3, updated_at = NOW() WHERE id = $1`, id, in.Title, in.Language)
}

// SetDocumentFile points the document at a newly stored file.
func (r *Repository) SetDocumentFile(ctx context.Context, q database.Querier, id int, key string, size int64, sha256 string) error {
	return updateOne(ctx, q, `
		UPDATE documents SET file_key = $2, file_size_bytes = $3, file_sha256 = $4, updated_at = NOW() WHERE id = $1
	`, id, key, size, sha256)
}

func (r *Repository) PublishDocument(ctx context.Context, q database.Querier, id int) error {
	return updateOne(ctx, q, `UPDATE documents SET published_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
}

func (r *Repository) UnpublishDocument(ctx context.Context, q database.Querier, id int) error {
	return updateOne(ctx, q, `UPDATE documents SET published_at = NULL, updated_at = NOW() WHERE id = $1`, id)
}

func (r *Repository) DeleteDocument(ctx context.Context, q database.Querier, id int) error {
	return updateOne(ctx, q, `UPDATE documents SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
}

// ShareLockDocuments is ShareLockPages for documents.
func (r *Repository) ShareLockDocuments(ctx context.Context, tx *sql.Tx, ids []int) ([]int, error) {
	return collect(ctx, tx, scanID, `
		SELECT id FROM documents WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY id FOR SHARE
	`, pq.Array(ids))
}

// FindPublishedDocumentByFileKey returns the published, non-deleted document
// whose current file is key, or sql.ErrNoRows.
func (r *Repository) FindPublishedDocumentByFileKey(ctx context.Context, q database.Querier, key string) (*Document, error) {
	return scanDocument(q.QueryRowContext(ctx, selectDocument+`
		WHERE d.file_key = $1 AND d.published_at IS NOT NULL AND d.deleted_at IS NULL
	`, key))
}

// ------------------------------------------------------------- placements

// ListPlacement returns the items of a placement in order, drafts included.
func (r *Repository) ListPlacement(ctx context.Context, q database.Querier, placement string) ([]*PlacementItem, error) {
	pages, err := collect(ctx, q, scanPage, selectPage+`
		JOIN placement_items i ON i.page_id = p.id WHERE i.placement = $1 AND p.deleted_at IS NULL
	`, placement)
	if err != nil {
		return nil, err
	}
	documents, err := collect(ctx, q, scanDocument, selectDocument+`
		JOIN placement_items i ON i.document_id = d.id WHERE i.placement = $1 AND d.deleted_at IS NULL
	`, placement)
	if err != nil {
		return nil, err
	}
	byRef := make(map[ItemRef]*PlacementItem, len(pages)+len(documents))
	for _, p := range pages {
		byRef[ItemRef{KindPage, p.ID}] = &PlacementItem{Page: p}
	}
	for _, d := range documents {
		byRef[ItemRef{KindDocument, d.ID}] = &PlacementItem{Document: d}
	}
	refs, err := collect(ctx, q, func(row scanner) (ItemRef, error) {
		var pageID, documentID sql.NullInt64
		err := row.Scan(&pageID, &documentID)
		if pageID.Valid {
			return ItemRef{KindPage, int(pageID.Int64)}, err
		}
		return ItemRef{KindDocument, int(documentID.Int64)}, err
	}, `SELECT page_id, document_id FROM placement_items WHERE placement = $1 ORDER BY position`, placement)
	if err != nil {
		return nil, err
	}
	items := make([]*PlacementItem, 0, len(refs))
	for _, ref := range refs {
		// An item changed between the queries is left out.
		if item, ok := byRef[ref]; ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// LockPlacement serializes changes of one placement until the transaction
// ends; it has no row of its own to lock.
func (r *Repository) LockPlacement(ctx context.Context, tx *sql.Tx, placement string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "persefona:placement:"+placement)
	return err
}

// SetPlacement replaces the items of the placement.
func (r *Repository) SetPlacement(ctx context.Context, q database.Querier, placement string, refs []ItemRef) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM placement_items WHERE placement = $1`, placement); err != nil {
		return err
	}
	for position, ref := range refs {
		var pageID, documentID *int
		if ref.Kind == KindPage {
			pageID = &ref.ID
		} else {
			documentID = &ref.ID
		}
		if _, err := q.ExecContext(ctx, `
			INSERT INTO placement_items (placement, page_id, document_id, position) VALUES ($1, $2, $3, $4)
		`, placement, pageID, documentID, position); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------- helpers

type scanner interface {
	Scan(dest ...any) error
}

// collect runs a query and scans every row. It never returns a nil slice
// without an error.
func collect[T any](ctx context.Context, q database.Querier, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func scanID(row scanner) (int, error) {
	var id int
	err := row.Scan(&id)
	return id, err
}

func scanPage(row scanner) (*Page, error) {
	p := &Page{}
	err := row.Scan(&p.ID, &p.SystemKey, &p.Slug, &p.Title, &p.Lead, &p.ContentHTML, &p.EffectiveOn,
		pq.Array(&p.Placements), &p.PublishedAt, &p.FirstPublishedAt, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func scanDocument(row scanner) (*Document, error) {
	d := &Document{UsedInPages: []PageRef{}}
	var language string
	err := row.Scan(&d.ID, &d.Title, &language, &d.FileKey, &d.FileSizeBytes, &d.FileSHA256,
		pq.Array(&d.Placements), &d.PublishedAt, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	d.Language = translation.Language(language)
	return d, nil
}

// updateOne runs an UPDATE and maps one that matched no row to
// sql.ErrNoRows.
func updateOne(ctx context.Context, q database.Querier, query string, args ...any) error {
	res, err := q.ExecContext(ctx, query, args...)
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

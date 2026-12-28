package pages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
)

const (
	pqUniqueViolation = "23505"
	slugUniqueIndex   = "uq_pages_slug"
	// maxSlugAttempts bounds retries after concurrent slug conflicts.
	maxSlugAttempts = 3

	// cleanupTimeout bounds best-effort object deletion, which runs detached
	// from the request context so a disconnecting client cannot skip it.
	cleanupTimeout = 30 * time.Second

	pdfContentType = "application/pdf"
)

// FileStore is the object storage of the PDFs; *storage.S3Store implements
// it. Its errors must not contain secrets.
type FileStore interface {
	PutStream(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
}

// txRunner runs fn in a transaction: commit on nil, rollback on error.
type txRunner func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error

// Service manages pages, documents and placements. Every mutation writes its
// audit event in the same transaction.
type Service struct {
	q        database.Querier
	runTx    txRunner
	repo     *Repository
	auditSvc audit.Logger
	files    FileStore
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{
		q: db,
		runTx: func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
			return database.InTx(ctx, db, fn)
		},
		repo:     NewRepository(),
		auditSvc: auditSvc,
	}
}

// WithFileStore enables file uploads and the cleanup of stored files.
// Without a store, uploads fail with ErrStorageUnavailable and everything
// else works.
func (s *Service) WithFileStore(store FileStore) *Service {
	s.files = store
	return s
}

// inTx is database.InTxResult over the service's transaction runner.
func inTx[T any](ctx context.Context, s *Service, fn func(ctx context.Context, tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		out, err = fn(ctx, tx)
		return err
	})
	return out, err
}

// mapNoRows turns sql.ErrNoRows into notFound.
func mapNoRows[T any](v T, err, notFound error) (T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		err = notFound
	}
	return v, err
}

// ------------------------------------------------------------------ pages

func (s *Service) ListPublishedPages(ctx context.Context) ([]*Page, error) {
	return s.repo.ListPublishedPages(ctx, s.q)
}

// GetPublishedPage returns a published page with its published attachments.
func (s *Service) GetPublishedPage(ctx context.Context, slug string) (*Page, error) {
	page, err := s.repo.GetPublishedPage(ctx, s.q, slug)
	if err != nil {
		return mapNoRows[*Page](nil, err, ErrPageNotFound)
	}
	page.Documents = slices.DeleteFunc(page.Documents, func(d *Document) bool { return d.PublishedAt == nil })
	return page, nil
}

func (s *Service) ListPages(ctx context.Context) ([]*Page, error) {
	return s.repo.ListPages(ctx, s.q)
}

func (s *Service) GetPage(ctx context.Context, id int) (*Page, error) {
	page, err := s.repo.GetPage(ctx, s.q, id)
	return mapNoRows(page, err, ErrPageNotFound)
}

// CreatePage stores a draft with a slug from its title and logs page_created.
// in must come from ParsePageRequest.
func (s *Service) CreatePage(ctx context.Context, actorID int, in PageInput) (*Page, error) {
	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		slug, err := s.freeSlug(ctx, tx, in.Title, 0)
		if err != nil {
			return nil, err
		}
		id, err := s.repo.CreatePage(ctx, tx, actorID, slug, in)
		if err != nil {
			return nil, err
		}
		if err := s.logPage(ctx, tx, actorID, id, audit.PageCreated, nil); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

// UpdatePage replaces the texts of a page under a row lock and logs
// page_updated with the names of the changed fields; a change of nothing logs
// nothing. A published page must stay publishable. The slug follows the title
// until the first publication; a system page keeps its slug always.
func (s *Service) UpdatePage(ctx context.Context, actorID, id int, in PageInput) (*Page, error) {
	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		current, err := s.lockPage(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if current.PublishedAt != nil {
			if err := in.publishable(); err != nil {
				return nil, err
			}
		}
		changed := changedPageFields(current, in)
		if len(changed) == 0 {
			return current, nil
		}
		slug := current.Slug
		if in.Title != current.Title && current.SystemKey == nil && current.FirstPublishedAt == nil {
			if slug, err = s.freeSlug(ctx, tx, in.Title, id); err != nil {
				return nil, err
			}
		}
		if err := s.repo.UpdatePage(ctx, tx, id, slug, in); err != nil {
			return nil, err
		}
		if err := s.logPage(ctx, tx, actorID, id, audit.PageUpdated, audit.Metadata{
			"changed_fields": changed,
			"slug_changed":   slug != current.Slug,
		}); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

// changedPageFields lists the names (never the values) of changed fields.
func changedPageFields(before *Page, after PageInput) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("title", before.Title != after.Title)
	add("lead", before.Lead != after.Lead)
	add("content_html", before.ContentHTML != after.ContentHTML)
	add("effective_on", formatDate(before.EffectiveOn) != formatDate(after.EffectiveOn))
	return fields
}

func formatDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(dateLayout)
}

// PublishPage publishes a draft with a title, a lead and a text, none of them
// a working text.
func (s *Service) PublishPage(ctx context.Context, actorID, id int) (*Page, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		page, err := s.lockPage(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if page.PublishedAt != nil {
			return nil, ErrPageAlreadyPublished
		}
		if err := (PageInput{Title: page.Title, Lead: page.Lead, ContentHTML: page.ContentHTML}).publishable(); err != nil {
			return nil, err
		}
		if err := s.repo.PublishPage(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logPage(ctx, tx, actorID, id, audit.PagePublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

// UnpublishPage turns a published page back into a draft. It stays in its
// placements and disappears from them on the website.
func (s *Service) UnpublishPage(ctx context.Context, actorID, id int) (*Page, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		page, err := s.lockPage(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if page.PublishedAt == nil {
			return nil, ErrPageNotPublished
		}
		if err := s.repo.UnpublishPage(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logPage(ctx, tx, actorID, id, audit.PageUnpublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

// DeletePage soft-deletes a page that is not a system page and not in any
// placement, and releases its attachments. Its slug stays reserved.
func (s *Service) DeletePage(ctx context.Context, actorID, id int) error {
	return s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		page, err := s.lockPage(ctx, tx, id)
		if err != nil {
			return err
		}
		if page.SystemKey != nil {
			return ErrSystemPage
		}
		if len(page.Placements) > 0 {
			return ErrPageInUse
		}
		if err := s.repo.DeletePage(ctx, tx, id); err != nil {
			return err
		}
		return s.logPage(ctx, tx, actorID, id, audit.PageDeleted, audit.Metadata{
			"was_published":     page.PublishedAt != nil,
			"removed_documents": len(page.Documents),
		})
	})
}

// SetPageDocuments makes ids the attachments of the page in this order and
// logs page_documents_changed with {added, removed, reordered, ids}. An
// unchanged list logs nothing. ids must come from ParseDocumentIDs.
func (s *Service) SetPageDocuments(ctx context.Context, actorID, id int, ids []int) (*Page, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		page, err := s.lockPage(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		found, err := s.repo.ShareLockDocuments(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		l := &errorList{}
		for i, documentID := range ids {
			if !slices.Contains(found, documentID) {
				l.add("document_ids["+strconv.Itoa(i)+"]", msgDocumentNotFound)
			}
		}
		if err := l.err(); err != nil {
			return nil, err
		}

		before := make([]int, 0, len(page.Documents))
		for _, d := range page.Documents {
			before = append(before, d.ID)
		}
		change := diff(before, ids)
		if !change.any() {
			return page, nil
		}
		if err := s.repo.SetPageDocuments(ctx, tx, id, ids); err != nil {
			return nil, err
		}
		if err := s.logPage(ctx, tx, actorID, id, audit.PageDocumentsChanged, audit.Metadata{
			"added":     change.added,
			"removed":   change.removed,
			"reordered": change.reordered,
			"ids":       ids,
		}); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

func (s *Service) lockPage(ctx context.Context, tx *sql.Tx, id int) (*Page, error) {
	page, err := s.repo.LockPage(ctx, tx, id)
	return mapNoRows(page, err, ErrPageNotFound)
}

func (s *Service) freeSlug(ctx context.Context, tx *sql.Tx, title string, excludeID int) (string, error) {
	base := baseSlug(title)
	taken, err := s.repo.TakenSlugs(ctx, tx, base, excludeID)
	if err != nil {
		return "", err
	}
	return nextFreeSlug(base, taken), nil
}

// withSlugRetry retries the whole transaction when a concurrent one claimed
// the same slug, as for articles.
func (s *Service) withSlugRetry(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) (*Page, error)) (*Page, error) {
	for range maxSlugAttempts {
		page, err := inTx(ctx, s, fn)
		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != pqUniqueViolation || pqErr.Constraint != slugUniqueIndex {
			return page, err
		}
	}
	return nil, ErrSlugConflict
}

func (s *Service) logPage(ctx context.Context, q database.Querier, actorID, id int, action audit.Action, metadata audit.Metadata) error {
	return s.log(ctx, q, actorID, audit.SubjectPage, audit.Page, &id, action, metadata)
}

func (s *Service) log(ctx context.Context, q database.Querier, actorID int, subject audit.SubjectType, entity audit.Entity, id *int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: subject,
		SubjectID:   id,
		Action:      action,
		Entity:      entity,
		EntityID:    id,
		Metadata:    metadata,
	})
	return err
}

// ------------------------------------------------------------- placements

// GetPlacement returns everything in a placement in order, drafts included.
func (s *Service) GetPlacement(ctx context.Context, placement string) ([]*PlacementItem, error) {
	if !slices.Contains(placements, placement) {
		return nil, ErrPlacementNotFound
	}
	return s.repo.ListPlacement(ctx, s.q, placement)
}

// GetPublishedPlacement returns the published items of a placement in order.
func (s *Service) GetPublishedPlacement(ctx context.Context, placement string) ([]*PlacementItem, error) {
	items, err := s.GetPlacement(ctx, placement)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(i *PlacementItem) bool {
		return (i.Page != nil && i.Page.PublishedAt == nil) || (i.Document != nil && i.Document.PublishedAt == nil)
	}), nil
}

// SetPlacement makes refs the content of the placement in this order and logs
// placement_changed. An unchanged list logs nothing. refs must come from
// ParsePlacementItems.
func (s *Service) SetPlacement(ctx context.Context, actorID int, placement string, refs []ItemRef) ([]*PlacementItem, error) {
	if !slices.Contains(placements, placement) {
		return nil, ErrPlacementNotFound
	}
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) ([]*PlacementItem, error) {
		if err := s.repo.LockPlacement(ctx, tx, placement); err != nil {
			return nil, err
		}
		if err := s.requireItems(ctx, tx, refs); err != nil {
			return nil, err
		}
		before, err := s.placementRefs(ctx, tx, placement)
		if err != nil {
			return nil, err
		}
		if err := s.savePlacement(ctx, tx, actorID, placement, before, refs); err != nil {
			return nil, err
		}
		return s.repo.ListPlacement(ctx, tx, placement)
	})
}

// SetPagePlacements makes names the places that link to the page. A new link
// goes to the end of its place; the order of everything else is kept. Every
// changed place logs placement_changed. names must come from ParsePlacements.
func (s *Service) SetPagePlacements(ctx context.Context, actorID, id int, names []string) (*Page, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Page, error) {
		if err := s.setItemPlacements(ctx, tx, actorID, ItemRef{KindPage, id}, names); err != nil {
			return nil, err
		}
		return s.repo.GetPage(ctx, tx, id)
	})
}

// SetDocumentPlacements is SetPagePlacements for documents.
func (s *Service) SetDocumentPlacements(ctx context.Context, actorID, id int, names []string) (*Document, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		if err := s.setItemPlacements(ctx, tx, actorID, ItemRef{KindDocument, id}, names); err != nil {
			return nil, err
		}
		return s.repo.GetDocument(ctx, tx, id)
	})
}

func (s *Service) setItemPlacements(ctx context.Context, tx *sql.Tx, actorID int, ref ItemRef, names []string) error {
	// Always all places in the same order and before the record, so that
	// concurrent changes wait for each other instead of deadlocking.
	for _, placement := range placements {
		if err := s.repo.LockPlacement(ctx, tx, placement); err != nil {
			return err
		}
	}
	lock, notFound := s.repo.ShareLockPages, ErrPageNotFound
	if ref.Kind == KindDocument {
		lock, notFound = s.repo.ShareLockDocuments, ErrDocumentNotFound
	}
	if found, err := lock(ctx, tx, []int{ref.ID}); err != nil {
		return err
	} else if len(found) == 0 {
		return notFound
	}

	l := &errorList{}
	for _, placement := range placements {
		before, err := s.placementRefs(ctx, tx, placement)
		if err != nil {
			return err
		}
		index := slices.Index(names, placement)
		if slices.Contains(before, ref) == (index >= 0) {
			continue
		}
		after := slices.DeleteFunc(slices.Clone(before), func(other ItemRef) bool { return other == ref })
		if index >= 0 {
			if len(before) >= maxPlacementItems {
				l.add(fmt.Sprintf("placements[%d]", index), fmt.Sprintf(msgTooManyFormat, maxPlacementItems))
				continue
			}
			after = append(after, ref)
		}
		if err := s.savePlacement(ctx, tx, actorID, placement, before, after); err != nil {
			return err
		}
	}
	return l.err()
}

func (s *Service) placementRefs(ctx context.Context, tx *sql.Tx, placement string) ([]ItemRef, error) {
	items, err := s.repo.ListPlacement(ctx, tx, placement)
	if err != nil {
		return nil, err
	}
	refs := make([]ItemRef, 0, len(items))
	for _, item := range items {
		refs = append(refs, item.Ref())
	}
	return refs, nil
}

// savePlacement stores and logs a changed list; an unchanged one does
// nothing.
func (s *Service) savePlacement(ctx context.Context, tx *sql.Tx, actorID int, placement string, before, after []ItemRef) error {
	change := diff(before, after)
	if !change.any() {
		return nil
	}
	if err := s.repo.SetPlacement(ctx, tx, placement, after); err != nil {
		return err
	}
	return s.log(ctx, tx, actorID, audit.SubjectPlacement, audit.Placement, nil, audit.PlacementChanged, audit.Metadata{
		"placement": placement,
		"added":     auditRefs(change.added),
		"removed":   auditRefs(change.removed),
		"reordered": change.reordered,
		"ids":       auditRefs(after),
	})
}

// requireItems checks that every item exists and keeps it from being deleted
// until the transaction ends.
func (s *Service) requireItems(ctx context.Context, tx *sql.Tx, refs []ItemRef) error {
	var pageIDs, documentIDs []int
	for _, ref := range refs {
		if ref.Kind == KindPage {
			pageIDs = append(pageIDs, ref.ID)
		} else {
			documentIDs = append(documentIDs, ref.ID)
		}
	}
	foundPages, err := s.repo.ShareLockPages(ctx, tx, pageIDs)
	if err != nil {
		return err
	}
	foundDocuments, err := s.repo.ShareLockDocuments(ctx, tx, documentIDs)
	if err != nil {
		return err
	}
	l := &errorList{}
	for i, ref := range refs {
		found := foundDocuments
		if ref.Kind == KindPage {
			found = foundPages
		}
		if !slices.Contains(found, ref.ID) {
			l.add("items["+strconv.Itoa(i)+"]", notFoundMessage(ref.Kind))
		}
	}
	return l.err()
}

// auditRefs renders items as page:<id> and document:<id>.
func auditRefs(refs []ItemRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, string(ref.Kind)+":"+strconv.Itoa(ref.ID))
	}
	return out
}

// deleteObject best-effort deletes key, logging failures without failing
// the caller.
func (s *Service) deleteObject(ctx context.Context, key *string, logMessage string) {
	if key == nil || s.files == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := s.files.Delete(ctx, *key); err != nil {
		slog.With("service", "pages").With("error", err).Warn(logMessage)
	}
}

var _ files.Lookup = (*Service)(nil)

package pages

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/files"
)

func (s *Service) ListDocuments(ctx context.Context) ([]*Document, error) {
	return s.repo.ListDocuments(ctx, s.q)
}

func (s *Service) GetDocument(ctx context.Context, id int) (*Document, error) {
	doc, err := s.repo.GetDocument(ctx, s.q, id)
	return mapNoRows(doc, err, ErrDocumentNotFound)
}

// LookupFile implements files.Lookup for GET /files/documents/*: only the
// current file of a published, non-deleted document is public. Drafts are
// opened by staff through the admin file route.
func (s *Service) LookupFile(ctx context.Context, key string) (*files.FileInfo, error) {
	doc, err := s.repo.FindPublishedDocumentByFileKey(ctx, s.q, key)
	if err != nil {
		return mapNoRows[*files.FileInfo](nil, err, files.ErrFileNotFound)
	}
	return fileInfo(doc), nil
}

func fileInfo(doc *Document) *files.FileInfo {
	info := &files.FileInfo{DownloadName: doc.DownloadName()}
	if doc.FileSHA256 != nil {
		info.SHA256 = *doc.FileSHA256
	}
	return info
}

// CreateDocument stores a draft without a file and logs document_created.
// in must come from ParseDocumentRequest.
func (s *Service) CreateDocument(ctx context.Context, actorID int, in DocumentInput) (*Document, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		id, err := s.repo.CreateDocument(ctx, tx, actorID, in)
		if err != nil {
			return nil, err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentCreated, audit.Metadata{"language": string(in.Language)}); err != nil {
			return nil, err
		}
		return s.repo.GetDocument(ctx, tx, id)
	})
}

// UpdateDocument changes the title and language under a row lock and logs
// document_updated with the names of the changed fields; a change of nothing
// logs nothing.
func (s *Service) UpdateDocument(ctx context.Context, actorID, id int, in DocumentInput) (*Document, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		current, err := s.lockDocument(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if current.PublishedAt != nil {
			if err := in.publishable(); err != nil {
				return nil, err
			}
		}
		changed := []string{}
		if in.Title != current.Title {
			changed = append(changed, "title")
		}
		if in.Language != current.Language {
			changed = append(changed, "language")
		}
		if len(changed) == 0 {
			return current, nil
		}
		if err := s.repo.UpdateDocument(ctx, tx, id, in); err != nil {
			return nil, err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentUpdated, audit.Metadata{"changed_fields": changed}); err != nil {
			return nil, err
		}
		return s.repo.GetDocument(ctx, tx, id)
	})
}

// CheckUpload fails fast, before the upload body is read, when the document
// does not exist or files cannot be stored.
func (s *Service) CheckUpload(ctx context.Context, id int) error {
	if s.files == nil {
		return ErrStorageUnavailable
	}
	_, err := s.GetDocument(ctx, id)
	return err
}

// SetDocumentFile stores a checked PDF under a fresh key and then, in one
// transaction, points the document at it and logs document_file_uploaded with
// {replaced, size_bytes}. The new file replaces the old one everywhere the
// document is used, at once for a published document.
//
// Consistency as for annual reports: the new object is written before the
// transaction and deleted again if it fails; the previous object is deleted
// only after a confirmed commit, and nothing is deleted when the commit
// outcome is unknown.
func (s *Service) SetDocumentFile(ctx context.Context, actorID, id int, pdf PDF) (*Document, error) {
	if err := s.CheckUpload(ctx, id); err != nil {
		return nil, err
	}

	key := files.NewDocumentKey(id)
	if err := s.files.PutStream(ctx, key, pdf.Reader(), pdf.Size(), pdfContentType); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// A failed upload stores nothing; minio-go aborts multipart uploads.
			return nil, ctxErr
		}
		slog.With("service", "pages").With("error", err).Error("failed to store document file")
		return nil, ErrStorageUnavailable
	}

	var previous *string
	txDone := false
	doc, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		locked, err := s.lockDocument(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		previous = locked.FileKey

		if err := s.repo.SetDocumentFile(ctx, tx, id, key, pdf.Size(), pdf.SHA256()); err != nil {
			return nil, err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentFileUploaded, audit.Metadata{
			"replaced":   previous != nil,
			"size_bytes": pdf.Size(),
		}); err != nil {
			return nil, err
		}
		doc, err := s.repo.GetDocument(ctx, tx, id)
		txDone = err == nil
		return doc, err
	})
	if err != nil {
		if txDone {
			slog.With("service", "pages").Error("file commit outcome unknown; keeping the uploaded object")
		} else {
			s.deleteObject(ctx, &key, "failed to remove the file of a failed upload")
		}
		return nil, err
	}

	s.deleteObject(ctx, previous, "failed to delete the previous document file")
	return doc, nil
}

// PublishDocument publishes a draft that has a file and no working text
// marker in its title.
func (s *Service) PublishDocument(ctx context.Context, actorID, id int) (*Document, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		doc, err := s.lockDocument(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if doc.PublishedAt != nil {
			return nil, ErrDocumentPublished
		}
		if doc.FileKey == nil {
			return nil, fieldError(files.UploadFormField, msgFileRequired)
		}
		if err := (DocumentInput{Title: doc.Title}).publishable(); err != nil {
			return nil, err
		}
		if err := s.repo.PublishDocument(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentPublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetDocument(ctx, tx, id)
	})
}

// UnpublishDocument turns a published document back into a draft: its file
// stops being served and it disappears from every page and placement on the
// website, where it stays assigned.
func (s *Service) UnpublishDocument(ctx context.Context, actorID, id int) (*Document, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Document, error) {
		doc, err := s.lockDocument(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if doc.PublishedAt == nil {
			return nil, ErrDocumentNotPublished
		}
		if err := s.repo.UnpublishDocument(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentUnpublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetDocument(ctx, tx, id)
	})
}

// DeleteDocument soft-deletes a document no page or placement uses and, after
// the commit, deletes its stored file.
func (s *Service) DeleteDocument(ctx context.Context, actorID, id int) error {
	var fileKey *string
	txDone := false
	err := s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		doc, err := s.lockDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(doc.UsedInPages) > 0 || len(doc.Placements) > 0 {
			return ErrDocumentInUse
		}
		if err := s.repo.DeleteDocument(ctx, tx, id); err != nil {
			return err
		}
		if err := s.logDocument(ctx, tx, actorID, id, audit.DocumentDeleted, audit.Metadata{
			"was_published": doc.PublishedAt != nil,
		}); err != nil {
			return err
		}
		fileKey = doc.FileKey
		txDone = true
		return nil
	})
	if err != nil {
		if txDone {
			slog.With("service", "pages").Error("delete commit outcome unknown; keeping the stored file")
		}
		return err
	}
	s.deleteObject(ctx, fileKey, "failed to delete the file of a deleted document")
	return nil
}

func (s *Service) lockDocument(ctx context.Context, tx *sql.Tx, id int) (*Document, error) {
	doc, err := s.repo.LockDocument(ctx, tx, id)
	return mapNoRows(doc, err, ErrDocumentNotFound)
}

func (s *Service) logDocument(ctx context.Context, q database.Querier, actorID, id int, action audit.Action, metadata audit.Metadata) error {
	return s.log(ctx, q, actorID, audit.SubjectDocument, audit.Document, &id, action, metadata)
}

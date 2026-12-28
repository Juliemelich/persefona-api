package pages

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
)

// ListDocuments returns the document library for staff.
//
//	@Summary		List documents (admin)
//	@Description	Returns drafts and published documents by title, without paging. used_in lists the pages and places that link to the document.
//	@Tags			admin-documents
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminDocument]	"Documents retrieved"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents [get]
//	@Security		CookieAuth
func (h *Handlers) ListDocuments(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListDocuments(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list documents")
		return
	}
	items := make([]domain.AdminDocument, 0, len(list))
	for _, doc := range list {
		item, err := h.toAdminDocument(doc)
		if err != nil {
			renderInternalError(w, r, err, "failed to build document file URL")
			return
		}
		items = append(items, item)
	}
	renderData(w, r, http.StatusOK, items)
}

// GetDocument returns a document for staff.
//
//	@Summary		Get document (admin)
//	@Description	Returns a draft or published document with the pages and places that link to it. Missing and deleted documents are not found.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			id	path	integer	true	"Document ID"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"Document retrieved"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid document ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) GetDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	doc, err := h.service.GetDocument(r.Context(), id)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to get document")
}

// GetDocumentFile streams the PDF of a draft or published document to staff.
//
//	@Summary		Open document PDF (admin)
//	@Description	Streams the current PDF with the session cookie, so staff can open a draft that GET /files/{key} does not serve. Same headers as GET /files/{key}, but Cache-Control: no-store. A document without a file is not found.
//	@Tags			admin-documents
//	@Produce		application/pdf,json
//	@Param			id	path	integer	true	"Document ID"
//	@Success		200	{string}	string	"PDF bytes"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid document ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Document or file not found"
//	@Failure		503	{object}	domain.ErrorResponse	"File storage unavailable"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id}/file [get]
//	@Security		CookieAuth
func (h *Handlers) GetDocumentFile(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireStaff(w, r); !ok {
		return
	}
	id, ok := parseID(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	doc, err := h.service.GetDocument(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get document")
		return
	}
	if doc.FileKey == nil {
		renderMessage(w, r, http.StatusNotFound, "Document has no file.")
		return
	}
	if h.store == nil {
		renderServiceError(w, r, ErrStorageUnavailable, "")
		return
	}
	files.ServeFile(w, r, h.store, *doc.FileKey, fileInfo(doc), files.PrivateCacheControl)
}

// CreateDocument stores a new draft without a file.
//
//	@Summary		Create document draft (admin)
//	@Description	Creates a draft with a title (max. 120 characters) and the language of the PDF (cs by default). The PDF is uploaded separately with PUT /v1/admin/documents/{id}/file.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			request	body	domain.DocumentRequest	true	"Title and language of the PDF"
//	@Success		201	{object}	domain.Response[domain.AdminDocument]	"Draft created"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid request body or fields"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents [post]
//	@Security		CookieAuth
func (h *Handlers) CreateDocument(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, ParseDocumentRequest)
	if !ok {
		return
	}
	doc, err := h.service.CreateDocument(r.Context(), actorID, in)
	h.renderDocument(w, r, http.StatusCreated, doc, err, "failed to create document")
}

// UpdateDocument changes the title and language of a document.
//
//	@Summary		Update document (admin)
//	@Description	Replaces the title and language of a draft or published document. The title of a published document must not contain a working text marker.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Param			request	body	domain.DocumentRequest	true	"Title and language of the PDF"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"Document updated"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, request body or fields"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) UpdateDocument(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	in, ok := decode(w, r, ParseDocumentRequest)
	if !ok {
		return
	}
	doc, err := h.service.UpdateDocument(r.Context(), actorID, id, in)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to update document")
}

// UploadDocumentFile stores or replaces the PDF of a document.
//
//	@Summary		Upload document PDF (admin)
//	@Description	Accepts one PDF of at most 30 MiB in the multipart field "file", checked and stored as an annual report PDF. The file replaces the previous one everywhere the document is used, for a published document at once. File errors are 400 on file. At most two PDF uploads are processed at a time; further uploads wait.
//	@Tags			admin-documents
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Param			file	formData	file	true	"PDF, max 30 MiB, not encrypted"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"File uploaded"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, missing, invalid, encrypted or too large PDF, or interrupted upload"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		503	{object}	domain.ErrorResponse	"File storage unavailable"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id}/file [put]
//	@Security		CookieAuth
func (h *Handlers) UploadDocumentFile(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	// Cheap checks before the body is read.
	if err := h.service.CheckUpload(r.Context(), id); err != nil {
		renderServiceError(w, r, err, "failed to check document upload")
		return
	}

	release, err := files.AcquirePDFUploadSlot(r.Context())
	if err != nil {
		renderMessage(w, r, http.StatusServiceUnavailable, "Too many uploads in progress. Try again later.")
		return
	}
	defer release()

	pdf, err := files.ReceiveUpload(w, r, h.tempDir)
	if err != nil {
		message := files.UploadErrorMessage(err)
		if message == "" {
			renderInternalError(w, r, err, "failed to receive document file")
			return
		}
		renderServiceError(w, r, fieldError(files.UploadFormField, message), "")
		return
	}
	defer func() {
		if err := pdf.Close(); err != nil {
			slog.With("service", "pages").With("error", err).Error("failed to remove temporary upload file")
		}
	}()

	doc, err := h.service.SetDocumentFile(r.Context(), actorID, id, pdf)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to store document file")
}

// SetDocumentPlacements sets the places that link to a document.
//
//	@Summary		Set places of a document (admin)
//	@Description	Makes the listed places of the website the only ones that link to the document. In a new place it goes to the end; the order of the other links is kept (see PUT /v1/admin/placements/{placement}). An empty list removes it from every place.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Param			request	body	domain.PlacementsRequest	true	"Every place that links to the document"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"Places saved"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, request body, unknown or duplicate place, or a full place"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id}/placements [put]
//	@Security		CookieAuth
func (h *Handlers) SetDocumentPlacements(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	names, ok := decode(w, r, parsePlacementsRequest)
	if !ok {
		return
	}
	doc, err := h.service.SetDocumentPlacements(r.Context(), actorID, id, names)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to set document placements")
}

// PublishDocument publishes a draft that has a file.
//
//	@Summary		Publish document (admin)
//	@Description	Publishes a draft now: its file is served at file_url and the document appears on the published pages and placements that use it. It needs a PDF, and the title must not contain [PRACOVNÍ TEXT] or [WORKING DRAFT]. What the PDF itself says is not checked.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"Document published"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, no PDF uploaded or working text marker"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Document is already published"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishDocument(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	doc, err := h.service.PublishDocument(r.Context(), actorID, id)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to publish document")
}

// UnpublishDocument turns a published document back into a draft.
//
//	@Summary		Unpublish document (admin)
//	@Description	The file stops being served and the document disappears from every page and place of the website; it stays assigned to them.
//	@Tags			admin-documents
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Success		200	{object}	domain.Response[domain.AdminDocument]	"Document unpublished"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid document ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Document is not published"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishDocument(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, msgInvalidDocumentID)
	if !ok {
		return
	}
	doc, err := h.service.UnpublishDocument(r.Context(), actorID, id)
	h.renderDocument(w, r, http.StatusOK, doc, err, "failed to unpublish document")
}

// DeleteDocument soft-deletes a document.
//
//	@Summary		Delete document (admin)
//	@Description	Soft-deletes a document that no page and no place uses. The stored PDF is deleted after the change is committed and its URL stops working.
//	@Tags			admin-documents
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Document ID"
//	@Success		204	"Document deleted"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid document ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Document not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Document is in use"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/documents/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteDocument(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, msgInvalidDocumentID, h.service.DeleteDocument, "failed to delete document")
}

const msgInvalidDocumentID = "Invalid document ID."

func (h *Handlers) renderDocument(w http.ResponseWriter, r *http.Request, status int, doc *Document, err error, logMessage string) {
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	out, err := h.toAdminDocument(doc)
	if err != nil {
		renderInternalError(w, r, err, "failed to build document file URL")
		return
	}
	renderData(w, r, status, out)
}

func (h *Handlers) toAdminDocument(doc *Document) (domain.AdminDocument, error) {
	out := domain.AdminDocument{
		ID:            strconv.Itoa(doc.ID),
		Title:         doc.Title,
		Language:      string(doc.Language),
		Status:        string(doc.Status()),
		FileSizeBytes: doc.FileSizeBytes,
		UsedIn: domain.DocumentUsage{
			Pages:      make([]domain.DocumentUsagePage, 0, len(doc.UsedInPages)),
			Placements: notNil(doc.Placements),
		},
		PublishedAt: formatOptionalTime(doc.PublishedAt),
		CreatedAt:   formatTime(doc.CreatedAt),
		UpdatedAt:   formatTime(doc.UpdatedAt),
	}
	for _, page := range doc.UsedInPages {
		out.UsedIn.Pages = append(out.UsedIn.Pages, domain.DocumentUsagePage{ID: strconv.Itoa(page.ID), Title: page.Title, Status: string(page.Status)})
	}
	if doc.FileKey != nil {
		url, err := h.fileURLs.FileURL(*doc.FileKey)
		if err != nil {
			return domain.AdminDocument{}, err
		}
		out.FileURL = &url
	}
	return out, nil
}

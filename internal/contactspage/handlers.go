package contactspage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// maxRequestBodyBytes follows the other admin APIs.
const maxRequestBodyBytes = 1 << 20

// service is what the handlers need; *Service implements it and tests use a
// fake.
type service interface {
	GetPublic(ctx context.Context, lang translation.Language) (*ContactsPage, error)
	GetAdmin(ctx context.Context) (*ContactsPage, error)
	Update(ctx context.Context, actorID int, p Patch) (*ContactsPage, error)
	UpdateTranslation(ctx context.Context, actorID int, lang translation.Language, in TranslationInput) (*ContactsPage, error)
	PublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error)
	UnpublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error)
	DeleteTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error)
}

var _ service = (*Service)(nil)

type Handlers struct {
	service service
}

func NewHandlers(svc service) *Handlers {
	return &Handlers{service: svc}
}

// GetPublic returns the public editable parts of the contacts page.
//
//	@Summary		Get contacts page
//	@Description	Returns the editable parts of the contacts page: office_hours for visits in person (not the helpline hours; day 1 is Monday, 7 is Sunday, times are HH:MM, ordered by day and time), the plain-text office_note, and directions_html and outreach_html as sanitized HTML. The page always exists and is always public; an empty part is [] or "". Phone numbers, e-mails and the address are not part of the API. With lang=en the hours are the same, directions_html and outreach_html are the published English texts or "" when not translated, and the endpoint answers 200 even without a translation. office_note is English only while the published translation is up to date, otherwise it is the Czech note: office_note_language says which one it is (null without a note).
//	@Tags			contacts-page
//	@Produce		json
//	@Param			lang	query	string	false	"Language, Czech by default"	Enums(cs, en)
//	@Success		200	{object}	domain.Response[domain.ContactsPage]	"Contacts page retrieved"
//	@Failure		400	{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/contacts-page [get]
func (h *Handlers) GetPublic(w http.ResponseWriter, r *http.Request) {
	lang, err := translation.FromQuery(r.URL.Query())
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	p, err := h.service.GetPublic(r.Context(), lang)
	if err != nil {
		renderServiceError(w, r, err, "failed to get contacts page")
		return
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.ContactsPage]{Data: toPublic(p)})
}

// GetAdmin returns the page for staff.
//
//	@Summary		Get contacts page (admin)
//	@Description	Returns the editable parts of the contacts page. translations.en carries the English translation with its status (missing, draft, published); is_outdated is true when a Czech text has changed since the translation was last saved. The office hours are not translated.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Success		200	{object}	domain.Response[domain.AdminContactsPage]	"Contacts page retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/contacts-page [get]
//	@Security		CookieAuth
func (h *Handlers) GetAdmin(w http.ResponseWriter, r *http.Request) {
	p, err := h.service.GetAdmin(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to get contacts page")
		return
	}
	renderAdmin(w, r, p)
}

// Update changes the sent fields of the page.
//
//	@Summary		Update contacts page (admin)
//	@Description	Changes only the fields present in the body; a missing field is not changed, an empty one ([] or "") clears the part and null is a 400 error on that field ("Must not be null."). Fields: office_hours (sent whole, at most 14 intervals; day 1 to 7, times HH:MM, closes_at after opens_at, intervals of one day must not overlap but may touch; stored ordered by day and time), office_note (plain text, at most 300 characters), directions_html and outreach_html (sanitized with the "text with lists" profile p, br, strong, em, ul, ol, li, a[href] with http, https or mailto; at most 5 000 characters of text and 20 000 of HTML). No text may contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]: the page has no draft, so it would be public at once ("Remove the working text marker before publishing."). All errors are reported at once. A body that changes nothing returns the page unchanged.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.ContactsPageRequest					true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminContactsPage]	"Contacts page updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/contacts-page [patch]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	patch, err := decodePatch(w, r)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	p, err := h.service.Update(r.Context(), actorID, patch)
	if err != nil {
		renderServiceError(w, r, err, "failed to update contacts page")
		return
	}
	renderAdmin(w, r, p)
}

var errInvalidBody = errors.New("invalid request body")

// decodePatch reads exactly one JSON object of at most maxRequestBodyBytes.
// Unknown fields are ignored. A null field is recorded in Nulls and rejected
// by the validation.
func decodePatch(w http.ResponseWriter, r *http.Request) (Patch, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		return Patch{}, errInvalidBody
	}
	var fields map[string]json.RawMessage
	body := &domain.ContactsPageRequest{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&fields); err != nil || fields == nil ||
		!errors.Is(dec.Decode(&struct{}{}), io.EOF) || json.Unmarshal(raw, body) != nil {
		return Patch{}, errInvalidBody
	}

	p := Patch{OfficeNote: body.OfficeNote, DirectionsHTML: body.DirectionsHTML, OutreachHTML: body.OutreachHTML}
	for _, field := range []string{"office_hours", "office_note", "directions_html", "outreach_html"} {
		if raw, ok := fields[field]; ok && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			p.Nulls = append(p.Nulls, field)
		}
	}
	if body.OfficeHours != nil {
		hours := make([]OfficeHours, 0, len(*body.OfficeHours))
		for _, h := range *body.OfficeHours {
			hours = append(hours, OfficeHours(h))
		}
		p.OfficeHours = &hours
	}
	return p, nil
}

func toPublic(p *ContactsPage) domain.ContactsPage {
	out := domain.ContactsPage{
		OfficeHours:    toDomainHours(p.OfficeHours),
		OfficeNote:     p.OfficeNote,
		DirectionsHTML: p.DirectionsHTML,
		OutreachHTML:   p.OutreachHTML,
		UpdatedAt:      formatTime(p.UpdatedAt),
	}
	if p.OfficeNote != "" {
		lang := string(p.NoteLanguage)
		out.OfficeNoteLanguage = &lang
	}
	return out
}

func renderAdmin(w http.ResponseWriter, r *http.Request, p *ContactsPage) {
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.AdminContactsPage]{Data: domain.AdminContactsPage{
		OfficeHours:    toDomainHours(p.OfficeHours),
		OfficeNote:     p.OfficeNote,
		DirectionsHTML: p.DirectionsHTML,
		OutreachHTML:   p.OutreachHTML,
		CreatedAt:      formatTime(p.CreatedAt),
		UpdatedAt:      formatTime(p.UpdatedAt),
		Translations:   domain.AdminContactsPageTranslations{En: toAdminTranslation(p, translation.English)},
	}})
}

func toDomainHours(hours []OfficeHours) []domain.OfficeHours {
	out := make([]domain.OfficeHours, 0, len(hours))
	for _, h := range hours {
		out = append(out, domain.OfficeHours(h))
	}
	return out
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// requireStaff returns the ID of the authenticated staff member, the audit
// actor of every mutation.
func requireStaff(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, ok := auth.StaffFromContext(r.Context())
	if !ok || s == nil {
		renderMessage(w, r, http.StatusUnauthorized, "Unauthorized.")
		return 0, false
	}
	return s.ID, true
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: validationErr.Errors})
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, errNoText):
		renderMessage(w, r, http.StatusBadRequest, "Translation has no text.")
	case errors.Is(err, translation.ErrUnsupportedLanguage):
		renderMessage(w, r, http.StatusBadRequest, translation.MsgUnsupportedLanguage)
	case errors.Is(err, translation.ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, translation.MsgNotFound)
	case errors.Is(err, translation.ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgAlreadyPublished)
	case errors.Is(err, translation.ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgNotPublished)
	default:
		renderInternalError(w, r, err, logMessage)
	}
}

// renderInternalError logs err server-side and answers with a generic body,
// so database details never reach the client.
func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "contactspage").With("error", err).Error(logMessage)
	renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}

package contactspage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// UpdateTranslation stores the whole translation of the page.
//
//	@Summary		Save contacts page translation (admin)
//	@Description	Stores the whole translation; without one, a draft is created. All three fields are required ("Field is required." when missing or null), but a draft may leave them empty. They use the same HTML profile and limits as the Czech texts. Saving marks the translation as up to date with the current Czech texts. A published translation must keep at least one text ("Translation has no text.") and must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field ("Remove the working text marker before publishing."). Saving unchanged content changes nothing.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Param			request				body		domain.ContactsPageTranslationRequest		true	"Whole translation"
//	@Success		200					{object}	domain.Response[domain.AdminContactsPage]	"Translation saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/contacts-page/translations/{lang} [put]
//	@Security		CookieAuth
func (h *Handlers) UpdateTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, func(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
		in, err := decodeTranslation(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.UpdateTranslation(ctx, actorID, lang, in)
	}, "failed to update contacts page translation")
}

// PublishTranslation makes the translation public.
//
//	@Summary		Publish contacts page translation (admin)
//	@Description	Makes the translation available at GET /v1/contacts-page?lang=…. At least one text is required ("Translation has no text.") and no field may contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]. An outdated translation can be published, but its office note stays hidden behind the Czech one until the translation is saved again.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminContactsPage]	"Translation published"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, missing text or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is already published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/contacts-page/translations/{lang}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.PublishTranslation, "failed to publish contacts page translation")
}

// UnpublishTranslation turns the translation back into a draft.
//
//	@Summary		Unpublish contacts page translation (admin)
//	@Description	Turns a published translation back into a draft. The Czech page stays public.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminContactsPage]	"Translation unpublished"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is not published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/contacts-page/translations/{lang}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.UnpublishTranslation, "failed to unpublish contacts page translation")
}

// DeleteTranslation removes the translation for good.
//
//	@Summary		Delete contacts page translation (admin)
//	@Description	Permanently removes a draft or published translation. The Czech page is not affected.
//	@Tags			admin-contacts-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminContactsPage]	"Translation deleted"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/contacts-page/translations/{lang} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.DeleteTranslation, "failed to delete contacts page translation")
}

// changeTranslation runs fn for the authenticated staff member and the
// language in the path and answers with the whole page.
func (h *Handlers) changeTranslation(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	lang, err := translation.ParseTarget(chi.URLParam(r, "lang"))
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	p, err := fn(r.Context(), actorID, lang)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, p)
}

// decodeTranslation reads exactly one JSON object of at most
// maxRequestBodyBytes. Unknown fields are ignored, as for the Czech page.
func decodeTranslation(w http.ResponseWriter, r *http.Request) (TranslationInput, error) {
	var body *domain.ContactsPageTranslationRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(&body); err != nil || body == nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		return TranslationInput{}, errInvalidBody
	}
	return TranslationInput(*body), nil
}

// toAdminTranslation always returns the same shape: a missing translation
// has empty texts and null times.
func toAdminTranslation(p *ContactsPage, lang translation.Language) domain.AdminContactsPageTranslation {
	tr := p.Translations[lang]
	if tr == nil {
		return domain.AdminContactsPageTranslation{Status: string(translation.StatusMissing)}
	}
	createdAt, updatedAt := formatTime(tr.CreatedAt), formatTime(tr.UpdatedAt)
	out := domain.AdminContactsPageTranslation{
		Status:         string(translation.StatusOf(tr.PublishedAt)),
		IsOutdated:     translation.IsOutdated(tr.SourceHash, sourceHash(p)),
		OfficeNote:     tr.OfficeNote,
		DirectionsHTML: tr.DirectionsHTML,
		OutreachHTML:   tr.OutreachHTML,
		CreatedAt:      &createdAt,
		UpdatedAt:      &updatedAt,
	}
	if tr.PublishedAt != nil {
		publishedAt := formatTime(*tr.PublishedAt)
		out.PublishedAt = &publishedAt
	}
	return out
}

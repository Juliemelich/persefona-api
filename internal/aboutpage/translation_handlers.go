package aboutpage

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
//	@Summary		Save about page translation (admin)
//	@Description	Stores the whole translation; without one, a draft is created. All three fields are required ("Field is required." when missing or null), but a draft may leave them empty. text_html uses the same HTML profile and limits as the Czech text. stats_labels pairs a translated label (at most 120 characters, unique) with a figure by its Czech source_label, which must belong to a current figure; a blank label means the figure is not translated. photo_alt has at most 300 characters. Saving marks the translation as up to date with the current Czech texts. A published translation must keep its text and must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field ("Remove the working text marker before publishing."). Saving unchanged content changes nothing.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Param			request				body		domain.AboutPageTranslationRequest		true	"Whole translation"
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Translation saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page/translations/{lang} [put]
//	@Security		CookieAuth
func (h *Handlers) UpdateTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, func(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
		in, err := decodeTranslation(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.UpdateTranslation(ctx, actorID, lang, in)
	}, "failed to update about page translation")
}

// PublishTranslation makes the translation public.
//
//	@Summary		Publish about page translation (admin)
//	@Description	Makes the translation available at GET /v1/about-page?lang=…. It must have a text and no field may contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]. An outdated translation can be published.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Translation published"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, missing text or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is already published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page/translations/{lang}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.PublishTranslation, "failed to publish about page translation")
}

// UnpublishTranslation turns the translation back into a draft.
//
//	@Summary		Unpublish about page translation (admin)
//	@Description	Turns a published translation back into a draft. The Czech page stays public.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Translation unpublished"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is not published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page/translations/{lang}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.UnpublishTranslation, "failed to unpublish about page translation")
}

// DeleteTranslation removes the translation for good.
//
//	@Summary		Delete about page translation (admin)
//	@Description	Permanently removes a draft or published translation. The Czech page is not affected.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Translation deleted"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Translation not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page/translations/{lang} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.DeleteTranslation, "failed to delete about page translation")
}

// changeTranslation runs fn for the authenticated staff member and the
// language in the path and answers with the whole page.
func (h *Handlers) changeTranslation(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error), logMessage string) {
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
	h.renderAdmin(w, r, p)
}

var errInvalidBody = errors.New("invalid request body")

// decodeTranslation reads exactly one JSON object of at most
// maxRequestBodyBytes. Unknown fields are ignored, as for the Czech page.
func decodeTranslation(w http.ResponseWriter, r *http.Request) (TranslationInput, error) {
	var body *domain.AboutPageTranslationRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(&body); err != nil || body == nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		return TranslationInput{}, errInvalidBody
	}
	in := TranslationInput{TextHTML: body.TextHTML, PhotoAlt: body.PhotoAlt}
	if body.StatsLabels != nil {
		labels := make([]StatLabel, 0, len(*body.StatsLabels))
		for _, l := range *body.StatsLabels {
			labels = append(labels, StatLabel(l))
		}
		in.StatsLabels = &labels
	}
	return in, nil
}

// renderTranslationError maps translation errors; it reports false for
// errors it does not handle.
func renderTranslationError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, translation.ErrUnsupportedLanguage):
		renderMessage(w, r, http.StatusBadRequest, translation.MsgUnsupportedLanguage)
	case errors.Is(err, translation.ErrNotAvailable):
		renderMessage(w, r, http.StatusNotFound, translation.MsgNotAvailable)
	case errors.Is(err, translation.ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, translation.MsgNotFound)
	case errors.Is(err, translation.ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgAlreadyPublished)
	case errors.Is(err, translation.ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgNotPublished)
	default:
		return false
	}
	return true
}

// toAdminTranslation always returns the same shape: a missing translation
// has empty texts and null times.
func toAdminTranslation(p *AboutPage, lang translation.Language) domain.AdminAboutPageTranslation {
	out := domain.AdminAboutPageTranslation{
		Status:      string(translation.StatusMissing),
		StatsLabels: []domain.AboutPageStatLabel{},
	}
	tr := p.Translations[lang]
	if tr == nil {
		return out
	}
	out.Status = string(translation.StatusOf(tr.PublishedAt))
	out.IsOutdated = translation.IsOutdated(tr.SourceHash, sourceHash(p))
	out.TextHTML = tr.TextHTML
	for _, l := range tr.StatsLabels {
		out.StatsLabels = append(out.StatsLabels, domain.AboutPageStatLabel(l))
	}
	out.PhotoAlt = tr.PhotoAlt
	createdAt, updatedAt := formatTime(tr.CreatedAt), formatTime(tr.UpdatedAt)
	out.CreatedAt, out.UpdatedAt = &createdAt, &updatedAt
	if tr.PublishedAt != nil {
		publishedAt := formatTime(*tr.PublishedAt)
		out.PublishedAt = &publishedAt
	}
	return out
}

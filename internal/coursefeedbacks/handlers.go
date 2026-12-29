package coursefeedbacks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const maxRequestBodyBytes = 1 << 20

type Handlers struct {
	service *Service
}

func NewHandlers(service *Service) *Handlers {
	return &Handlers{service: service}
}

// ListPublic returns the quotes the website shows.
//
//	@Summary		List published course feedbacks
//	@Description	Returns at most 6 published quotes of course participants in the order set by staff; an empty result is an empty array. Nothing about the consent is returned. The response must not be cached, so a withdrawn quote does not outlive its deletion.
//	@Tags			course-feedbacks
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.CourseFeedback]	"Feedbacks retrieved"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/course-feedbacks [get]
func (h *Handlers) ListPublic(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListPublic(r.Context())
	if err != nil {
		renderServiceError(w, r, err, "failed to list published course feedbacks")
		return
	}
	items := make([]domain.CourseFeedback, 0, len(list))
	for _, f := range list {
		items = append(items, domain.CourseFeedback{ID: strconv.Itoa(f.ID), Quote: f.Quote, Signature: f.Signature, Course: f.Course})
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.CourseFeedback]{Data: items})
}

// List returns every quote for staff.
//
//	@Summary		List course feedbacks (admin)
//	@Description	Returns the drafts and published quotes in the order set by staff. is_on_website is false for a published quote beyond the first 6.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminCourseFeedback]	"Feedbacks retrieved"
//	@Failure		401	{object}	domain.ErrorResponse							"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse							"Internal server error"
//	@Router			/v1/admin/course-feedbacks [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.List(r.Context())
	if err != nil {
		renderServiceError(w, r, err, "failed to list course feedbacks")
		return
	}
	renderAdminList(w, r, list)
}

// Get returns one quote for staff.
//
//	@Summary		Get course feedback (admin)
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			id	path		integer										true	"Feedback ID"
//	@Success		200	{object}	domain.Response[domain.AdminCourseFeedback]	"Feedback retrieved"
//	@Failure		400	{object}	domain.ErrorResponse						"Invalid feedback ID"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse						"Feedback not found"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/course-feedbacks/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	f, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get course feedback")
		return
	}
	renderAdmin(w, r, http.StatusOK, f)
}

// Create stores a new draft quote.
//
//	@Summary		Create course feedback draft (admin)
//	@Description	Creates a draft at the end of the order. The quote is required (at most 400 characters, plain text without quotation marks); the signature (at most 80, a profession or a general description, never a name) and the course (at most 120) can wait until publishing. consent_given_on is a date from 2005 to today, consent_form is paper, email or online_form. confirm_consent true states that the participant consented in writing to exactly these texts and requires both. The document itself stays with the organisation.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.CourseFeedbackRequest				true	"Feedback"
//	@Success		201					{object}	domain.Response[domain.AdminCourseFeedback]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/course-feedbacks [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to create course feedback"
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, err := decodeInput(w, r)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	f, err := h.service.Create(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusCreated, f)
}

// Update replaces the texts and the consent of a quote.
//
//	@Summary		Update course feedback (admin)
//	@Description	Replaces the texts and the consent of a draft or published quote. The texts are compared with the stored ones (spaces aside). When the quote, the signature or the course changed, only confirm_consent true in this request confirms the consent to the new wording: without it a draft loses the earlier confirmation and a published quote is refused with 400 on consent_confirmed ("The text changed. Confirm the written consent to the new wording."). When they did not change, an omitted confirm_consent keeps the confirmation and false takes it back. A consent_confirmed sent back from a response is ignored. A published quote must stay complete and without the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]. Saving unchanged content changes nothing.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Feedback ID"
//	@Param			request				body		domain.CourseFeedbackRequest				true	"Feedback"
//	@Success		200					{object}	domain.Response[domain.AdminCourseFeedback]	"Feedback updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid feedback ID, request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Feedback not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/course-feedbacks/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(ctx context.Context, actorID, id int) (*Feedback, error) {
		in, err := decodeInput(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.Update(ctx, actorID, id, in)
	}, "failed to update course feedback")
}

// Publish makes a draft quote public.
//
//	@Summary		Publish course feedback (admin)
//	@Description	Requires the quote, the signature and the course, no marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in them, and a confirmed consent.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Feedback ID"
//	@Success		200					{object}	domain.Response[domain.AdminCourseFeedback]	"Feedback published"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid feedback ID, missing text or consent, or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Feedback not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Feedback is already published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/course-feedbacks/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Publish, "failed to publish course feedback")
}

// Unpublish turns a published quote back into a draft.
//
//	@Summary		Unpublish course feedback (admin)
//	@Description	Hides the quote but keeps it stored. When the participant withdraws the consent, delete the quote instead.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Feedback ID"
//	@Success		200					{object}	domain.Response[domain.AdminCourseFeedback]	"Feedback unpublished"
//	@Failure		400					{object}	domain.ErrorResponse						"Invalid feedback ID"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Feedback not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Feedback is not published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/course-feedbacks/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Unpublish, "failed to unpublish course feedback")
}

// Delete removes a quote for good.
//
//	@Summary		Withdraw consent and delete course feedback (admin)
//	@Description	Removes a draft or published quote for good, with the signature, the course and the data of the consent; it cannot be restored. The one step to take when the participant withdraws the consent. Only an audit event with the ID stays, without any of the texts.
//	@Tags			admin-course-feedbacks
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Feedback ID"
//	@Success		204					"Feedback deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid feedback ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Feedback not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/course-feedbacks/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, "failed to delete course feedback")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Reorder sets the order of the quotes.
//
//	@Summary		Reorder course feedbacks (admin)
//	@Description	ids must list every quote (drafts and published) exactly once, as decimal strings in the new order. A malformed list is 400 on ids; a list that does not match the stored quotes is 409. Returns the list in the new order. updated_at is not changed.
//	@Tags			admin-course-feedbacks
//	@Produce		json
//	@Param			X-Requested-With	header		string											true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.CourseFeedbackOrderRequest				true	"Feedback IDs in the new order"
//	@Success		200					{object}	domain.Response[[]domain.AdminCourseFeedback]	"Order saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse					"Invalid request body or list"
//	@Failure		401					{object}	domain.ErrorResponse							"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse							"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse							"Feedback list changed"
//	@Failure		500					{object}	domain.ErrorResponse							"Internal server error"
//	@Router			/v1/admin/course-feedbacks/order [put]
//	@Security		CookieAuth
func (h *Handlers) Reorder(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to reorder course feedbacks"
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	var body *domain.CourseFeedbackOrderRequest
	if err := decodeBody(w, r, &body); err != nil || body == nil {
		renderServiceError(w, r, errInvalidBody, logMessage)
		return
	}
	list, err := h.service.Reorder(r.Context(), actorID, body.IDs)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdminList(w, r, list)
}

// change runs fn for the authenticated staff member and the quote in the
// path and answers with the quote.
func (h *Handlers) change(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*Feedback, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	f, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusOK, f)
}

// decodeBody reads exactly one JSON value of at most maxRequestBodyBytes.
// Unknown fields are ignored, as in the other packages.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(dst); err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		return errInvalidBody
	}
	return nil
}

func decodeInput(w http.ResponseWriter, r *http.Request) (RawInput, error) {
	var body *domain.CourseFeedbackRequest
	if err := decodeBody(w, r, &body); err != nil || body == nil {
		return RawInput{}, errInvalidBody
	}
	return RawInput{
		Texts:          Texts{Quote: body.Quote, Signature: body.Signature, Course: body.Course},
		ConsentGivenOn: body.ConsentGivenOn,
		ConsentForm:    body.ConsentForm,
		ConfirmConsent: body.ConfirmConsent,
	}, nil
}

func renderAdmin(w http.ResponseWriter, r *http.Request, status int, f *Feedback) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminCourseFeedback]{Data: toAdmin(f)})
}

func renderAdminList(w http.ResponseWriter, r *http.Request, list []*Feedback) {
	items := make([]domain.AdminCourseFeedback, 0, len(list))
	for _, f := range list {
		items = append(items, toAdmin(f))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminCourseFeedback]{Data: items})
}

func toAdmin(f *Feedback) domain.AdminCourseFeedback {
	out := domain.AdminCourseFeedback{
		ID:               strconv.Itoa(f.ID),
		Status:           string(translation.StatusOf(f.PublishedAt)),
		IsOnWebsite:      f.IsOnWebsite,
		Position:         f.Position,
		Quote:            f.Quote,
		Signature:        f.Signature,
		Course:           f.Course,
		ConsentConfirmed: f.ConsentConfirmedAt != nil,
		CreatedAt:        formatTime(f.CreatedAt),
		UpdatedAt:        formatTime(f.UpdatedAt),
	}
	if f.ConsentGivenOn != nil {
		date := formatDate(f.ConsentGivenOn)
		out.ConsentGivenOn = &date
	}
	if f.ConsentForm != nil {
		form := string(*f.ConsentForm)
		out.ConsentForm = &form
	}
	if f.PublishedAt != nil {
		published := formatTime(*f.PublishedAt)
		out.PublishedAt = &published
	}
	return out
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// requireStaff returns the ID of the authenticated staff member, the author
// and audit actor of every mutation.
func requireStaff(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, ok := auth.StaffFromContext(r.Context())
	if !ok || s == nil {
		renderMessage(w, r, http.StatusUnauthorized, "Unauthorized.")
		return 0, false
	}
	return s.ID, true
}

// parseID parses the {id} path parameter. IDs are positive INT columns, so
// anything outside 1..MaxInt32 cannot exist.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		renderMessage(w, r, http.StatusBadRequest, "Invalid feedback ID.")
		return 0, false
	}
	return int(id), true
}

// renderServiceError maps errors to responses. Unknown errors are logged and
// reported as a generic 500. pq.Error prints only the message of the server,
// not the detail with the row, so no text reaches the log.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: validationErr.Errors})
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, "Feedback not found.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Feedback is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Feedback is not published.")
	case errors.Is(err, ErrOrderChanged):
		renderMessage(w, r, http.StatusConflict, "Feedback list changed; reload and try again.")
	default:
		slog.With("service", "coursefeedbacks").With("error", err).Error(logMessage)
		renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
	}
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}

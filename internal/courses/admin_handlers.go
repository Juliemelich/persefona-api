package courses

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

// defaultAdminLimit and maxRequestBodyBytes follow the admin articles API.
const (
	defaultAdminLimit   = 25
	maxRequestBodyBytes = 1 << 20
)

// List returns non-deleted courses for staff.
//
//	@Summary		List courses (admin)
//	@Description	Returns non-deleted drafts and published courses in the public order: position ascending, then id ascending.
//	@Tags			admin-courses
//	@Produce		json
//	@Param			status	query		string									false	"Filter by status"						Enums(draft, published)
//	@Param			limit	query		int										false	"Items per page (default 25, max 100)"	minimum(1)	maximum(100)
//	@Param			offset	query		int										false	"Items to skip (default 0)"				minimum(0)
//	@Success		200		{object}	domain.Response[[]domain.AdminCourse]	"Courses retrieved"
//	@Failure		400		{object}	domain.ValidationErrorResponse			"Invalid query parameters"
//	@Failure		401		{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		500		{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/courses [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, offset, validationErrors := parsePaging(query, defaultAdminLimit)

	filters := ListFilters{Limit: limit, Offset: offset}
	if query.Has("status") {
		switch status := Status(query.Get("status")); status {
		case StatusDraft, StatusPublished:
			filters.Status = &status
		default:
			validationErrors = append(validationErrors, domain.ValidationError{Field: "status", Message: "Status must be draft or published."})
		}
	}
	if len(validationErrors) > 0 {
		renderValidationErrors(w, r, validationErrors)
		return
	}

	list, err := h.service.List(r.Context(), filters)
	if err != nil {
		renderInternalError(w, r, err, "failed to list courses")
		return
	}

	items := make([]domain.AdminCourse, 0, len(list))
	for _, c := range list {
		items = append(items, toAdminCourse(c))
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminCourse]{Data: items})
}

// Get returns a non-deleted course for staff.
//
//	@Summary		Get course (admin)
//	@Description	Returns a non-deleted draft or published course. Missing and deleted courses are not found.
//	@Tags			admin-courses
//	@Produce		json
//	@Param			id	path		integer								true	"Course ID"
//	@Success		200	{object}	domain.Response[domain.AdminCourse]	"Course retrieved"
//	@Failure		400	{object}	domain.ErrorResponse				"Invalid course ID"
//	@Failure		401	{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse				"Course not found"
//	@Failure		500	{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/courses/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	c, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get course")
		return
	}

	renderAdminCourse(w, r, http.StatusOK, c)
}

// Create stores a new draft course.
//
//	@Summary		Create course draft (admin)
//	@Description	Creates a draft. The slug is generated from the title (as for articles) and is unique among all courses, including deleted ones. Values are plain text; strings and array items are trimmed and arrays keep their order. hours and program[].no are display strings. The new course goes to the end of the order.
//	@Tags			admin-courses
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.CourseRequest				true	"Course content"
//	@Success		201					{object}	domain.Response[domain.AdminCourse]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid request body"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse				"Slug could not be allocated"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/courses [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, ok := decodeInput(w, r)
	if !ok {
		return
	}

	c, err := h.service.Create(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to create course")
		return
	}

	renderAdminCourse(w, r, http.StatusCreated, c)
}

// Update replaces the content of a draft or published course.
//
//	@Summary		Update course (admin)
//	@Description	Replaces the content of a non-deleted draft or published course. A published course must keep everything publishing requires (non-blank title, field, lead, hours, detail_lead and lektor and at least one program block); otherwise the update is rejected with the same field errors as publishing. The slug follows the title only until the course is first published and is preserved afterwards, also after unpublishing. The position is kept; it changes only through PUT /v1/admin/courses/order.
//	@Tags			admin-courses
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Course ID"
//	@Param			request				body		domain.CourseRequest				true	"Course content"
//	@Success		200					{object}	domain.Response[domain.AdminCourse]	"Course updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid course ID or request body, or a published course would lose required content"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Course not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Slug could not be allocated"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/courses/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	in, ok := decodeInput(w, r)
	if !ok {
		return
	}

	c, err := h.service.Update(r.Context(), actorID, id, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to update course")
		return
	}

	renderAdminCourse(w, r, http.StatusOK, c)
}

// Publish publishes a draft course immediately.
//
//	@Summary		Publish course (admin)
//	@Description	Requires non-blank title, field, lead, hours, detail_lead and lektor and at least one program block. Sets published_at to now and, on the first publication only, first_published_at, which fixes the slug. The course then appears in the public list and detail.
//	@Tags			admin-courses
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Course ID"
//	@Success		200					{object}	domain.Response[domain.AdminCourse]	"Course published"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid course ID or missing required content"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Course not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Course is already published"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/courses/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Publish, "failed to publish course")
}

// Unpublish turns a published course back into a draft.
//
//	@Summary		Unpublish course (admin)
//	@Description	Sets published_at to null; first_published_at and the slug are preserved. The course disappears from the public list and detail.
//	@Tags			admin-courses
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Course ID"
//	@Success		200					{object}	domain.Response[domain.AdminCourse]	"Course unpublished"
//	@Failure		400					{object}	domain.ErrorResponse				"Invalid course ID"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Course not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Course is not published"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/courses/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Unpublish, "failed to unpublish course")
}

// Delete soft-deletes a course.
//
//	@Summary		Delete course (admin)
//	@Description	Soft-deletes a draft or published course. It disappears from every list and detail; its slug stays reserved.
//	@Tags			admin-courses
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Course ID"
//	@Success		204					"Course deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid course ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Course not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/courses/{id} [delete]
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
		renderServiceError(w, r, err, "failed to delete course")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Reorder sets the public course order.
//
//	@Summary		Reorder courses (admin)
//	@Description	Sets the public order of all non-deleted courses (drafts and published). ids must list every such course exactly once, as decimal strings in the new order. A malformed list (missing ids, an ID that is not a decimal string, an ID listed twice or an ID of a course that never existed) is 400 on ids. A list that misses a course or names a deleted one means the courses changed in the meantime and is 409. Returns all non-deleted courses in the new order. updated_at is not changed.
//	@Tags			admin-courses
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.CourseOrderRequest				true	"Course IDs in the new order"
//	@Success		200					{object}	domain.Response[[]domain.AdminCourse]	"Order saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid request body or course list"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse					"Course list changed"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/courses/order [put]
//	@Security		CookieAuth
func (h *Handlers) Reorder(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	body := &domain.CourseOrderRequest{}
	if !decodeJSONBody(w, r, body) {
		return
	}

	list, err := h.service.Reorder(r.Context(), actorID, body.IDs)
	if err != nil {
		renderServiceError(w, r, err, "failed to reorder courses")
		return
	}

	items := make([]domain.AdminCourse, 0, len(list))
	for _, c := range list {
		items = append(items, toAdminCourse(c))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminCourse]{Data: items})
}

// transition runs a publish/unpublish state change and renders the result.
func (h *Handlers) transition(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*AdminCourse, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	c, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}

	renderAdminCourse(w, r, http.StatusOK, c)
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

// decodeJSONBody reads exactly one JSON value of at most
// maxRequestBodyBytes into dst. Unknown fields are ignored, as for articles.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(dst); err != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	return true
}

// decodeInput reads a CourseRequest into an Input.
func decodeInput(w http.ResponseWriter, r *http.Request) (Input, bool) {
	body := &domain.CourseRequest{}
	if !decodeJSONBody(w, r, body) {
		return Input{}, false
	}

	program := make([]ProgramBlock, 0, len(body.Program))
	for _, b := range body.Program {
		program = append(program, ProgramBlock{No: b.No, Title: b.Title, Text: b.Text})
	}
	return Input{
		Field:      body.Field,
		Title:      body.Title,
		Lead:       body.Lead,
		Hours:      body.Hours,
		Meta:       body.Meta,
		DetailLead: body.DetailLead,
		ForWhom:    body.ForWhom,
		Outcome:    body.Outcome,
		Program:    program,
		Lektor:     body.Lektor,
	}, true
}

func renderAdminCourse(w http.ResponseWriter, r *http.Request, status int, c *AdminCourse) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminCourse]{Data: toAdminCourse(c)})
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case errors.Is(err, ErrCourseNotFound):
		renderMessage(w, r, http.StatusNotFound, "Course not found.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Course is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Course is not published.")
	case errors.Is(err, ErrOrderChanged):
		renderMessage(w, r, http.StatusConflict, "Course list changed; reload and try again.")
	case errors.Is(err, ErrSlugConflict):
		renderMessage(w, r, http.StatusConflict, "Could not allocate a unique slug. Try again.")
	default:
		renderInternalError(w, r, err, logMessage)
	}
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}

// parseID parses the {id} path parameter. IDs are positive INT columns, so
// anything outside 1..MaxInt32 cannot exist.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		renderMessage(w, r, http.StatusBadRequest, "Invalid course ID.")
		return 0, false
	}
	return int(id), true
}

// formatTime renders timestamps as RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatTime(*t)
	return &s
}

func toProgram(blocks []ProgramBlock) []domain.CourseProgramBlock {
	out := make([]domain.CourseProgramBlock, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, domain.CourseProgramBlock{No: b.No, Title: b.Title, Text: b.Text})
	}
	return out
}

func toAdminCourse(c *AdminCourse) domain.AdminCourse {
	return domain.AdminCourse{
		ID:               strconv.Itoa(c.ID),
		AuthorID:         c.AuthorID,
		Status:           string(c.Status()),
		Position:         c.Position,
		Slug:             c.Slug,
		Field:            c.Field,
		Title:            c.Title,
		Lead:             c.Lead,
		Hours:            c.Hours,
		Meta:             nonNil(c.Meta),
		DetailLead:       c.DetailLead,
		ForWhom:          nonNil(c.ForWhom),
		Outcome:          nonNil(c.Outcome),
		Program:          toProgram(c.Program),
		Lektor:           c.Lektor,
		PublishedAt:      formatOptionalTime(c.PublishedAt),
		FirstPublishedAt: formatOptionalTime(c.FirstPublishedAt),
		CreatedAt:        formatTime(c.CreatedAt),
		UpdatedAt:        formatTime(c.UpdatedAt),
	}
}

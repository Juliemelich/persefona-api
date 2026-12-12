package courses

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

// Paging follows the public articles list: default and maximum limit 100.
const (
	defaultPublicLimit = 100
	maxLimit           = 100
)

type Handlers struct {
	service *Service
}

func NewHandlers(service *Service) *Handlers {
	return &Handlers{service: service}
}

// ListPublished returns published courses in admin-controlled order.
//
//	@Summary		List published courses
//	@Description	Returns published, non-deleted courses ordered by their admin-controlled position, then by creation order. An empty result is an empty array. hours is a display string.
//	@Tags			courses
//	@Produce		json
//	@Param			limit	query		int										false	"Items per page (default 100, max 100)"	minimum(1)	maximum(100)
//	@Param			offset	query		int										false	"Items to skip (default 0)"				minimum(0)
//	@Success		200		{object}	domain.Response[[]domain.CourseMinimal]	"Courses retrieved"
//	@Failure		400		{object}	domain.ValidationErrorResponse			"Invalid paging parameters"
//	@Failure		500		{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/courses [get]
func (h *Handlers) ListPublished(w http.ResponseWriter, r *http.Request) {
	limit, offset, validationErrors := parsePaging(r.URL.Query(), defaultPublicLimit)
	if len(validationErrors) > 0 {
		renderValidationErrors(w, r, validationErrors)
		return
	}

	list, err := h.service.ListPublished(r.Context(), limit, offset)
	if err != nil {
		renderInternalError(w, r, err, "failed to list published courses")
		return
	}

	items := make([]domain.CourseMinimal, 0, len(list))
	for _, c := range list {
		items = append(items, toCourseMinimal(c))
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.CourseMinimal]{Data: items})
}

// GetPublished returns a published course by its slug.
//
//	@Summary		Get published course
//	@Description	Returns a published, non-deleted course by its exact slug. Missing, draft and deleted courses are all not found. Array fields are always arrays (empty when there are no items) and keep their stored order. hours and program[].no are display strings.
//	@Tags			courses
//	@Produce		json
//	@Param			slug	path		string							true	"Course slug"
//	@Success		200		{object}	domain.Response[domain.Course]	"Course retrieved"
//	@Failure		404		{object}	domain.ErrorResponse			"Course not found"
//	@Failure		500		{object}	domain.ErrorResponse			"Internal server error"
//	@Router			/v1/courses/{slug} [get]
func (h *Handlers) GetPublished(w http.ResponseWriter, r *http.Request) {
	c, err := h.service.GetPublishedBySlug(r.Context(), chi.URLParam(r, "slug"))
	switch {
	case errors.Is(err, ErrCourseNotFound):
		render.Status(r, http.StatusNotFound)
		render.JSON(w, r, domain.ErrorResponse{Message: "Course not found."})
		return
	case err != nil:
		renderInternalError(w, r, err, "failed to get published course")
		return
	}

	program := make([]domain.CourseProgramBlock, 0, len(c.Program))
	for _, b := range c.Program {
		program = append(program, domain.CourseProgramBlock{No: b.No, Title: b.Title, Text: b.Text})
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.Course]{Data: domain.Course{
		CourseMinimal: toCourseMinimal(&c.CourseMinimal),
		Meta:          nonNil(c.Meta),
		DetailLead:    c.DetailLead,
		ForWhom:       nonNil(c.ForWhom),
		Outcome:       nonNil(c.Outcome),
		Program:       program,
		Lektor:        c.Lektor,
	}})
}

func toCourseMinimal(c *CourseMinimal) domain.CourseMinimal {
	return domain.CourseMinimal{
		Slug:  c.Slug,
		Field: c.Field,
		Title: c.Title,
		Lead:  c.Lead,
		Hours: c.Hours,
	}
}

// nonNil returns s, or an empty slice when s is nil, so JSON renders []
// instead of null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// renderInternalError logs err server-side and answers with a generic body,
// so database details never reach the client.
func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "courses").With("error", err).Error(logMessage)
	render.Status(r, http.StatusInternalServerError)
	render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
}

func renderValidationErrors(w http.ResponseWriter, r *http.Request, errs []domain.ValidationError) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: errs})
}

// parsePaging validates limit (1..maxLimit, default defaultLimit) and offset
// (0..MaxInt32, default 0), exactly like the public articles list. A
// parameter that is present but empty is invalid.
func parsePaging(query url.Values, defaultLimit int) (limit, offset int, errs []domain.ValidationError) {
	limit = defaultLimit
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil || n < 1 || n > maxLimit {
			errs = append(errs, domain.ValidationError{Field: "limit", Message: "Limit must be an integer between 1 and 100."})
		} else {
			limit = n
		}
	}
	if query.Has("offset") {
		n, err := strconv.Atoi(query.Get("offset"))
		if err != nil || n < 0 || n > math.MaxInt32 {
			errs = append(errs, domain.ValidationError{Field: "offset", Message: "Offset must be a non-negative integer."})
		} else {
			offset = n
		}
	}
	return limit, offset, errs
}

package support

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

const invalidYearID = "Invalid support year ID."

// ListYears returns every non-deleted support year.
//
//	@Summary		List support years (admin)
//	@Description	Returns every non-deleted draft and published support year, newest first, without paging, each with its projects in their order. A published year without projects is not shown on the website.
//	@Tags			admin-support
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminSupportYear]	"Support years retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years [get]
//	@Security		CookieAuth
func (h *Handlers) ListYears(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListYears(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list support years")
		return
	}
	out := make([]domain.AdminSupportYear, 0, len(list))
	for _, y := range list {
		out = append(out, toAdminYear(y))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminSupportYear]{Data: out})
}

// GetYear returns a non-deleted support year.
//
//	@Summary		Get support year (admin)
//	@Description	Returns a non-deleted support year with its projects in their order. Missing and deleted years are not found.
//	@Tags			admin-support
//	@Produce		json
//	@Param			id	path		integer										true	"Support year ID"
//	@Success		200	{object}	domain.Response[domain.AdminSupportYear]	"Support year retrieved"
//	@Failure		400	{object}	domain.ErrorResponse						"Invalid support year ID"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse						"Support year not found"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) GetYear(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathID(w, r, invalidYearID)
	if !ok {
		return
	}
	y, err := h.service.GetYear(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get support year")
		return
	}
	renderYear(w, r, http.StatusOK, y)
}

// CreateYear stores a new draft year.
//
//	@Summary		Create support year (admin)
//	@Description	Creates a draft year without projects. year is required, from 2007 to next year and unique among non-deleted years; intro is plain text of at most 1000 characters. Projects are set with PUT /v1/admin/support-years/{id}/projects.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.SupportYearRequest					true	"Support year"
//	@Success		201					{object}	domain.Response[domain.AdminSupportYear]	"Support year created"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body or fields, or year already taken"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years [post]
//	@Security		CookieAuth
func (h *Handlers) CreateYear(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	body := domain.SupportYearRequest{}
	nulls, ok := decodeObject(w, r, &body, "year", "intro")
	if !ok {
		return
	}
	in, err := ParseYearRequest(body, nulls, true, h.service.Now())
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	y, err := h.service.CreateYear(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to create support year")
		return
	}
	renderYear(w, r, http.StatusCreated, y)
}

// UpdateYear changes a support year.
//
//	@Summary		Update support year (admin)
//	@Description	Changes only the fields present in the body (year, intro), neither of which may be null. The new year must be from 2007 to next year and free among non-deleted years.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Support year ID"
//	@Param			request				body		domain.SupportYearRequest					true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminSupportYear]	"Support year updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID, request body or fields, or year already taken"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Support year not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years/{id} [patch]
//	@Security		CookieAuth
func (h *Handlers) UpdateYear(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidYearID)
	if !ok {
		return
	}
	body := domain.SupportYearRequest{}
	nulls, ok := decodeObject(w, r, &body, "year", "intro")
	if !ok {
		return
	}
	in, err := ParseYearRequest(body, nulls, false, h.service.Now())
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	y, err := h.service.UpdateYear(r.Context(), actorID, id, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to update support year")
		return
	}
	renderYear(w, r, http.StatusOK, y)
}

// SetYearProjects sets the projects of a year and their order.
//
//	@Summary		Set support year projects (admin)
//	@Description	Sets the whole list of projects of the year at once, in order: listed projects are assigned at their index, every other project is removed from the year. project_ids is required (an empty list removes every project), holds at most 50 IDs, each once, of non-deleted projects; errors point at the item (project_ids[2]). A published year left without projects is no longer shown on the website. An unchanged list changes nothing.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Support year ID"
//	@Param			request				body		domain.SupportYearProjectsRequest			true	"Project IDs in order"
//	@Success		200					{object}	domain.Response[domain.AdminSupportYear]	"Projects set"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID, request body or project list"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Support year not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years/{id}/projects [put]
//	@Security		CookieAuth
func (h *Handlers) SetYearProjects(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidYearID)
	if !ok {
		return
	}
	body := domain.SupportYearProjectsRequest{}
	if _, ok := decodeObject(w, r, &body); !ok {
		return
	}
	ids, err := ParseProjectIDs(body.ProjectIDs)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	y, err := h.service.SetYearProjects(r.Context(), actorID, id, ids)
	if err != nil {
		renderServiceError(w, r, err, "failed to set support year projects")
		return
	}
	renderYear(w, r, http.StatusOK, y)
}

// PublishYear publishes a draft year.
//
//	@Summary		Publish support year (admin)
//	@Description	Publishes a draft year now. The year needs at least one project; otherwise 400 on projects.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Support year ID"
//	@Success		200					{object}	domain.Response[domain.AdminSupportYear]	"Support year published"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID or no projects"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Support year not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Support year is already published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishYear(w http.ResponseWriter, r *http.Request) {
	h.yearTransition(w, r, h.service.PublishYear, "failed to publish support year")
}

// UnpublishYear turns a published year back into a draft.
//
//	@Summary		Unpublish support year (admin)
//	@Description	Sets published_at to null; the year disappears from the website.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Support year ID"
//	@Success		200					{object}	domain.Response[domain.AdminSupportYear]	"Support year unpublished"
//	@Failure		400					{object}	domain.ErrorResponse						"Invalid support year ID"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Support year not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Support year is not published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/support-years/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishYear(w http.ResponseWriter, r *http.Request) {
	h.yearTransition(w, r, h.service.UnpublishYear, "failed to unpublish support year")
}

// DeleteYear soft-deletes a support year.
//
//	@Summary		Delete support year (admin)
//	@Description	Soft-deletes a draft or published year; its value becomes free and it disappears from the website. Its projects stay.
//	@Tags			admin-support
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Support year ID"
//	@Success		204					"Support year deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid support year ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Support year not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/support-years/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteYear(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidYearID)
	if !ok {
		return
	}
	if err := h.service.DeleteYear(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, "failed to delete support year")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) yearTransition(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*SupportYear, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidYearID)
	if !ok {
		return
	}
	y, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderYear(w, r, http.StatusOK, y)
}

func renderYear(w http.ResponseWriter, r *http.Request, status int, y *SupportYear) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminSupportYear]{Data: toAdminYear(y)})
}

func toAdminYear(y *SupportYear) domain.AdminSupportYear {
	projects := make([]domain.AdminSupportYearProject, 0, len(y.Projects))
	for _, p := range y.Projects {
		projects = append(projects, domain.AdminSupportYearProject{
			ID:         strconv.Itoa(p.ID),
			Title:      p.Title,
			StartsOn:   formatDate(p.StartsOn),
			EndsOn:     formatOptionalDate(p.EndsOn),
			FunderName: p.FunderName,
		})
	}
	return domain.AdminSupportYear{
		ID:          strconv.Itoa(y.ID),
		Year:        y.Year,
		Intro:       y.Intro,
		Status:      string(y.Status()),
		PublishedAt: formatOptionalTime(y.PublishedAt),
		Projects:    projects,
		CreatedAt:   formatTime(y.CreatedAt),
		UpdatedAt:   formatTime(y.UpdatedAt),
	}
}

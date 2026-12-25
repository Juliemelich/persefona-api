package support

import (
	"net/http"
	"strconv"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

const invalidProjectID = "Invalid project ID."

// ListProjects returns every non-deleted project.
//
//	@Summary		List projects (admin)
//	@Description	Returns every non-deleted project, newest start first, without paging, with its funder and the non-deleted support years it is assigned to.
//	@Tags			admin-support
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminProject]	"Projects retrieved"
//	@Failure		401	{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/projects [get]
//	@Security		CookieAuth
func (h *Handlers) ListProjects(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListProjects(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list projects")
		return
	}
	out := make([]domain.AdminProject, 0, len(list))
	for _, p := range list {
		out = append(out, toAdminProject(p))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminProject]{Data: out})
}

// GetProject returns a non-deleted project.
//
//	@Summary		Get project (admin)
//	@Description	Returns a non-deleted project. Missing and deleted projects are not found.
//	@Tags			admin-support
//	@Produce		json
//	@Param			id	path		integer									true	"Project ID"
//	@Success		200	{object}	domain.Response[domain.AdminProject]	"Project retrieved"
//	@Failure		400	{object}	domain.ErrorResponse					"Invalid project ID"
//	@Failure		401	{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse					"Project not found"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/projects/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) GetProject(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathID(w, r, invalidProjectID)
	if !ok {
		return
	}
	p, err := h.service.GetProject(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get project")
		return
	}
	renderProject(w, r, http.StatusOK, p)
}

// CreateProject stores a new project.
//
//	@Summary		Create project (admin)
//	@Description	Creates a project. title (at most 200 characters), perex (at most 600) and starts_on are required; ends_on (null when the end is not known) is not before starts_on; funder_id is a non-deleted funder or null. Projects have no publication state: they appear on the website through published support years.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.ProjectRequest					true	"Project"
//	@Success		201					{object}	domain.Response[domain.AdminProject]	"Project created"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid request body or fields"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/projects [post]
//	@Security		CookieAuth
func (h *Handlers) CreateProject(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	body := domain.ProjectRequest{}
	nulls, ok := decodeObject(w, r, &body, "title", "perex", "starts_on")
	if !ok {
		return
	}
	in, err := ParseProjectRequest(body, nulls, true)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	p, err := h.service.CreateProject(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to create project")
		return
	}
	renderProject(w, r, http.StatusCreated, p)
}

// UpdateProject changes a project.
//
//	@Summary		Update project (admin)
//	@Description	Changes only the fields present in the body; a change shows on the website at once in every published year of the project. title, perex and starts_on must not be null; null ends_on means the end is not known, null funder_id removes the funder. The period is checked against the stored dates.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Project ID"
//	@Param			request				body		domain.ProjectRequest					true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminProject]	"Project updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid ID, request body or fields"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Project not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/projects/{id} [patch]
//	@Security		CookieAuth
func (h *Handlers) UpdateProject(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidProjectID)
	if !ok {
		return
	}
	body := domain.ProjectRequest{}
	nulls, ok := decodeObject(w, r, &body, "title", "perex", "starts_on")
	if !ok {
		return
	}
	in, err := ParseProjectRequest(body, nulls, false)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	p, err := h.service.UpdateProject(r.Context(), actorID, id, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to update project")
		return
	}
	renderProject(w, r, http.StatusOK, p)
}

// DeleteProject soft-deletes a project.
//
//	@Summary		Delete project (admin)
//	@Description	Soft-deletes a project and, in the same transaction, removes it from every support year (the years are listed in the project's years before the delete). A published year left without projects is no longer shown on the website.
//	@Tags			admin-support
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Project ID"
//	@Success		204					"Project deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid project ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Project not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/projects/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteProject(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidProjectID)
	if !ok {
		return
	}
	if err := h.service.DeleteProject(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, "failed to delete project")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func renderProject(w http.ResponseWriter, r *http.Request, status int, p *Project) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminProject]{Data: toAdminProject(p)})
}

func toAdminProject(p *Project) domain.AdminProject {
	out := domain.AdminProject{
		ID:         strconv.Itoa(p.ID),
		Title:      p.Title,
		Perex:      p.Perex,
		StartsOn:   formatDate(p.StartsOn),
		EndsOn:     formatOptionalDate(p.EndsOn),
		FunderName: p.FunderName,
		Years:      p.Years,
		CreatedAt:  formatTime(p.CreatedAt),
		UpdatedAt:  formatTime(p.UpdatedAt),
	}
	if out.Years == nil {
		out.Years = []int{}
	}
	if p.FunderID != nil {
		id := strconv.Itoa(*p.FunderID)
		out.FunderID = &id
	}
	return out
}

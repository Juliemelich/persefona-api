package domain

// SupportYear is a published support year of the "Podporují nás" section
// with its projects in their editorial order. Years without a non-deleted
// project are not listed.
type SupportYear struct {
	Year     int              `json:"year" example:"2026"`
	Intro    string           `json:"intro" example:"V roce 2026 naši práci podpořili:"`
	Projects []SupportProject `json:"projects"`
} // @name SupportYear

// SupportProject is a project as shown in a support year. Without a funder,
// funder_name is null; without a logo, funder_logo_url is null.
// funder_logo_alt is null unless the logo says more than the funder name.
type SupportProject struct {
	ID            string  `json:"id" example:"12"`
	Title         string  `json:"title" example:"Poradenství pro oběti domácího násilí"`
	Perex         string  `json:"perex" example:"Bezplatné poradenství a doprovod k soudu."`
	StartsOn      string  `json:"starts_on" example:"2026-01-01"`
	EndsOn        *string `json:"ends_on" extensions:"x-nullable" example:"2026-12-31"`
	FunderName    *string `json:"funder_name" extensions:"x-nullable" example:"Jihomoravský kraj"`
	FunderLogoURL *string `json:"funder_logo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/funders/3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png"`
	FunderLogoAlt *string `json:"funder_logo_alt" extensions:"x-nullable" example:"Evropská unie – Evropský sociální fond plus"`
} // @name SupportProject

// AdminFunder is the staff representation of a non-deleted funder.
// project_count counts its non-deleted projects; a funder with projects
// cannot be deleted.
type AdminFunder struct {
	ID           string  `json:"id" example:"3"`
	Name         string  `json:"name" example:"Jihomoravský kraj"`
	LogoURL      *string `json:"logo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/funders/3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png"`
	LogoAlt      *string `json:"logo_alt" extensions:"x-nullable" example:"Evropská unie – Evropský sociální fond plus"`
	ProjectCount int     `json:"project_count" example:"2"`
	CreatedAt    string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt    string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminFunder

// FunderRequest creates or changes a funder. On create name is required; on
// PATCH only fields present in the body change. name (at most 200
// characters) is unique among non-deleted funders, ignoring case. logo_alt
// (at most 300 characters) is only for a logo that says more than the name;
// null or an empty string clears it.
type FunderRequest struct {
	Name    *string        `json:"name" maxLength:"200" example:"Jihomoravský kraj"`
	LogoAlt NullableString `json:"logo_alt" swaggertype:"string" extensions:"x-nullable" maxLength:"300" example:"Evropská unie – Evropský sociální fond plus"`
} // @name FunderRequest

// AdminProject is the staff representation of a non-deleted project. years
// lists the non-deleted support years the project is assigned to, oldest
// first.
type AdminProject struct {
	ID         string  `json:"id" example:"12"`
	Title      string  `json:"title" example:"Poradenství pro oběti domácího násilí"`
	Perex      string  `json:"perex" example:"Bezplatné poradenství a doprovod k soudu."`
	StartsOn   string  `json:"starts_on" example:"2026-01-01"`
	EndsOn     *string `json:"ends_on" extensions:"x-nullable" example:"2026-12-31"`
	FunderID   *string `json:"funder_id" extensions:"x-nullable" example:"3"`
	FunderName *string `json:"funder_name" extensions:"x-nullable" example:"Jihomoravský kraj"`
	Years      []int   `json:"years" example:"2025,2026"`
	CreatedAt  string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt  string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminProject

// ProjectRequest creates or changes a project. On create title, perex and
// starts_on are required; on PATCH only fields present in the body change.
// title has at most 200 and perex at most 600 characters. Dates are
// YYYY-MM-DD from 1990 to 2100; ends_on is not before starts_on, and null
// means the end is not known. funder_id is a non-deleted funder or null.
type ProjectRequest struct {
	Title    *string        `json:"title" maxLength:"200" example:"Poradenství pro oběti domácího násilí"`
	Perex    *string        `json:"perex" maxLength:"600" example:"Bezplatné poradenství a doprovod k soudu."`
	StartsOn *string        `json:"starts_on" example:"2026-01-01"`
	EndsOn   NullableString `json:"ends_on" swaggertype:"string" extensions:"x-nullable" example:"2026-12-31"`
	FunderID NullableString `json:"funder_id" swaggertype:"string" extensions:"x-nullable" example:"3"`
} // @name ProjectRequest

// AdminSupportYear is the staff representation of a non-deleted support
// year with its projects in their order. A published year without projects
// is not shown on the website.
type AdminSupportYear struct {
	ID          string                    `json:"id" example:"5"`
	Year        int                       `json:"year" example:"2026"`
	Intro       string                    `json:"intro" example:"V roce 2026 naši práci podpořili:"`
	Status      string                    `json:"status" enums:"draft,published" example:"draft"`
	PublishedAt *string                   `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	Projects    []AdminSupportYearProject `json:"projects"`
	CreatedAt   string                    `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   string                    `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminSupportYear

// AdminSupportYearProject is a project assigned to a support year.
type AdminSupportYearProject struct {
	ID         string  `json:"id" example:"12"`
	Title      string  `json:"title" example:"Poradenství pro oběti domácího násilí"`
	StartsOn   string  `json:"starts_on" example:"2026-01-01"`
	EndsOn     *string `json:"ends_on" extensions:"x-nullable" example:"2026-12-31"`
	FunderName *string `json:"funder_name" extensions:"x-nullable" example:"Jihomoravský kraj"`
} // @name AdminSupportYearProject

// SupportYearRequest creates or changes a support year. On create year is
// required; on PATCH only fields present in the body change. year runs from
// 2005 to next year and is unique among non-deleted years; intro is plain
// text of at most 1000 characters.
type SupportYearRequest struct {
	Year  *int    `json:"year" minimum:"2005" example:"2026"`
	Intro *string `json:"intro" maxLength:"1000" example:"V roce 2026 naši práci podpořili:"`
} // @name SupportYearRequest

// SupportYearProjectsRequest sets the projects of a support year and their
// order at once: every listed project is assigned at its index, every other
// project is removed from the year. At most 50 IDs, each once, of
// non-deleted projects.
type SupportYearProjectsRequest struct {
	ProjectIDs []string `json:"project_ids" example:"12,7"`
} // @name SupportYearProjectsRequest

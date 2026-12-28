package domain

// PageMinimal is a published text page in the public list.
type PageMinimal struct {
	Slug      string `json:"slug" example:"stiznosti"`
	Title     string `json:"title" example:"Stížnosti"`
	UpdatedAt string `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name PageMinimal

// Page is a published text page with its published attachments. effective_on
// is the date the text is valid from (YYYY-MM-DD) or null.
type Page struct {
	PageMinimal
	Lead        string     `json:"lead" example:"Jak podat stížnost a jak ji vyřídíme."`
	ContentHTML string     `json:"content_html" example:"<h2>Nadpis</h2>"`
	EffectiveOn *string    `json:"effective_on" extensions:"x-nullable" example:"2027-01-01"`
	Documents   []Document `json:"documents"`
} // @name Page

// Document is a published PDF. file_url is absolute (PUBLIC_FILES_BASE_URL +
// key) and opens the PDF inline. language is the language of the PDF.
type Document struct {
	Title         string `json:"title" example:"Formulář stížnosti"`
	Language      string `json:"language" enums:"cs,en" example:"cs"`
	FileURL       string `json:"file_url" example:"https://api.persefona.cz/files/documents/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"`
	FileSizeBytes int64  `json:"file_size_bytes" example:"245760"`
} // @name Document

// PlacementItem is a published page or document linked from a place of the
// website. A page has slug, a document has file_url and file_size_bytes; the
// others are null.
type PlacementItem struct {
	Kind          string  `json:"kind" enums:"page,document" example:"page"`
	Title         string  `json:"title" example:"Stížnosti"`
	Language      string  `json:"language" enums:"cs,en" example:"cs"`
	Slug          *string `json:"slug" extensions:"x-nullable" example:"stiznosti"`
	FileURL       *string `json:"file_url" extensions:"x-nullable"`
	FileSizeBytes *int64  `json:"file_size_bytes" extensions:"x-nullable"`
} // @name PlacementItem

// AdminPageMinimal is the staff representation of a page in the list.
// system_key is set for the pages the website refers to by name: they cannot
// be deleted and keep their slug. placements are the places that link to the
// page.
type AdminPageMinimal struct {
	ID          string   `json:"id" example:"3"`
	SystemKey   *string  `json:"system_key" extensions:"x-nullable" example:"privacy"`
	Slug        string   `json:"slug" example:"stiznosti"`
	Title       string   `json:"title" example:"Stížnosti"`
	Lead        string   `json:"lead" example:"Jak podat stížnost a jak ji vyřídíme."`
	Status      string   `json:"status" enums:"draft,published" example:"draft"`
	EffectiveOn *string  `json:"effective_on" extensions:"x-nullable" example:"2027-01-01"`
	Placements  []string `json:"placements" enums:"legal,help_violence,help_anger,education"`
	PublishedAt *string  `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt   string   `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   string   `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminPageMinimal

// AdminPage is a page with its text and attachments, drafts included.
type AdminPage struct {
	AdminPageMinimal
	ContentHTML string              `json:"content_html" example:"<h2>Nadpis</h2>"`
	Documents   []AdminPageDocument `json:"documents"`
} // @name AdminPage

// AdminPageDocument is a document attached to a page. A draft is left out on
// the website.
type AdminPageDocument struct {
	ID       string `json:"id" example:"7"`
	Title    string `json:"title" example:"Formulář stížnosti"`
	Language string `json:"language" enums:"cs,en" example:"cs"`
	Status   string `json:"status" enums:"draft,published" example:"draft"`
} // @name AdminPageDocument

// PageRequest creates or replaces the texts of a page. content_html is
// sanitized and repaired on write. effective_on is YYYY-MM-DD; omitted, null
// or blank stores no date.
type PageRequest struct {
	Title       string  `json:"title" example:"Stížnosti"`
	Lead        string  `json:"lead" example:"Jak podat stížnost a jak ji vyřídíme."`
	ContentHTML string  `json:"content_html" example:"<h2>Nadpis</h2>"`
	EffectiveOn *string `json:"effective_on" extensions:"x-nullable" example:"2027-01-01"`
} // @name PageRequest

// PageDocumentsRequest is the whole list of attachments in order.
type PageDocumentsRequest struct {
	DocumentIDs []string `json:"document_ids" example:"7,4"`
} // @name PageDocumentsRequest

// AdminDocument is the staff representation of a non-deleted document.
// Without a file, file_url and file_size_bytes are null. file_url is the
// public address and works only while the document is published; staff open
// the file through GET /v1/admin/documents/{id}/file. used_in lists the pages
// and places that link to it; a used document cannot be deleted.
type AdminDocument struct {
	ID            string        `json:"id" example:"7"`
	Title         string        `json:"title" example:"Formulář stížnosti"`
	Language      string        `json:"language" enums:"cs,en" example:"cs"`
	Status        string        `json:"status" enums:"draft,published" example:"draft"`
	FileURL       *string       `json:"file_url" extensions:"x-nullable"`
	FileSizeBytes *int64        `json:"file_size_bytes" extensions:"x-nullable" example:"245760"`
	UsedIn        DocumentUsage `json:"used_in"`
	PublishedAt   *string       `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt     string        `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt     string        `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminDocument

// DocumentUsage lists where a document is linked from.
type DocumentUsage struct {
	Pages      []DocumentUsagePage `json:"pages"`
	Placements []string            `json:"placements" enums:"legal,help_violence,help_anger,education"`
} // @name DocumentUsage

type DocumentUsagePage struct {
	ID     string `json:"id" example:"3"`
	Title  string `json:"title" example:"Stížnosti"`
	Status string `json:"status" enums:"draft,published" example:"published"`
} // @name DocumentUsagePage

// DocumentRequest creates or replaces the title and language of a document.
// language defaults to cs.
type DocumentRequest struct {
	Title    string `json:"title" example:"Formulář stížnosti"`
	Language string `json:"language" enums:"cs,en" example:"cs"`
} // @name DocumentRequest

// AdminPlacement is one place of the website with everything it links to in
// order, drafts included.
type AdminPlacement struct {
	Placement string               `json:"placement" enums:"legal,help_violence,help_anger,education" example:"legal"`
	Items     []AdminPlacementItem `json:"items"`
} // @name AdminPlacement

// AdminPlacementItem is a page or document in a placement. A draft is left
// out on the website.
type AdminPlacementItem struct {
	Kind   string `json:"kind" enums:"page,document" example:"page"`
	ID     string `json:"id" example:"3"`
	Title  string `json:"title" example:"Stížnosti"`
	Status string `json:"status" enums:"draft,published" example:"published"`
} // @name AdminPlacementItem

// PlacementsRequest is every place of the website that links to one page or
// document.
type PlacementsRequest struct {
	Placements []string `json:"placements" enums:"legal,help_violence,help_anger,education" example:"legal"`
} // @name PlacementsRequest

// PlacementRequest is the whole content of a placement in order.
type PlacementRequest struct {
	Items []PlacementItemRequest `json:"items"`
} // @name PlacementRequest

type PlacementItemRequest struct {
	Kind string `json:"kind" enums:"page,document" example:"page"`
	ID   string `json:"id" example:"3"`
} // @name PlacementItemRequest

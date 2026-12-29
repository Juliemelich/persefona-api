package domain

// MediaItem is a published link to an article, interview or report about
// Persefona in another medium.
type MediaItem struct {
	ID     string `json:"id" example:"7"`
	Outlet string `json:"outlet" example:"Název média"`
	Title  string `json:"title" example:"Titulek přesně podle redakce"`
	Date   string `json:"date" format:"date" example:"2026-01-02"`
	Kind   string `json:"kind" example:"Rozhovor"`
	URL    string `json:"url" format:"uri" example:"https://example.com/clanek"`
} // @name MediaItem

// AdminMediaItem is the staff representation of a draft or published link.
type AdminMediaItem struct {
	ID          string  `json:"id" example:"7"`
	Status      string  `json:"status" enums:"draft,published" example:"draft"`
	Outlet      string  `json:"outlet" example:"Název média"`
	Title       string  `json:"title" example:"Titulek přesně podle redakce"`
	Date        string  `json:"date" format:"date" example:"2026-01-02"`
	Kind        string  `json:"kind" example:"Rozhovor"`
	URL         string  `json:"url" format:"uri" example:"https://example.com/clanek"`
	PublishedAt *string `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt   string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminMediaItem

// MediaItemRequest creates or replaces a link. Every field is required, in a
// draft too. The publication state cannot be set here.
type MediaItemRequest struct {
	Outlet string `json:"outlet" maxLength:"60" example:"Název média"`
	Title  string `json:"title" maxLength:"200" example:"Titulek přesně podle redakce"`
	Date   string `json:"date" format:"date" example:"2026-01-02"`
	Kind   string `json:"kind" maxLength:"30" example:"Rozhovor"`
	URL    string `json:"url" maxLength:"2000" format:"uri" example:"https://example.com/clanek"`
} // @name MediaItemRequest

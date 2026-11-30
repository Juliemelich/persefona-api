package domain

// ArticleMinimal is a published article in the public list. Timestamps are
// RFC 3339 in UTC. Cover images are not supported yet, so both cover fields
// are always null.
type ArticleMinimal struct {
	ID             string  `json:"id" example:"42"`
	Slug           string  `json:"slug" example:"novy-clanek"`
	Title          string  `json:"title" example:"Nový článek"`
	Perex          string  `json:"perex" example:"Krátké shrnutí článku."`
	PublishedAt    string  `json:"published_at" example:"2026-01-02T03:04:05Z"`
	ReadingMinutes int     `json:"reading_minutes" example:"3"`
	CoverImageURL  *string `json:"cover_image_url" extensions:"x-nullable"`
	CoverImageAlt  *string `json:"cover_image_alt" extensions:"x-nullable"`
} // @name ArticleMinimal

// Article is a published article detail.
type Article struct {
	ArticleMinimal
	ContentHTML string `json:"content_html" example:"<h2>Nadpis</h2>"`
	UpdatedAt   string `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name Article

// AdminArticle is the staff representation of a draft or published article
// with its Czech translation. Cover images are not supported yet, so both
// cover fields are always null.
type AdminArticle struct {
	ID                  string  `json:"id" example:"42"`
	AuthorID            int     `json:"author_id" example:"1"`
	Status              string  `json:"status" enums:"draft,published" example:"draft"`
	Language            string  `json:"language" example:"cs"`
	Slug                string  `json:"slug" example:"novy-clanek"`
	Title               string  `json:"title" example:"Nový článek"`
	Perex               string  `json:"perex" example:"Krátké shrnutí článku."`
	ContentHTML         string  `json:"content_html" example:"<h2>Nadpis</h2>"`
	ReadingMinutes      int     `json:"reading_minutes" example:"3"`
	IsMachineTranslated bool    `json:"is_machine_translated" example:"false"`
	CoverImageURL       *string `json:"cover_image_url" extensions:"x-nullable"`
	CoverImageAlt       *string `json:"cover_image_alt" extensions:"x-nullable"`
	PublishedAt         *string `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt           string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt           string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminArticle

// ArticleRequest creates or replaces the Czech translation of an article.
// content_html is sanitized on write. When reading_minutes is omitted or
// null it is derived from the word count of content_html.
type ArticleRequest struct {
	Title          string `json:"title" example:"Nový článek"`
	Perex          string `json:"perex" example:"Krátké shrnutí článku."`
	ContentHTML    string `json:"content_html" example:"<h2>Nadpis</h2>"`
	ReadingMinutes *int   `json:"reading_minutes,omitempty" minimum:"1" example:"3"`
} // @name ArticleRequest

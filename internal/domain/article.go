package domain

// ArticleMinimal is a published article in the public list. Timestamps are
// RFC 3339 in UTC. cover_image_url is an absolute URL of the small card image
// in lists and of the large detail image in the article detail. Both cover
// fields are null when the article has no cover image.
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
// with its Czech translation. cover_image_url is an absolute URL of the small
// card image in lists and of the large detail image in single-article
// responses. Both cover fields are null when the article has no cover image.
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
// null it is derived from the word count of content_html. cover_image_alt is
// trimmed; omitted, null or blank stores null. It is required for publishing
// only when the article has a cover image. The cover image itself cannot be
// set through this request.
type ArticleRequest struct {
	Title          string  `json:"title" example:"Nový článek"`
	Perex          string  `json:"perex" example:"Krátké shrnutí článku."`
	ContentHTML    string  `json:"content_html" example:"<h2>Nadpis</h2>"`
	ReadingMinutes *int    `json:"reading_minutes,omitempty" minimum:"1" example:"3"`
	CoverImageAlt  *string `json:"cover_image_alt,omitempty" extensions:"x-nullable" example:"Popis titulního obrázku"`
} // @name ArticleRequest

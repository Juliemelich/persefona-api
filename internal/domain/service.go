package domain

// HelpService is a published service of "Jak pomáháme". group is the tab it
// belongs to. detail_html is sanitized HTML of the "text with lists" profile
// (p, br, strong, em, ul, ol, li, a[href]) and is "" when the service has no
// details to open. eyebrow may be "" and tags [].
type HelpService struct {
	ID          string   `json:"id" example:"7"`
	Group       string   `json:"group" enums:"violence,anger" example:"violence"`
	Title       string   `json:"title" example:"Sociální poradenství"`
	Eyebrow     string   `json:"eyebrow" example:"Začíná se tady"`
	Description string   `json:"description" example:"Text karty."`
	Tags        []string `json:"tags" example:"osobně i telefonem,anonymně"`
	DetailHTML  string   `json:"detail_html" example:"<p>Podrobnosti</p>"`
} // @name HelpService

// AdminHelpService is the staff representation of a draft or published
// service. translations always carries every supported language.
type AdminHelpService struct {
	ID          string   `json:"id" example:"7"`
	AuthorID    int      `json:"author_id" example:"1"`
	Status      string   `json:"status" enums:"draft,published" example:"draft"`
	Position    int      `json:"position" example:"0"`
	Group       string   `json:"group" enums:"violence,anger" example:"violence"`
	Title       string   `json:"title" example:"Sociální poradenství"`
	Eyebrow     string   `json:"eyebrow" example:"Začíná se tady"`
	Description string   `json:"description" example:"Text karty."`
	Tags        []string `json:"tags" example:"osobně i telefonem,anonymně"`
	DetailHTML  string   `json:"detail_html" example:"<p>Podrobnosti</p>"`
	PublishedAt *string  `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt   string   `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   string   `json:"updated_at" example:"2026-01-02T03:04:05Z"`

	Translations AdminHelpServiceTranslations `json:"translations"`
} // @name AdminHelpService

// AdminHelpServiceTranslations holds the translations by language code.
type AdminHelpServiceTranslations struct {
	En AdminHelpServiceTranslation `json:"en"`
} // @name AdminHelpServiceTranslations

// AdminHelpServiceTranslation is one translation of a service. A missing
// translation has empty texts and null times. is_outdated tells that a Czech
// text has changed since the translation was last saved.
type AdminHelpServiceTranslation struct {
	Status      string   `json:"status" enums:"missing,draft,published" example:"draft"`
	IsOutdated  bool     `json:"is_outdated" example:"false"`
	Title       string   `json:"title" example:"Social counselling"`
	Eyebrow     string   `json:"eyebrow" example:"Start here"`
	Description string   `json:"description" example:"Card text."`
	Tags        []string `json:"tags" example:"in person or by phone,anonymous"`
	DetailHTML  string   `json:"detail_html" example:"<p>Details</p>"`
	PublishedAt *string  `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt   *string  `json:"created_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   *string  `json:"updated_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
} // @name AdminHelpServiceTranslation

// HelpServiceRequest creates or replaces the Czech texts and the group of a
// service. Omitted texts are stored empty. The position and the publication
// state cannot be set here.
type HelpServiceRequest struct {
	Group       string   `json:"group" enums:"violence,anger" example:"violence"`
	Title       string   `json:"title" maxLength:"80" example:"Sociální poradenství"`
	Eyebrow     string   `json:"eyebrow" maxLength:"30" example:"Začíná se tady"`
	Description string   `json:"description" maxLength:"400" example:"Text karty."`
	Tags        []string `json:"tags" maxItems:"5" example:"osobně i telefonem,anonymně"`
	DetailHTML  string   `json:"detail_html" maxLength:"10000" example:"<p>Podrobnosti</p>"`
} // @name HelpServiceRequest

// HelpServiceTranslationRequest is the whole translation of a service. Every
// field is required, empty values are allowed in a draft.
type HelpServiceTranslationRequest struct {
	Title       *string   `json:"title" maxLength:"80" example:"Social counselling"`
	Eyebrow     *string   `json:"eyebrow" maxLength:"30" example:"Start here"`
	Description *string   `json:"description" maxLength:"400" example:"Card text."`
	Tags        *[]string `json:"tags" maxItems:"5"`
	DetailHTML  *string   `json:"detail_html" maxLength:"10000" example:"<p>Details</p>"`
} // @name HelpServiceTranslationRequest

// HelpServiceOrderRequest sets the order of one group. ids lists each of its
// non-deleted services (drafts and published) exactly once, as decimal
// strings in the new order.
type HelpServiceOrderRequest struct {
	Group string   `json:"group" enums:"violence,anger" example:"violence"`
	IDs   []string `json:"ids" example:"7,3,12"`
} // @name HelpServiceOrderRequest

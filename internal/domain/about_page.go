package domain

// AboutPageStat is one figure of the "Kdo jsme" page. value is a display
// string; thousands are separated by a non-breaking space (U+00A0).
type AboutPageStat struct {
	Value string `json:"value" example:"2 859"`
	Label string `json:"label" example:"konzultací osobně, telefonem, e-mailem i chatem"`
} // @name AboutPageStat

// AboutPage is the public "Kdo jsme" content. text_html is sanitized HTML of
// the "Kdo jsme" profile (p, br, strong, em, a[href]). stats_year is null when
// there are no figures. Without a photo, photo_url, photo_url_large and
// photo_alt are null. photo_url is the variant up to 960 px wide,
// photo_url_large up to 1920 px; both keep the photo's aspect ratio.
type AboutPage struct {
	TextHTML      string          `json:"text_html" example:"<p>Persefona vznikla v roce 2007 v Brně.</p>"`
	StatsYear     *int            `json:"stats_year" extensions:"x-nullable" example:"2020"`
	Stats         []AboutPageStat `json:"stats"`
	PhotoURL      *string         `json:"photo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg"`
	PhotoURLLarge *string         `json:"photo_url_large" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/lg.jpg"`
	PhotoAlt      *string         `json:"photo_alt" extensions:"x-nullable" example:"Poradenská místnost"`
	UpdatedAt     string          `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AboutPage

// AdminAboutPage is the staff representation of the "Kdo jsme" page. Unlike
// the public shape it carries the stored stats_year even without figures and
// the stored photo_alt (a string, possibly empty) even without a photo, which
// keeps its alt text when removed.
// translations always carries every supported language.
type AdminAboutPage struct {
	TextHTML      string          `json:"text_html" example:"<p>Persefona vznikla v roce 2007 v Brně.</p>"`
	StatsYear     *int            `json:"stats_year" extensions:"x-nullable" example:"2020"`
	Stats         []AboutPageStat `json:"stats"`
	PhotoURL      *string         `json:"photo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg"`
	PhotoURLLarge *string         `json:"photo_url_large" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/lg.jpg"`
	PhotoAlt      string          `json:"photo_alt" example:"Poradenská místnost"`
	CreatedAt     string          `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt     string          `json:"updated_at" example:"2026-01-02T03:04:05Z"`

	Translations AdminAboutPageTranslations `json:"translations"`
} // @name AdminAboutPage

// AdminAboutPageTranslations holds the translations by language code.
type AdminAboutPageTranslations struct {
	En AdminAboutPageTranslation `json:"en"`
} // @name AdminAboutPageTranslations

// AboutPageStatLabel is the translated label of the figure whose Czech label
// is source_label.
type AboutPageStatLabel struct {
	SourceLabel string `json:"source_label" example:"konzultací osobně, telefonem, e-mailem i chatem"`
	Label       string `json:"label" example:"consultations in person, by phone, email and chat"`
} // @name AboutPageStatLabel

// AdminAboutPageTranslation is one translation of the "Kdo jsme" page. A
// missing translation has empty texts and null times. is_outdated tells that
// a Czech text has changed since the translation was last saved.
// stats_labels lists only translated figures and may still hold a label of a
// figure that has been renamed or removed since.
type AdminAboutPageTranslation struct {
	Status      string               `json:"status" enums:"missing,draft,published" example:"draft"`
	IsOutdated  bool                 `json:"is_outdated" example:"false"`
	TextHTML    string               `json:"text_html" example:"<p>Persefona was founded in Brno in 2007.</p>"`
	StatsLabels []AboutPageStatLabel `json:"stats_labels"`
	PhotoAlt    string               `json:"photo_alt" example:"Counselling room"`
	PublishedAt *string              `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt   *string              `json:"created_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	UpdatedAt   *string              `json:"updated_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
} // @name AdminAboutPageTranslation

// AboutPageTranslationRequest is the whole translation of the "Kdo jsme"
// page. Every field is required, empty values are allowed in a draft.
type AboutPageTranslationRequest struct {
	TextHTML    *string               `json:"text_html" example:"<p>Persefona was founded in Brno in 2007.</p>"`
	StatsLabels *[]AboutPageStatLabel `json:"stats_labels"`
	PhotoAlt    *string               `json:"photo_alt" maxLength:"300" example:"Counselling room"`
} // @name AboutPageTranslationRequest

// AboutPageRequest changes the "Kdo jsme" page. Only fields present in the
// body change; a missing field is kept. null is allowed only for stats_year
// and clears the year (only while there are no figures); null in text_html,
// stats or photo_alt is a validation error on that field. stats is always
// sent whole and replaces the stored list. text_html is sanitized with the
// "Kdo jsme" profile.
type AboutPageRequest struct {
	TextHTML  *string          `json:"text_html" example:"<p>Persefona vznikla v roce 2007 v Brně.</p>"`
	StatsYear *int             `json:"stats_year" extensions:"x-nullable" example:"2020"`
	Stats     *[]AboutPageStat `json:"stats"`
	PhotoAlt  *string          `json:"photo_alt" maxLength:"300" example:"Poradenská místnost"`
} // @name AboutPageRequest

package domain

// EducationStep is one item of "Jak kurzy probíhají". Both texts are plain.
type EducationStep struct {
	Title string `json:"title" maxLength:"60" example:"Přijedeme k vám"`
	Text  string `json:"text" maxLength:"400" example:"Kurzy vedeme po celé ČR."`
} // @name EducationStep

// EducationPage is the public content of the editable parts of "Vzdělávání".
// While the page is a draft, steps is [] and the photo fields are null.
// photo_url is the variant up to 960 px wide, photo_url_large up to 1920 px;
// both keep the photo's aspect ratio.
type EducationPage struct {
	Steps         []EducationStep `json:"steps"`
	PhotoURL      *string         `json:"photo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/education/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg"`
	PhotoURLLarge *string         `json:"photo_url_large" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/education/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/lg.jpg"`
	PhotoAlt      *string         `json:"photo_alt" extensions:"x-nullable" example:"Prázdná učebna připravená na kurz"`
} // @name EducationPage

// AdminEducationPage is the staff representation of the page, draft or
// published. photo_alt is "" without a photo.
type AdminEducationPage struct {
	Status        string          `json:"status" enums:"draft,published" example:"draft"`
	Steps         []EducationStep `json:"steps"`
	PhotoURL      *string         `json:"photo_url" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/education/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg"`
	PhotoURLLarge *string         `json:"photo_url_large" extensions:"x-nullable" example:"https://api.persefona.cz/images/pages/education/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/lg.jpg"`
	PhotoAlt      string          `json:"photo_alt" example:"Prázdná učebna připravená na kurz"`
	PublishedAt   *string         `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt     string          `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt     string          `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminEducationPage

// EducationPageRequest changes the page. Only fields present in the body
// change and null is a validation error. steps is always sent whole.
// photo_alt can be changed only while there is a photo.
type EducationPageRequest struct {
	Steps    *[]EducationStep `json:"steps" maxItems:"8"`
	PhotoAlt *string          `json:"photo_alt" maxLength:"300" example:"Prázdná učebna připravená na kurz"`
} // @name EducationPageRequest

// CourseFeedback is a published quote of a course participant.
type CourseFeedback struct {
	ID        string `json:"id" example:"7"`
	Quote     string `json:"quote" example:"Text citace bez uvozovek."`
	Signature string `json:"signature" example:"sociální pracovnice"`
	Course    string `json:"course" example:"Práce s agresí"`
} // @name CourseFeedback

// AdminCourseFeedback is the staff representation of a draft or published
// quote. consent_confirmed tells that staff confirmed a written consent to
// exactly these texts. is_on_website is false for a published quote that does
// not fit the number of quotes the website shows.
type AdminCourseFeedback struct {
	ID               string  `json:"id" example:"7"`
	Status           string  `json:"status" enums:"draft,published" example:"draft"`
	IsOnWebsite      bool    `json:"is_on_website" example:"false"`
	Position         int     `json:"position" example:"0"`
	Quote            string  `json:"quote" example:"Text citace bez uvozovek."`
	Signature        string  `json:"signature" example:"sociální pracovnice"`
	Course           string  `json:"course" example:"Práce s agresí"`
	ConsentGivenOn   *string `json:"consent_given_on" extensions:"x-nullable" example:"2026-01-02"`
	ConsentForm      *string `json:"consent_form" extensions:"x-nullable" enums:"paper,email,online_form" example:"paper"`
	ConsentConfirmed bool    `json:"consent_confirmed" example:"true"`
	PublishedAt      *string `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt        string  `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt        string  `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminCourseFeedback

// CourseFeedbackRequest creates or replaces a quote. confirm_consent true
// states that the participant gave a written consent to exactly the quote,
// signature and course of this request. It is not called consent_confirmed as
// in the response on purpose: a client that sends back what it has read must
// not confirm a consent to a changed text. The position and the publication
// state cannot be set here.
type CourseFeedbackRequest struct {
	Quote          string  `json:"quote" maxLength:"400" example:"Text citace bez uvozovek."`
	Signature      string  `json:"signature" maxLength:"80" example:"sociální pracovnice"`
	Course         string  `json:"course" maxLength:"120" example:"Práce s agresí"`
	ConsentGivenOn *string `json:"consent_given_on" extensions:"x-nullable" example:"2026-01-02"`
	ConsentForm    *string `json:"consent_form" extensions:"x-nullable" enums:"paper,email,online_form" example:"paper"`
	ConfirmConsent *bool   `json:"confirm_consent,omitempty" example:"true"`
} // @name CourseFeedbackRequest

// CourseFeedbackOrderRequest lists every quote (drafts and published) exactly
// once, as decimal strings in the new order.
type CourseFeedbackOrderRequest struct {
	IDs []string `json:"ids" example:"7,3,12"`
} // @name CourseFeedbackOrderRequest

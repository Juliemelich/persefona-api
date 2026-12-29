// Package coursefeedbacks manages the quotes of course participants shown on
// "Vzdělávání". A quote is personal data published with a written consent:
//
//   - it can be public only while staff have confirmed a consent to exactly
//     its texts;
//   - withdrawing the consent is Delete, which removes the row for good;
//   - neither the audit log nor the server log may ever hold a quote, its
//     signature, the course or the consent. Every value is validated before it
//     reaches the database, because PostgreSQL writes a row refused by a
//     constraint to its own log.
package coursefeedbacks

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

// MaxPublic is how many published quotes the website shows.
const MaxPublic = 6

var (
	ErrNotFound         = errors.New("course feedback not found")
	ErrAlreadyPublished = errors.New("course feedback is already published")
	ErrNotPublished     = errors.New("course feedback is not published")
	// ErrOrderChanged means the submitted order does not match the stored
	// quotes: one was added or deleted meanwhile.
	ErrOrderChanged = errors.New("course feedback list changed")

	errInvalidBody = errors.New("invalid request body")
)

// ConsentForm says how the participant gave the consent.
type ConsentForm string

const (
	ConsentPaper      ConsentForm = "paper"
	ConsentEmail      ConsentForm = "email"
	ConsentOnlineForm ConsentForm = "online_form"
)

func (f ConsentForm) valid() bool {
	return f == ConsentPaper || f == ConsentEmail || f == ConsentOnlineForm
}

// Texts is what the consent covers and what the website shows.
type Texts struct {
	Quote     string
	Signature string
	Course    string
}

// RawInput is a request of staff before validation.
type RawInput struct {
	Texts
	ConsentGivenOn *string
	ConsentForm    *string
	ConfirmConsent *bool
}

// Input is a validated request. ConfirmConsent true is an explicit statement
// that the written consent covers exactly Texts, which only the person who saw
// the document can make; false takes an earlier one back. Nil says nothing: an
// earlier confirmation then holds only while Texts stay the same.
type Input struct {
	Texts
	ConsentGivenOn *time.Time
	ConsentForm    *ConsentForm
	ConfirmConsent *bool
}

// confirmsConsent tells whether the request itself confirms the consent.
func (in Input) confirmsConsent() bool {
	return in.ConfirmConsent != nil && *in.ConfirmConsent
}

// consentAfter tells whether the consent is confirmed once in replaces
// current. The confirmation of the old wording never passes to a new one.
func (in Input) consentAfter(current *Feedback) bool {
	if in.ConfirmConsent != nil {
		return *in.ConfirmConsent
	}
	return current.ConsentConfirmedAt != nil && current.Texts == in.Texts
}

// Feedback is a stored quote. IsOnWebsite tells whether a published one is
// among the first MaxPublic.
type Feedback struct {
	ID int
	Texts
	ConsentGivenOn     *time.Time
	ConsentForm        *ConsentForm
	ConsentConfirmedAt *time.Time
	Position           int
	PublishedAt        *time.Time
	IsOnWebsite        bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ValidationError carries field errors rendered as a 400 validation response.
type ValidationError struct {
	Errors []domain.ValidationError
}

func (e *ValidationError) Error() string {
	fields := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		fields = append(fields, fe.Field)
	}
	return "invalid course feedback: " + strings.Join(fields, ", ")
}

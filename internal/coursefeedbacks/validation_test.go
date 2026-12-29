package coursefeedbacks

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

func ptr[T any](v T) *T { return &v }

func checkErrors(t *testing.T, err error, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		for _, e := range validationErr.Errors {
			got[e.Field] = e.Message
		}
	} else if err != nil {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPrepareInput(t *testing.T) {
	// Half past midnight on 2 January in Prague.
	now := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		in   RawInput
		want map[string]string
	}{
		"draft with a quote only": {RawInput{Texts: Texts{Quote: "Text"}}, nil},
		"no quote":                {RawInput{Texts: Texts{Quote: " \n"}}, map[string]string{"quote": quoteRequiredMessage}},
		"at the limits":           {RawInput{Texts: Texts{strings.Repeat("ž", 400), strings.Repeat("ž", 80), strings.Repeat("ž", 120)}}, nil},
		"too long": {RawInput{Texts: Texts{strings.Repeat("ž", 401), strings.Repeat("ž", 81), strings.Repeat("ž", 121)}}, map[string]string{
			"quote": "Must not exceed 400 characters.", "signature": "Must not exceed 80 characters.", "course": "Must not exceed 120 characters.",
		}},
		"null byte":                {RawInput{Texts: Texts{Quote: "a\x00b"}}, map[string]string{"quote": nullByteMessage}},
		"confirmed without a date": {RawInput{Texts: Texts{Quote: "a"}, ConfirmConsent: ptr(true)}, map[string]string{"consent_given_on": consentDateNeeded, "consent_form": consentFormNeeded}},
		"not a date":               {RawInput{Texts: Texts{Quote: "a"}, ConsentGivenOn: ptr("2. 1. 2026"), ConsentForm: ptr("fax")}, map[string]string{"consent_given_on": consentDateMessage, "consent_form": consentFormMessage}},
		"today after midnight":     {RawInput{Texts: Texts{Quote: "a"}, ConsentGivenOn: ptr("2026-01-02")}, nil},
		"tomorrow":                 {RawInput{Texts: Texts{Quote: "a"}, ConsentGivenOn: ptr("2026-01-03")}, map[string]string{"consent_given_on": consentDateRangeMessage}},
		"typing error in the year": {RawInput{Texts: Texts{Quote: "a"}, ConsentGivenOn: ptr("0206-01-02")}, map[string]string{"consent_given_on": consentDateRangeMessage}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := PrepareInput(tc.in, now)
			checkErrors(t, err, tc.want)
		})
	}
}

func TestPublishable(t *testing.T) {
	checkErrors(t, publishable(Texts{Quote: "a"}, false), map[string]string{"signature": signatureNeeded, "course": courseNeeded, "consent_confirmed": consentNeeded})
	checkErrors(t, publishable(Texts{"[PRACOVNÍ TEXT] a", "[pracovní text]", "[PRACOVNÍ TEXT]"}, true), map[string]string{
		"quote": translation.MsgWorkingText, "signature": translation.MsgWorkingText, "course": translation.MsgWorkingText,
	})
	checkErrors(t, publishable(Texts{"a", "b", "c"}, true), nil)
}

func TestCheckUpdate(t *testing.T) {
	when := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	stored := Texts{"a", "b", "c"}
	quote, signature, course := Texts{"x", "b", "c"}, Texts{"a", "x", "c"}, Texts{"a", "b", "x"}
	dated := func(texts Texts, confirm *bool) Input {
		return Input{Texts: texts, ConsentGivenOn: &when, ConsentForm: ptr(ConsentPaper), ConfirmConsent: confirm}
	}
	refused := map[string]string{"consent_confirmed": consentNeededForChange}
	for name, tc := range map[string]struct {
		in        Input
		confirmed bool
		// For a published quote; a draft with these inputs is always saved.
		want map[string]string
	}{
		"new quote without a confirmation":     {dated(quote, nil), false, refused},
		"new signature without a confirmation": {dated(signature, nil), false, refused},
		"new course without a confirmation":    {dated(course, nil), false, refused},
		"new quote, consent denied":            {dated(quote, ptr(false)), false, refused},
		"new quote with a confirmation":        {dated(quote, ptr(true)), true, nil},
		"same texts":                           {dated(stored, nil), true, nil},
		"same texts, consent taken back":       {dated(stored, ptr(false)), false, map[string]string{"consent_confirmed": consentNeeded}},
	} {
		t.Run(name, func(t *testing.T) {
			draft := &Feedback{Texts: stored, ConsentConfirmedAt: &when}
			if got := tc.in.consentAfter(draft); got != tc.confirmed {
				t.Errorf("confirmed: got %v", got)
			}
			checkErrors(t, checkUpdate(draft, tc.in), nil)
			checkErrors(t, checkUpdate(&Feedback{Texts: stored, ConsentConfirmedAt: &when, PublishedAt: &when}, tc.in), tc.want)
		})
	}

	// A confirmation that stays still needs its date and form.
	checkErrors(t, checkUpdate(&Feedback{Texts: stored, ConsentConfirmedAt: &when}, Input{Texts: stored}),
		map[string]string{"consent_given_on": consentDateNeeded, "consent_form": consentFormNeeded})
	if (Input{Texts: stored}).consentAfter(&Feedback{Texts: stored}) {
		t.Error("an unconfirmed consent became confirmed")
	}
}

// A client that changes a text and sends back the rest of a response confirms
// nothing.
func TestDecodeInputIgnoresConsentOfResponse(t *testing.T) {
	for body, want := range map[string]*bool{
		`{"quote": "a", "consent_confirmed": true}`: nil,
		`{"quote": "a", "confirm_consent": true}`:   ptr(true),
	} {
		in, err := decodeInput(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
		if err != nil || in.Quote != "a" || (in.ConfirmConsent == nil) != (want == nil) {
			t.Errorf("%s: got %+v, %v", body, in, err)
		}
	}
}

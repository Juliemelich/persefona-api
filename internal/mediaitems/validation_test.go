package mediaitems

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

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

func valid() Content {
	return Content{Outlet: "Deník", Title: "Titulek", Date: "2026-01-01", Kind: "Článek", URL: "https://example.com/a"}
}

func TestPrepare(t *testing.T) {
	// Half past midnight on 2 January in Prague.
	now := time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		change func(*Content)
		want   map[string]string
	}{
		"complete": {func(*Content) {}, nil},
		"nothing": {func(c *Content) { *c = Content{Title: " \n"} }, map[string]string{
			"outlet": outletRequiredMessage, "title": titleRequiredMessage, "date": dateRequiredMessage, "kind": kindRequiredMessage, "url": urlRequiredMessage,
		}},
		"at the limits": {func(c *Content) {
			c.Outlet, c.Title, c.Kind = strings.Repeat("ž", 60), strings.Repeat("ž", 200), strings.Repeat("ž", 30)
			c.URL = "https://example.com/" + strings.Repeat("a", 1980)
		}, nil},
		"too long": {func(c *Content) {
			c.Outlet, c.Title, c.Kind = strings.Repeat("ž", 61), strings.Repeat("ž", 201), strings.Repeat("ž", 31)
			c.URL = "https://example.com/" + strings.Repeat("a", 1981)
		}, map[string]string{
			"outlet": tooLongMessage(60), "title": tooLongMessage(200), "kind": tooLongMessage(30), "url": tooLongMessage(2000),
		}},
		"null byte":                {func(c *Content) { c.Title = "a\x00b" }, map[string]string{"title": controlMessage}},
		"title in capitals":        {func(c *Content) { c.Title = "TITULEK REDAKCE" }, nil},
		"today after midnight":     {func(c *Content) { c.Date = "2026-01-02" }, nil},
		"tomorrow":                 {func(c *Content) { c.Date = "2026-01-03" }, map[string]string{"date": dateRangeMessage}},
		"typing error in the year": {func(c *Content) { c.Date = "0206-01-02" }, map[string]string{"date": dateRangeMessage}},
		"day that does not exist":  {func(c *Content) { c.Date = "2025-02-30" }, map[string]string{"date": dateMessage}},
		"Czech date":               {func(c *Content) { c.Date = "2. 1. 2026" }, map[string]string{"date": dateMessage}},
	} {
		t.Run(name, func(t *testing.T) {
			in := valid()
			tc.change(&in)
			_, err := Prepare(in, now)
			checkErrors(t, err, tc.want)
		})
	}

	for _, outlet := range []string{"MF DNES", "DVTV", "iROZHLAS"} {
		in := valid()
		in.Outlet = outlet
		if got, err := Prepare(in, now); err != nil || got.Outlet != outlet {
			t.Errorf("%s must stay as the medium writes it: got %q, %v", outlet, got.Outlet, err)
		}
	}

	got, err := Prepare(Content{Outlet: " Deník ", Title: "Dva\n řádky", Date: " 2026-01-01 ", Kind: "Esej\t", URL: " https://example.com/a\n"}, now)
	if want := (Content{"Deník", "Dva řádky", "2026-01-01", "Esej", "https://example.com/a"}); err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestPrepareURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://example.com":                      "https://example.com",
		"HTTPS://WWW.Example.COM/Cesta?Q=A#Cast":   "https://www.example.com/Cesta?Q=A#Cast",
		"https://háčky.example.cz/článek":          "https://háčky.example.cz/článek",
		"https://xn--hky-ela5q.cz/a%20b":           "https://xn--hky-ela5q.cz/a%20b",
		"https://example.com?a=https://b.cz/@c:80": "https://example.com?a=https://b.cz/@c:80",
	} {
		if got, message := prepareURL(raw); got != want || message != "" {
			t.Errorf("%s: got %s, %q", raw, got, message)
		}
	}
	for raw, want := range map[string]string{
		"http://example.com/a":             urlSchemeMessage,
		"example.com/a":                    urlSchemeMessage,
		"//example.com/a":                  urlSchemeMessage,
		"javascript:alert(1)":              urlSchemeMessage,
		"data:text/html,x":                 urlSchemeMessage,
		"java\nscript:alert(1)":            urlSchemeMessage,
		"https:/example.com":               urlSchemeMessage,
		"https://":                         urlMessage,
		"https:///example.com":             urlMessage,
		"https://localhost/a":              urlMessage,
		"https://127.0.0.1/a":              urlMessage,
		"https://[::1]/a":                  urlMessage,
		"https://example.com:8443/a":       urlMessage,
		"https://denik.cz@example.com/a":   urlMessage,
		"https://user:pass@example.com/a":  urlMessage,
		"https://example..com/a":           urlMessage,
		"https://-example.com/a":           urlMessage,
		"https://exa mple.com/a":           urlMessage,
		"https://exam%70le.com/a":          urlMessage,
		"https://example.com\\@denik.cz/a": urlMessage,
		"https://example.com/a\\b":         urlMessage,
		"https://example.com/a b":          urlMessage,
		"https://example.com/a\nb":         urlMessage,
		"https://example.com/a\x00":        urlMessage,
		"https://example.com/\xff":         urlMessage,
		"https://example.com/%zz":          urlMessage,
	} {
		if _, message := prepareURL(raw); message != want {
			t.Errorf("%q: got %q, want %q", raw, message, want)
		}
	}
}

func TestPublishable(t *testing.T) {
	checkErrors(t, publishable(valid()), nil)
	checkErrors(t, publishable(Content{Outlet: "[PRACOVNÍ TEXT] a", Title: "[pracovní text]", Kind: "[PRACOVNÍ TEXT]"}), map[string]string{
		"outlet": translation.MsgWorkingText, "title": translation.MsgWorkingText, "kind": translation.MsgWorkingText,
	})
}

func TestChangedFields(t *testing.T) {
	if got := changedFields(valid(), valid()); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	if got := changedFields(Content{}, valid()); !slices.Equal(got, []string{"outlet", "title", "date", "kind", "url"}) {
		t.Errorf("got %v", got)
	}
}

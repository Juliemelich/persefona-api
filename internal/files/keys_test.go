package files

import (
	"errors"
	"strings"
	"testing"
)

const testUUID = "0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"

func TestNewAnnualReportKeyIsPublicAndUnique(t *testing.T) {
	a, b := NewAnnualReportKey(7), NewAnnualReportKey(7)
	if a == b {
		t.Fatal("every upload must get a new key")
	}
	if !strings.HasPrefix(a, "annual-reports/7/") || !strings.HasSuffix(a, ".pdf") || !IsPublicFileKey(a) {
		t.Fatalf("unexpected key %q", a)
	}
}

func TestNewDocumentKeyIsPublicAndUnique(t *testing.T) {
	a, b := NewDocumentKey(7), NewDocumentKey(7)
	if a == b || !strings.HasPrefix(a, "documents/7/") || !IsPublicFileKey(a) {
		t.Fatalf("unexpected keys %q, %q", a, b)
	}
}

func TestIsPublicFileKey(t *testing.T) {
	if !IsPublicFileKey("annual-reports/7/" + testUUID + ".pdf") {
		t.Fatal("expected a generated key to be public")
	}
	for _, key := range []string{
		"",
		"annual-reports/0/" + testUUID + ".pdf",
		"annual-reports/07/" + testUUID + ".pdf",
		"annual-reports/12345678901/" + testUUID + ".pdf",
		"annual-reports/7/" + strings.ToUpper(testUUID) + ".pdf",
		"annual-reports/7/" + testUUID + ".PDF",
		"annual-reports/7/" + testUUID + ".pdf/",
		"annual-reports/7/" + testUUID + ".pdf\n",
		"annual-reports/7/" + testUUID,
		"annual-reports/7/../" + testUUID + ".pdf",
		"/annual-reports/7/" + testUUID + ".pdf",
		"articles/7/" + testUUID + "/card.jpg",
		"pages/about/" + testUUID + "/md.jpg",
		"documents/0/" + testUUID + ".pdf",
		"documents/7/" + testUUID + "/a.pdf",
		"xdocuments/7/" + testUUID + ".pdf",
		"other/7/" + testUUID + ".pdf",
	} {
		if IsPublicFileKey(key) {
			t.Errorf("%q must not be public", key)
		}
	}
}

func TestURLBuilder(t *testing.T) {
	key := "annual-reports/7/" + testUUID + ".pdf"
	got, err := NewURLBuilder("http://localhost:3001/files/").FileURL(key)
	if err != nil || got != "http://localhost:3001/files/"+key {
		t.Fatalf("unexpected URL %q, %v", got, err)
	}
	if _, err := NewURLBuilder("").FileURL(key); !errors.Is(err, ErrBaseURLNotConfigured) {
		t.Fatalf("expected ErrBaseURLNotConfigured, got %v", err)
	}
	if _, err := NewURLBuilder("http://files.example.com").FileURL(key); err == nil {
		t.Fatal("expected an error for an invalid base URL")
	}
	if _, err := NewURLBuilder("https://api.example.com/files").FileURL("../secret"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

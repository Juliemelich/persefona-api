package images

import (
	"errors"
	"strings"
	"testing"
)

const sampleKey = "articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"

func TestVariantKeyUsesDeterministicJPEGSuffix(t *testing.T) {
	cases := map[Variant]string{
		VariantCard:   sampleKey + "/card.jpg",
		VariantDetail: sampleKey + "/detail.jpg",
	}
	for v, want := range cases {
		got, err := VariantKey(sampleKey, v)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", v, err)
		}
		if got != want {
			t.Errorf("%s: expected %q, got %q", v, want, got)
		}
		if got == sampleKey {
			t.Errorf("%s: variant key must differ from the base key", v)
		}
	}
}

func TestVariantKeyRejectsUnknownVariantAndUnsafeKeys(t *testing.T) {
	if _, err := VariantKey(sampleKey, Variant("original")); !errors.Is(err, ErrUnknownVariant) {
		t.Errorf("expected ErrUnknownVariant, got %v", err)
	}
	for _, key := range []string{
		"",
		"/articles/42/x",
		"articles/42/x/",
		"articles//x",
		"articles/../x",
		"./x",
		"articles/42/x?y=1",
		"articles/42/x#y",
		"articles/42/a b",
		"articles\\42",
		"https://evil.example.com/x",
		"articles/42/%2e%2e",
	} {
		if _, err := VariantKey(key, VariantCard); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%q: expected ErrInvalidKey, got %v", key, err)
		}
	}
}

func TestURLBuilderBuildsAbsoluteVariantURLs(t *testing.T) {
	b := NewURLBuilder("https://images.example.com/persefona")
	card, err := b.VariantURL(sampleKey, VariantCard)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "https://images.example.com/persefona/" + sampleKey + "/card.jpg"; card != want {
		t.Errorf("expected %q, got %q", want, card)
	}
	detail, err := b.VariantURL(sampleKey, VariantDetail)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "https://images.example.com/persefona/" + sampleKey + "/detail.jpg"; detail != want {
		t.Errorf("expected %q, got %q", want, detail)
	}

	local := NewURLBuilder("http://localhost:9001/")
	got, err := local.VariantURL(sampleKey, VariantCard)
	if err != nil || got != "http://localhost:9001/"+sampleKey+"/card.jpg" {
		t.Errorf("unexpected local URL %q, %v", got, err)
	}
}

func TestURLBuilderFailsClosedWithoutValidBaseURL(t *testing.T) {
	if _, err := NewURLBuilder("").VariantURL(sampleKey, VariantCard); !errors.Is(err, ErrBaseURLNotConfigured) {
		t.Errorf("expected ErrBaseURLNotConfigured, got %v", err)
	}
	for _, base := range []string{"/images", "images.example.com", "http://images.example.com", "ftp://x"} {
		got, err := NewURLBuilder(base).VariantURL(sampleKey, VariantCard)
		if err == nil || got != "" {
			t.Errorf("%q: expected error and no URL, got %q, %v", base, got, err)
		}
	}
	var nilBuilder *URLBuilder
	if _, err := nilBuilder.VariantURL(sampleKey, VariantCard); !errors.Is(err, ErrBaseURLNotConfigured) {
		t.Errorf("nil builder: expected ErrBaseURLNotConfigured, got %v", err)
	}
}

func TestNewCoverBaseKeyIsUniqueAndValid(t *testing.T) {
	a, b := NewCoverBaseKey(42), NewCoverBaseKey(42)
	if a == b {
		t.Fatalf("expected a unique key per upload, got %q twice", a)
	}
	for _, key := range []string{a, b} {
		if !strings.HasPrefix(key, "articles/42/") {
			t.Errorf("unexpected key %q", key)
		}
		for _, v := range []Variant{VariantCard, VariantDetail} {
			variantKey, err := VariantKey(key, v)
			if err != nil {
				t.Fatalf("%q: %v", key, err)
			}
			if !IsPublicVariantKey(variantKey) {
				t.Errorf("generated variant key %q must be publicly readable", variantKey)
			}
		}
	}
}

func TestIsPublicVariantKeyAllowsOnlyGeneratedCoverVariants(t *testing.T) {
	for _, key := range []string{sampleKey + "/card.jpg", sampleKey + "/detail.jpg"} {
		if !IsPublicVariantKey(key) {
			t.Errorf("%q: expected allowed", key)
		}
	}
	for _, key := range []string{
		"",
		sampleKey,
		sampleKey + "/",
		sampleKey + "/original.jpg",
		sampleKey + "/card.png",
		sampleKey + "/card.jpg/x",
		"/" + sampleKey + "/card.jpg",
		"articles/0/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg",
		"articles/abc/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg",
		"articles/42/../42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg",
		"articles/42/0B8F2C1E-6D0A-4C3E-9A51-7F1D2E3C4B5A/card.jpg",
		"articles/42/not-a-uuid/card.jpg",
		"staff/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg",
		"articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg?x=1",
		"articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg\n",
		"articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a%2Fcard.jpg",
		"backups/db.sql",
	} {
		if IsPublicVariantKey(key) {
			t.Errorf("%q: expected rejected", key)
		}
	}
}

func TestURLBuilderRejectsInvalidKey(t *testing.T) {
	if _, err := NewURLBuilder("https://images.example.com").VariantURL("../secret", VariantDetail); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("expected ErrInvalidKey, got %v", err)
	}
}

const samplePageKey = "pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"

func TestIsPublicVariantKeyAllowsOnlyGeneratedPagePhotoVariants(t *testing.T) {
	for _, key := range []string{samplePageKey + "/md.jpg", samplePageKey + "/lg.jpg", NewPagePhotoBaseKey(PageEducation) + "/md.jpg"} {
		if !IsPublicVariantKey(key) {
			t.Errorf("%q: expected allowed", key)
		}
	}
	for _, key := range []string{
		samplePageKey,
		samplePageKey + "/card.jpg",
		samplePageKey + "/detail.jpg",
		samplePageKey + "/original.jpg",
		samplePageKey + "/md.png",
		sampleKey + "/md.jpg",
		sampleKey + "/lg.jpg",
		"pages/contacts/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg",
		"pages/about/0B8F2C1E-6D0A-4C3E-9A51-7F1D2E3C4B5A/md.jpg",
		"pages/about/not-a-uuid/md.jpg",
		"pages/about/../about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/md.jpg",
		"/" + samplePageKey + "/md.jpg",
		samplePageKey + "/md.jpg\n",
	} {
		if IsPublicVariantKey(key) {
			t.Errorf("%q: expected rejected", key)
		}
	}
}

func TestNewPagePhotoBaseKeyIsUniqueAndValid(t *testing.T) {
	a, b := NewPagePhotoBaseKey(PageAbout), NewPagePhotoBaseKey(PageAbout)
	if a == b {
		t.Fatal("expected a fresh key per upload")
	}
	for _, v := range PagePhotoVariants {
		key, err := VariantKey(a, v)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", v, err)
		}
		if !IsPublicVariantKey(key) {
			t.Errorf("%q: generated key must be served", key)
		}
	}
}

const sampleLogoKey = "funders/3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"

func TestIsPublicVariantKeyAllowsOnlyGeneratedLogoVariants(t *testing.T) {
	if !IsPublicVariantKey(sampleLogoKey + "/logo.png") {
		t.Errorf("logo variant must be allowed")
	}
	for _, key := range []string{
		sampleLogoKey,
		sampleLogoKey + "/logo.jpg",
		sampleLogoKey + "/logo.svg",
		sampleLogoKey + "/md.jpg",
		sampleLogoKey + "/original.png",
		sampleKey + "/logo.png",
		samplePageKey + "/logo.png",
		"funders/0/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png",
		"funders/abc/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png",
		"funders/3/0B8F2C1E-6D0A-4C3E-9A51-7F1D2E3C4B5A/logo.png",
		"funders/3/../3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png",
		"/" + sampleLogoKey + "/logo.png",
		sampleLogoKey + "/logo.png\n",
	} {
		if IsPublicVariantKey(key) {
			t.Errorf("%q: expected rejected", key)
		}
	}
}

func TestNewFunderLogoBaseKeyIsUniqueAndValid(t *testing.T) {
	a, b := NewFunderLogoBaseKey(3), NewFunderLogoBaseKey(3)
	if a == b {
		t.Fatal("expected a fresh key per upload")
	}
	key, err := VariantKey(a, VariantLogo)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if !IsPublicVariantKey(key) || ContentTypeOf(key) != "image/png" {
		t.Errorf("%q: generated logo key must be served as PNG", key)
	}
	if ContentTypeOf(sampleKey+"/card.jpg") != "image/jpeg" {
		t.Error("cover variants stay JPEG")
	}
}

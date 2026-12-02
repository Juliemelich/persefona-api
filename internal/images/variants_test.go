package images

import (
	"errors"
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

func TestURLBuilderRejectsInvalidKey(t *testing.T) {
	if _, err := NewURLBuilder("https://images.example.com").VariantURL("../secret", VariantDetail); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("expected ErrInvalidKey, got %v", err)
	}
}

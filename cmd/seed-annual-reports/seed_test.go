package main

import (
	"bytes"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

func TestTestPDFsPassTheUploadCheckAndSayTheyAreTestFiles(t *testing.T) {
	for _, year := range seedYears {
		data := testPDF(year)
		pdf, err := files.ReceivePDF(bytes.NewReader(data), t.TempDir())
		if err != nil {
			t.Fatalf("%d: generated PDF must pass the upload check: %v", year, err)
		}
		_ = pdf.Close()
		if !bytes.Contains(data, []byte("TESTOVACI SOUBOR")) || !bytes.Contains(data, []byte("Neni to skutecna vyrocni zprava")) {
			t.Fatalf("%d: the PDF must say it is a test file", year)
		}
	}
}

func TestRequireSeedStorage(t *testing.T) {
	remote := &storage.Config{Endpoint: "t3.storageapi.dev"}
	if err := requireSeedStorage(remote, true); err != nil {
		t.Errorf("staging storage must be allowed, got %v", err)
	}
	if err := requireSeedStorage(remote, false); err == nil {
		t.Error("remote storage must be refused outside staging")
	}
	if err := requireSeedStorage(nil, true); err == nil {
		t.Error("missing storage must be refused in staging too")
	}
}

func TestRequireLocalStorage(t *testing.T) {
	for _, endpoint := range []string{"localhost:9001", "127.0.0.1:9001", "[::1]:9001", "LOCALHOST"} {
		if err := requireLocalStorage(&storage.Config{Endpoint: endpoint}); err != nil {
			t.Errorf("%s: expected local, got %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{"t3.storageapi.dev", "s3.example.com:443", "10.0.0.5:9000", "localhost.example.com:9001"} {
		if err := requireLocalStorage(&storage.Config{Endpoint: endpoint}); err == nil {
			t.Errorf("%s: expected refusal", endpoint)
		}
	}
	if err := requireLocalStorage(nil); err == nil {
		t.Error("missing storage must be refused")
	}
}

package articles

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

const (
	setCoverKeySQL = `^UPDATE articles SET cover_image_key = \$2, updated_at = NOW\(\) WHERE id = \$1$`
	previousKey    = "articles/42/11111111-2222-4333-8444-555555555555"
)

// fakeCoverStore records object writes and deletes. When afterCommit is set,
// every delete checks that all DB expectations (including COMMIT or
// ROLLBACK) were already consumed, proving cleanup ran after the transaction.
type fakeCoverStore struct {
	t           *testing.T
	puts        map[string][]byte
	putOrder    []string
	putTypes    map[string]string
	deletes     []string
	failPutAt   int // 1-based; 0 never fails
	failDeletes bool
	afterTx     sqlmock.Sqlmock
}

func newFakeCoverStore(t *testing.T) *fakeCoverStore {
	return &fakeCoverStore{t: t, puts: map[string][]byte{}, putTypes: map[string]string{}}
}

func (f *fakeCoverStore) Put(_ context.Context, key string, data []byte, contentType string) error {
	if f.failPutAt == len(f.putOrder)+1 {
		return storage.ErrUnavailable
	}
	f.puts[key] = data
	f.putTypes[key] = contentType
	f.putOrder = append(f.putOrder, key)
	return nil
}

func (f *fakeCoverStore) Delete(_ context.Context, key string) error {
	if f.afterTx != nil {
		if err := f.afterTx.ExpectationsWereMet(); err != nil {
			f.t.Errorf("object %q deleted before the transaction finished: %v", key, err)
		}
	}
	f.deletes = append(f.deletes, key)
	if f.failDeletes {
		return storage.ErrUnavailable
	}
	return nil
}

func newCoverService(t *testing.T) (*Service, sqlmock.Sqlmock, *fakeCoverStore) {
	t.Helper()
	svc, mock := newMockService(t)
	store := newFakeCoverStore(t)
	store.afterTx = mock
	return svc.WithCoverStore(store), mock, store
}

func coverPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 32, 20))
	for y := range 20 {
		for x := range 32 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 8), G: uint8(y * 12), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// keyArg captures the cover key argument of the UPDATE.
type keyArg struct{ got *driver.Value }

func (k keyArg) Match(v driver.Value) bool { *k.got = v; return true }

func variantKeys(t *testing.T, base string) []string {
	t.Helper()
	card, err := images.VariantKey(base, images.VariantCard)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := images.VariantKey(base, images.VariantDetail)
	if err != nil {
		t.Fatal(err)
	}
	return []string{card, detail}
}

func assertNoKeyInMetadata(t *testing.T, md map[string]any, keys ...string) {
	t.Helper()
	b, _ := json.Marshal(md)
	for _, k := range append(keys, "articles/") {
		if strings.Contains(string(b), k) {
			t.Errorf("audit metadata must not contain storage keys: %s", b)
		}
	}
}

func rowWithKey(r articleRow, key string) articleRow {
	r.coverKey = strPtr(key)
	return r
}

func TestSetCoverUploadsVariantsThenUpdatesKeyAndAuditsInOneTransaction(t *testing.T) {
	svc, mock, store := newCoverService(t)
	var gotKey driver.Value

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, keyArg{&gotKey}).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(nil)))
	mock.ExpectCommit()

	a, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a == nil || a.CoverImageKey == nil {
		t.Fatalf("expected the updated article, got %+v", a)
	}

	key, ok := gotKey.(string)
	if !ok || !strings.HasPrefix(key, "articles/42/") || key == sampleCoverKey {
		t.Fatalf("expected a fresh base key, got %v", gotKey)
	}
	want := variantKeys(t, key)
	if !slices.Equal(store.putOrder, want) {
		t.Fatalf("expected uploads %v, got %v", want, store.putOrder)
	}
	for _, k := range want {
		if store.putTypes[k] != "image/jpeg" {
			t.Errorf("%s: expected image/jpeg, got %q", k, store.putTypes[k])
		}
		if _, format, err := image.DecodeConfig(bytes.NewReader(store.puts[k])); err != nil || format != "jpeg" {
			t.Errorf("%s: expected a JPEG object, got %q, %v", k, format, err)
		}
	}
	if len(store.deletes) != 0 {
		t.Errorf("no objects should be deleted for a first cover, got %v", store.deletes)
	}
	if (*md)["replaced"] != false {
		t.Errorf("expected replaced=false, got %v", *md)
	}
	assertNoKeyInMetadata(t, *md, key)
}

func TestSetCoverReplacingDeletesPreviousObjectsOnlyAfterCommit(t *testing.T) {
	svc, mock, store := newCoverService(t)
	current := rowWithKey(sampleRow(), previousKey)

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(nil)))
	mock.ExpectCommit()

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := variantKeys(t, previousKey); !slices.Equal(store.deletes, want) {
		t.Fatalf("expected previous objects %v to be deleted, got %v", want, store.deletes)
	}
	if (*md)["replaced"] != true {
		t.Errorf("expected replaced=true, got %v", *md)
	}
	assertNoKeyInMetadata(t, *md, previousKey)
}

func TestSetCoverPreviousObjectCleanupFailureKeepsCommittedUpdate(t *testing.T) {
	svc, mock, store := newCoverService(t)
	store.failDeletes = true
	current := rowWithKey(sampleRow(), previousKey)

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(nil)))
	mock.ExpectCommit()

	a, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t))
	if err != nil || a == nil {
		t.Fatalf("cleanup failure must not fail the committed update, got %v", err)
	}
	if len(store.deletes) != 2 {
		t.Errorf("expected both previous objects to be attempted, got %v", store.deletes)
	}
}

func TestSetCoverDatabaseFailureDeletesOnlyNewObjects(t *testing.T) {
	svc, mock, store := newCoverService(t)
	current := rowWithKey(sampleRow(), previousKey)

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); err == nil {
		t.Fatal("expected the audit failure to fail the upload")
	}
	if !slices.Equal(store.deletes, store.putOrder) || len(store.deletes) != 2 {
		t.Fatalf("expected only the new objects %v to be deleted, got %v", store.putOrder, store.deletes)
	}
	for _, old := range variantKeys(t, previousKey) {
		if slices.Contains(store.deletes, old) {
			t.Errorf("previous object %q must survive a failed update", old)
		}
	}
}

func TestSetCoverUnknownCommitOutcomeDeletesNothing(t *testing.T) {
	svc, mock, store := newCoverService(t)
	current := rowWithKey(sampleRow(), previousKey)

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(nil)))
	mock.ExpectCommit().WillReturnError(errors.New("connection reset"))

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); err == nil {
		t.Fatal("expected the commit failure to be returned")
	}
	if len(store.deletes) != 0 {
		t.Fatalf("with an unknown commit outcome neither new nor previous objects may be deleted, got %v", store.deletes)
	}
}

func TestSetCoverArticleDeletedBeforeLockCleansUpNewObjectsOnly(t *testing.T) {
	svc, mock, store := newCoverService(t)
	current := rowWithKey(sampleRow(), previousKey)

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows())
	mock.ExpectRollback()

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); !errors.Is(err, ErrArticleNotFound) {
		t.Fatalf("expected ErrArticleNotFound, got %v", err)
	}
	if !slices.Equal(store.deletes, store.putOrder) {
		t.Fatalf("expected only new objects to be deleted, got %v", store.deletes)
	}
}

func TestSetCoverStorageFailureRemovesPartialUploadWithoutTouchingTheDatabase(t *testing.T) {
	svc, mock, store := newCoverService(t)
	store.failPutAt = 2
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("expected ErrStorageUnavailable, got %v", err)
	}
	if len(store.putOrder) != 1 || !slices.Equal(store.deletes, store.putOrder) {
		t.Fatalf("expected the one uploaded object to be removed, puts=%v deletes=%v", store.putOrder, store.deletes)
	}
}

func TestSetCoverRejectsBeforeUploading(t *testing.T) {
	t.Run("article not found", func(t *testing.T) {
		svc, mock, store := newCoverService(t)
		mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows())
		if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); !errors.Is(err, ErrArticleNotFound) {
			t.Fatalf("expected ErrArticleNotFound, got %v", err)
		}
		if len(store.putOrder) != 0 {
			t.Fatal("nothing may be uploaded")
		}
	})

	t.Run("invalid image", func(t *testing.T) {
		svc, mock, store := newCoverService(t)
		mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
		if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, []byte("GIF89a not really")); !errors.Is(err, images.ErrUnsupportedImage) {
			t.Fatalf("expected ErrUnsupportedImage, got %v", err)
		}
		if len(store.putOrder) != 0 {
			t.Fatal("nothing may be uploaded")
		}
	})

	t.Run("published article without alt", func(t *testing.T) {
		svc, mock, store := newCoverService(t)
		mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().published()))
		_, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t))
		var verr *ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "cover_image_alt" {
			t.Fatalf("expected cover_image_alt validation error, got %v", err)
		}
		if len(store.putOrder) != 0 {
			t.Fatal("nothing may be uploaded")
		}
	})

	t.Run("storage not configured", func(t *testing.T) {
		svc, _ := newMockService(t)
		if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); !errors.Is(err, ErrStorageUnavailable) {
			t.Fatalf("expected ErrStorageUnavailable, got %v", err)
		}
	})
}

func TestSetCoverPublishedArticleWithAltIsAllowed(t *testing.T) {
	svc, mock, _ := newCoverService(t)
	current := sampleRow().published()
	current.coverAlt = strPtr("Popis")

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current.withCover(strPtr("Popis"))))
	mock.ExpectCommit()

	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetCoverRechecksPublishedAltUnderLock(t *testing.T) {
	svc, mock, store := newCoverService(t)
	draft := sampleRow()

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(draft))
	mock.ExpectBegin()
	// Published without alt by a concurrent request after the pre-check.
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(draft.published()))
	mock.ExpectRollback()

	var verr *ValidationError
	if _, err := svc.SetCover(context.Background(), staffActorID, sampleArticleID, coverPNG(t)); !errors.As(err, &verr) {
		t.Fatalf("expected validation error, got %v", err)
	}
	if !slices.Equal(store.deletes, store.putOrder) {
		t.Fatalf("expected new objects to be cleaned up, got %v", store.deletes)
	}
}

func TestUpdateCannotClearAltOfPublishedArticleWithCover(t *testing.T) {
	svc, mock := newMockService(t)
	current := sampleRow().published().withCover(strPtr("Popis"))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectRollback()

	_, err := svc.Update(context.Background(), staffActorID, sampleArticleID, Input{
		Title: defaultSampleTitle, Perex: defaultSamplePerex, ContentHTML: defaultSampleContent, CoverImageAlt: strPtr("   "),
	})
	var verr *ValidationError
	if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "cover_image_alt" {
		t.Fatalf("expected cover_image_alt validation error, got %v", err)
	}
}

func TestRemoveCoverClearsKeyAuditsAndDeletesObjectsAfterCommit(t *testing.T) {
	svc, mock, store := newCoverService(t)
	current := rowWithKey(sampleRow().published(), previousKey)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(current))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleCoverRemoved, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	a, err := svc.RemoveCover(context.Background(), staffActorID, sampleArticleID)
	if err != nil || a == nil || a.CoverImageKey != nil {
		t.Fatalf("unexpected result %+v, %v", a, err)
	}
	if want := variantKeys(t, previousKey); !slices.Equal(store.deletes, want) {
		t.Fatalf("expected %v to be deleted, got %v", want, store.deletes)
	}
	assertNoKeyInMetadata(t, *md, previousKey)
}

func TestRemoveCoverWithoutCoverChangesNothing(t *testing.T) {
	svc, mock, store := newCoverService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	a, err := svc.RemoveCover(context.Background(), staffActorID, sampleArticleID)
	if err != nil || a == nil || a.ID != sampleArticleID {
		t.Fatalf("unexpected result %+v, %v", a, err)
	}
	if len(store.deletes) != 0 {
		t.Fatalf("nothing should be deleted, got %v", store.deletes)
	}
}

func TestRemoveCoverFailuresKeepObjects(t *testing.T) {
	t.Run("audit failure", func(t *testing.T) {
		svc, mock, store := newCoverService(t)
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(rowWithKey(sampleRow(), previousKey)))
		mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, nil).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(insertAuditSQL).WillReturnError(errors.New("audit down"))
		mock.ExpectRollback()

		if _, err := svc.RemoveCover(context.Background(), staffActorID, sampleArticleID); err == nil {
			t.Fatal("expected error")
		}
		if len(store.deletes) != 0 {
			t.Fatalf("objects must survive a rolled-back removal, got %v", store.deletes)
		}
	})

	t.Run("deleted article", func(t *testing.T) {
		svc, mock, store := newCoverService(t)
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows())
		mock.ExpectRollback()

		if _, err := svc.RemoveCover(context.Background(), staffActorID, sampleArticleID); !errors.Is(err, ErrArticleNotFound) {
			t.Fatalf("expected ErrArticleNotFound, got %v", err)
		}
		if len(store.deletes) != 0 {
			t.Fatalf("objects of soft-deleted articles are never deleted, got %v", store.deletes)
		}
	})

	t.Run("storage not configured", func(t *testing.T) {
		svc, _ := newMockService(t)
		if _, err := svc.RemoveCover(context.Background(), staffActorID, sampleArticleID); !errors.Is(err, ErrStorageUnavailable) {
			t.Fatalf("expected ErrStorageUnavailable, got %v", err)
		}
	})
}

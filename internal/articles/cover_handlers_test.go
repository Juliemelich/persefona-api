package articles

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

type coverRequest func(method, path string, body io.Reader, contentType string) testResponse

func newCoverHandlerHarness(t *testing.T, withStore bool, actor *staff.Staff) (coverRequest, sqlmock.Sqlmock, *fakeCoverStore) {
	t.Helper()
	svc, mock := newMockService(t)
	store := newFakeCoverStore(t)
	if withStore {
		svc.WithCoverStore(store)
	}
	router := newTestRouter(NewHandlers(svc, images.NewURLBuilder(testImagesBaseURL)), actor)
	return func(method, path string, body io.Reader, contentType string) testResponse {
		req := httptest.NewRequest(method, path, body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return testResponse{status: rec.Code, body: rec.Body.String()}
	}, mock, store
}

// multipartBody builds a form with one part per field; the declared part
// Content-Type is deliberately independent of the bytes.
func multipartBody(t *testing.T, field, filename, partType string, data []byte) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+filename+`"`)
	h.Set("Content-Type", partType)
	part, err := w.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, w.FormDataContentType()
}

func expectSuccessfulUpload(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, anyArg{}).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCoverUploaded, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(strPtr("Alt"))))
	mock.ExpectCommit()
}

func TestAdminUploadCoverReturnsArticleWithDetailURL(t *testing.T) {
	do, mock, store := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
	expectSuccessfulUpload(mock)

	// The declared type and file name are wrong on purpose: only the bytes count.
	body, contentType := multipartBody(t, "file", "cover.txt", "text/plain", coverPNG(t))
	res := do(http.MethodPut, "/v1/admin/articles/42/cover", body, contentType)

	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	data := decode[struct{ Data map[string]any }](t, res.body).Data
	assertKeys(t, data, adminKeys)
	assertCover(t, res, data, testImagesBaseURL+"/"+sampleCoverKey+"/detail.jpg", "Alt")
	if strings.Contains(res.body, "cover_image_key") {
		t.Error("the storage key field must never be returned")
	}
	if len(store.putOrder) != 2 {
		t.Errorf("expected two uploaded variants, got %v", store.putOrder)
	}
}

func TestAdminUploadCoverAcceptsExactlyMaxBytes(t *testing.T) {
	do, mock, _ := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
	expectSuccessfulUpload(mock)

	src := coverPNG(t)
	src = append(src, make([]byte, images.MaxUploadBytes-len(src))...)
	body, contentType := multipartBody(t, "file", "cover.png", "image/png", src)
	if res := do(http.MethodPut, "/v1/admin/articles/42/cover", body, contentType); res.status != http.StatusOK {
		t.Fatalf("expected 200 at exactly 10 MiB, got %d %s", res.status, res.body)
	}
}

func TestAdminUploadCoverRejectsInvalidUploadsBeforeStorage(t *testing.T) {
	big := image.NewGray(image.Rect(0, 0, images.MaxDimension+1, 1))
	var bigPNG bytes.Buffer
	if err := png.Encode(&bigPNG, big); err != nil {
		t.Fatal(err)
	}
	oversized := append(coverPNG(t), make([]byte, images.MaxUploadBytes)...)

	type upload struct {
		body        io.Reader
		contentType string
	}
	form := func(field, partType string, data []byte) upload {
		b, ct := multipartBody(t, field, "x", partType, data)
		return upload{b, ct}
	}

	cases := map[string]struct {
		in        upload
		dbChecked bool // the article pre-check runs only for well-formed uploads
	}{
		"image MIME but text bytes":  {form("file", "image/png", []byte("definitely not a png")), true},
		"jpeg MIME but GIF bytes":    {form("file", "image/jpeg", []byte("GIF89a\x01\x00\x01\x00")), true},
		"too wide":                   {form("file", "image/png", bigPNG.Bytes()), true},
		"empty file":                 {form("file", "image/png", nil), false},
		"wrong field name":           {form("image", "image/png", coverPNG(t)), false},
		"more than 10 MiB":           {form("file", "image/png", oversized), false},
		"JSON instead of multipart":  {upload{strings.NewReader(`{"file":"x"}`), "application/json"}, false},
		"no body":                    {upload{nil, ""}, false},
		"malformed multipart":        {upload{strings.NewReader("--x\r\nbroken"), "multipart/form-data; boundary=x"}, false},
		"multipart without boundary": {upload{strings.NewReader("x"), "multipart/form-data"}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock, store := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
			if tc.dbChecked {
				mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
			}
			res := do(http.MethodPut, "/v1/admin/articles/42/cover", tc.in.body, tc.in.contentType)
			assertValidationFields(t, res, "file")
			if len(store.putOrder) != 0 {
				t.Errorf("nothing may be stored, got %v", store.putOrder)
			}
		})
	}
}

func TestAdminCoverErrors(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		do, _, _ := newCoverHandlerHarness(t, true, nil)
		body, ct := multipartBody(t, "file", "c.png", "image/png", coverPNG(t))
		assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/42/cover", body, ct), http.StatusUnauthorized)
		assertErrorMessage(t, do(http.MethodDelete, "/v1/admin/articles/42/cover", nil, ""), http.StatusUnauthorized)
	})

	t.Run("invalid id", func(t *testing.T) {
		do, _, _ := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
		body, ct := multipartBody(t, "file", "c.png", "image/png", coverPNG(t))
		assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/abc/cover", body, ct), http.StatusBadRequest)
		assertErrorMessage(t, do(http.MethodDelete, "/v1/admin/articles/0/cover", nil, ""), http.StatusBadRequest)
	})

	t.Run("not found", func(t *testing.T) {
		do, mock, _ := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
		mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows())
		body, ct := multipartBody(t, "file", "c.png", "image/png", coverPNG(t))
		assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/42/cover", body, ct), http.StatusNotFound)
	})

	t.Run("storage not configured", func(t *testing.T) {
		do, _, _ := newCoverHandlerHarness(t, false, &staff.Staff{ID: staffActorID})
		body, ct := multipartBody(t, "file", "c.png", "image/png", coverPNG(t))
		for _, res := range []testResponse{
			do(http.MethodPut, "/v1/admin/articles/42/cover", body, ct),
			do(http.MethodDelete, "/v1/admin/articles/42/cover", nil, ""),
		} {
			assertErrorMessage(t, res, http.StatusServiceUnavailable)
			if strings.Contains(strings.ToLower(res.body), "s3") || strings.Contains(res.body, "articles/") {
				t.Errorf("error leaked storage details: %s", res.body)
			}
		}
	})

	t.Run("storage failure", func(t *testing.T) {
		do, mock, store := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
		store.failPutAt = 1
		mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
		body, ct := multipartBody(t, "file", "c.png", "image/png", coverPNG(t))
		assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/42/cover", body, ct), http.StatusServiceUnavailable)
	})

	t.Run("audit failure", func(t *testing.T) {
		do, mock, _ := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(rowWithKey(sampleRow(), previousKey)))
		mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, nil).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(insertAuditSQL).WillReturnError(io.ErrUnexpectedEOF)
		mock.ExpectRollback()
		assertErrorMessage(t, do(http.MethodDelete, "/v1/admin/articles/42/cover", nil, ""), http.StatusInternalServerError)
	})
}

func TestAdminRemoveCoverReturnsArticleWithNullCover(t *testing.T) {
	do, mock, store := newCoverHandlerHarness(t, true, &staff.Staff{ID: staffActorID})
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(rowWithKey(sampleRow(), previousKey)))
	mock.ExpectExec(setCoverKeySQL).WithArgs(sampleArticleID, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCoverRemoved, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	res := do(http.MethodDelete, "/v1/admin/articles/42/cover", nil, "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	data := decode[struct{ Data map[string]any }](t, res.body).Data
	assertKeys(t, data, adminKeys)
	assertCover(t, res, data, nil, nil)
	if len(store.deletes) != 2 {
		t.Errorf("expected the previous variants to be deleted, got %v", store.deletes)
	}
}

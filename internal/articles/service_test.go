package articles

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	selectArticleSQL      = `SELECT a\.id, a\.author_id, a\.published_at, a\.created_at, a\.updated_at, a\.deleted_at, a\.cover_image_key, t\.id, t\.language, t\.title, t\.perex, t\.slug, t\.content_html, t\.reading_minutes, t\.is_machine_translated, t\.cover_image_alt, t\.created_at, t\.updated_at FROM articles a JOIN article_translations t ON t\.article_id = a\.id AND t\.language = \$1 `
	listPublishedSQL      = selectArticleSQL + `WHERE a\.deleted_at IS NULL AND a\.published_at IS NOT NULL ORDER BY a\.published_at DESC, a\.id DESC LIMIT \$2 OFFSET \$3$`
	getPublishedSlugSQL   = selectArticleSQL + `WHERE t\.slug = \$2 AND a\.deleted_at IS NULL AND a\.published_at IS NOT NULL$`
	getByIDSQL            = selectArticleSQL + `WHERE a\.id = \$2 AND a\.deleted_at IS NULL$`
	getByIDForUpdateSQL   = selectArticleSQL + `WHERE a\.id = \$2 AND a\.deleted_at IS NULL FOR UPDATE OF a$`
	insertArticleSQL      = `^INSERT INTO articles \(author_id\) VALUES \(\$1\) RETURNING id$`
	takenSlugsSQL         = `^SELECT slug FROM article_translations WHERE \(slug = \$1 OR slug LIKE \$2\) AND id <> \$3$`
	insertTranslationSQL  = `^INSERT INTO article_translations \(article_id, language, title, perex, slug, content_html, reading_minutes, cover_image_alt\) VALUES \(\$1, \$2, \$3, \$4, \$5, \$6, \$7, \$8\)$`
	updateTranslationSQL  = `^UPDATE article_translations SET title = \$2, perex = \$3, slug = \$4, content_html = \$5, reading_minutes = \$6, cover_image_alt = \$7, updated_at = NOW\(\) WHERE id = \$1$`
	touchArticleSQL       = `^UPDATE articles SET updated_at = NOW\(\) WHERE id = \$1$`
	publishArticleSQL     = `^UPDATE articles SET published_at = NOW\(\), updated_at = NOW\(\) WHERE id = \$1$`
	unpublishArticleSQL   = `^UPDATE articles SET published_at = NULL, updated_at = NOW\(\) WHERE id = \$1$`
	softDeleteArticleSQL  = `^UPDATE articles SET deleted_at = NOW\(\), updated_at = NOW\(\) WHERE id = \$1$`
	insertAuditSQL        = `^INSERT INTO audit_logs \(actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at\)`
	auditHasPublishedSQL  = `SELECT EXISTS \( SELECT 1 FROM audit_logs WHERE entity = \$1 AND entity_id = \$2 AND action = \$3 \)`
	staffActorID          = 1
	sampleArticleID       = 42
	sampleTranslationID   = 7
	defaultSampleSlug     = "hello-world"
	defaultSampleTitle    = "Hello World"
	defaultSampleContent  = "<h2>Body</h2>"
	defaultSampleMinutes  = 3
	defaultSamplePerex    = "Perex"
	defaultSampleLanguage = "cs"
)

var (
	articleColumns = []string{
		"id", "author_id", "published_at", "created_at", "updated_at", "deleted_at", "cover_image_key",
		"t_id", "language", "title", "perex", "slug", "content_html", "reading_minutes",
		"is_machine_translated", "cover_image_alt", "t_created_at", "t_updated_at",
	}
	auditColumns = []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}
	createdAt    = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	publishedAt  = time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
)

type articleRow struct {
	id          int
	publishedAt *time.Time
	title       string
	perex       string
	slug        string
	content     string
	minutes     int
	// translationUpdatedAt defaults to createdAt; coverKey and coverAlt to NULL.
	translationUpdatedAt *time.Time
	coverKey             *string
	coverAlt             *string
}

const sampleCoverKey = "articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"

func strPtr(s string) *string { return &s }

func (r articleRow) withCover(alt *string) articleRow {
	r.coverKey = strPtr(sampleCoverKey)
	r.coverAlt = alt
	return r
}

func sampleRow() articleRow {
	return articleRow{
		id: sampleArticleID, title: defaultSampleTitle, perex: defaultSamplePerex,
		slug: defaultSampleSlug, content: defaultSampleContent, minutes: defaultSampleMinutes,
	}
}

func (r articleRow) published() articleRow {
	r.publishedAt = &publishedAt
	return r
}

func (r articleRow) values() []driver.Value {
	var pub driver.Value
	if r.publishedAt != nil {
		pub = *r.publishedAt
	}
	var tUpdated driver.Value = createdAt
	if r.translationUpdatedAt != nil {
		tUpdated = *r.translationUpdatedAt
	}
	var key driver.Value
	if r.coverKey != nil {
		key = *r.coverKey
	}
	var alt driver.Value
	if r.coverAlt != nil {
		alt = *r.coverAlt
	}
	return []driver.Value{
		r.id, staffActorID, pub, createdAt, createdAt, nil, key,
		sampleTranslationID, defaultSampleLanguage, r.title, r.perex, r.slug, r.content, r.minutes,
		false, alt, createdAt, tUpdated,
	}
}

func rows(rs ...articleRow) *sqlmock.Rows {
	out := sqlmock.NewRows(articleColumns)
	for _, r := range rs {
		out.AddRow(r.values()...)
	}
	return out
}

func newMockService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(true)
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	return NewService(db, audit.NewService(db)), mock
}

// metadataArg matches the JSON audit metadata argument and records it.
type metadataArg struct{ got *map[string]any }

func (m metadataArg) Match(v driver.Value) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	return json.Unmarshal(b, m.got) == nil
}

type anyArg struct{}

func (anyArg) Match(driver.Value) bool { return true }

// expectAudit expects the audit insert for an article event and captures its
// metadata.
func expectAudit(mock sqlmock.Sqlmock, action audit.Action, articleID int) *map[string]any {
	md := map[string]any{}
	mock.ExpectQuery(insertAuditSQL).
		WithArgs("staff", staffActorID, "article", articleID, action.String(), "article", articleID, metadataArg{&md}, anyArg{}).
		WillReturnRows(sqlmock.NewRows(auditColumns).
			AddRow(1, "staff", staffActorID, "article", articleID, action.String(), "article", articleID, []byte(`{}`), time.Now()))
	return &md
}

func assertNoContentInMetadata(t *testing.T, md map[string]any) {
	t.Helper()
	b, _ := json.Marshal(md)
	for _, forbidden := range []string{defaultSampleTitle, "New Title", defaultSamplePerex, "Body", "<"} {
		if strings.Contains(string(b), forbidden) {
			t.Errorf("audit metadata must not contain article content %q: %s", forbidden, b)
		}
	}
}

func intPtr(i int) *int { return &i }

func TestListPublishedFiltersOrdersAndPages(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(listPublishedSQL).WithArgs("cs", 10, 20).WillReturnRows(rows(sampleRow().published()))

	list, err := svc.ListPublished(context.Background(), 10, 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list) != 1 || list[0].ID != sampleArticleID || list[0].Translation.Slug != defaultSampleSlug {
		t.Fatalf("unexpected list %+v", list)
	}
}

func TestListPublishedReturnsEmptySliceNotNil(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(listPublishedSQL).WithArgs("cs", 100, 0).WillReturnRows(rows())

	list, err := svc.ListPublished(context.Background(), 100, 0)
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v, %v", list, err)
	}
}

func TestGetPublishedBySlug(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(getPublishedSlugSQL).WithArgs("cs", "missing").WillReturnRows(rows())
	if _, err := svc.GetPublishedBySlug(context.Background(), "missing"); !errors.Is(err, ErrArticleNotFound) {
		t.Fatalf("expected ErrArticleNotFound, got %v", err)
	}

	mock.ExpectQuery(getPublishedSlugSQL).WithArgs("cs", defaultSampleSlug).WillReturnRows(rows(sampleRow().published()))
	a, err := svc.GetPublishedBySlug(context.Background(), defaultSampleSlug)
	if err != nil || a.PublishedAt == nil || !a.PublishedAt.Equal(publishedAt) {
		t.Fatalf("unexpected article %+v, %v", a, err)
	}
}

func TestListAdminFiltersByStatus(t *testing.T) {
	cases := map[string]struct {
		status *Status
		where  string
	}{
		"all":       {nil, `WHERE a\.deleted_at IS NULL ORDER BY`},
		"draft":     {statusPtr(StatusDraft), `WHERE a\.deleted_at IS NULL AND a\.published_at IS NULL ORDER BY`},
		"published": {statusPtr(StatusPublished), `WHERE a\.deleted_at IS NULL AND a\.published_at IS NOT NULL ORDER BY`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			mock.ExpectQuery(selectArticleSQL+tc.where+` a\.published_at DESC NULLS FIRST, a\.id DESC LIMIT \$2 OFFSET \$3$`).
				WithArgs("cs", 25, 5).WillReturnRows(rows())

			list, err := svc.List(context.Background(), ListFilters{Status: tc.status, Limit: 25, Offset: 5})
			if err != nil || list == nil {
				t.Fatalf("unexpected %#v, %v", list, err)
			}
		})
	}
}

func statusPtr(s Status) *Status { return &s }

func TestGetByIDLoadsInternalCoverImageKey(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().withCover(strPtr("Alt"))))
	a, err := svc.GetByID(context.Background(), sampleArticleID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.CoverImageKey == nil || *a.CoverImageKey != sampleCoverKey {
		t.Fatalf("expected cover key to be loaded, got %v", a.CoverImageKey)
	}

	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	a, err = svc.GetByID(context.Background(), sampleArticleID)
	if err != nil || a.CoverImageKey != nil {
		t.Fatalf("expected NULL cover key, got %v, %v", a.CoverImageKey, err)
	}
}

func TestGetByIDNotFound(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", 9).WillReturnRows(rows())
	if _, err := svc.GetByID(context.Background(), 9); !errors.Is(err, ErrArticleNotFound) {
		t.Fatalf("expected ErrArticleNotFound, got %v", err)
	}
}

func TestCreateSanitizesComputesReadingTimeAllocatesSlugAndAuditsInOneTransaction(t *testing.T) {
	svc, mock := newMockService(t)
	body := strings.Repeat("slovo ", 201)
	dirty := `<h2 onclick="x()">Nadpis</h2><script>alert(1)</script><p>` + body + `</p>`
	clean := `<h2>Nadpis</h2><p>` + body + `</p>`

	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WithArgs(staffActorID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WithArgs("hello-world", "hello-world-%", 0).
		WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("hello-world").AddRow("hello-world-2"))
	mock.ExpectExec(insertTranslationSQL).
		WithArgs(sampleArticleID, "cs", defaultSampleTitle, defaultSamplePerex, "hello-world-3", clean, 2, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleCreated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	a, err := svc.Create(context.Background(), staffActorID, Input{Title: "  Hello World ", Perex: " Perex ", ContentHTML: dirty})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.ID != sampleArticleID {
		t.Fatalf("unexpected article %+v", a)
	}
	if (*md)["language"] != "cs" {
		t.Errorf("unexpected audit metadata %v", *md)
	}
	assertNoContentInMetadata(t, *md)
}

func TestCreateHonorsExplicitReadingMinutes(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).
		WithArgs(sampleArticleID, "cs", defaultSampleTitle, "", defaultSampleSlug, "", 9, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCreated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	if _, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle, ReadingMinutes: intPtr(9)}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreatePersistsTrimmedCoverImageAltAndKeepsNullSemantics(t *testing.T) {
	cases := map[string]struct {
		alt  *string
		want driver.Value
	}{
		"trimmed":         {strPtr("  Popis obrázku \n"), "Popis obrázku"},
		"omitted is null": {nil, nil},
		"blank is null":   {strPtr(" \t "), nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			mock.ExpectBegin()
			mock.ExpectQuery(insertArticleSQL).WithArgs(staffActorID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
			mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
			mock.ExpectExec(insertTranslationSQL).
				WithArgs(sampleArticleID, "cs", defaultSampleTitle, "", defaultSampleSlug, "", 1, tc.want).
				WillReturnResult(sqlmock.NewResult(0, 1))
			md := expectAudit(mock, audit.ArticleCreated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
			mock.ExpectCommit()

			if _, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle, CoverImageAlt: tc.alt}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if b, _ := json.Marshal(*md); strings.Contains(string(b), "Popis") {
				t.Errorf("audit metadata must not contain the alt text: %s", b)
			}
		})
	}
}

func TestUpdateReplacesCoverImageAltAndAuditsOnlyTheFieldName(t *testing.T) {
	cases := map[string]struct {
		current *string
		in      *string
		want    driver.Value
		changed bool
	}{
		"set":            {nil, strPtr(" Nový popis "), "Nový popis", true},
		"unchanged":      {strPtr("Popis"), strPtr("Popis "), "Popis", false},
		"omitted clears": {strPtr("Popis"), nil, nil, true},
		"blank clears":   {strPtr("Popis"), strPtr("   "), nil, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			current := sampleRow().published()
			current.coverAlt = tc.current

			mock.ExpectBegin()
			mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(current))
			mock.ExpectExec(updateTranslationSQL).
				WithArgs(sampleTranslationID, defaultSampleTitle, defaultSamplePerex, defaultSampleSlug, defaultSampleContent, defaultSampleMinutes, tc.want).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			md := expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().published()))
			mock.ExpectCommit()

			_, err := svc.Update(context.Background(), staffActorID, sampleArticleID, Input{
				Title: defaultSampleTitle, Perex: defaultSamplePerex, ContentHTML: defaultSampleContent,
				ReadingMinutes: intPtr(defaultSampleMinutes), CoverImageAlt: tc.in,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			fields, _ := (*md)["changed_fields"].([]any)
			got := len(fields) == 1 && fields[0] == "cover_image_alt"
			if tc.changed != got {
				t.Errorf("changed=%v, got changed_fields %v", tc.changed, (*md)["changed_fields"])
			}
			if b, _ := json.Marshal(*md); strings.Contains(string(b), "popis") || strings.Contains(string(b), "Popis") {
				t.Errorf("audit metadata must not contain the alt text: %s", b)
			}
		})
	}
}

func TestCreateUsesFallbackSlugForTitleWithoutSlugCharacters(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WithArgs(fallbackSlug, fallbackSlug+"-%", 0).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).
		WithArgs(sampleArticleID, "cs", "!!!", "", fallbackSlug, "", 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCreated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	if _, err := svc.Create(context.Background(), staffActorID, Input{Title: "!!!"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateRollsBackWhenAuditFails(t *testing.T) {
	svc, mock := newMockService(t)
	auditErr := errors.New("audit insert failed")

	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(auditErr)
	mock.ExpectRollback()

	a, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle})
	if !errors.Is(err, auditErr) || a != nil {
		t.Fatalf("expected audit error and no article, got %+v, %v", a, err)
	}
}

func slugViolation() error {
	return &pq.Error{Code: "23505", Constraint: "uq_article_translations_slug"}
}

func TestCreateRetriesWholeTransactionOnConcurrentSlugConflict(t *testing.T) {
	svc, mock := newMockService(t)

	// First attempt: another transaction committed "hello-world" after our
	// SELECT, so the unique index rejects our insert and everything rolls back.
	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).WithArgs(sampleArticleID, "cs", defaultSampleTitle, "", "hello-world", "", 1, nil).
		WillReturnError(slugViolation())
	mock.ExpectRollback()

	// Second attempt sees the committed slug and picks the next suffix.
	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID + 1))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("hello-world"))
	mock.ExpectExec(insertTranslationSQL).WithArgs(sampleArticleID+1, "cs", defaultSampleTitle, "", "hello-world-2", "", 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCreated, sampleArticleID+1)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID+1).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	if _, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateGivesUpAfterRepeatedSlugConflicts(t *testing.T) {
	svc, mock := newMockService(t)
	for i := 0; i < maxSlugAttempts; i++ {
		mock.ExpectBegin()
		mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
		mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
		mock.ExpectExec(insertTranslationSQL).WillReturnError(slugViolation())
		mock.ExpectRollback()
	}

	if _, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle}); !errors.Is(err, ErrSlugConflict) {
		t.Fatalf("expected ErrSlugConflict, got %v", err)
	}
}

func TestCreateDoesNotRetryOtherUniqueViolations(t *testing.T) {
	svc, mock := newMockService(t)
	other := &pq.Error{Code: "23505", Constraint: "uq_article_translations_article_language"}

	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).WillReturnError(other)
	mock.ExpectRollback()

	if _, err := svc.Create(context.Background(), staffActorID, Input{Title: defaultSampleTitle}); !errors.Is(err, other) {
		t.Fatalf("expected original error, got %v", err)
	}
}

func TestCreateValidatesInputWithoutTouchingTheDatabase(t *testing.T) {
	cases := map[string]struct {
		in    Input
		field string
	}{
		"missing title":        {Input{Title: "   "}, "title"},
		"title too long":       {Input{Title: strings.Repeat("a", maxTitleLength+1)}, "title"},
		"perex too long":       {Input{Title: "x", Perex: strings.Repeat("a", maxPerexLength+1)}, "perex"},
		"zero reading minutes": {Input{Title: "x", ReadingMinutes: intPtr(0)}, "reading_minutes"},
		"negative minutes":     {Input{Title: "x", ReadingMinutes: intPtr(-1)}, "reading_minutes"},
		"minutes overflow":     {Input{Title: "x", ReadingMinutes: intPtr(maxReadingMinutes + 1)}, "reading_minutes"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, _ := newMockService(t)
			_, err := svc.Create(context.Background(), staffActorID, tc.in)
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("expected ValidationError, got %v", err)
			}
			if len(verr.Errors) != 1 || verr.Errors[0].Field != tc.field {
				t.Fatalf("unexpected validation errors %+v", verr.Errors)
			}
		})
	}
}

func TestUpdateDraftTitleChangeRegeneratesSlug(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectQuery(auditHasPublishedSQL).WithArgs("article", sampleArticleID, "article_published").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(takenSlugsSQL).WithArgs("new-title", "new-title-%", sampleTranslationID).
		WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("new-title"))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, "New Title", defaultSamplePerex, "new-title-2", "<strong>x</strong>", 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	_, err := svc.Update(context.Background(), staffActorID, sampleArticleID,
		Input{Title: "New Title", Perex: defaultSamplePerex, ContentHTML: `<strong style="x">x</strong>`})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if (*md)["slug_changed"] != true {
		t.Errorf("expected slug_changed in metadata, got %v", *md)
	}
	fields, _ := (*md)["changed_fields"].([]any)
	if len(fields) != 3 || fields[0] != "title" || fields[1] != "content_html" || fields[2] != "reading_minutes" {
		t.Errorf("unexpected changed_fields %v", (*md)["changed_fields"])
	}
	assertNoContentInMetadata(t, *md)
}

func TestUpdateDraftWithSameTitleKeepsSlug(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, defaultSampleTitle, "New perex", defaultSampleSlug, defaultSampleContent, 5, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	_, err := svc.Update(context.Background(), staffActorID, sampleArticleID,
		Input{Title: defaultSampleTitle, Perex: "New perex", ContentHTML: defaultSampleContent, ReadingMinutes: intPtr(5)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdatePublishedArticlePreservesSlug(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, "New Title", defaultSamplePerex, defaultSampleSlug, defaultSampleContent, 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	_, err := svc.Update(context.Background(), staffActorID, sampleArticleID,
		Input{Title: "New Title", Perex: defaultSamplePerex, ContentHTML: defaultSampleContent})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if (*md)["slug_changed"] != false {
		t.Errorf("expected slug_changed=false, got %v", *md)
	}
}

func TestUpdatePreviouslyPublishedDraftPreservesSlug(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectQuery(auditHasPublishedSQL).WithArgs("article", sampleArticleID, "article_published").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, "New Title", defaultSamplePerex, defaultSampleSlug, defaultSampleContent, 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	_, err := svc.Update(context.Background(), staffActorID, sampleArticleID,
		Input{Title: "New Title", Perex: defaultSamplePerex, ContentHTML: defaultSampleContent})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateNotFoundRollsBack(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", 9).WillReturnRows(rows())
	mock.ExpectRollback()

	if _, err := svc.Update(context.Background(), staffActorID, 9, Input{Title: "x"}); !errors.Is(err, ErrArticleNotFound) {
		t.Fatalf("expected ErrArticleNotFound, got %v", err)
	}
}

func TestUpdateRetriesOnSlugConflict(t *testing.T) {
	svc, mock := newMockService(t)

	for _, taken := range [][]string{nil, {"new-title"}} {
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
		mock.ExpectQuery(auditHasPublishedSQL).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		slugRows := sqlmock.NewRows([]string{"slug"})
		for _, s := range taken {
			slugRows.AddRow(s)
		}
		mock.ExpectQuery(takenSlugsSQL).WillReturnRows(slugRows)
		if taken == nil {
			mock.ExpectExec(updateTranslationSQL).WithArgs(sampleTranslationID, "New Title", "", "new-title", "", 1, nil).
				WillReturnError(slugViolation())
			mock.ExpectRollback()
			continue
		}
		mock.ExpectExec(updateTranslationSQL).WithArgs(sampleTranslationID, "New Title", "", "new-title-2", "", 1, nil).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
		expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
		mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
		mock.ExpectCommit()
	}

	if _, err := svc.Update(context.Background(), staffActorID, sampleArticleID, Input{Title: "New Title"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPublishSetsPublishedAtAndAudits(t *testing.T) {
	svc, mock := newMockService(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(publishArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticlePublished, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	a, err := svc.Publish(context.Background(), staffActorID, sampleArticleID)
	if err != nil || a.PublishedAt == nil {
		t.Fatalf("unexpected %+v, %v", a, err)
	}
}

func TestPublishRequiresTitlePerexAndContent(t *testing.T) {
	svc, mock := newMockService(t)
	row := sampleRow()
	row.perex = "  "
	row.content = "<p><strong> </strong></p>"

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(row))
	mock.ExpectRollback()

	_, err := svc.Publish(context.Background(), staffActorID, sampleArticleID)
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	got := []string{}
	for _, e := range verr.Errors {
		got = append(got, e.Field)
	}
	if strings.Join(got, ",") != "perex,content_html" {
		t.Fatalf("unexpected fields %v", got)
	}
}

func TestPublishRequiresCzechCoverAltOnlyWhenCoverImageExists(t *testing.T) {
	cases := map[string]struct {
		row     articleRow
		allowed bool
	}{
		"no image, no alt":     {sampleRow(), true},
		"no image, blank alt":  {func() articleRow { r := sampleRow(); r.coverAlt = strPtr("  "); return r }(), true},
		"image with valid alt": {sampleRow().withCover(strPtr("Popis obrázku")), true},
		"image, missing alt":   {sampleRow().withCover(nil), false},
		"image, empty alt":     {sampleRow().withCover(strPtr("")), false},
		"image, blank alt":     {sampleRow().withCover(strPtr(" \t\n ")), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			mock.ExpectBegin()
			mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(tc.row))
			if !tc.allowed {
				mock.ExpectRollback()
				_, err := svc.Publish(context.Background(), staffActorID, sampleArticleID)
				var verr *ValidationError
				if !errors.As(err, &verr) {
					t.Fatalf("expected ValidationError, got %v", err)
				}
				if len(verr.Errors) != 1 || verr.Errors[0].Field != "cover_image_alt" || verr.Errors[0].Message == "" {
					t.Fatalf("unexpected validation errors %+v", verr.Errors)
				}
				return
			}

			mock.ExpectExec(publishArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticlePublished, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(tc.row.published()))
			mock.ExpectCommit()
			if a, err := svc.Publish(context.Background(), staffActorID, sampleArticleID); err != nil || a.PublishedAt == nil {
				t.Fatalf("expected publish to succeed, got %+v, %v", a, err)
			}
		})
	}
}

func TestPublishReportsCoverAltWithOtherMissingFields(t *testing.T) {
	svc, mock := newMockService(t)
	row := sampleRow().withCover(nil)
	row.perex = ""
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(row))
	mock.ExpectRollback()

	_, err := svc.Publish(context.Background(), staffActorID, sampleArticleID)
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	got := []string{}
	for _, e := range verr.Errors {
		got = append(got, e.Field)
	}
	if strings.Join(got, ",") != "perex,cover_image_alt" {
		t.Fatalf("unexpected fields %v", got)
	}
}

func TestPublishAlreadyPublished(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectRollback()

	if _, err := svc.Publish(context.Background(), staffActorID, sampleArticleID); !errors.Is(err, ErrAlreadyPublished) {
		t.Fatalf("expected ErrAlreadyPublished, got %v", err)
	}
}

func TestPublishRollsBackWhenAuditFails(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(publishArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()

	if _, err := svc.Publish(context.Background(), staffActorID, sampleArticleID); err == nil {
		t.Fatal("expected error")
	}
}

func TestUnpublish(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(unpublishArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUnpublished, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	a, err := svc.Unpublish(context.Background(), staffActorID, sampleArticleID)
	if err != nil || a.PublishedAt != nil {
		t.Fatalf("unexpected %+v, %v", a, err)
	}
}

func TestUnpublishDraft(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectRollback()

	if _, err := svc.Unpublish(context.Background(), staffActorID, sampleArticleID); !errors.Is(err, ErrNotPublished) {
		t.Fatalf("expected ErrNotPublished, got %v", err)
	}
}

func TestDeleteSoftDeletesAndAudits(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(softDeleteArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectAudit(mock, audit.ArticleDeleted, sampleArticleID)
	mock.ExpectCommit()

	if err := svc.Delete(context.Background(), staffActorID, sampleArticleID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if (*md)["was_published"] != true {
		t.Errorf("unexpected metadata %v", *md)
	}
}

func TestDeleteNotFoundAndAuditFailure(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows())
	mock.ExpectRollback()
	if err := svc.Delete(context.Background(), staffActorID, sampleArticleID); !errors.Is(err, ErrArticleNotFound) {
		t.Fatalf("expected ErrArticleNotFound, got %v", err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(softDeleteArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()
	if err := svc.Delete(context.Background(), staffActorID, sampleArticleID); err == nil {
		t.Fatal("expected error when audit fails")
	}
}

func TestValidationErrorMessage(t *testing.T) {
	err := &ValidationError{Errors: []domain.ValidationError{{Field: "title", Message: "Title is required."}}}
	if err.Error() == "" {
		t.Fatal("expected message")
	}
}

// Markup the API cannot repair is refused before anything is written.
func TestSavingUnrepairableContentIsAFieldError(t *testing.T) {
	_, err := prepareTranslation(Input{Title: "Nadpis", ContentHTML: strings.Repeat("<em>", 600) + "x"})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || len(validationErr.Errors) != 1 ||
		validationErr.Errors[0] != (domain.ValidationError{Field: "content_html", Message: richtext.MsgUnstableHTML}) {
		t.Fatalf("expected one content_html error, got %v", err)
	}
}

func workingTextFields(t *testing.T, err error) string {
	t.Helper()
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	fields := []string{}
	for _, e := range verr.Errors {
		if e.Message != translation.MsgWorkingText {
			t.Errorf("unexpected message %+v", e)
		}
		fields = append(fields, e.Field)
	}
	return strings.Join(fields, ",")
}

func TestWorkingTextCannotBePublic(t *testing.T) {
	// Formatting, letter case and spaces must not hide a marker.
	marked := Input{
		Title:         "[PRACOVNÍ TEXT] Název",
		Perex:         "[working  draft] Perex",
		ContentHTML:   "<p>Text [PRACOVNÍ <strong>TEXT</strong>]</p>",
		CoverImageAlt: strPtr("Popis [WORKING DRAFT]"),
	}
	const allFields = "title,perex,content_html,cover_image_alt"

	t.Run("publish", func(t *testing.T) {
		svc, mock := newMockService(t)
		row := sampleRow()
		row.title, row.perex, row.content, row.coverAlt = marked.Title, marked.Perex, marked.ContentHTML, marked.CoverImageAlt
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(row))
		mock.ExpectRollback()
		_, err := svc.Publish(context.Background(), staffActorID, sampleArticleID)
		if got := workingTextFields(t, err); got != allFields {
			t.Errorf("unexpected fields %s", got)
		}
	})

	t.Run("update of a published article", func(t *testing.T) {
		svc, mock := newMockService(t)
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
		mock.ExpectRollback()
		_, err := svc.Update(context.Background(), staffActorID, sampleArticleID, marked)
		if got := workingTextFields(t, err); got != allFields {
			t.Errorf("unexpected fields %s", got)
		}
	})

	t.Run("update of a draft is allowed", func(t *testing.T) {
		svc, mock := newMockService(t)
		mock.ExpectBegin()
		mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
		mock.ExpectExec(updateTranslationSQL).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
		expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
		mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
		mock.ExpectCommit()
		if _, err := svc.Update(context.Background(), staffActorID, sampleArticleID,
			Input{Title: defaultSampleTitle, Perex: marked.Perex, ContentHTML: marked.ContentHTML}); err != nil {
			t.Errorf("a draft may hold the marker: %v", err)
		}
	})
}

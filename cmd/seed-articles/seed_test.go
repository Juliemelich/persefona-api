package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type auditRecorder struct {
	calls []audit.AuditLog
	q     []database.Querier
	err   error
}

func (r *auditRecorder) LogEvent(_ context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error) {
	r.calls = append(r.calls, log)
	r.q = append(r.q, q)
	if r.err != nil {
		return nil, r.err
	}
	return &log, nil
}

func TestLoadSeedDataMatchesPlaceholderSet(t *testing.T) {
	seeds, err := loadSeedData()
	if err != nil {
		t.Fatalf("load seed data: %v", err)
	}
	if len(seeds) != 9 {
		t.Fatalf("loaded %d seed articles, want 9", len(seeds))
	}
	if seeds[0].ID != "1" || seeds[0].Slug != "otevirame-chat" || seeds[0].Title != "Otevíráme chat pro lidi se zkušeností se sexualizovaným násilím" {
		t.Fatalf("first seed article does not match the placeholder: %#v", seeds[0])
	}
	if seeds[0].CoverImageURL != nil || seeds[0].CoverImageAlt != nil {
		t.Fatal("placeholder cover fields must remain null")
	}
	if seeds[0].ContentHTML[:3] != "<p>" || seeds[0].UpdatedAt != seeds[0].PublishedAt {
		t.Fatal("placeholder HTML paragraphs and updated_at must be preserved")
	}
}

func TestRunSeedRollsBackWhenAuditWriteFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	seed := testSeed()
	publishedAt, _ := time.Parse("2006-01-02", seed.PublishedAt)
	recorder := &auditRecorder{err: errors.New("audit unavailable")}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs(seedLockKey).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT a\\.id, t\\.language, t\\.title, t\\.perex, t\\.content_html").WithArgs(seed.Slug).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT EXISTS").WithArgs(1).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("SELECT id FROM staff").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectExec("INSERT INTO articles").WithArgs(1, 7, publishedAt, publishedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO article_translations").WithArgs(1, seed.Title, seed.Perex, seed.Slug, seed.ContentHTML, seed.ReadingMinutes, publishedAt, publishedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectRollback()

	_, runErr := runSeed(context.Background(), db, recorder, []articleSeed{seed})
	if !errors.Is(runErr, recorder.err) {
		t.Fatalf("expected audit failure to abort the seed transaction, got %v", runErr)
	}
	if len(recorder.calls) != 1 || recorder.calls[0].Action != audit.ArticleCreated {
		t.Fatalf("expected an article_created event, got %#v", recorder.calls)
	}
	if recorder.calls[0].ActorType != domain.ActorTypeSystem || recorder.calls[0].SubjectID == nil || *recorder.calls[0].SubjectID != 1 {
		t.Fatalf("unexpected seed audit actor or subject: %#v", recorder.calls[0])
	}
	if len(recorder.q) != 1 {
		t.Fatalf("expected one audit call, got %d", len(recorder.q))
	}
	if _, ok := recorder.q[0].(*sql.Tx); !ok {
		t.Fatalf("audit must receive the article transaction, got %T", recorder.q[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSeedSkipsAnExactExistingArticle(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seed := testSeed()
	publishedAt, _ := time.Parse("2006-01-02", seed.PublishedAt)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs(seedLockKey).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT a\\.id, t\\.language, t\\.title, t\\.perex, t\\.content_html").WithArgs(seed.Slug).WillReturnRows(
		sqlmock.NewRows([]string{"id", "language", "title", "perex", "content_html", "reading_minutes", "published_at", "updated_at", "cover_image_alt"}).
			AddRow(1, "cs", seed.Title, seed.Perex, seed.ContentHTML, seed.ReadingMinutes, publishedAt, publishedAt, nil),
	)
	mock.ExpectCommit()

	inserted, err := runSeed(context.Background(), db, &auditRecorder{}, []articleSeed{seed})
	if err != nil {
		t.Fatalf("runSeed: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("inserted %d rows for an identical seed, want 0", inserted)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSeedRejectsDifferentExistingArticleWithoutOverwriting(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seed := testSeed()
	publishedAt, _ := time.Parse("2006-01-02", seed.PublishedAt)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs(seedLockKey).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT a\\.id, t\\.language, t\\.title, t\\.perex, t\\.content_html").WithArgs(seed.Slug).WillReturnRows(
		sqlmock.NewRows([]string{"id", "language", "title", "perex", "content_html", "reading_minutes", "published_at", "updated_at", "cover_image_alt"}).
			AddRow(1, "cs", "Edited title", seed.Perex, seed.ContentHTML, seed.ReadingMinutes, publishedAt, publishedAt, nil),
	)
	mock.ExpectRollback()

	if _, err := runSeed(context.Background(), db, &auditRecorder{}, []articleSeed{seed}); err == nil {
		t.Fatal("expected a different existing article to be rejected")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func testSeed() articleSeed {
	return articleSeed{
		ID: "1", Slug: "alpha", Title: "Alpha", Perex: "Summary",
		PublishedAt: "2026-08-18", ReadingMinutes: 3,
		ContentHTML: "<p>Text</p>", UpdatedAt: "2026-08-18",
	}
}

func TestStagingArticlesAreMarkedDrafts(t *testing.T) {
	seeds, err := loadSeedData()
	if err != nil {
		t.Fatal(err)
	}
	for i, draft := range stagingDrafts(seeds) {
		if draft.PublishedAt != "" || !strings.HasPrefix(draft.Perex, translation.WorkingTextMarker+" ") {
			t.Errorf("%s: expected a draft with the marker, got %q, %q", draft.Slug, draft.PublishedAt, draft.Perex)
		}
		if seeds[i].PublishedAt == "" || strings.Contains(seeds[i].Perex, translation.WorkingTextMarker) {
			t.Errorf("%s: the local seed must not change", draft.Slug)
		}
	}
}

func TestRunSeedInsertsAStagingArticleUnpublished(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seed := stagingDrafts([]articleSeed{testSeed()})[0]
	updatedAt, _ := time.Parse("2006-01-02", seed.UpdatedAt)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs(seedLockKey).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT a\\.id, t\\.language").WithArgs(seed.Slug).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT EXISTS").WithArgs(1).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery("SELECT id FROM staff").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectExec("INSERT INTO articles").WithArgs(1, 7, nil, updatedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO article_translations").WithArgs(1, seed.Title, seed.Perex, seed.Slug, seed.ContentHTML, seed.ReadingMinutes, updatedAt, updatedAt).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT setval").WillReturnRows(sqlmock.NewRows([]string{"setval"}).AddRow(1))
	mock.ExpectCommit()

	if inserted, err := runSeed(context.Background(), db, &auditRecorder{}, []articleSeed{seed}); err != nil || inserted != 1 {
		t.Fatalf("expected one draft, got %d, %v", inserted, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

package audit

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

var auditColumns = []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}

const insertAuditSQL = `INSERT INTO audit_logs \(actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at\)\s+VALUES \(\$1, \$2, \$3, \$4, \$5, \$6, \$7, \$8, \$9\)\s+RETURNING id, actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at`

func newMockService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	return NewService(db), mock
}

// jsonArg matches a JSON metadata argument by its decoded content.
type jsonArg struct{ want map[string]any }

func (j jsonArg) Match(v driver.Value) bool {
	b, ok := v.([]byte)
	if !ok {
		return false
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		return false
	}
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(j.want)
	return string(gb) == string(wb)
}

// anyTime matches any time.Time argument.
type anyTime struct{}

func (anyTime) Match(v driver.Value) bool { _, ok := v.(time.Time); return ok }

func articleLog() AuditLog {
	actor, article := 1, 42
	return AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actor,
		SubjectType: SubjectArticle,
		SubjectID:   &article,
		Action:      ArticleCreated,
		Entity:      Article,
		EntityID:    &article,
	}
}

func TestLogEventInsertsWithQuerierAndSanitizesMetadata(t *testing.T) {
	svc, mock := newMockService(t)
	now := time.Now()

	mock.ExpectBegin()
	tx := mustBegin(t, svc)
	mock.ExpectQuery(insertAuditSQL).
		WithArgs("staff", 1, "article", 42, "article_created", "article", 42,
			jsonArg{map[string]any{"language": "cs", "token": RedactedValue}}, anyTime{}).
		WillReturnRows(sqlmock.NewRows(auditColumns).
			AddRow(7, "staff", 1, "article", 42, "article_created", "article", 42, []byte(`{"language":"cs","token":"[REDACTED]"}`), now))

	log := articleLog()
	log.Metadata = Metadata{"language": "cs", "token": "secret-value"}
	saved, err := svc.LogEvent(context.Background(), tx, log)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if saved.ID != 7 || saved.Action != ArticleCreated || saved.Entity != Article || saved.SubjectType != SubjectArticle {
		t.Fatalf("unexpected saved log %+v", saved)
	}
	if saved.Metadata["token"] != RedactedValue {
		t.Fatalf("expected scanned metadata, got %v", saved.Metadata)
	}
	if log.Metadata["token"] != "secret-value" {
		t.Fatal("LogEvent must not mutate the caller's metadata")
	}
}

func TestLogEventStoresEmptyObjectForNilMetadata(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(insertAuditSQL).
		WithArgs("staff", 1, "article", 42, "article_created", "article", 42, jsonArg{map[string]any{}}, anyTime{}).
		WillReturnRows(sqlmock.NewRows(auditColumns).
			AddRow(1, "staff", 1, "article", 42, "article_created", "article", 42, []byte(`{}`), time.Now()))

	if _, err := svc.LogEvent(context.Background(), svc.db, articleLog()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLogEventRejectsInvalidLogWithoutWriting(t *testing.T) {
	svc, _ := newMockService(t)
	log := articleLog()
	log.Action = Action{}

	if _, err := svc.LogEvent(context.Background(), svc.db, log); !errors.Is(err, ErrInvalidAuditLog) {
		t.Fatalf("expected ErrInvalidAuditLog, got %v", err)
	}
}

func TestLogEventReturnsDatabaseError(t *testing.T) {
	svc, mock := newMockService(t)
	dbErr := errors.New("insert failed")
	mock.ExpectQuery(insertAuditSQL).WillReturnError(dbErr)

	if _, err := svc.LogEvent(context.Background(), svc.db, articleLog()); !errors.Is(err, dbErr) {
		t.Fatalf("expected db error, got %v", err)
	}
}

func TestHasEvent(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectQuery(`SELECT EXISTS \(\s*SELECT 1 FROM audit_logs\s+WHERE entity = \$1 AND entity_id = \$2 AND action = \$3\s*\)`).
		WithArgs("article", 42, "article_published").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	ok, err := svc.HasEvent(context.Background(), svc.db, Article, 42, ArticlePublished)
	if err != nil || !ok {
		t.Fatalf("expected true, got %v, %v", ok, err)
	}
}

// mustBegin opens a transaction so tests prove LogEvent writes through the
// supplied Querier (the caller's transaction) rather than the pool.
func mustBegin(t *testing.T, svc *Service) database.Querier {
	t.Helper()
	tx, err := svc.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	return tx
}

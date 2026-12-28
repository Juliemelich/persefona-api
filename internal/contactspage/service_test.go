package contactspage

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	testActorID = 7

	selectSQL            = `SELECT office_hours, office_note, directions_html, outreach_html, created_at, updated_at FROM contacts_page WHERE id = \$1$`
	lockSQL              = `FROM contacts_page WHERE id = \$1 FOR UPDATE`
	updateSQL            = `UPDATE contacts_page SET office_hours = \$2, office_note = \$3, directions_html = \$4, outreach_html = \$5, updated_at = NOW\(\) WHERE id = \$1`
	listTranslationsSQL  = `FROM contacts_page_translations WHERE contacts_page_id = \$1$`
	getTranslationSQL    = `FROM contacts_page_translations WHERE contacts_page_id = \$1 AND language = \$2`
	upsertTranslationSQL = `INSERT INTO contacts_page_translations .* ON CONFLICT \(contacts_page_id, language\) DO UPDATE`
	publishSQL           = `UPDATE contacts_page_translations SET published_at = CASE WHEN \$3::boolean THEN NOW\(\) END, updated_at = NOW\(\)`
	deleteSQL            = `DELETE FROM contacts_page_translations WHERE contacts_page_id = \$1 AND language = \$2`
	auditInsert          = `INSERT INTO audit_logs`
)

func newMockService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	return NewService(db, audit.NewService(db)), mock
}

func pageRows() *sqlmock.Rows {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p := basePage()
	return sqlmock.NewRows([]string{"office_hours", "office_note", "directions_html", "outreach_html", "created_at", "updated_at"}).
		AddRow([]byte(`[{"day":1,"opens_at":"09:00","closes_at":"17:00"}]`), p.OfficeNote, p.DirectionsHTML, p.OutreachHTML, ts, ts)
}

func translationRows(trs ...*Translation) *sqlmock.Rows {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"language", "office_note", "directions_html", "outreach_html", "source_hash", "published_at", "created_at", "updated_at"})
	for _, tr := range trs {
		var publishedAt any
		if tr.PublishedAt != nil {
			publishedAt = *tr.PublishedAt
		}
		rows.AddRow("en", tr.OfficeNote, tr.DirectionsHTML, tr.OutreachHTML, tr.SourceHash, publishedAt, ts, ts)
	}
	return rows
}

// jsonArg matches audit metadata by its JSON value.
type jsonArg string

func (a jsonArg) Match(v driver.Value) bool {
	var got, want any
	b, ok := v.([]byte)
	return ok && json.Unmarshal(b, &got) == nil && json.Unmarshal([]byte(a), &want) == nil && fmt.Sprint(got) == fmt.Sprint(want)
}

func expectAudit(mock sqlmock.Sqlmock, action, entity, metadata string) {
	var entityID any
	if entity == "contacts_page" {
		entityID = ID
	}
	cols := []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}
	mock.ExpectQuery(auditInsert).
		WithArgs("staff", testActorID, "contacts_page", ID, action, entity, entityID, jsonArg(metadata), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(1, "staff", testActorID, "contacts_page", ID, action, entity, entityID, []byte("{}"), time.Now()))
}

func expectLock(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(pageRows())
}

func TestUpdateLogsNamesInTheSameTransaction(t *testing.T) {
	svc, mock := newMockService(t)
	expectLock(mock)
	mock.ExpectExec(updateSQL).
		WithArgs(ID, `[{"day":2,"opens_at":"10:00","closes_at":"12:00"}]`, "Nová", "<p>Cesta</p>", "<ul><li>Oblast</li></ul>").
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, "contacts_page_updated", "contacts_page", `{"changed_fields":["office_hours","office_note"]}`)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(pageRows())
	mock.ExpectQuery(listTranslationsSQL).WithArgs(ID).WillReturnRows(translationRows(translated(true)))
	mock.ExpectCommit()

	p, err := svc.Update(context.Background(), testActorID, Patch{OfficeHours: &[]OfficeHours{{2, "10:00", "12:00"}}, OfficeNote: ptr("Nová")})
	if err != nil || p.Translations[translation.English] == nil {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func TestUpdateWithoutChangesWritesNothing(t *testing.T) {
	svc, mock := newMockService(t)
	expectLock(mock)
	mock.ExpectQuery(listTranslationsSQL).WithArgs(ID).WillReturnRows(translationRows())
	mock.ExpectCommit()
	if _, err := svc.Update(context.Background(), testActorID, Patch{OfficeNote: ptr(" Zavřeno 24. 12. ")}); err != nil {
		t.Fatal(err)
	}
}

func TestAuditFailureRollsBack(t *testing.T) {
	svc, mock := newMockService(t)
	expectLock(mock)
	mock.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(auditInsert).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()
	if _, err := svc.Update(context.Background(), testActorID, Patch{OfficeNote: ptr("")}); err == nil {
		t.Error("expected the audit failure to fail the update")
	}

	expectLock(mock)
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows(translated(false)))
	mock.ExpectExec(publishSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(auditInsert).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()
	if _, err := svc.PublishTranslation(context.Background(), testActorID, translation.English); err == nil {
		t.Error("expected the audit failure to fail the publication")
	}
}

func TestUpdateTranslation(t *testing.T) {
	outdated := translated(true)
	outdated.SourceHash = "old"
	for name, tc := range map[string]struct {
		stored   []*Translation
		metadata string
	}{
		"creates a draft":            {nil, `{"language":"en","changed_fields":["office_note","directions_html","outreach_html","source_hash"]}`},
		"confirms the current Czech": {[]*Translation{outdated}, `{"language":"en","changed_fields":["source_hash"]}`},
		"no change":                  {[]*Translation{translated(true)}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			expectLock(mock)
			mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows(tc.stored...))
			if tc.metadata != "" {
				tr := translated(false)
				mock.ExpectExec(upsertTranslationSQL).
					WithArgs(ID, "en", tr.OfficeNote, tr.DirectionsHTML, tr.OutreachHTML, tr.SourceHash).
					WillReturnResult(sqlmock.NewResult(0, 1))
				expectAudit(mock, "translation_updated", "translation", tc.metadata)
			}
			mock.ExpectQuery(listTranslationsSQL).WithArgs(ID).WillReturnRows(translationRows(translated(false)))
			mock.ExpectCommit()
			if _, err := svc.UpdateTranslation(context.Background(), testActorID, translation.English, fullInput()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTranslationTransitions(t *testing.T) {
	marked := translated(false)
	marked.OutreachHTML = "<ul><li>[WORKING DRAFT] Area</li></ul>"
	publish := (*Service).PublishTranslation
	unpublish := (*Service).UnpublishTranslation
	remove := (*Service).DeleteTranslation
	for name, tc := range map[string]struct {
		call   func(*Service, context.Context, int, translation.Language) (*ContactsPage, error)
		stored *Translation
		exec   string
		action string
		err    error
		marker bool
	}{
		"publish":              {call: publish, stored: translated(false), exec: publishSQL, action: "translation_published"},
		"publish missing":      {call: publish, err: translation.ErrNotFound},
		"publish published":    {call: publish, stored: translated(true), err: translation.ErrAlreadyPublished},
		"publish working text": {call: publish, stored: marked, marker: true},
		"publish without text": {call: publish, stored: &Translation{SourceHash: "x"}, err: errNoText},
		"unpublish":            {call: unpublish, stored: translated(true), exec: publishSQL, action: "translation_unpublished"},
		"unpublish draft":      {call: unpublish, stored: translated(false), err: translation.ErrNotPublished},
		"delete":               {call: remove, stored: translated(true), exec: deleteSQL, action: "translation_deleted"},
		"delete missing":       {call: remove, err: translation.ErrNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			expectLock(mock)
			rows := translationRows()
			if tc.stored != nil {
				rows = translationRows(tc.stored)
			}
			mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(rows)
			if tc.exec == "" {
				mock.ExpectRollback()
			} else {
				mock.ExpectExec(tc.exec).WillReturnResult(sqlmock.NewResult(0, 1))
				expectAudit(mock, tc.action, "translation", `{"language":"en"}`)
				mock.ExpectQuery(listTranslationsSQL).WithArgs(ID).WillReturnRows(translationRows())
				mock.ExpectCommit()
			}
			_, err := tc.call(svc, context.Background(), testActorID, translation.English)
			if tc.marker {
				checkErrors(t, err, map[string]string{"outreach_html": translation.MsgWorkingText})
			} else if !errors.Is(err, tc.err) {
				t.Fatalf("got %v, want %v", err, tc.err)
			}
		})
	}
}

// Without a published translation the page is still available: only the note
// is served in Czech.
func TestGetPublicInEnglish(t *testing.T) {
	for name, tc := range map[string]struct {
		rows             *sqlmock.Rows
		note, directions string
	}{
		"missing":   {translationRows(), "Zavřeno 24. 12.", ""},
		"draft":     {translationRows(translated(false)), "Zavřeno 24. 12.", ""},
		"published": {translationRows(translated(true)), "Closed 24 December", "<p>Directions</p>"},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(pageRows())
			mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(tc.rows)
			p, err := svc.GetPublic(context.Background(), translation.English)
			if err != nil || p.OfficeNote != tc.note || p.DirectionsHTML != tc.directions {
				t.Fatalf("got %+v, %v", p, err)
			}
		})
	}

	svc, mock := newMockService(t)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(pageRows())
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnError(errors.New("db down"))
	if _, err := svc.GetPublic(context.Background(), translation.English); err == nil {
		t.Error("a failed query must not look like a missing translation")
	}
}

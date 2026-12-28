//go:build integration

package pages

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Run with: make test-integration (needs a migrated local database).
// The whole test runs in one transaction that is rolled back at the end: the
// service's transactions become savepoints of it, and deferred constraints
// are checked when each of them "commits". Nothing stays in the database.

type fixture struct {
	t     *testing.T
	svc   *Service
	tx    *sql.Tx
	store *memoryStore
	actor int
}

type memoryStore struct {
	objects map[string][]byte
	fail    bool
}

func (m *memoryStore) PutStream(_ context.Context, key string, r io.Reader, _ int64, contentType string) error {
	if m.fail || contentType != "application/pdf" {
		return errors.New("storage down")
	}
	b, err := io.ReadAll(r)
	m.objects[key] = b
	return err
}

func (m *memoryStore) Delete(_ context.Context, key string) error {
	delete(m.objects, key)
	return nil
}

type testPDF string

func (p testPDF) Reader() io.Reader { return bytes.NewReader([]byte(p)) }
func (p testPDF) Size() int64       { return int64(len(p)) }
func (p testPDF) SHA256() string {
	sum := sha256.Sum256([]byte(p))
	return hex.EncodeToString(sum[:])
}

// failingAudit fails every event, to prove an audit failure rolls back.
type failingAudit struct{ audit.Logger }

func (failingAudit) LogEvent(context.Context, database.Querier, audit.AuditLog) (*audit.AuditLog, error) {
	return nil, errors.New("audit down")
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		t.Skip("DB_CONNECTION_STRING not set")
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback()
		_ = db.Close()
	})
	f := &fixture{t: t, tx: tx, store: &memoryStore{objects: map[string][]byte{}}}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO staff (full_name, email, password) VALUES ('Test', 'pages-integration@example.invalid', 'x') RETURNING id
	`).Scan(&f.actor); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	// The placements start empty whatever the local database holds.
	if _, err := tx.ExecContext(ctx, `DELETE FROM placement_items`); err != nil {
		t.Fatal(err)
	}
	f.svc = NewService(db, audit.NewService(db)).WithFileStore(f.store)
	f.svc.q = tx
	f.svc.runTx = func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
		if _, err := tx.ExecContext(ctx, `SAVEPOINT service_tx`); err != nil {
			return err
		}
		err := fn(ctx, tx)
		if err == nil {
			_, err = tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
		}
		if err != nil {
			_, rollbackErr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT service_tx`)
			return errors.Join(err, rollbackErr)
		}
		_, err = tx.ExecContext(ctx, `SET CONSTRAINTS ALL DEFERRED`)
		return err
	}
	return f
}

func (f *fixture) page(title string) *Page {
	f.t.Helper()
	page, err := f.svc.CreatePage(context.Background(), f.actor, PageInput{Title: title, Lead: "Perex", ContentHTML: "<p>Text</p>"})
	if err != nil {
		f.t.Fatalf("create page: %v", err)
	}
	return page
}

func (f *fixture) publishedPage(title string) *Page {
	f.t.Helper()
	page, err := f.svc.PublishPage(context.Background(), f.actor, f.page(title).ID)
	if err != nil {
		f.t.Fatalf("publish page: %v", err)
	}
	return page
}

func (f *fixture) document(title string, published bool) *Document {
	f.t.Helper()
	ctx := context.Background()
	doc, err := f.svc.CreateDocument(ctx, f.actor, DocumentInput{Title: title, Language: translation.Czech})
	if err == nil {
		doc, err = f.svc.SetDocumentFile(ctx, f.actor, doc.ID, testPDF(title))
	}
	if err == nil && published {
		doc, err = f.svc.PublishDocument(ctx, f.actor, doc.ID)
	}
	if err != nil {
		f.t.Fatalf("document: %v", err)
	}
	return doc
}

func (f *fixture) events(subject string, id *int) []string {
	f.t.Helper()
	rows, err := f.tx.Query(`
		SELECT action || ' ' || metadata::text FROM audit_logs
		WHERE subject_type = $1 AND entity = $1 AND subject_id IS NOT DISTINCT FROM $2 AND entity_id IS NOT DISTINCT FROM $2 AND actor_id = $3
		ORDER BY id
	`, subject, id, f.actor)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func requireError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPageLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	page := f.page("Zkouška integrace")
	if page.Slug != "zkouska-integrace" || page.Status() != StatusDraft {
		t.Fatalf("got %+v", page)
	}
	if other := f.page("Zkouška integrace"); other.Slug != "zkouska-integrace-2" {
		t.Fatalf("expected a free slug, got %q", other.Slug)
	}
	_, err := f.svc.GetPublishedPage(ctx, page.Slug)
	requireError(t, err, ErrPageNotFound)

	// The marker is fine in a draft and blocks publishing.
	working := PageInput{Title: "Zkouška druhá", Lead: "Perex", ContentHTML: "<p>[PRACOVNÍ TEXT]</p>"}
	page, err = f.svc.UpdatePage(ctx, f.actor, page.ID, working)
	requireNoError(t, err)
	if page.Slug != "zkouska-druha" {
		t.Fatalf("the slug of a draft follows the title, got %q", page.Slug)
	}
	if _, err = f.svc.PublishPage(ctx, f.actor, page.ID); fieldErrors(err)["content_html"] != translation.MsgWorkingText {
		t.Fatalf("expected the marker to block publishing, got %v", err)
	}

	approved := PageInput{Title: "Zkouška druhá", Lead: "Perex", ContentHTML: "<p>Hotovo</p>"}
	_, err = f.svc.UpdatePage(ctx, f.actor, page.ID, approved)
	requireNoError(t, err)
	_, err = f.svc.UpdatePage(ctx, f.actor, page.ID, approved)
	requireNoError(t, err)
	_, err = f.svc.PublishPage(ctx, f.actor, page.ID)
	requireNoError(t, err)
	_, err = f.svc.PublishPage(ctx, f.actor, page.ID)
	requireError(t, err, ErrPageAlreadyPublished)
	if public, err := f.svc.GetPublishedPage(ctx, "zkouska-druha"); err != nil || public.ID != page.ID {
		t.Fatalf("got %+v, %v", public, err)
	}

	// Saving a published page keeps it publishable and its slug fixed, also
	// after it is taken down.
	if _, err = f.svc.UpdatePage(ctx, f.actor, page.ID, working); fieldErrors(err)["content_html"] != translation.MsgWorkingText {
		t.Fatalf("expected the marker to block saving, got %v", err)
	}
	_, err = f.svc.UnpublishPage(ctx, f.actor, page.ID)
	requireNoError(t, err)
	_, err = f.svc.UnpublishPage(ctx, f.actor, page.ID)
	requireError(t, err, ErrPageNotPublished)
	approved.Title = "Zkouška třetí"
	page, err = f.svc.UpdatePage(ctx, f.actor, page.ID, approved)
	requireNoError(t, err)
	if page.Slug != "zkouska-druha" {
		t.Fatalf("the slug is fixed after the first publication, got %q", page.Slug)
	}
	requireNoError(t, f.svc.DeletePage(ctx, f.actor, page.ID))
	_, err = f.svc.GetPage(ctx, page.ID)
	requireError(t, err, ErrPageNotFound)

	want := []string{
		`page_created {}`,
		`page_updated {"slug_changed": true, "changed_fields": ["title", "content_html"]}`,
		`page_updated {"slug_changed": false, "changed_fields": ["content_html"]}`,
		`page_published {}`,
		`page_unpublished {}`,
		`page_updated {"slug_changed": false, "changed_fields": ["title"]}`,
		`page_deleted {"was_published": false, "removed_documents": 0}`,
	}
	if got := f.events("page", &page.ID); !slices.Equal(got, want) {
		t.Fatalf("audit:\n got %s\nwant %s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSystemPagesKeepTheirSlugAndCannotBeDeleted(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for key, slug := range map[string]string{"privacy": "zasady-zpracovani-osobnich-udaju", "recognise_violence": "jak-poznam-nasili"} {
		var id int
		if err := f.tx.QueryRow(`SELECT id FROM pages WHERE system_key = $1 AND slug = $2`, key, slug).Scan(&id); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		// The local page may be published, and a published one refuses to lose
		// its text; the rollback of the test undoes this.
		if _, err := f.tx.Exec(`UPDATE pages SET published_at = NULL WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		page, err := f.svc.UpdatePage(ctx, f.actor, id, PageInput{Title: "Jiný název", Lead: "x"})
		if err != nil || page.Slug != slug {
			t.Fatalf("the slug must stay %q, got %+v, %v", slug, page, err)
		}
		requireError(t, f.svc.DeletePage(ctx, f.actor, id), ErrSystemPage)
	}
}

func TestOneDocumentInManyPlaces(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	first, second := f.publishedPage("Zkouška A"), f.publishedPage("Zkouška B")
	doc, draft := f.document("Formulář", true), f.document("Koncept", false)

	for _, page := range []*Page{first, second} {
		_, err := f.svc.SetPageDocuments(ctx, f.actor, page.ID, []int{draft.ID, doc.ID})
		requireNoError(t, err)
	}
	_, err := f.svc.SetPlacement(ctx, f.actor, "help_violence", []ItemRef{{KindDocument, doc.ID}, {KindPage, first.ID}})
	requireNoError(t, err)

	// Drafts are left out on the website and shown to staff.
	public, err := f.svc.GetPublishedPage(ctx, first.Slug)
	if err != nil || len(public.Documents) != 1 || public.Documents[0].ID != doc.ID {
		t.Fatalf("got %+v, %v", public, err)
	}
	if staff, err := f.svc.GetPage(ctx, first.ID); err != nil || len(staff.Documents) != 2 || staff.Documents[0].ID != draft.ID || !slices.Equal(staff.Placements, []string{"help_violence"}) {
		t.Fatalf("got %+v, %v", staff, err)
	}
	doc, err = f.svc.GetDocument(ctx, doc.ID)
	if err != nil || len(doc.UsedInPages) != 2 || doc.UsedInPages[0].ID != first.ID || doc.UsedInPages[0].Status != StatusPublished || !slices.Equal(doc.Placements, []string{"help_violence"}) {
		t.Fatalf("got %+v, %v", doc, err)
	}

	// A new file replaces the old one everywhere, at once.
	oldKey := *doc.FileKey
	doc, err = f.svc.SetDocumentFile(ctx, f.actor, doc.ID, testPDF("new"))
	requireNoError(t, err)
	if _, kept := f.store.objects[oldKey]; kept || len(f.store.objects) != 2 {
		t.Fatal("the replaced object must be deleted")
	}
	_, err = f.svc.LookupFile(ctx, oldKey)
	requireError(t, err, files.ErrFileNotFound)
	info, err := f.svc.LookupFile(ctx, *doc.FileKey)
	if err != nil || info.DownloadName != "formular.pdf" || info.SHA256 != testPDF("new").SHA256() {
		t.Fatalf("got %+v, %v", info, err)
	}
	for _, page := range []*Page{first, second} {
		if public, err := f.svc.GetPublishedPage(ctx, page.Slug); err != nil || *public.Documents[0].FileKey != *doc.FileKey {
			t.Fatalf("got %+v, %v", public, err)
		}
	}
	_, err = f.svc.LookupFile(ctx, *draft.FileKey)
	requireError(t, err, files.ErrFileNotFound)

	// What is in use cannot be deleted; taking it down only hides it.
	requireError(t, f.svc.DeleteDocument(ctx, f.actor, doc.ID), ErrDocumentInUse)
	requireError(t, f.svc.DeletePage(ctx, f.actor, first.ID), ErrPageInUse)
	_, err = f.svc.UnpublishDocument(ctx, f.actor, doc.ID)
	requireNoError(t, err)
	_, err = f.svc.LookupFile(ctx, *doc.FileKey)
	requireError(t, err, files.ErrFileNotFound)
	if items, err := f.svc.GetPublishedPlacement(ctx, "help_violence"); err != nil || len(items) != 1 || items[0].Page == nil {
		t.Fatalf("got %v, %v", items, err)
	}
	if items, err := f.svc.GetPlacement(ctx, "help_violence"); err != nil || len(items) != 2 || items[0].Document == nil {
		t.Fatalf("staff see the draft in its place, got %v, %v", items, err)
	}

	// Removed from every place, both can be deleted. Deleting a page releases
	// its documents.
	_, err = f.svc.SetPlacement(ctx, f.actor, "help_violence", []ItemRef{})
	requireNoError(t, err)
	requireNoError(t, f.svc.DeletePage(ctx, f.actor, first.ID))
	requireError(t, f.svc.DeleteDocument(ctx, f.actor, doc.ID), ErrDocumentInUse)
	requireNoError(t, f.svc.DeletePage(ctx, f.actor, second.ID))
	requireNoError(t, f.svc.DeleteDocument(ctx, f.actor, doc.ID))
	if _, kept := f.store.objects[*doc.FileKey]; kept {
		t.Fatal("the file of a deleted document must be deleted")
	}
	_, err = f.svc.SetPlacement(ctx, f.actor, "help_violence", []ItemRef{{KindDocument, doc.ID}, {KindPage, first.ID}})
	if got := fieldErrors(err); got["items[0]"] != msgDocumentNotFound || got["items[1]"] != msgPageNotFound {
		t.Fatalf("got %v", err)
	}

	size := func(p testPDF) string { return strconv.FormatInt(p.Size(), 10) }
	want := []string{
		`document_created {"language": "cs"}`,
		`document_file_uploaded {"replaced": false, "size_bytes": ` + size("Formulář") + `}`,
		`document_published {}`,
		`document_file_uploaded {"replaced": true, "size_bytes": ` + size("new") + `}`,
		`document_unpublished {}`,
		`document_deleted {"was_published": false}`,
	}
	if got := f.events("document", &doc.ID); !slices.Equal(got, want) {
		t.Fatalf("audit:\n got %s\nwant %s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOrderIsKeptAndAudited(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	page := f.page("Zkouška pořadí")
	a, b, c := f.document("A", false), f.document("B", false), f.document("C", false)
	for _, ids := range [][]int{{a.ID, b.ID}, {b.ID, a.ID}, {b.ID, a.ID}, {c.ID, b.ID}} {
		got, err := f.svc.SetPageDocuments(ctx, f.actor, page.ID, ids)
		if err != nil || got.Documents[0].ID != ids[0] || got.Documents[1].ID != ids[1] || len(got.Documents) != 2 {
			t.Fatalf("%v: got %+v, %v", ids, got, err)
		}
	}
	events := f.events("page", &page.ID)
	if len(events) != 4 || !strings.Contains(events[2], `"reordered": true`) || !strings.Contains(events[3], `"added": [`+strconv.Itoa(c.ID)+`]`) || !strings.Contains(events[3], `"removed": [`+strconv.Itoa(a.ID)+`]`) {
		t.Fatalf("got %v", events)
	}

	pageRef, documentRef := ItemRef{KindPage, page.ID}, ItemRef{KindDocument, a.ID}
	for _, refs := range [][]ItemRef{{pageRef, documentRef}, {documentRef, pageRef}, {documentRef, pageRef}} {
		items, err := f.svc.SetPlacement(ctx, f.actor, "legal", refs)
		if err != nil || len(items) != 2 || items[0].Ref() != refs[0] || items[1].Ref() != refs[1] {
			t.Fatalf("%v: got %v, %v", refs, items, err)
		}
	}
	events = f.events("placement", nil)
	want := `"ids": ["document:` + strconv.Itoa(a.ID) + `", "page:` + strconv.Itoa(page.ID) + `"]`
	if len(events) != 2 || !strings.Contains(events[1], want) || !strings.Contains(events[1], `"placement": "legal"`) {
		t.Fatalf("got %v, want %s", events, want)
	}
	_, err := f.svc.SetPlacement(ctx, f.actor, "footer", nil)
	requireError(t, err, ErrPlacementNotFound)
	_, err = f.svc.GetPublishedPlacement(ctx, "footer")
	requireError(t, err, ErrPlacementNotFound)
}

func TestPlacesOfOneRecordKeepTheOrderOfTheOthers(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	page, doc := f.publishedPage("Zkouška míst"), f.document("Místa", true)
	other := f.document("Jiný", true)
	pageRef, docRef, otherRef := ItemRef{KindPage, page.ID}, ItemRef{KindDocument, doc.ID}, ItemRef{KindDocument, other.ID}
	content := func(placement string) []ItemRef {
		t.Helper()
		items, err := f.svc.GetPlacement(ctx, placement)
		requireNoError(t, err)
		refs := []ItemRef{}
		for _, item := range items {
			refs = append(refs, item.Ref())
		}
		return refs
	}
	for _, placement := range placements {
		_, err := f.svc.SetPlacement(ctx, f.actor, placement, []ItemRef{})
		requireNoError(t, err)
	}
	_, err := f.svc.SetPlacement(ctx, f.actor, "legal", []ItemRef{docRef, otherRef})
	requireNoError(t, err)
	logged := len(f.events("placement", nil))

	// legal is unchanged and keeps its order, the new places are appended.
	got, err := f.svc.SetDocumentPlacements(ctx, f.actor, doc.ID, []string{"help_anger", "legal"})
	if err != nil || !slices.Equal(got.Placements, []string{"help_anger", "legal"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	staff, err := f.svc.SetPagePlacements(ctx, f.actor, page.ID, []string{"legal"})
	if err != nil || !slices.Equal(staff.Placements, []string{"legal"}) {
		t.Fatalf("got %+v, %v", staff, err)
	}
	if got := content("legal"); !slices.Equal(got, []ItemRef{docRef, otherRef, pageRef}) {
		t.Fatalf("got %v", got)
	}
	if got := content("help_anger"); !slices.Equal(got, []ItemRef{docRef}) {
		t.Fatalf("got %v", got)
	}
	// The same places again change and log nothing.
	_, err = f.svc.SetPagePlacements(ctx, f.actor, page.ID, []string{"legal"})
	requireNoError(t, err)
	_, err = f.svc.SetDocumentPlacements(ctx, f.actor, doc.ID, []string{})
	requireNoError(t, err)
	if got := content("legal"); !slices.Equal(got, []ItemRef{otherRef, pageRef}) || len(content("help_anger")) != 0 {
		t.Fatalf("got %v", got)
	}
	if got := len(f.events("placement", nil)) - logged; got != 4 {
		t.Fatalf("expected one event for every changed place, got %d", got)
	}

	// A full place refuses the link and nothing is saved, the other place
	// included.
	full := []ItemRef{}
	for i := range maxPlacementItems {
		full = append(full, ItemRef{KindDocument, f.document("Plno "+strconv.Itoa(i), false).ID})
	}
	_, err = f.svc.SetPlacement(ctx, f.actor, "education", full)
	requireNoError(t, err)

	requireNoError(t, f.svc.DeleteDocument(ctx, f.actor, doc.ID))
	_, err = f.svc.SetDocumentPlacements(ctx, f.actor, doc.ID, []string{"legal"})
	requireError(t, err, ErrDocumentNotFound)
	_, err = f.svc.SetPagePlacements(ctx, f.actor, doc.ID+100_000, []string{"legal"})
	requireError(t, err, ErrPageNotFound)
	_, err = f.svc.SetPagePlacements(ctx, f.actor, page.ID, []string{"help_anger", "education"})
	if fieldErrors(err)["placements[1]"] != "Must not contain more than 50 items." {
		t.Fatalf("got %v", err)
	}
	if got := content("legal"); len(content("help_anger")) != 0 || !slices.Equal(got, []ItemRef{otherRef, pageRef}) {
		t.Fatalf("the other places changed: %v", got)
	}
}

func TestPublishingADocumentNeedsAFileAndAnApprovedTitle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	doc, err := f.svc.CreateDocument(ctx, f.actor, DocumentInput{Title: "[PRACOVNÍ TEXT] Přihláška", Language: translation.Czech})
	requireNoError(t, err)
	if _, err = f.svc.PublishDocument(ctx, f.actor, doc.ID); fieldErrors(err)["file"] != msgFileRequired {
		t.Fatalf("got %v", err)
	}
	_, err = f.svc.SetDocumentFile(ctx, f.actor, doc.ID, testPDF("x"))
	requireNoError(t, err)
	if _, err = f.svc.PublishDocument(ctx, f.actor, doc.ID); fieldErrors(err)["title"] != translation.MsgWorkingText {
		t.Fatalf("got %v", err)
	}
	_, err = f.svc.UpdateDocument(ctx, f.actor, doc.ID, DocumentInput{Title: "Přihláška", Language: translation.English})
	requireNoError(t, err)
	_, err = f.svc.PublishDocument(ctx, f.actor, doc.ID)
	requireNoError(t, err)
	if _, err = f.svc.UpdateDocument(ctx, f.actor, doc.ID, DocumentInput{Title: "[WORKING DRAFT]", Language: translation.English}); fieldErrors(err)["title"] != translation.MsgWorkingText {
		t.Fatalf("got %v", err)
	}
}

func TestAuditFailureRollsEverythingBack(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	page, doc := f.publishedPage("Zkouška auditu"), f.document("Audit", true)
	key := *doc.FileKey
	f.svc.auditSvc = failingAudit{}

	for name, run := range map[string]func() error{
		"create page": func() error { return second(f.svc.CreatePage(ctx, f.actor, PageInput{Title: "Nevznikne nikdy"})) },
		"update page": func() error {
			return second(f.svc.UpdatePage(ctx, f.actor, page.ID, PageInput{Title: "Jiné", Lead: "x", ContentHTML: "<p>x</p>"}))
		},
		"unpublish page":       func() error { return second(f.svc.UnpublishPage(ctx, f.actor, page.ID)) },
		"delete page":          func() error { return f.svc.DeletePage(ctx, f.actor, page.ID) },
		"page documents":       func() error { return second(f.svc.SetPageDocuments(ctx, f.actor, page.ID, []int{doc.ID})) },
		"placement":            func() error { return second(f.svc.SetPlacement(ctx, f.actor, "legal", []ItemRef{{KindPage, page.ID}})) },
		"placements of a page": func() error { return second(f.svc.SetPagePlacements(ctx, f.actor, page.ID, []string{"legal"})) },
		"placements of a document": func() error {
			return second(f.svc.SetDocumentPlacements(ctx, f.actor, doc.ID, []string{"help_anger"}))
		},
		"update document": func() error {
			return second(f.svc.UpdateDocument(ctx, f.actor, doc.ID, DocumentInput{Title: "Jiné", Language: "en"}))
		},
		"replace file":       func() error { return second(f.svc.SetDocumentFile(ctx, f.actor, doc.ID, testPDF("other"))) },
		"unpublish document": func() error { return second(f.svc.UnpublishDocument(ctx, f.actor, doc.ID)) },
		"delete document":    func() error { return f.svc.DeleteDocument(ctx, f.actor, doc.ID) },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "audit down") {
			t.Errorf("%s: expected the audit failure, got %v", name, err)
		}
	}

	after, err := f.svc.GetPage(ctx, page.ID)
	if err != nil || after.Title != page.Title || after.Status() != StatusPublished || len(after.Documents) != 0 || len(after.Placements) != 0 {
		t.Errorf("the page changed: %+v, %v", after, err)
	}
	afterDoc, err := f.svc.GetDocument(ctx, doc.ID)
	if err != nil || afterDoc.Title != doc.Title || *afterDoc.FileKey != key || afterDoc.Status() != StatusPublished {
		t.Errorf("the document changed: %+v, %v", afterDoc, err)
	}
	if _, kept := f.store.objects[key]; !kept || len(f.store.objects) != 1 {
		t.Errorf("only the original object may remain, got %d", len(f.store.objects))
	}
	var created int
	if err := f.tx.QueryRow(`SELECT count(*) FROM pages WHERE slug = 'nevznikne-nikdy'`).Scan(&created); err != nil || created != 0 {
		t.Errorf("the page was created: %d, %v", created, err)
	}
}

func TestUploadWithoutStorage(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	doc, err := f.svc.CreateDocument(ctx, f.actor, DocumentInput{Title: "x", Language: translation.Czech})
	requireNoError(t, err)
	f.store.fail = true
	_, err = f.svc.SetDocumentFile(ctx, f.actor, doc.ID, testPDF("x"))
	requireError(t, err, ErrStorageUnavailable)
	f.svc.files = nil
	requireError(t, f.svc.CheckUpload(ctx, doc.ID), ErrStorageUnavailable)
}

package aboutpage

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	listTranslationsSQL  = `SELECT language, text_html, stats_labels, photo_alt, source_hash, published_at, created_at, updated_at FROM about_page_translations WHERE about_page_id = \$1$`
	getTranslationSQL    = `FROM about_page_translations WHERE about_page_id = \$1 AND language = \$2`
	upsertTranslationSQL = `INSERT INTO about_page_translations .* ON CONFLICT \(about_page_id, language\) DO UPDATE`
	publishSQL           = `UPDATE about_page_translations SET published_at = CASE WHEN \$3::boolean THEN NOW\(\) END, updated_at = NOW\(\)`
	deleteSQL            = `DELETE FROM about_page_translations WHERE about_page_id = \$1 AND language = \$2`
	translationsPath     = "/v1/admin/about-page/translations/"
)

func (f *fakeService) translate(call string, actorID int, lang translation.Language) (*AboutPage, error) {
	if actorID != testActorID {
		return nil, errors.New("wrong actor")
	}
	f.calls = append(f.calls, call+" "+string(lang))
	return f.page, f.err
}
func (f *fakeService) UpdateTranslation(_ context.Context, actorID int, lang translation.Language, in TranslationInput) (*AboutPage, error) {
	f.input = &in
	return f.translate("update", actorID, lang)
}
func (f *fakeService) PublishTranslation(_ context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
	return f.translate("publish", actorID, lang)
}
func (f *fakeService) UnpublishTranslation(_ context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
	return f.translate("unpublish", actorID, lang)
}
func (f *fakeService) DeleteTranslation(_ context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
	return f.translate("delete", actorID, lang)
}

func translationRows(trs ...*Translation) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"language", "text_html", "stats_labels", "photo_alt", "source_hash", "published_at", "created_at", "updated_at"})
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tr := range trs {
		var publishedAt any
		if tr.PublishedAt != nil {
			publishedAt = *tr.PublishedAt
		}
		labels := `[{"source_label":"lidí","label":"people"}]`
		if len(tr.StatsLabels) == 0 {
			labels = `[]`
		}
		rows.AddRow("en", tr.TextHTML, []byte(labels), tr.PhotoAlt, tr.SourceHash, publishedAt, ts, ts)
	}
	return rows
}

func expectTranslations(mock sqlmock.Sqlmock, trs ...*Translation) {
	mock.ExpectQuery(listTranslationsSQL).WithArgs(ID).WillReturnRows(translationRows(trs...))
}

// translated is a complete translation of basePage and defaultRow.
func translated(published bool) *Translation {
	tr := &Translation{
		Language:    translation.English,
		TextHTML:    "<p>English</p>",
		StatsLabels: []StatLabel{{SourceLabel: "lidí", Label: "people"}},
		PhotoAlt:    "Room",
		SourceHash:  sourceHash(basePage()),
	}
	if published {
		tr.PublishedAt = ptr(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	}
	return tr
}

func fullInput() TranslationInput {
	return TranslationInput{
		TextHTML:    ptr("<p>English</p>"),
		StatsLabels: &[]StatLabel{{SourceLabel: "lidí", Label: "people"}},
		PhotoAlt:    ptr("Room"),
	}
}

func TestSourceHashIgnoresWhatIsNotTranslated(t *testing.T) {
	page := basePage()
	page.Stats = []Stat{{Value: "1", Label: "a"}, {Value: "2", Label: "b"}}
	want := sourceHash(page)

	same := *page
	same.Stats = []Stat{{Value: "30", Label: "b"}, {Value: "4", Label: "a"}}
	same.StatsYear, same.PhotoKey, same.UpdatedAt = ptr(2024), ptr(testPhotoKey), time.Now()
	if sourceHash(&same) != want {
		t.Error("order, values, year and photo must not make a translation outdated")
	}
	if page.Stats[0].Label != "a" {
		t.Error("hashing must not reorder the figures")
	}

	for name, change := range map[string]func(p *AboutPage){
		"text":  func(p *AboutPage) { p.TextHTML = "<p>Jiný</p>" },
		"alt":   func(p *AboutPage) { p.PhotoAlt = "Jiný" },
		"label": func(p *AboutPage) { p.Stats = []Stat{{Value: "1", Label: "a"}, {Value: "2", Label: "c"}} },
	} {
		changed := *page
		change(&changed)
		if sourceHash(&changed) == want {
			t.Errorf("a changed %s must change the hash", name)
		}
	}
}

func TestLocalizeNeverShowsCzech(t *testing.T) {
	page := basePage()
	page.PhotoKey, page.PhotoAlt = ptr(testPhotoKey), "Místnost"
	page.Stats = []Stat{{Value: "2\u00a0859", Label: "konzultací"}, {Value: "7", Label: "bez překladu"}, {Value: "4,5", Label: "let"}}
	tr := translated(true)
	tr.StatsLabels = []StatLabel{{SourceLabel: "let", Label: "years"}, {SourceLabel: "Konzultací ", Label: "consultations"}, {SourceLabel: "zrušené", Label: "gone"}}

	got := localize(page, tr)
	if want := []Stat{{Value: "2,859", Label: "consultations"}, {Value: "4.5", Label: "years"}}; !slices.Equal(got.Stats, want) {
		t.Errorf("got %v, want %v in the Czech order", got.Stats, want)
	}
	if got.TextHTML != "<p>English</p>" || got.PhotoAlt != "Room" || got.PhotoKey == nil {
		t.Errorf("unexpected %+v", got)
	}

	tr.PhotoAlt = ""
	if got := localize(page, tr); got.PhotoKey != nil || got.PhotoAlt != "" {
		t.Error("a photo without a translated alt text must be left out")
	}
	if page.PhotoKey == nil || page.Stats[0].Value != "2\u00a0859" {
		t.Error("the Czech page must not be modified")
	}
}

func TestApplyTranslationDraftMayBeIncomplete(t *testing.T) {
	next, err := applyTranslation(basePage(), &Translation{Language: translation.English, StatsLabels: []StatLabel{}}, TranslationInput{
		TextHTML: ptr("<p></p>"), StatsLabels: &[]StatLabel{{SourceLabel: "lidí", Label: "  "}}, PhotoAlt: ptr(" "),
	})
	if err != nil || next.TextHTML != "" || len(next.StatsLabels) != 0 || next.PhotoAlt != "" || next.SourceHash != sourceHash(basePage()) {
		t.Fatalf("got %+v, %v", next, err)
	}
	// The working text marker is what drafts are for.
	in := fullInput()
	in.TextHTML = ptr("<p>[WORKING DRAFT] Text</p>")
	if _, err := applyTranslation(basePage(), translated(false), in); err != nil {
		t.Fatalf("a draft may contain the marker: %v", err)
	}
}

func TestApplyTranslationNormalizes(t *testing.T) {
	page := basePage()
	page.Stats = []Stat{{Value: "1", Label: "z"}, {Value: "2", Label: "a"}}
	next, err := applyTranslation(page, translated(false), TranslationInput{
		TextHTML:    ptr(`<h2>Title</h2><p style="x">Text</p>`),
		StatsLabels: &[]StatLabel{{SourceLabel: "Z", Label: " last "}, {SourceLabel: "a", Label: "first"}},
		PhotoAlt:    ptr(" Room "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(next.TextHTML, "h2") || strings.Contains(next.TextHTML, "style") || next.PhotoAlt != "Room" {
		t.Errorf("unexpected %+v", next)
	}
	if want := []StatLabel{{SourceLabel: "a", Label: "first"}, {SourceLabel: "z", Label: "last"}}; !slices.Equal(next.StatsLabels, want) {
		t.Errorf("got %v, want %v", next.StatsLabels, want)
	}
}

func TestApplyTranslationErrors(t *testing.T) {
	page := basePage()
	page.Stats = []Stat{{Value: "1", Label: "a"}, {Value: "2", Label: "b"}}
	long := strings.Repeat("x", maxPhotoAltLength+1)

	_, err := applyTranslation(page, translated(false), TranslationInput{})
	got := fieldErrors(t, err)
	for _, field := range []string{"text_html", "stats_labels", "photo_alt"} {
		if got[field] != fieldRequiredMessage {
			t.Errorf("%s: got %q", field, got[field])
		}
	}

	_, err = applyTranslation(page, translated(false), TranslationInput{
		TextHTML: ptr("<p>" + strings.Repeat("x", maxVisibleTextChars+1) + "</p>"),
		StatsLabels: &[]StatLabel{
			{SourceLabel: "neznámý", Label: "unknown"},
			{SourceLabel: "a", Label: long},
			{SourceLabel: "b", Label: "UNKNOWN"},
		},
		PhotoAlt: &long,
	})
	want := map[string]string{
		"text_html":                    "Must not exceed 6000 characters.",
		"stats_labels[0].source_label": unknownSourceLabelMessage,
		"stats_labels[1].label":        "Must not exceed 120 characters.",
		"stats_labels[2].label":        duplicateItemMessage,
		"photo_alt":                    "Must not exceed 300 characters.",
	}
	got = fieldErrors(t, err)
	if len(got) != len(want) {
		t.Errorf("unexpected errors %v", got)
	}
	for field, message := range want {
		if got[field] != message {
			t.Errorf("%s: got %q, want %q", field, got[field], message)
		}
	}

	in := fullInput()
	in.StatsLabels = &[]StatLabel{{SourceLabel: "a", Label: "x"}, {SourceLabel: "A", Label: "y"}}
	if _, err := applyTranslation(page, translated(false), in); fieldErrors(t, err)["stats_labels[1].source_label"] != duplicateItemMessage {
		t.Errorf("got %v", err)
	}
	many := make([]StatLabel, maxStats+1)
	in.StatsLabels = &many
	if _, err := applyTranslation(page, translated(false), in); fieldErrors(t, err)["stats_labels"] == "" {
		t.Errorf("got %v", err)
	}
}

func TestSavingAPublishedTranslationKeepsItPublishable(t *testing.T) {
	page := basePage()
	page.Stats = []Stat{{Value: "1", Label: "a"}, {Value: "2", Label: "b"}}
	_, err := applyTranslation(page, translated(true), TranslationInput{
		TextHTML: ptr("<p>[WORKING <strong>DRAFT</strong>] Text</p>"),
		// The index is that of the request, although the blank label is dropped.
		StatsLabels: &[]StatLabel{{SourceLabel: "a", Label: ""}, {SourceLabel: "b", Label: "[working draft] b"}},
		PhotoAlt:    ptr("Room [WORKING DRAFT]"),
	})
	got := fieldErrors(t, err)
	for _, field := range []string{"text_html", "stats_labels[1].label", "photo_alt"} {
		if got[field] != translation.MsgWorkingText {
			t.Errorf("%s: got %q", field, got[field])
		}
	}

	in := fullInput()
	in.TextHTML, in.StatsLabels = ptr(""), &[]StatLabel{}
	if _, err := applyTranslation(page, translated(true), in); fieldErrors(t, err)["text_html"] != textRequiredMessage {
		t.Errorf("got %v", err)
	}
}

func TestUpdateTranslationCreatesADraftAndLogsNames(t *testing.T) {
	svc, mock := newMockService(t)
	m := &auditMatch{action: "translation_updated", entity: "translation", entityID: nil}
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows())
	mock.ExpectExec(upsertTranslationSQL).
		WithArgs(ID, "en", "<p>English</p>", `[{"source_label":"lidí","label":"people"}]`, "Room", sourceHash(basePage())).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, m)
	expectTranslations(mock, translated(false))
	mock.ExpectCommit()

	p, err := svc.UpdateTranslation(context.Background(), testActorID, translation.English, fullInput())
	if err != nil || p.Translations[translation.English] == nil {
		t.Fatalf("got %+v, %v", p, err)
	}
	fields, _ := m.metadata["changed_fields"].([]any)
	if m.metadata["language"] != "en" || len(m.metadata) != 2 || len(fields) != 4 || fields[0] != "text_html" || fields[3] != "source_hash" {
		t.Fatalf("unexpected metadata %v", m.metadata)
	}
}

func TestUpdateTranslationWithoutChangesWritesNothing(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows(translated(true)))
	expectTranslations(mock, translated(true))
	mock.ExpectCommit()
	if _, err := svc.UpdateTranslation(context.Background(), testActorID, translation.English, fullInput()); err != nil {
		t.Fatal(err)
	}
}

// The editor checked an outdated translation and it still fits.
func TestUpdateTranslationConfirmsTheCurrentCzechText(t *testing.T) {
	svc, mock := newMockService(t)
	old := translated(true)
	old.SourceHash = "old"
	m := &auditMatch{action: "translation_updated", entity: "translation", entityID: nil}
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows(old))
	mock.ExpectExec(upsertTranslationSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, m)
	expectTranslations(mock, translated(true))
	mock.ExpectCommit()
	if _, err := svc.UpdateTranslation(context.Background(), testActorID, translation.English, fullInput()); err != nil {
		t.Fatal(err)
	}
	if fields, _ := m.metadata["changed_fields"].([]any); len(fields) != 1 || fields[0] != "source_hash" {
		t.Fatalf("unexpected metadata %v", m.metadata)
	}
}

func TestTranslationTransitions(t *testing.T) {
	marked := translated(false)
	marked.TextHTML = "<p>[WORKING DRAFT] English</p>"
	empty := translated(false)
	empty.TextHTML = ""

	publish := (*Service).PublishTranslation
	unpublish := (*Service).UnpublishTranslation
	remove := (*Service).DeleteTranslation
	cases := map[string]struct {
		call   func(*Service, context.Context, int, translation.Language) (*AboutPage, error)
		stored *Translation
		exec   string
		action string
		err    error
		field  string
	}{
		"publish":              {call: publish, stored: translated(false), exec: publishSQL, action: "translation_published"},
		"publish missing":      {call: publish, err: translation.ErrNotFound},
		"publish published":    {call: publish, stored: translated(true), err: translation.ErrAlreadyPublished},
		"publish working text": {call: publish, stored: marked, field: translation.MsgWorkingText},
		"publish without text": {call: publish, stored: empty, field: textRequiredMessage},
		"unpublish":            {call: unpublish, stored: translated(true), exec: publishSQL, action: "translation_unpublished"},
		"unpublish missing":    {call: unpublish, err: translation.ErrNotFound},
		"unpublish draft":      {call: unpublish, stored: translated(false), err: translation.ErrNotPublished},
		"delete draft":         {call: remove, stored: translated(false), exec: deleteSQL, action: "translation_deleted"},
		"delete published":     {call: remove, stored: translated(true), exec: deleteSQL, action: "translation_deleted"},
		"delete missing":       {call: remove, err: translation.ErrNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			m := &auditMatch{action: tc.action, entity: "translation", entityID: nil}
			mock.ExpectBegin()
			mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
			rows := translationRows()
			if tc.stored != nil {
				rows = translationRows(tc.stored)
			}
			mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(rows)
			if tc.exec == "" {
				mock.ExpectRollback()
			} else {
				mock.ExpectExec(tc.exec).WillReturnResult(sqlmock.NewResult(0, 1))
				expectAudit(mock, m)
				expectTranslations(mock)
				mock.ExpectCommit()
			}

			_, err := tc.call(svc, context.Background(), testActorID, translation.English)
			switch {
			case tc.field != "":
				if got := fieldErrors(t, err)["text_html"]; got != tc.field {
					t.Fatalf("got %q, want %q", got, tc.field)
				}
			case !errors.Is(err, tc.err):
				t.Fatalf("got %v, want %v", err, tc.err)
			case tc.err == nil && (m.metadata["language"] != "en" || len(m.metadata) != 1):
				t.Fatalf("unexpected metadata %v", m.metadata)
			}
		})
	}
}

func TestTranslationAuditFailureRollsBack(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(translationRows(translated(false)))
	mock.ExpectExec(publishSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(auditInsert).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()
	if _, err := svc.PublishTranslation(context.Background(), testActorID, translation.English); err == nil {
		t.Fatal("expected the audit failure to fail the publication")
	}
}

func TestGetPublicNeedsAPublishedTranslation(t *testing.T) {
	for name, tc := range map[string]struct {
		rows *sqlmock.Rows
		err  error
	}{
		"missing":   {translationRows(), translation.ErrNotAvailable},
		"draft":     {translationRows(translated(false)), translation.ErrNotAvailable},
		"published": {translationRows(translated(true)), nil},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mock := newMockService(t)
			mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
			mock.ExpectQuery(getTranslationSQL).WithArgs(ID, "en").WillReturnRows(tc.rows)
			p, err := svc.GetPublic(context.Background(), translation.English)
			if !errors.Is(err, tc.err) || (tc.err != nil) != (p == nil) {
				t.Fatalf("got %+v, %v", p, err)
			}
			if p != nil && p.TextHTML != "<p>English</p>" {
				t.Fatalf("unexpected %+v", p)
			}
		})
	}
}

func TestGetPublicHandlerReadsTheLanguage(t *testing.T) {
	for query, want := range map[string]translation.Language{"": "cs", "?lang=cs": "cs", "?lang=en": "en"} {
		svc := &fakeService{page: samplePage()}
		if res := newRouter(svc, nil)(http.MethodGet, "/v1/about-page"+query, nil, ""); res.status != http.StatusOK || svc.lang != want {
			t.Errorf("%q: got %d, language %q", query, res.status, svc.lang)
		}
	}
	svc := &fakeService{page: samplePage()}
	res := newRouter(svc, nil)(http.MethodGet, "/v1/about-page?lang=de", nil, "")
	if res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != `{"message":"Unsupported language."}` || svc.lang != "" {
		t.Errorf("got %d %s", res.status, res.body)
	}
	res = newRouter(&fakeService{err: translation.ErrNotAvailable}, nil)(http.MethodGet, "/v1/about-page?lang=en", nil, "")
	if res.status != http.StatusNotFound || strings.TrimSpace(res.body) != `{"message":"Translation not available."}` {
		t.Errorf("got %d %s", res.status, res.body)
	}
}

func TestAdminTranslationShape(t *testing.T) {
	get := func(page *AboutPage) map[string]any {
		do := newRouter(&fakeService{page: page}, &staff.Staff{ID: testActorID})
		data := decodeData(t, do(http.MethodGet, "/v1/admin/about-page", nil, "").body)
		return data["translations"].(map[string]any)["en"].(map[string]any)
	}
	const shape = "created_at,is_outdated,photo_alt,published_at,stats_labels,status,text_html,updated_at"

	en := get(samplePage())
	if keys(en) != shape || en["status"] != "missing" || en["is_outdated"] != false || en["text_html"] != "" ||
		en["published_at"] != nil || en["updated_at"] != nil || len(en["stats_labels"].([]any)) != 0 {
		t.Errorf("unexpected missing translation %v", en)
	}

	page := basePage()
	page.Translations = map[translation.Language]*Translation{translation.English: translated(false)}
	if en := get(page); keys(en) != shape || en["status"] != "draft" || en["is_outdated"] != false || en["published_at"] != nil {
		t.Errorf("unexpected draft %v", en)
	}
	page.TextHTML = "<p>Změněný</p>"
	page.Translations[translation.English] = translated(true)
	en = get(page)
	if en["status"] != "published" || en["is_outdated"] != true || en["published_at"] != "2026-02-01T00:00:00Z" {
		t.Errorf("unexpected outdated translation %v", en)
	}
	if label := en["stats_labels"].([]any)[0].(map[string]any); label["source_label"] != "lidí" || label["label"] != "people" {
		t.Errorf("unexpected label %v", label)
	}
}

func TestTranslationHandlers(t *testing.T) {
	svc := &fakeService{page: samplePage()}
	do := newRouter(svc, &staff.Staff{ID: testActorID})
	body := `{"text_html":"<p>x</p>","stats_labels":[{"source_label":"a","label":"b"}],"photo_alt":""}`
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPut, "en", body},
		{http.MethodPost, "en/publish", ""},
		{http.MethodPost, "en/unpublish", ""},
		{http.MethodDelete, "en", ""},
	} {
		if res := do(req.method, translationsPath+req.path, strings.NewReader(req.body), ""); res.status != http.StatusOK {
			t.Errorf("%s %s: got %d %s", req.method, req.path, res.status, res.body)
		}
	}
	if want := []string{"update en", "publish en", "unpublish en", "delete en"}; !slices.Equal(svc.calls, want) {
		t.Errorf("got calls %v", svc.calls)
	}
	if in := svc.input; *in.TextHTML != "<p>x</p>" || (*in.StatsLabels)[0] != (StatLabel{SourceLabel: "a", Label: "b"}) || *in.PhotoAlt != "" {
		t.Errorf("unexpected input %+v", in)
	}

	// Missing and null fields reach the validation as nil.
	if do(http.MethodPut, translationsPath+"en", strings.NewReader(`{"stats_labels":null}`), ""); *svc.input != (TranslationInput{}) {
		t.Errorf("unexpected input %+v", svc.input)
	}

	svc.calls = nil
	for _, body := range []string{"", "null", "[]", `{"text_html":1}`, `{} {}`, strings.Repeat(" ", maxRequestBodyBytes) + "{}"} {
		if res := do(http.MethodPut, translationsPath+"en", strings.NewReader(body), ""); res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != `{"message":"Invalid request body."}` {
			t.Errorf("%.20q: got %d %s", body, res.status, res.body)
		}
	}
	for _, lang := range []string{"cs", "de"} {
		if res := do(http.MethodPut, translationsPath+lang, strings.NewReader(body), ""); res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != `{"message":"Unsupported language."}` {
			t.Errorf("%s: got %d %s", lang, res.status, res.body)
		}
	}
	if len(svc.calls) != 0 {
		t.Errorf("the service must not be called, got %v", svc.calls)
	}

	for err, want := range map[error]response{
		translation.ErrNotFound:         {status: http.StatusNotFound, body: `{"message":"Translation not found."}`},
		translation.ErrAlreadyPublished: {status: http.StatusConflict, body: `{"message":"Translation is already published."}`},
		translation.ErrNotPublished:     {status: http.StatusConflict, body: `{"message":"Translation is not published."}`},
	} {
		res := newRouter(&fakeService{err: err}, &staff.Staff{ID: testActorID})(http.MethodPost, translationsPath+"en/publish", nil, "")
		if res.status != want.status || strings.TrimSpace(res.body) != want.body {
			t.Errorf("%v: got %d %s", err, res.status, res.body)
		}
	}
	if res := newRouter(svc, nil)(http.MethodDelete, translationsPath+"en", nil, ""); res.status != http.StatusUnauthorized {
		t.Errorf("without staff: got %d", res.status)
	}
}

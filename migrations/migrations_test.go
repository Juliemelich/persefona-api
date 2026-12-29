// Package migrations holds static checks for the golang-migrate SQL files.
// The tests only read the files; they never connect to a database.
package migrations

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var fileName = regexp.MustCompile(`^(\d{6})_([a-z0-9_]+)\.(up|down)\.sql$`)

func readMigration(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return normalize(string(b))
}

// normalize lowercases SQL, drops comments and collapses whitespace.
func normalize(sql string) string {
	var lines []string
	for _, line := range strings.Split(sql, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		lines = append(lines, line)
	}
	return strings.Join(strings.Fields(strings.ToLower(strings.Join(lines, " "))), " ")
}

func TestMigrationsAreSequentialUpDownPairs(t *testing.T) {
	files, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]map[string]bool{}
	for _, f := range files {
		m := fileName.FindStringSubmatch(f)
		if m == nil {
			t.Fatalf("unexpected migration file name %q", f)
		}
		if versions[m[1]] == nil {
			versions[m[1]] = map[string]bool{}
		}
		versions[m[1]][m[3]] = true
	}
	keys := make([]string, 0, len(versions))
	for v := range versions {
		keys = append(keys, v)
	}
	sort.Strings(keys)
	for i, v := range keys {
		if want := fmt.Sprintf("%06d", i+1); v != want {
			t.Fatalf("expected version %s, got %s", want, v)
		}
		if !versions[v]["up"] || !versions[v]["down"] {
			t.Fatalf("version %s must have both up and down files", v)
		}
	}
	if len(keys) != 15 {
		t.Fatalf("expected 15 migrations, got %d", len(keys))
	}
}

func TestEmbeddedFSHoldsExactlyTheSQLFilesOnDisk(t *testing.T) {
	onDisk, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := fs.Glob(FS, "*")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(embedded, onDisk) {
		t.Fatalf("embedded files %v differ from SQL files on disk %v", embedded, onDisk)
	}
	for _, name := range onDisk {
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fs.ReadFile(FS, name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("embedded %s differs from the file on disk", name)
		}
	}
}

func TestAuditLogsMigrationIsSeparateAndMatchesModel(t *testing.T) {
	up := readMigration(t, "000002_create_audit_logs_table.up.sql")
	for _, want := range []string{
		"create table audit_logs (",
		"id bigint generated always as identity primary key",
		"actor_type text not null",
		"actor_id int,",
		"subject_type text not null",
		"subject_id int,",
		"action text not null",
		"entity text not null",
		"entity_id int,",
		"metadata jsonb not null default '{}'",
		"created_at timestamp with time zone not null default now()",
		"create index idx_audit_logs_actor_id on audit_logs (actor_id)",
		"create index idx_audit_logs_subject on audit_logs (subject_type, subject_id)",
		"create index idx_audit_logs_entity on audit_logs (entity, entity_id)",
		"create index idx_audit_logs_action on audit_logs (action)",
		"create index idx_audit_logs_created_at on audit_logs (created_at desc)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("audit up migration is missing %q", want)
		}
	}
	for _, forbidden := range []string{"references", "articles"} {
		if strings.Contains(up, forbidden) {
			t.Errorf("audit up migration must not contain %q", forbidden)
		}
	}
	if down := readMigration(t, "000002_create_audit_logs_table.down.sql"); down != "drop table if exists audit_logs;" {
		t.Errorf("unexpected audit down migration %q", down)
	}
}

func TestArticlesMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000003_create_articles_tables.up.sql")
	for _, want := range []string{
		"create table articles (",
		"id int generated always as identity primary key",
		"author_id int not null references staff (id) on delete restrict",
		"published_at timestamp with time zone,",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
		"deleted_at timestamp with time zone",
		"create index idx_articles_published_at_id on articles (published_at desc, id desc)",
		"create index idx_articles_deleted_at on articles (deleted_at) where deleted_at is null",
		"create table article_translations (",
		"article_id int not null references articles (id) on delete cascade",
		"language text not null check (language in ('cs', 'en'))",
		"title text not null",
		"perex text not null",
		"slug text not null",
		"content_html text not null",
		"reading_minutes int not null check (reading_minutes > 0)",
		"is_machine_translated boolean not null default false",
		"cover_image_alt text,",
		"constraint uq_article_translations_article_language unique (article_id, language)",
		"create unique index uq_article_translations_slug on article_translations (slug)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("articles up migration is missing %q", want)
		}
	}
	for _, forbidden := range []string{"cover_image_id", "images", "is_featured", "audit_logs", "(language, slug)"} {
		if strings.Contains(up, forbidden) {
			t.Errorf("articles up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000003_create_articles_tables.down.sql")
	if want := "drop table if exists article_translations; drop table if exists articles;"; down != want {
		t.Errorf("unexpected articles down migration %q", down)
	}
}

func TestArticleCoverImageKeyMigrationAddsNullableTextColumnAndRollsBack(t *testing.T) {
	up := readMigration(t, "000004_add_articles_cover_image_key.up.sql")
	if want := "alter table articles add column cover_image_key text;"; up != want {
		t.Errorf("unexpected cover image key up migration %q", up)
	}
	for _, forbidden := range []string{"not null", "default", "create table", "article_translations"} {
		if strings.Contains(up, forbidden) {
			t.Errorf("cover image key up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000004_add_articles_cover_image_key.down.sql")
	if want := "alter table articles drop column if exists cover_image_key;"; down != want {
		t.Errorf("unexpected cover image key down migration %q", down)
	}
}

func TestStaffSessionVersionMigrationAddsOneBigintColumnAndRollsBack(t *testing.T) {
	up := readMigration(t, "000005_add_staff_session_version.up.sql")
	if want := "alter table staff add column session_version bigint not null default 0;"; up != want {
		t.Errorf("unexpected session version up migration %q", up)
	}

	down := readMigration(t, "000005_add_staff_session_version.down.sql")
	if want := "alter table staff drop column if exists session_version;"; down != want {
		t.Errorf("unexpected session version down migration %q", down)
	}
}

func TestCoursesMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000006_create_courses_table.up.sql")
	for _, want := range []string{
		"create table courses (",
		"id int generated always as identity primary key",
		"author_id int not null references staff (id) on delete restrict",
		"slug text not null check (slug <> '')",
		"field text not null",
		"title text not null",
		"lead text not null",
		"hours text not null",
		"meta text[] not null default '{}'",
		"detail_lead text not null",
		"for_whom text[] not null default '{}'",
		"outcome text[] not null default '{}'",
		"program jsonb not null default '[]' check (jsonb_typeof(program) = 'array')",
		"lektor text not null",
		"position int not null default 0 check (position >= 0)",
		"published_at timestamp with time zone,",
		"first_published_at timestamp with time zone,",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
		"deleted_at timestamp with time zone",
		"constraint ck_courses_published_has_first_published check (published_at is null or first_published_at is not null)",
		"create unique index uq_courses_slug on courses (slug)",
		"create index idx_courses_public_order on courses (position asc, id asc) where published_at is not null and deleted_at is null",
		"create index idx_courses_author_id on courses (author_id)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("courses up migration is missing %q", want)
		}
	}
	for _, forbidden := range []string{
		"trigger", "function", "numeric", "decimal", "hours int",
		"attachment", "feedback", "translation", "language", "images",
		"audit_logs", "alter table", "drop ",
	} {
		if strings.Contains(up, forbidden) {
			t.Errorf("courses up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000006_create_courses_table.down.sql")
	if want := "drop table if exists courses;"; down != want {
		t.Errorf("unexpected courses down migration %q", down)
	}
}

func TestAboutPageMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000007_create_about_page.up.sql")
	for _, want := range []string{
		"create table about_page (",
		"id int primary key default 1 check (id = 1)",
		"text_html text not null default ''",
		"stats_year int check (stats_year between 1990 and 2100)",
		"stats jsonb not null default '[]' check (jsonb_typeof(stats) = 'array')",
		"photo_key text,",
		"photo_alt text not null default ''",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
		"constraint ck_about_page_photo_alt check (photo_key is null or btrim(photo_alt) <> '')",
		"constraint ck_about_page_stats_year check (jsonb_array_length(stats) = 0 or stats_year is not null)",
		"insert into about_page (id, text_html, stats_year, stats) values ( 1,",
		"<p>jsme zapsaný spolek.</p>', 2020,",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("about page up migration is missing %q", want)
		}
	}
	// The verified text only: the unconfirmed registration sentence, the
	// fixed annual-report sentence of the website and sample data stay out.
	for _, forbidden := range []string{
		"author_id", "deleted_at", "trigger", "function", "images",
		"registrovaná", "akreditace", "výročních zpráv", "/vyrocni-zpravy", "href", "todo", "predbezne",
		"alter table", "drop ",
	} {
		if strings.Contains(up, forbidden) {
			t.Errorf("about page up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000007_create_about_page.down.sql")
	if want := "drop table if exists about_page;"; down != want {
		t.Errorf("unexpected about page down migration %q", down)
	}
}

func TestAnnualReportsMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000008_create_annual_reports.up.sql")
	for _, want := range []string{
		"create table annual_reports (",
		"id int generated always as identity primary key",
		"author_id int not null references staff (id) on delete restrict",
		"year int not null check (year between 1990 and 2100)",
		"file_key text,",
		"file_size_bytes bigint check (file_size_bytes > 0)",
		"file_sha256 text,",
		"published_at timestamp with time zone,",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
		"deleted_at timestamp with time zone,",
		"constraint ck_annual_reports_file check ((file_key is null) = (file_size_bytes is null))",
		"constraint ck_annual_reports_published_has_file check (published_at is null or file_key is not null)",
		"create unique index uq_annual_reports_year on annual_reports (year) where deleted_at is null",
		"create index idx_annual_reports_public on annual_reports (year desc) where published_at is not null and deleted_at is null",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("annual reports up migration is missing %q", want)
		}
	}
	// No stored title or original file name, and no sample data.
	for _, forbidden := range []string{"title", "file_name", "filename", "insert into", "alter table", "drop "} {
		if strings.Contains(up, forbidden) {
			t.Errorf("annual reports up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000008_create_annual_reports.down.sql")
	if want := "drop table if exists annual_reports;"; down != want {
		t.Errorf("unexpected annual reports down migration %q", down)
	}
}

func TestSupportTablesMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000009_create_support_tables.up.sql")
	for _, want := range []string{
		"create table funders (",
		"name text not null check (btrim(name) <> '')",
		"logo_key text,",
		"logo_alt text,",
		"create unique index uq_funders_name on funders (lower(name)) where deleted_at is null",
		"create table projects (",
		"author_id int not null references staff (id) on delete restrict",
		"funder_id int references funders (id) on delete restrict",
		"title text not null check (btrim(title) <> '')",
		"perex text not null default ''",
		"starts_on date not null",
		"ends_on date,",
		"constraint ck_projects_period check (ends_on is null or ends_on >= starts_on)",
		"create index idx_projects_funder_id on projects (funder_id)",
		"create table support_years (",
		"year int not null check (year between 1990 and 2100)",
		"intro text not null default ''",
		"published_at timestamp with time zone,",
		"create unique index uq_support_years_year on support_years (year) where deleted_at is null",
		"create table support_year_projects (",
		"support_year_id int not null references support_years (id) on delete cascade",
		"project_id int not null references projects (id) on delete cascade",
		"position int not null check (position >= 0)",
		"primary key (support_year_id, project_id)",
		"constraint uq_support_year_projects_position unique (support_year_id, position) deferrable initially deferred",
		"create index idx_support_year_projects_project_id on support_year_projects (project_id)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("support tables up migration is missing %q", want)
		}
	}
	// Phase 1 has no project detail: no slug, cover or content, and no data.
	for _, forbidden := range []string{"slug", "cover", "content_html", "insert into", "alter table", "drop "} {
		if strings.Contains(up, forbidden) {
			t.Errorf("support tables up migration must not contain %q", forbidden)
		}
	}
	if n := strings.Count(up, "created_at timestamp with time zone not null default now()"); n != 3 {
		t.Errorf("expected created_at on 3 tables, got %d", n)
	}
	if n := strings.Count(up, "deleted_at timestamp with time zone"); n != 3 {
		t.Errorf("expected deleted_at on 3 tables, got %d", n)
	}

	down := readMigration(t, "000009_create_support_tables.down.sql")
	want := "drop table if exists support_year_projects; drop table if exists support_years; drop table if exists projects; drop table if exists funders;"
	if down != want {
		t.Errorf("unexpected support tables down migration %q", down)
	}
}

func TestAboutPageTranslationsMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000010_create_about_page_translations.up.sql")
	for _, want := range []string{
		"create table about_page_translations (",
		"about_page_id int not null references about_page (id) on delete cascade",
		"language text not null check (language in ('en'))",
		"text_html text not null default ''",
		"stats_labels jsonb not null default '[]' check (jsonb_typeof(stats_labels) = 'array')",
		"photo_alt text not null default ''",
		"source_hash text not null,",
		"published_at timestamp with time zone,",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
		"primary key (about_page_id, language)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("about page translations up migration is missing %q", want)
		}
	}
	// The Czech page stays as it is and no translated text is shipped.
	for _, forbidden := range []string{"insert into", "alter table", "update ", "drop "} {
		if strings.Contains(up, forbidden) {
			t.Errorf("about page translations up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000010_create_about_page_translations.down.sql")
	if want := "drop table if exists about_page_translations;"; down != want {
		t.Errorf("unexpected about page translations down migration %q", down)
	}
}

func TestContactsPageMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000011_create_contacts_page.up.sql")
	for _, want := range []string{
		"create table contacts_page (",
		"id int primary key default 1 check (id = 1)",
		"office_hours jsonb not null default '[]' check (jsonb_typeof(office_hours) = 'array')",
		"insert into contacts_page (id) values (1);",
		"create table contacts_page_translations (",
		"contacts_page_id int not null references contacts_page (id) on delete cascade",
		"language text not null check (language in ('en'))",
		"source_hash text not null,",
		"published_at timestamp with time zone,",
		"primary key (contacts_page_id, language)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("contacts page up migration is missing %q", want)
		}
	}
	for _, column := range []string{
		"office_note text not null default ''",
		"directions_html text not null default ''",
		"outreach_html text not null default ''",
		"created_at timestamp with time zone not null default now()",
		"updated_at timestamp with time zone not null default now()",
	} {
		if n := strings.Count(up, column); n != 2 {
			t.Errorf("expected %q in both tables, got %d", column, n)
		}
	}
	// Contacts and the donation account stay in the website code, and the
	// content comes from the organisation.
	for _, forbidden := range []string{"phone", "email", "account", "address", "<p>", "alter table", "update ", "drop "} {
		if strings.Contains(up, forbidden) {
			t.Errorf("contacts page up migration must not contain %q", forbidden)
		}
	}
	if n := strings.Count(up, "insert into"); n != 1 {
		t.Errorf("expected only the empty row to be inserted, got %d inserts", n)
	}

	down := readMigration(t, "000011_create_contacts_page.down.sql")
	if want := "drop table if exists contacts_page_translations; drop table if exists contacts_page;"; down != want {
		t.Errorf("unexpected contacts page down migration %q", down)
	}
}

func TestPagesMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000012_create_pages_and_documents.up.sql")
	for _, want := range []string{
		"create table documents (",
		"language text not null default 'cs' check (language in ('cs', 'en'))",
		"constraint ck_documents_published_has_file check (published_at is null or file_key is not null)",
		"create table pages (",
		"system_key text constraint uq_pages_system_key unique",
		"slug text not null constraint uq_pages_slug unique check (slug <> '')",
		"constraint ck_pages_author check (author_id is not null or system_key is not null)",
		"constraint ck_pages_system_not_deleted check (system_key is null or deleted_at is null)",
		"create table page_documents (",
		"constraint uq_page_documents_position unique (page_id, position) deferrable initially deferred",
		"create table placement_items (",
		"placement text not null check (placement in ('legal', 'help_violence', 'help_anger', 'education'))",
		"check (num_nonnulls(page_id, document_id) = 1)",
		"constraint uq_placement_items_position unique (placement, position) deferrable initially deferred",
		"('privacy', 'zasady-zpracovani-osobnich-udaju', 'zásady zpracování osobních údajů')",
		"('recognise_violence', 'jak-poznam-nasili', 'jak poznám násilí')",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("pages up migration is missing %q", want)
		}
	}
	// The system pages start as empty drafts and existing tables do not change.
	for _, forbidden := range []string{"<p>", "pracovní text", "alter table", "update ", "drop "} {
		if strings.Contains(up, forbidden) {
			t.Errorf("pages up migration must not contain %q", forbidden)
		}
	}
	if n := strings.Count(up, "insert into"); n != 1 {
		t.Errorf("expected only the system pages to be inserted, got %d inserts", n)
	}

	down := readMigration(t, "000012_create_pages_and_documents.down.sql")
	if want := "drop table if exists placement_items; drop table if exists page_documents; drop table if exists pages; drop table if exists documents;"; down != want {
		t.Errorf("unexpected pages down migration %q", down)
	}
}

func TestServicesMigrationMatchesConfirmedModel(t *testing.T) {
	up := readMigration(t, "000013_create_services.up.sql")
	for _, want := range []string{
		"create table services (",
		"group_key text not null check (group_key in ('violence', 'anger'))",
		"title text not null check (btrim(title) <> '')",
		"tags text[] not null default '{}'",
		"create unique index uq_services_group_title on services (group_key, lower(title)) where deleted_at is null",
		"create table service_translations (",
		"language text not null check (language in ('en'))",
		"source_hash text not null,",
		"primary key (service_id, language)",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("services up migration is missing %q", want)
		}
	}
	// The texts wait for approval, so the migration inserts none, and a
	// service has no address.
	for _, forbidden := range []string{"insert into", "alter table", "update ", "drop ", "slug text"} {
		if strings.Contains(up, forbidden) {
			t.Errorf("services up migration must not contain %q", forbidden)
		}
	}

	down := readMigration(t, "000013_create_services.down.sql")
	if want := "drop table if exists service_translations; drop table if exists services;"; down != want {
		t.Errorf("unexpected services down migration %q", down)
	}
}

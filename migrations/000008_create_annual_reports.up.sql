-- annual_reports: one PDF annual report per year (unique among non-deleted
-- rows). published_at NULL means draft; publishing requires a stored file.
-- The title is not stored: the API builds it as "Výroční zpráva {year}".
-- file_key is the object key in storage (annual-reports/<id>/<uuid>.pdf); a
-- new upload gets a new key and the previous object is deleted after commit.
-- file_sha256 is the hex SHA-256 of the file, used as the ETag of GET
-- /files/*; it is never sent to clients. The original file name is not
-- stored. deleted_at marks a soft delete.
CREATE TABLE annual_reports (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    year INT NOT NULL CHECK (year BETWEEN 1990 AND 2100),
    file_key TEXT,
    file_size_bytes BIGINT CHECK (file_size_bytes > 0),
    file_sha256 TEXT,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT ck_annual_reports_file CHECK ((file_key IS NULL) = (file_size_bytes IS NULL)),
    CONSTRAINT ck_annual_reports_published_has_file CHECK (published_at IS NULL OR file_key IS NOT NULL)
);

-- One report per year among non-deleted rows.
CREATE UNIQUE INDEX uq_annual_reports_year ON annual_reports (year) WHERE deleted_at IS NULL;
-- Public list order for published, non-deleted reports.
CREATE INDEX idx_annual_reports_public ON annual_reports (year DESC) WHERE published_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX idx_annual_reports_author_id ON annual_reports (author_id);

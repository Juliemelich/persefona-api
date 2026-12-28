-- Text pages (/informace/<slug>), a shared library of PDF documents and the
-- places on the website that link to them.

-- documents: a PDF used by any number of pages and placements. published_at
-- NULL means draft; publishing requires a stored file. language is the
-- language of the PDF itself. file_key is the object key in storage
-- (documents/<id>/<uuid>.pdf); a new upload gets a new key and the previous
-- object is deleted after commit. file_sha256 is the hex SHA-256 of the file,
-- used as the ETag of GET /files/*; it is never sent to clients. The original
-- file name is not stored. deleted_at marks a soft delete; a document in use
-- cannot be deleted.
CREATE TABLE documents (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    language TEXT NOT NULL DEFAULT 'cs' CHECK (language IN ('cs', 'en')),
    file_key TEXT,
    file_size_bytes BIGINT CHECK (file_size_bytes > 0),
    file_sha256 TEXT,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT ck_documents_file CHECK ((file_key IS NULL) = (file_size_bytes IS NULL)),
    CONSTRAINT ck_documents_published_has_file CHECK (published_at IS NULL OR file_key IS NOT NULL)
);

CREATE INDEX idx_documents_author_id ON documents (author_id);

-- pages: a Czech text page. content_html is sanitized by the API with the
-- article profile. effective_on is the date the text is valid from. The slug
-- is unique among all pages including deleted ones; it follows the title
-- until the first publication (first_published_at) and is fixed afterwards.
-- system_key marks a page the website refers to by name: its slug is fixed,
-- it cannot be deleted and it has no author.
CREATE TABLE pages (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT REFERENCES staff (id) ON DELETE RESTRICT,
    system_key TEXT CONSTRAINT uq_pages_system_key UNIQUE,
    slug TEXT NOT NULL CONSTRAINT uq_pages_slug UNIQUE CHECK (slug <> ''),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    lead TEXT NOT NULL DEFAULT '',
    content_html TEXT NOT NULL DEFAULT '',
    effective_on DATE,
    published_at TIMESTAMP WITH TIME ZONE,
    first_published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT ck_pages_author CHECK (author_id IS NOT NULL OR system_key IS NOT NULL),
    CONSTRAINT ck_pages_system_not_deleted CHECK (system_key IS NULL OR deleted_at IS NULL),
    CONSTRAINT ck_pages_first_published CHECK (published_at IS NULL OR first_published_at IS NOT NULL)
);

CREATE INDEX idx_pages_author_id ON pages (author_id);

-- page_documents: the documents attached to a page, in order. The position is
-- unique per page, checked at commit so a reorder can update positions in any
-- order.
CREATE TABLE page_documents (
    page_id INT NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    document_id INT NOT NULL REFERENCES documents (id) ON DELETE RESTRICT,
    position INT NOT NULL CHECK (position >= 0),
    PRIMARY KEY (page_id, document_id),
    CONSTRAINT uq_page_documents_position UNIQUE (page_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX idx_page_documents_document_id ON page_documents (document_id);

-- placement_items: where the website links to a page or a document, in order:
-- legal is the list at /informace, help_violence and help_anger are the two
-- tabs of "Jak pomáháme" and education is on "Vzdělávání". Each item is either
-- a page or a document, at most once per placement.
CREATE TABLE placement_items (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    placement TEXT NOT NULL CHECK (placement IN ('legal', 'help_violence', 'help_anger', 'education')),
    page_id INT REFERENCES pages (id) ON DELETE RESTRICT,
    document_id INT REFERENCES documents (id) ON DELETE RESTRICT,
    position INT NOT NULL CHECK (position >= 0),
    CONSTRAINT ck_placement_items_target CHECK (num_nonnulls(page_id, document_id) = 1),
    CONSTRAINT uq_placement_items_page UNIQUE (placement, page_id),
    CONSTRAINT uq_placement_items_document UNIQUE (placement, document_id),
    CONSTRAINT uq_placement_items_position UNIQUE (placement, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX idx_placement_items_page_id ON placement_items (page_id);
CREATE INDEX idx_placement_items_document_id ON placement_items (document_id);

-- The two system pages as empty drafts; their texts come from the
-- organisation.
INSERT INTO pages (system_key, slug, title) VALUES
    ('privacy', 'zasady-zpracovani-osobnich-udaju', 'Zásady zpracování osobních údajů'),
    ('recognise_violence', 'jak-poznam-nasili', 'Jak poznám násilí');

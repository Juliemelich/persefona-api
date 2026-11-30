-- articles: language-independent article metadata. published_at NULL means
-- draft; publishing sets it to NOW(). deleted_at marks a soft delete.
CREATE TABLE articles (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_articles_published_at_id ON articles (published_at DESC, id DESC);
CREATE INDEX idx_articles_deleted_at ON articles (deleted_at) WHERE deleted_at IS NULL;
CREATE INDEX idx_articles_author_id ON articles (author_id);

-- article_translations: localized content. Only Czech is written in this
-- phase. Slugs are unique across all translations and languages.
CREATE TABLE article_translations (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    article_id INT NOT NULL REFERENCES articles (id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('cs', 'en')),
    title TEXT NOT NULL,
    perex TEXT NOT NULL,
    slug TEXT NOT NULL CHECK (slug <> ''),
    content_html TEXT NOT NULL,
    reading_minutes INT NOT NULL CHECK (reading_minutes > 0),
    is_machine_translated BOOLEAN NOT NULL DEFAULT FALSE,
    cover_image_alt TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_article_translations_article_language UNIQUE (article_id, language)
);

CREATE UNIQUE INDEX uq_article_translations_slug ON article_translations (slug);

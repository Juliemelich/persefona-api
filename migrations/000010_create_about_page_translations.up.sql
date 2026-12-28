-- about_page_translations: the "Kdo jsme" page in other languages. Czech
-- stays in about_page; a missing row means the page is not translated.
-- text_html is sanitized by the API with the same profile as the Czech text.
-- stats_labels is a JSON array of {source_label, label} items paired with
-- about_page.stats by the Czech label; the figures themselves are not
-- translated. source_hash is the SHA-256 of the Czech texts at the time the
-- translation was last saved; a different current hash means it is outdated.
-- published_at NULL means draft.
CREATE TABLE about_page_translations (
    about_page_id INT NOT NULL REFERENCES about_page (id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('en')),
    text_html TEXT NOT NULL DEFAULT '',
    stats_labels JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(stats_labels) = 'array'),
    photo_alt TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (about_page_id, language)
);

-- media_items: articles, interviews and reports about Persefona published
-- elsewhere. Only links: the title is taken word for word from the medium and
-- no text or picture of it is ever stored. published_on is the day the medium
-- published it and gives the order on the website: published_on DESC, id DESC.
-- published_at NULL means draft; deleted_at marks a soft delete.
CREATE TABLE media_items (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    outlet TEXT NOT NULL CHECK (btrim(outlet) <> ''),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    kind TEXT NOT NULL CHECK (btrim(kind) <> ''),
    published_on DATE NOT NULL,
    url TEXT NOT NULL CHECK (url LIKE 'https://%'),
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE
);

-- An address is listed once; a deleted item gives it back. The hash keeps a
-- long address within the size limit of an index row.
CREATE UNIQUE INDEX uq_media_items_url ON media_items (md5(url)) WHERE deleted_at IS NULL;
CREATE INDEX idx_media_items_order ON media_items (published_on DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_media_items_author_id ON media_items (author_id);

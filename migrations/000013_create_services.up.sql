-- services: the cards of "Jak pomáháme". group_key is the tab: violence for
-- people experiencing violence in a close relationship, anger for people who
-- struggle with anger. There is no slug on purpose: the address of the
-- website must never say which service somebody was reading.
-- eyebrow is the short note in the corner of the card, tags are short
-- labels. detail_html is sanitized by the API with the "text with lists"
-- profile (p, br, strong, em, ul, ol, li, a[href]); empty means that the
-- card has no details to open.
-- published_at NULL means draft; deleted_at marks a soft delete. position
-- orders the services within their group: position ASC, id ASC.
CREATE TABLE services (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    group_key TEXT NOT NULL CHECK (group_key IN ('violence', 'anger')),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    eyebrow TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    tags TEXT[] NOT NULL DEFAULT '{}',
    detail_html TEXT NOT NULL DEFAULT '',
    position INT NOT NULL CHECK (position >= 0),
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE
);

-- A title is unique within its tab, letter case aside; a deleted service
-- gives its title back.
CREATE UNIQUE INDEX uq_services_group_title ON services (group_key, lower(title)) WHERE deleted_at IS NULL;
CREATE INDEX idx_services_order ON services (group_key, position ASC, id ASC) WHERE deleted_at IS NULL;
CREATE INDEX idx_services_author_id ON services (author_id);

-- service_translations: the texts in other languages. Czech stays in
-- services; the group, the order and the publication of the Czech record are
-- shared. source_hash is the SHA-256 of the Czech texts at the time the
-- translation was last saved; a different current hash means it is outdated.
-- published_at NULL means draft.
CREATE TABLE service_translations (
    service_id INT NOT NULL REFERENCES services (id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('en')),
    title TEXT NOT NULL DEFAULT '',
    eyebrow TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    tags TEXT[] NOT NULL DEFAULT '{}',
    detail_html TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (service_id, language)
);

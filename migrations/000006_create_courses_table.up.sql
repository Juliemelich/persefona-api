-- courses: Czech-only course catalogue (no translations table).
-- published_at NULL means draft; unpublishing sets it back to NULL.
-- first_published_at is set on the first publication and never cleared, so
-- the slug can follow the title only while it is NULL and stays fixed
-- afterwards, even after unpublishing. The API maintains both columns; there
-- is no trigger. deleted_at marks a soft delete.
-- hours and the program block numbers are display strings, not numbers.
-- program is a JSON array of blocks; the API validates the block shape.
-- position is admin-controlled ordering: public order is position ASC, id ASC.
CREATE TABLE courses (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    slug TEXT NOT NULL CHECK (slug <> ''),
    field TEXT NOT NULL,
    title TEXT NOT NULL,
    lead TEXT NOT NULL,
    hours TEXT NOT NULL,
    meta TEXT[] NOT NULL DEFAULT '{}',
    detail_lead TEXT NOT NULL,
    for_whom TEXT[] NOT NULL DEFAULT '{}',
    outcome TEXT[] NOT NULL DEFAULT '{}',
    program JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(program) = 'array'),
    lektor TEXT NOT NULL,
    position INT NOT NULL DEFAULT 0 CHECK (position >= 0),
    published_at TIMESTAMP WITH TIME ZONE,
    first_published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT ck_courses_published_has_first_published CHECK (published_at IS NULL OR first_published_at IS NOT NULL)
);

-- Slugs are globally unique among courses, including soft-deleted rows.
CREATE UNIQUE INDEX uq_courses_slug ON courses (slug);
-- Public list order for published, non-deleted courses.
CREATE INDEX idx_courses_public_order ON courses (position ASC, id ASC) WHERE published_at IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX idx_courses_author_id ON courses (author_id);

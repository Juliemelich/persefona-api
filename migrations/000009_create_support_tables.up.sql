-- "Podporují nás": funders, their projects and the editorial support years
-- that group the projects on the website ("Kdo jsme", one tab per year).

-- funders: a grant or subsidy provider. Its name and logo are entered once
-- and shared by all of its projects. The name is unique (case-insensitive)
-- among non-deleted funders. logo_key is the internal base key of the stored
-- logo (funders/<id>/<uuid>, variant logo.png) and is never sent to clients.
-- logo_alt is set only when the logo says more than the name. deleted_at
-- marks a soft delete; a funder with non-deleted projects cannot be deleted.
CREATE TABLE funders (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    logo_key TEXT,
    logo_alt TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE
);

-- One funder name among non-deleted funders, ignoring case.
CREATE UNIQUE INDEX uq_funders_name ON funders (lower(name)) WHERE deleted_at IS NULL;

-- projects: a supported project. Projects have no publication state of their
-- own: they appear on the website through published support years. ends_on
-- NULL means the end is not known. deleted_at marks a soft delete, which
-- also removes the project from every support year.
CREATE TABLE projects (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    funder_id INT REFERENCES funders (id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    perex TEXT NOT NULL DEFAULT '',
    starts_on DATE NOT NULL,
    ends_on DATE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE,
    CONSTRAINT ck_projects_period CHECK (ends_on IS NULL OR ends_on >= starts_on)
);

CREATE INDEX idx_projects_funder_id ON projects (funder_id);
CREATE INDEX idx_projects_author_id ON projects (author_id);

-- support_years: an editorial year with its own intro. published_at NULL
-- means draft; only published, non-deleted years are public. One year per
-- value among non-deleted rows.
CREATE TABLE support_years (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    year INT NOT NULL CHECK (year BETWEEN 1990 AND 2100),
    intro TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMP WITH TIME ZONE
);

CREATE UNIQUE INDEX uq_support_years_year ON support_years (year) WHERE deleted_at IS NULL;

-- Manual assignment of a project to a year with its position in the year. A
-- project can be in several years. The position is unique per year, checked
-- at commit so a reorder can update positions in any order.
CREATE TABLE support_year_projects (
    support_year_id INT NOT NULL REFERENCES support_years (id) ON DELETE CASCADE,
    project_id INT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    position INT NOT NULL CHECK (position >= 0),
    PRIMARY KEY (support_year_id, project_id),
    CONSTRAINT uq_support_year_projects_position UNIQUE (support_year_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX idx_support_year_projects_project_id ON support_year_projects (project_id);

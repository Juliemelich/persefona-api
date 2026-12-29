-- education_page: the single row of the editable parts of "Vzdělávání" (id is
-- always 1): the photo of a course and "Jak kurzy probíhají". The row is
-- inserted here empty and never deleted; the rest of the page is in the
-- website code. Unlike about_page it has a draft: published_at NULL means
-- that the website shows neither the photo nor the steps.
-- steps is a JSON array of {title, text} items; the API validates the item
-- shape and limits. photo_key is the internal storage base key of the photo
-- variants and is never returned to clients; photo_alt describes that photo.
CREATE TABLE education_page (
    id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    steps JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(steps) = 'array'),
    photo_key TEXT,
    photo_alt TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_education_page_photo_alt CHECK (photo_key IS NULL OR btrim(photo_alt) <> '')
);

INSERT INTO education_page (id) VALUES (1);

-- course_feedbacks: quotes of course participants, published only with their
-- written consent. The document with the consent stays with the organisation;
-- here are only its date and form, and when staff confirmed that it covers
-- exactly these texts. signature is a profession or a general description,
-- never a name. course is a text, not a reference: the quote stays valid
-- when the course leaves the catalogue.
-- There is no deleted_at on purpose. Withdrawing the consent deletes the
-- row, so nothing of the quote stays behind.
CREATE TABLE course_feedbacks (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    quote TEXT NOT NULL,
    signature TEXT NOT NULL DEFAULT '',
    course TEXT NOT NULL DEFAULT '',
    consent_given_on DATE,
    consent_form TEXT CHECK (consent_form IN ('paper', 'email', 'online_form')),
    consent_confirmed_at TIMESTAMP WITH TIME ZONE,
    position INT NOT NULL CHECK (position >= 0),
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_course_feedbacks_consent CHECK (
        consent_confirmed_at IS NULL OR (consent_given_on IS NOT NULL AND consent_form IS NOT NULL)
    ),
    CONSTRAINT ck_course_feedbacks_published CHECK (published_at IS NULL OR consent_confirmed_at IS NOT NULL)
);

CREATE INDEX idx_course_feedbacks_order ON course_feedbacks (position ASC, id ASC);
CREATE INDEX idx_course_feedbacks_author_id ON course_feedbacks (author_id);

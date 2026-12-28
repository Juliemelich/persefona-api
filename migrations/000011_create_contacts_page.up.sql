-- contacts_page: the single row with the editable parts of the contacts page
-- (id is always 1). The row is inserted here empty and never deleted; who
-- changed it is in audit_logs. Phone numbers, e-mails, the address, the
-- helpline hours and the donation account are not stored here on purpose:
-- they live in the website code.
-- office_hours is a JSON array of {day, opens_at, closes_at} items (day 1 is
-- Monday, 7 is Sunday, times are HH:MM) ordered by day and time; the API
-- validates the item shape, the limits and overlaps. They are the hours for
-- visits in person, not those of the helpline.
-- office_note is plain text. directions_html and outreach_html are sanitized
-- by the API with the "text with lists" profile (p, br, strong, em, ul, ol,
-- li, a[href]).
CREATE TABLE contacts_page (
    id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    office_hours JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(office_hours) = 'array'),
    office_note TEXT NOT NULL DEFAULT '',
    directions_html TEXT NOT NULL DEFAULT '',
    outreach_html TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

INSERT INTO contacts_page (id) VALUES (1);

-- contacts_page_translations: the texts in other languages. Czech stays in
-- contacts_page; a missing row means the page is not translated. The office
-- hours are the same in every language. source_hash is the SHA-256 of the
-- Czech texts at the time the translation was last saved; a different current
-- hash means it is outdated. published_at NULL means draft.
CREATE TABLE contacts_page_translations (
    contacts_page_id INT NOT NULL REFERENCES contacts_page (id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('en')),
    office_note TEXT NOT NULL DEFAULT '',
    directions_html TEXT NOT NULL DEFAULT '',
    outreach_html TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL,
    published_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    PRIMARY KEY (contacts_page_id, language)
);

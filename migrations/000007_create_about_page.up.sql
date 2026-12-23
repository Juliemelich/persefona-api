-- about_page: the single row of the "Kdo jsme" page (id is always 1). The
-- row is inserted here and never deleted; who changed it is in audit_logs.
-- text_html is sanitized by the API with the "Kdo jsme" subset of the HTML
-- contract (p, br, strong, em, a[href]); the migration text already is.
-- stats is a JSON array of {value, label} items; the API validates the item
-- shape and limits. stats_year is the year the figures describe and is
-- required whenever there is at least one item.
-- photo_key is the internal storage base key of the photo variants and is
-- never returned to clients; photo_alt stays stored when the photo is removed.
CREATE TABLE about_page (
    id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    text_html TEXT NOT NULL DEFAULT '',
    stats_year INT CHECK (stats_year BETWEEN 1990 AND 2100),
    stats JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(stats) = 'array'),
    photo_key TEXT,
    photo_alt TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_about_page_photo_alt CHECK (photo_key IS NULL OR btrim(photo_alt) <> ''),
    CONSTRAINT ck_about_page_stats_year CHECK (jsonb_array_length(stats) = 0 OR stats_year IS NOT NULL)
);

-- Text moved from the website code (persefona-webapp, kdo-jsme/+page.svelte),
-- the founding year written as 2007 (FOUNDED_YEAR). Figures from the 2020
-- annual report; thousands are separated by a non-breaking space (U+00A0).
INSERT INTO about_page (id, text_html, stats_year, stats) VALUES (
    1,
    '<p>Persefona vznikla v roce 2007 v Brně a od té doby dělá v podstatě jednu věc: je s lidmi po celou dobu, kdy řeší násilí ve svém blízkém vztahu. Ne jednu konzultaci, ale celou cestu — od prvního telefonátu přes jednání s úřady až po život, který přijde potom.</p>
<p>Poskytujeme sociální, právní a psychologické poradenství i terapii. Jsme tu pro lidi, kteří zažívají násilí v blízkém vztahu, i pro ty, kdo mají zkušenost se sexualizovaným násilím — nedávno, nebo i před mnoha lety. Ozvat se mohou i lidé, kteří stojí vedle: rodina, přátelé nebo kolegové, kteří se o někoho bojí a nevědí, jak pomoct.</p>
<p>Pracujeme také s lidmi, kteří nezvládají vztek v blízkých vztazích a chtějí s tím něco udělat. Není to trest ani diagnóza — je to práce na tom, aby se násilné chování neopakovalo v tomhle vztahu ani v žádném dalším. Bez odsuzování a tempem, které člověku vyhovuje.</p>
<p>Jsme zapsaný spolek.</p>',
    2020,
    '[
        {"value": "458", "label": "lidí nás požádalo o pomoc"},
        {"value": "2\u00a0859", "label": "konzultací osobně, telefonem, e-mailem i chatem"},
        {"value": "105", "label": "lidí pracovalo na zvládání vzteku"},
        {"value": "2\u00a0727", "label": "lidí za dobu fungování organizace"}
    ]'
);

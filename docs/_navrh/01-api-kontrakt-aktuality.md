# Návrh API kontraktu — Aktuality

> Historický návrh. Aktuální stav: 04-stav-projektu.md, postup: 00-pracovni-postup.md.

Stav: návrh zapracovává uživatelkou zodpovězené otázky; repozitáře/kód zatím nevznikají. První etapa edituje pouze Aktuality. Datový model podporuje jazykové překlady, v první etapě se ukládá pouze čeština. Automatický překlad je budoucí etapa.

## Závazné vstupy a kompatibilita

Veřejný web očekává `GET /v1/articles?limit=&offset=` vracející `{ data: ArticleMinimal[] }` a `GET /v1/articles/{slug}` vracející `{ data: Article }`. Všechny odpovědi backendu mají podle technického dokumentu tvar `domain.Response[T]{Data, Meta}`; `meta` může být v JSON vynecháno/nulové podle existující serializace. Chyby: `{ "message": string }`, validační chyby `{ "message": string, "errors": [{ "field": string, "message": string }] }`.

Veřejná reprezentace musí zachovat přesná pole a význam typů webu:

- `ArticleMinimal`: `id: string`, `slug`, `title`, `perex`, `published_at`, `reading_minutes`, `cover_image_url: string | null`, `cover_image_alt: string | null`. `is_featured` se odstraní.
- `Article`: všechna výše uvedená pole + `content_html: string` a `updated_at`.

DB používá celočíselné ID, API je serializuje jako string. Časy jsou RFC 3339 v UTC. Veřejný web v první etapě dostává český překlad ve stávajícím kontraktu; před zpřístupněním angličtiny se společně rozšíří webový API klient a kontrakt o jazyk.

## Datový model a migrace

Navržené doménové balíčky: `internal/articles/` (`handlers.go`, `service.go`, `repository.go`, `model.go`) a společné `internal/images`, `internal/auth`, `internal/audit`, `internal/domain`, `internal/database` podle vzoru m2safe-api a dokumentu 01.

Navržené tabulky:

- `staff`: obecná tabulka účtů podporující více řádků; v první etapě jediný účet vytvořený CLI/`make seed-admin`, bez registrace, rolí či subadminů.
- `articles`: `id` identity PK, `author_id` FK staff (`ON DELETE RESTRICT`), `published_at TIMESTAMPTZ NULL` (NULL = koncept; publikace okamžitě nastaví NOW()), volitelný `cover_image_id` FK images, `created_at`, `updated_at`, `deleted_at` pro soft delete. Žádný `is_featured`.
- `article_translations`: `id`, `article_id` FK cascade, `language` (`cs`, `en`), `title`, `perex`, `slug`, `content_html`, `reading_minutes INT CHECK (>0)`, `is_machine_translated BOOLEAN DEFAULT FALSE`, `cover_image_alt`, časová pole. Unique `(article_id, language)` a `(language, slug)`. Alt text je lokalizovaný; povinný, pokud článek má cover image.

Titulek, perex a text povinné pro publikaci. `reading_minutes` se automaticky odvodí z délky textu, editor jej smí přepsat. Slug se automaticky tvoří z titulku; po první publikaci se při změně titulku automaticky nemění. Kolize dostávají `-2`, `-3` atd.; redirecty nejsou v rozsahu. Publikovaný článek lze přímo upravovat, bez verzí a schvalování. Soft-deleted články veřejné dotazy vynechají. Veřejný seznam řadí `published_at DESC, id DESC`, první je hlavní aktualita.

Indexy: `(published_at DESC, id DESC)`, unique `(article_id, language)`, unique `(language, slug)`, index pro soft-delete filtr. Záznamy dalších obsahových entit nyní nevytvářet.

Migrace golang-migrate ve `migrations/`, sekvenční up/down SQL; vytvořit tabulky/indexy a FK v up, odstranit je v down. Konkrétní pořadí migrations číslovat podle čistého nového repozitáře. Migrace se zde pouze specifikuje, nespouští.

Obrázky: multipart upload přímo do API, max 10 MB, JPEG/PNG/WebP. Validovat MIME i skutečné dekódování, ne příponu samotnou. `govips` generuje plnou a náhledovou variantu podle m2safe-api; obě do veřejného Railway bucketu, bez privátního/šifrovaného úložiště. Alt povinný pro překlad, když je cover připojen. Bez obrázku vrací API obě cover pole jako null; fallback kreslí web. Bezpečně řešit osiřelé soubory a nesmazat objekt sdílený jiným článkem.

## Endpointy veřejného webu

| Metoda a cesta | Přístup | Výsledek |
|---|---|---|
| `GET /v1/articles?limit={n}&offset={n}` | veřejný | `{data: ArticleMinimal[]}`; publikované, nesmazané články s českým překladem, řazení `published_at DESC, id DESC`; default limit 100, maximum 100. |
| `GET /v1/articles/{slug}` | veřejný | `{data: Article}` pouze publikovaného článku; neexistující/nepublikovaný vrátí 404 `{message}`. |

Limit a offset validovat. Prázdný seznam serializovat jako `[]`, nikdy `null`.

## Endpointy administrace — návrh k potvrzení

Zvolený tvar odpovídá doménovému API a odděluje veřejné čtení od staff operací. Všechny admin endpointy vyžadují autentizovaného staff uživatele; žádná veřejná registrace.

| Metoda a cesta | Účel |
|---|---|
| `POST /v1/auth/staff/login` | E-mail/heslo, nastaví HttpOnly cookies; generická chyba při neúspěchu. |
| `POST /v1/auth/staff/refresh` | Rotuje refresh token cookie. |
| `POST /v1/auth/staff/logout` | Revokuje refresh session/family, smaže cookies. |
| `GET /v1/auth/staff/me` | Identita aktuální staff session. |
| `GET /v1/admin/articles?status=draft\|published&limit=&offset=` | Admin seznam; default limit 25, maximum 100. |
| `POST /v1/admin/articles` | Vytvoření konceptu; audit `article_created`. |
| `GET /v1/admin/articles/{id}` | Detail včetně HTML a metadat obrázku. |
| `PUT /v1/admin/articles/{id}` | Přímá editace konceptu i publikovaného článku; audit `article_updated`. |
| `POST /v1/admin/articles/{id}/publish` | Okamžitá publikace, povinný titulek/perex/text a alt při cover obrázku; audit `article_published`. |
| `POST /v1/admin/articles/{id}/unpublish` | Stažení (publikace zpět na NULL); audit `article_unpublished`. |
| `DELETE /v1/admin/articles/{id}` | Soft delete; audit `article_deleted`. |
| `POST /v1/admin/images` | Multipart upload a validace obrázku; audit `image_created`. |

Admin model obsahuje společná metadata a český překlad. Budoucí automatický překlad při publikaci uloží EN překlad s `is_machine_translated=true`; redaktor jej může později přímo upravit, bez schvalování. Výběr překladové služby a co se stane s EN při následné CZ editaci zůstává otevřené. Všechny nové handlery dostanou swaggo anotace; po změně `make generate-docs`.

## Autentizace a bezpečnost

Web zůstává veřejný bez loginu; admin auth používá HttpOnly + Secure + SameSite=Lax cookies, protože web/admin/API jsou pod společnou site `persefona.cz`. CORS má explicitní allowlist, credentials zapnuté a nikdy wildcard. Produkční originy: `https://persefona.cz`, `https://admin.persefona.cz`; API `https://api.persefona.cz`. Cookie domain/path a CSRF ochranu mutací určit při implementaci. Žádná veřejná registrace ani e-mailový reset; jediný účet založí CLI `make seed-admin`, DB přesto podporuje více staff účtů.

Audit každé mutace článku, překladu, obrázku a stavové auth události zapsat atomicky s DB změnou přes `database.InTx` a `audit.LogEvent`. Audit se nikdy nemaže, nemá retenci ani mazací job. Zaznamenat aktéra, akci a entitu; metadata nesmí obsahovat obsah článku, hesla, cookies ani tokeny.

Dle m2safe-api: access JWT HS256 15 minut, refresh 7 dní; refresh token má 32 náhodných bajtů Base64 URL-safe, v DB je uložen HMAC-SHA256 hash, refresh se rotuje v rámci token family a detekované zneužití revokuje family. Hesla bcrypt cost 12. Přidat login rate limit přes Valkey a jednotnou chybovou hlášku bez enumerace účtů. Vzor neurčuje limit/okno rate limiteru, takže tyto konkrétní hodnoty zůstávají otevřené. HTTPS a serverová HTML sanitizace povinné.

## CORS a lokální napojení

Produkce: web `persefona.cz`, admin `admin.persefona.cz`, API `api.persefona.cz`. Explicitní CORS allowlist pro web/admin originy, credentials povoleny, nikdy wildcard s credentials. Lokální porty dle M2safe vzoru: API 3000, PostgreSQL 5432, Valkey 6379, Garage S3 API 9000; přesné dev server porty admin/web potvrdit podle jejich Vite configů při implementaci.

# Persefona — stav projektu

Aktualizováno: 2026-12-18

Pracovní postup (větve, commity, předání) popisuje [00-pracovni-postup.md](00-pracovni-postup.md).

## Repozitáře

Stav k 2026-12-18 po `git fetch origin`: ve všech třech repech je lokální `main` shodný s `origin/main` (`0 0`) a pracovní strom je čistý.

- `persefona-api`: `main` na `77291a7` (sloučený `docs/sections-analysis`). Kromě Aktualit obsahuje schéma kurzů (`c6d174c`), veřejné endpointy kurzů (`045a384`) a záznam odložené zpětné vazby a kontroly PDF (`b3e64c0`).
- `persefona-webapp`: `main` na `a21daa6`.
- `persefona-admin`: `main` na `20997b5`.
- Rozpracovaná větev `wip/admin-courses` v `persefona-api` (jen na GitHubu, jeden commit `04c6981` nad `b3e64c0`, admin endpointy kurzů). Rozhodnuto: převzít po revizi do nové větve z `main` (varianta 1), až po úpravě modelu kurzu podle Q4 (úkol 4). Do té doby se na ni nesahá. Rozbor je v [SECTIONS.md](SECTIONS.md), kap. 5.3.
- Inventura sekcí webu [SECTIONS.md](SECTIONS.md) je na `main` (`docs/sections-analysis`), podklad pro výběr sekcí editovatelných z adminu. Rozhodnutí z 2026-12-18 jsou zapsaná ve sloupci „Editovatelné?“ a v kap. 8.2, plán úkolů (opravy webu → základ vzhledu adminu → návrh modelu a API pro fázi 1 → kurzy, Kdo jsme, výroční zprávy, projekty) v kap. 9.
- Větev `fix/webapp-cleanup` (úkol 2, jen lokálně, čeká na push uživatelky) v `persefona-webapp` a `persefona-api` (jen dokumentace), viz níže.
- Stav Railway nebyl ověřován.

## Úkol 2: drobné opravy webu (`fix/webapp-cleanup`)

Hotovo v `persefona-webapp`, každý bod samostatným commitem:

- `/kdo-jsme`: neověřená věta o registrujícím úřadu a akreditaci se nezobrazuje, zůstala jako komentář `TODO` v kódu. Na stránce je „Jsme zapsaný spolek. Co jsme za jednotlivé roky udělali, najdete ve výročních zprávách.“ Údaje čekají na klientku ([otázka 7](03-otevrene-otazky.md)).
- `+error.svelte`: telefon se bere z `HELPLINE.phones[0]` jako odkaz `tel:`.
- `/vzdelavani`: doba pro objednávky kurzů je v `EDUCATION_CONTACT.hours`, oddělená od linky pomoci; neověřená ([otázka 8](03-otevrene-otazky.md)). Na detailu kurzu se nezobrazuje.
- `sitemap.xml`: jen stránky s obsahem (`/`, `/kdo-jsme`, `/jak-pomahame`, `/vzdelavani`, `/aktuality`, seznam typovaný jako `Routes[]`) a detaily článků a kurzů z API (`limit=100`, každý seznam ve vlastním `try`). Při chybě API se detaily vynechají, ukázková data se do sitemap nedostanou nikdy. Stránky s „Obsah teprve vznikne“ se do sitemap přidají až s obsahem.
- `aktuality/+page.server.ts`: odstraněn zastaralý komentář.

**Upozornění pro větev `preview`:** `preview` má vlastní verzi `src/routes/sitemap.xml/+server.ts` (`PREVIEW ONLY`, `export const prerender = true`). Při sloučení `main` do `preview` v tom souboru vznikne konflikt: vzít verzi z `main` a doplnit do ní blok `PREVIEW ONLY` s `prerender = true`. Při statickém buildu API neběží, takže sitemap náhledu obsahuje jen statické stránky; build tím nespadne. Náhled indexaci stejně zakazuje (`robots.txt` s `Disallow: /`).

## Kurzy

- API na `main`: tabulka kurzů (migrace `000006`) a veřejné endpointy `GET /v1/courses` a `GET /v1/courses/{slug}`; vracejí jen publikované, nesmazané kurzy v pořadí určeném v administraci.
- Admin endpointy kurzů ani správa kurzů v adminu na `main` nejsou (rozpracováno ve `wip/admin-courses`, viz výše).
- Zpětné vazby ke kurzům jsou odložené, viz [otevřené otázky](03-otevrene-otazky.md). Web je čte z `GET /v1/courses/feedbacks`; na `main` ten požadavek padne do `GET /v1/courses/{slug}` a vrátí 404, web proto ukazuje ukázková data.
- Veřejný tvar kurzů v API odpovídá typům webu pole po poli (srovnání v [SECTIONS.md](SECTIONS.md), kap. 5.2).

## Aktuality — funkční lokálně

- Admin: seznam konceptů a publikovaných článků, zakládání, editace, formátovaný text v TipTapu, publikace, stažení z webu a soft delete. Vpravo v seznamu jsou tři kompaktní ikony v jedné řadě: Upravit, Publikovat nebo Stáhnout z webu a Smazat. Stažení i smazání vyžadují potvrzení.
- API: chráněné administrační endpointy, veřejný seznam `GET /v1/articles` a detail `GET /v1/articles/{slug}`; veřejně se vracejí jen publikované, nesmazané české články. Mutace článků a jejich auditní události jsou v jedné DB transakci. Detail/list používají různé varianty obrázku.
- HTML kontrakt: `p`, `br`, `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, `blockquote`, `a[href]` s protokoly `http`, `https`, `mailto`. Editor i API sanitizer musí zůstat sladěné; žádné `img`, `style`, `id` ani `class`.
- Titulní obrázky: JPEG, PNG a WebP do 10 MiB a 8000 × 8000 px; u JPEG se před ořezem aplikuje EXIF orientace. API znovu zakóduje dva JPEGy bez původních metadat včetně EXIF/GPS: 800 × 500 a 1600 × 1000 px. Pro publikovaný článek s obrázkem je povinný český alternativní text. Privátní S3 bucket se nevystavuje; obrázky vydává `GET /images/*` na API. EXIF orientaci aplikuje `internal/images/process.go` (commit `8f41d61`).
- Uživatelka ručně ověřila celý lokální řetězec od nahrání fotky z telefonu po zobrazení na veřejném webu. Při této kontrole navíc prošly `npm run lint`, `npm run check`, 205 testů Vitest a 1 test Playwright včetně buildu; test seznamu v Chromium měří skutečné rozměry a mezery ikon. Produkční prostředí nebylo ověřováno.

## Lokální spuštění a přihlášení

- API `localhost:3001`, admin `localhost:5174`, web obvykle `localhost:5173`, PostgreSQL `localhost:5434`, Valkey `localhost:6380`, Garage `localhost:9001`. Admin a web lokálně používají `PUBLIC_API_BASE_URL=http://localhost:3001`; lokální CORS pro admin je `http://localhost:5174`.
- Lokálně v API: `docker compose up -d`, `make migrate`, podle potřeby `make seed-admin` a `make seed-articles`, potom `make dev`. Migrace `000001`–`000006` zahrnují staff, audit, články/překlady, interní klíč obrázku, verzi relace účtu a kurzy. Go příkazy běží přes `make` na toolchainu z `go.mod`. Devcare MinIO (porty 9000–9001) koliduje s Garage a musí být zastavený. Seedy jsou vývojové; seed článků vkládá devět ukázkových článků a nepřepisuje konfliktní záznamy. V každém frontendu slouží ke spuštění `npm run dev`. Dokumentace API se generuje příkazem `make generate-docs`.
- Access (`__Host-persefona_access`, `Path=/`) i refresh cookie (`__Secure-persefona_refresh`, `Path=/v1/auth`) jsou vydané API bez `Domain`, s `Secure`, `HttpOnly`, `SameSite=Lax`. Admin volá API s `credentials: 'include'`, mutace přidávají `X-Requested-With`. Špatné heslo a neexistující účet vracejí stejné `401`; Valkey blokuje dvojici normalizovaný e-mail + IP po pěti chybách v 15 minutách na 15 minut.
- Při `401` klient sdílí jeden probíhající refresh, zopakuje původní požadavek nejvýš jednou a při neúspěchu přesměruje na `/login`. Testy pokrývají i opakovaný multipart upload. Bez ukládání tokenů nebo rozepsaného článku do webového úložiště.

## Před produkcí

- Produkční topologie: `admin.persefona.cz` a `api.persefona.cz` přes HTTPS, soukromé PostgreSQL, Valkey a S3-kompatibilní úložiště. Cookie není sdílená na `persefona.cz`: prohlížeč ji přidává výhradně k požadavkům na API. Přesný produkční CORS allowlist je nutný pro požadavky z adminu.
- Produkční migrace a kontrolu verze zajišťují `/bin/api migrate` a `/bin/api migrate status`; první účet založí `/bin/api bootstrap-admin`. Statický admin má produkční Dockerfile a nginx se SPA fallbackem (commit `c3de891`, ověřeno v lokálním Dockeru).
- `/health` ověřuje, že HTTP server odpovídá. Pro Railway nastav `/ready`: kontroluje dostupnost PostgreSQL, Valkey a S3 bucketu souběžně s celkovým limitem 2 s. Odpověď nemá tělo (`200` nebo `503`); podrobnost je jen v logu. Ověřeno na izolovaných lokálních službách. Před nasazením otestovat zálohu a obnovu databáze i objektů.
- **Podmínka spuštění:** každá sekce webu s fallbackem na ukázková data (`PREDBEZNE`) musí mít před produkcí data z API, nebo být skrytá. Ukázková data (vymyšlené citace, mediální výstupy) se nesmí zobrazit veřejně. Seznam sekcí je v [SECTIONS.md](SECTIONS.md).
- Veřejný web se přepne až po ověření API/adminu a přípravě produkčního obsahu. Aktuální fallback může po chybě API ukázat ukázkový článek, a u detailu to platí i po skutečné `404`, pokud slug odpovídá ukázce. Samotné zobrazení stránky tedy nedokazuje, že funguje produkční API.

## Odložené

- Angličtina a automatický překlad jsou samostatná etapa; publikování je zatím na úrovni článku, ne jazyka.
- Admin seznam nemá celkový počet z API; čte po 100 položkách pro každý stav. Při růstu zvážit běžné stránkování.
- Odložené je také obnovení přihlášení bez ztráty rozepsaného formuláře; při selhání obnovy session se dnes přesměruje na `/login`.
- [Otevřené otázky](03-otevrene-otazky.md) evidují zbývající produkční otázky a možná rozšíření Aktualit. Kroky nasazení jsou v [postupu pro Railway](../../deploy/railway/README.md).

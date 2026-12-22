# Persefona — stav projektu

Aktualizováno: 2026-12-21

Pracovní postup (větve, commity, předání) popisuje [00-pracovni-postup.md](00-pracovni-postup.md).

## Repozitáře

Stav k 2026-12-21 po `git fetch origin` (na začátku úkolu 4): ve všech třech repech byl lokální `main` shodný s `origin/main` (`0 0`) a pracovní strom čistý.

- `persefona-api`: `main` na `a78ac06` (sloučený `feat/admin-ui-foundation`, úkol 3, jen dokumentace). Kromě Aktualit obsahuje schéma kurzů (`c6d174c`), veřejné endpointy kurzů (`045a384`) a záznam odložené zpětné vazby a kontroly PDF (`b3e64c0`).
- `persefona-webapp`: `main` na `d2bf8a9` (sloučený úkol 2).
- `persefona-admin`: `main` na `73a2640` (sloučený úkol 3).
- Větev `docs/phase-1-design` (úkol 4, jen lokálně, čeká na push uživatelky) v `persefona-api`, jen dokumentace, viz níže.
- Rozpracovaná větev `wip/admin-courses` v `persefona-api` (jen na GitHubu, jeden commit `04c6981` nad `b3e64c0`, admin endpointy kurzů). Rozhodnuto: převzít po revizi do nové větve z `main` (varianta 1). Přesný postup převzetí navrhuje [05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 2.9; do schválení návrhu se na větev nesahá. Rozbor je v [SECTIONS.md](SECTIONS.md), kap. 5.3.
- Inventura sekcí webu [SECTIONS.md](SECTIONS.md) je na `main` (`docs/sections-analysis`), podklad pro výběr sekcí editovatelných z adminu. Rozhodnutí z 2026-12-18 jsou zapsaná ve sloupci „Editovatelné?“ a v kap. 8.2, plán úkolů (opravy webu → základ vzhledu adminu → návrh modelu a API pro fázi 1 → kurzy, Kdo jsme, výroční zprávy, projekty) v kap. 9.
- Stav Railway nebyl ověřován.

## Další úkol: Linka pomoci na mobilu (prioritní, hned po úkolu 5, před Kdo jsme)

Na mobilu není linka pomoci vidět bez posouvání na `/`, `/kdo-jsme`, `/vzdelavani` a na detailu kurzu, což porušuje `persefona-webapp/docs/02-obsah-a-jazyk.md`. Týká se všech stránek s tmavým herem; řeší se společně jedním úkolem. V úkolu 5 se hlavička detailu kurzu záměrně neměnila (limit názvu kurzu 120 znaků zůstává). Je to **podmínka spuštění** (viz Před produkcí).

Měření z úkolu 5 (Playwright, stránka nahoře, svislá pozice prvního odkazu `tel:` v px; viditelná výška okna 568, resp. 667 px):

| Stránka | 320 × 568 px | 375 × 667 px |
|---|---|---|
| `/` | 948–992, není vidět | 824–868, není vidět |
| `/kdo-jsme` | 569–613, není vidět | 505–549, vidět |
| `/vzdelavani` | 685–729, není vidět | 650–694, není vidět |
| detail kurzu, název 53 znaků („Oznamovací povinnost vyplývající z trestního zákoníku“) | 504–596, není vidět | 457–525, vidět |
| detail kurzu, název 120 znaků s dlouhými slovy | 781–873, není vidět | 669–737, není vidět |
| `/jak-pomahame` (pro srovnání) | 490–534, vidět | 417–461, vidět |
| `/aktuality` (světlá hlavička s CrisisBar) | 419–463, vidět | 413–457, vidět |

Varianty k posouzení (rozhodnutí před implementací):

- kompaktní linka nebo `CrisisBar` i na stránkách s tmavým herem, jen na mobilu;
- linka pomoci v hlavičce u tlačítka Rychlý odchod;
- přeskládání hera (linka nad nadpisem nebo hned pod ním).

Do úkolu patří i detail článku: název článku smí mít až 300 znaků a dlouhý název na mobilu odsune linku pomoci v hlavičce detailu pod okraj obrazovky. U kurzů se limit názvu zkrátil na 120 znaků (úkol 5), na 320 × 568 px to samo nestačí. Ověřit hlavičku detailu článku s názvem na limitu na 320 × 568 a 375 × 667 px a vyřešit ji stejnou variantou jako ostatní stránky (případně zkrátit limit názvu článku v API).

## Úkol 4: návrh datového modelu a API pro fázi 1 (`docs/phase-1-design`)

Návrh v [05-navrh-faze-1.md](05-navrh-faze-1.md), **schválený 2026-12-21**; nic není implementované. Obsah: kurzy (úprava modelu podle Q4 b) bez změny schématu, endpoint pro pořadí, převzetí `wip/admin-courses`), Kdo jsme (singleton `about_page`, migrace `000007`), výroční zprávy (PDF přes `/files/*`, migrace `000008`), projekty a roky podpory (poskytovatelé, projekty, roky s ručním přiřazením, migrace `000009`), chování webu při chybě API bez ukázkových dat, přenos obsahu, testy a rozdělení na úkoly 5–9. Rozhodnutí U1–U12 jsou zapsaná v kap. 9.1 návrhu a promítnutá do textu (mj. audit pořadí s ID v novém pořadí, PDF `inline` s popiskem „Otevřít“ a streamovaným nahráním bez načtení do paměti, bez SVG log, poskytovatelé jako samostatná tabulka, prázdné výroční zprávy a roky podpory se nevykreslí). Otázky pro klientku K1–K7 jsou sloučené do [03-otevrene-otazky.md](03-otevrene-otazky.md) (otázky 2, 4–7, 9–11); tam je i nový požadavek na stránku `/jak-skryt-navstevu` (mazání stažených souborů kvůli Chrome na Androidu). Další krok: úkol 5 (kurzy, `feat/courses-admin`). Po jeho sloučení uživatelka smaže vzdálenou větev `wip/admin-courses`.

## Úkol 3: základ vzhledu adminu (`feat/admin-ui-foundation`, sloučeno do `main`)

Hotovo v `persefona-admin`, každý bod samostatným commitem; podrobnosti a vědomé odchylky od vzorů jsou v [00-pracovni-postup.md](00-pracovni-postup.md), sekce „Plán sjednocení s vzory“.

- Nové komponenty: `Card`, `CardTitle`, `Skeleton`, `PageHeader`, `Dialog` s `ConfirmDialog` (pomocník `Confirmation` vrací `Promise<boolean>`), `Sidebar`, `SidebarNavItem`, `Toaster` (`src/lib/toast.svelte.ts`). Nové tokeny `--color-admin-backdrop` a `--color-admin-skeleton`.
- Stažení a smazání článku (v seznamu i ve formuláři) a odstranění úvodního obrázku se potvrzují v `Dialog` místo `window.confirm`.
- Potvrzení úspěchu (uloženo, vytvořeno, publikováno, staženo, smazáno, obrázek nahrán a odstraněn, e-mail a heslo změněny) jsou toasty. Nově se po smazání článku ve formuláři ukáže na seznamu „Článek byl smazán.“ Potvrzení po založení článku se už nepředává přes `page.state`, ale toastem.
- Mobilní menu: zavřené už není v pořadí fokusu (dřív šly jeho odkazy mimo obrazovku vybrat tabulátorem), má tlačítko „Zavřít navigaci“ a vrací fokus na tlačítko menu.
- Písmo Persefony self-hosted (`@fontsource-variable/inter` a `@fontsource-variable/source-serif-4` `^5.3.0`, v lockfile 5.3.2). Licence ověřená v `node_modules` (`package.json`, `LICENSE`, `metadata.json`): obě písma SIL Open Font License 1.1 (`OFL-1.1`); Inter © 2016 The Inter Project Authors, u Source Serif 4 balíček uvádí atribuci „Google Inc.“.
- Admin nezobrazuje anglické hlášky API: přihlášení ukazuje české texty u polí, nahrání obrázku jen známé důvody česky, formulář článku převádí všechny známé hlášky polí a neznámou nahradí obecným textem k poli.
- Stránky přihlášení, úvod, seznam článků, nový a upravovaný článek a profil používají `PageHeader`, `Card` a `Skeleton`; chování se kromě bodů výše nezměnilo.
- Kontroly: `npm run lint`, `npm run check` a 234 testů Vitest prošly. Snímky před a po (Playwright) jsou lokálně v `persefona-admin/.playwright-mcp/ukol3-pred/` a `ukol3-po/` (ignorováno gitem).

## Úkol 2: drobné opravy webu (sloučeno do `main`)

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

- Admin: seznam konceptů a publikovaných článků, zakládání, editace, formátovaný text v TipTapu, publikace, stažení z webu a soft delete. Vpravo v seznamu jsou tři kompaktní ikony v jedné řadě: Upravit, Publikovat nebo Stáhnout z webu a Smazat. Stažení i smazání vyžadují potvrzení v dialogu.
- API: chráněné administrační endpointy, veřejný seznam `GET /v1/articles` a detail `GET /v1/articles/{slug}`; veřejně se vracejí jen publikované, nesmazané české články. Mutace článků a jejich auditní události jsou v jedné DB transakci. Detail/list používají různé varianty obrázku.
- HTML kontrakt: `p`, `br`, `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, `blockquote`, `a[href]` s protokoly `http`, `https`, `mailto`. Editor i API sanitizer musí zůstat sladěné; žádné `img`, `style`, `id` ani `class`.
- Titulní obrázky: JPEG, PNG a WebP do 10 MiB a 8000 × 8000 px; u JPEG se před ořezem aplikuje EXIF orientace. API znovu zakóduje dva JPEGy bez původních metadat včetně EXIF/GPS: 800 × 500 a 1600 × 1000 px. Pro publikovaný článek s obrázkem je povinný český alternativní text. Privátní S3 bucket se nevystavuje; obrázky vydává `GET /images/*` na API. EXIF orientaci aplikuje `internal/images/process.go` (commit `8f41d61`).
- Uživatelka ručně ověřila celý lokální řetězec od nahrání fotky z telefonu po zobrazení na veřejném webu. Při této kontrole navíc prošly `npm run lint`, `npm run check`, 205 testů Vitest a 1 test Playwright včetně buildu; test seznamu v Chromium měří skutečné rozměry a mezery ikon. Produkční prostředí nebylo ověřováno.

## Lokální spuštění a přihlášení

- API `localhost:3001`, admin `localhost:5174`, web obvykle `localhost:5173`, PostgreSQL `localhost:5434`, Valkey `localhost:6380`, Garage `localhost:9001`. Admin a web lokálně používají `PUBLIC_API_BASE_URL=http://localhost:3001`; lokální CORS pro admin je `http://localhost:5174`.
- Lokálně v API: `docker compose up -d`, `make migrate`, podle potřeby `make seed-admin` a `make seed-articles`, potom `make dev`. Migrace `000001`–`000006` zahrnují staff, audit, články/překlady, interní klíč obrázku, verzi relace účtu a kurzy. Go příkazy běží přes `make` na toolchainu z `go.mod`. Port 9001 nesmí držet jiný kontejner (Devcare MinIO dnes běží na 9000 a 9101 a nekoliduje). Seedy jsou vývojové; seed článků vkládá devět ukázkových článků a nepřepisuje konfliktní záznamy. V každém frontendu slouží ke spuštění `npm run dev`. Dokumentace API se generuje příkazem `make generate-docs`.
- Access (`__Host-persefona_access`, `Path=/`) i refresh cookie (`__Secure-persefona_refresh`, `Path=/v1/auth`) jsou vydané API bez `Domain`, s `Secure`, `HttpOnly`, `SameSite=Lax`. Admin volá API s `credentials: 'include'`, mutace přidávají `X-Requested-With`. Špatné heslo a neexistující účet vracejí stejné `401`; Valkey blokuje dvojici normalizovaný e-mail + IP po pěti chybách v 15 minutách na 15 minut.
- Při `401` klient sdílí jeden probíhající refresh, zopakuje původní požadavek nejvýš jednou a při neúspěchu přesměruje na `/login`. Testy pokrývají i opakovaný multipart upload. Bez ukládání tokenů nebo rozepsaného článku do webového úložiště.

## Před produkcí

- Produkční topologie: `admin.persefona.cz` a `api.persefona.cz` přes HTTPS, soukromé PostgreSQL, Valkey a S3-kompatibilní úložiště. Cookie není sdílená na `persefona.cz`: prohlížeč ji přidává výhradně k požadavkům na API. Přesný produkční CORS allowlist je nutný pro požadavky z adminu.
- Produkční migrace a kontrolu verze zajišťují `/bin/api migrate` a `/bin/api migrate status`; první účet založí `/bin/api bootstrap-admin`. Statický admin má produkční Dockerfile a nginx se SPA fallbackem (commit `c3de891`, ověřeno v lokálním Dockeru).
- `/health` ověřuje, že HTTP server odpovídá. Pro Railway nastav `/ready`: kontroluje dostupnost PostgreSQL, Valkey a S3 bucketu souběžně s celkovým limitem 2 s. Odpověď nemá tělo (`200` nebo `503`); podrobnost je jen v logu. Ověřeno na izolovaných lokálních službách. Před nasazením otestovat zálohu a obnovu databáze i objektů.
- **Podmínka spuštění:** každá sekce webu s fallbackem na ukázková data (`PREDBEZNE`) musí mít před produkcí data z API, nebo být skrytá. Ukázková data (vymyšlené citace, mediální výstupy) se nesmí zobrazit veřejně. Seznam sekcí je v [SECTIONS.md](SECTIONS.md). Dále musí být na mobilu linka pomoci vidět bez posouvání na všech stránkách (úkol „Linka pomoci na mobilu“, viz výše).
- Veřejný web se přepne až po ověření API/adminu a přípravě produkčního obsahu. Aktuální fallback může po chybě API ukázat ukázkový článek, a u detailu to platí i po skutečné `404`, pokud slug odpovídá ukázce. Samotné zobrazení stránky tedy nedokazuje, že funguje produkční API.

## Odložené

- Angličtina a automatický překlad jsou samostatná etapa; publikování je zatím na úrovni článku, ne jazyka.
- Admin seznam nemá celkový počet z API; čte po 100 položkách pro každý stav. Při růstu zvážit běžné stránkování.
- Odložené je také obnovení přihlášení bez ztráty rozepsaného formuláře; při selhání obnovy session se dnes přesměruje na `/login`.
- Admin: úvodní stránka `/` má jen nadpis; přesměrování na články, nebo jednoduchý přehled (backlog v [00-pracovni-postup.md](00-pracovni-postup.md)).
- Admin: toasty nejsou vyzkoušené se skutečnou čtečkou obrazovky (VoiceOver, NVDA); ověřeno jen ARIA strukturou a klávesnicí v Playwright.
- [Otevřené otázky](03-otevrene-otazky.md) evidují zbývající produkční otázky a možná rozšíření Aktualit. Kroky nasazení jsou v [postupu pro Railway](../../deploy/railway/README.md).

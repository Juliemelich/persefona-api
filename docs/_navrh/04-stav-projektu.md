# Persefona — stav projektu

Aktualizováno: 2027-01-02

Pracovní postup (větve, commity, předání) popisuje [00-pracovni-postup.md](00-pracovni-postup.md).

## Repozitáře

Stav k 2027-01-02 (začátek úkolu 21): ve všech třech repech je lokální `main` shodný s `origin/main` a pracovní strom byl čistý.

- `persefona-api`: `main` na `ba76b76` (sloučený úkol 20).
- `persefona-webapp`: `main` na `49dd73d` (sloučený úkol 20).
- `persefona-admin`: `main` na `61416a7` (sloučený úkol 20).
- Obsahová část fáze 1 (úkoly 5–8) je hotová a sloučená.
- Úkol 11 (`feat/i18n-foundation`) je sloučený ve všech třech repech.
- Úkol 12 (`feat/contacts-page`) je sloučený ve všech třech repech (API `784c5ec`, web `8cc7d3d`, admin `c40ba3d`).
- Úkol 13 (`feat/safe-chat-entry`) je sloučený ve webu i v API repu (API `1d7b35c`, web `4efbfa0`).
- Úkol 14 (`feat/pages-documents`) je sloučený ve všech třech repech (API `3e093f2`, web `327be3d`, admin `8ec4a02`).
- Úkol 15 (`feat/recognizing-violence`) je sloučený ve všech třech repech (API `822c0df`, web `8f776bf`, admin `33f3185`).
- Úkol 16 (`feat/editable-services`) je sloučený ve všech třech repech (API `7ae074f`, web `7c7dac2`, admin `7124238`).
- Úkol 16b (`chore/test-database`), jen `persefona-api`, je sloučený (`a0546a6`).
- Úkol 17 (`feat/education-page`) je sloučený ve všech třech repech (API `e7b32fa`, web `357f962`, admin `6a7f94c`).
- Úkol 18 (`feat/media-items`) je sloučený ve všech třech repech (API `ff6bc9a`, web `fd4706d`, admin `b51f290`).
- Úkol 19 (`feat/english-pages`) je sloučený ve všech třech repech (API `0eded2e`, web `3a628c4`, admin `d516f56`).
- **Úkol 20** (`chore/web-admin-leftovers` ve všech třech repech) je sloučený ve všech třech repech.
- Větev `wip/admin-courses` v `persefona-api` (jen na GitHubu, commit `04c6981`) je převzatá do úkolu 5, který je sloučený; uživatelka ji může smazat.
- Inventura sekcí webu [SECTIONS.md](SECTIONS.md) je na `main` (`docs/sections-analysis`), podklad pro výběr sekcí editovatelných z adminu. Rozhodnutí z 2026-12-18 jsou zapsaná ve sloupci „Editovatelné?“ a v kap. 8.2, plán úkolů (opravy webu → základ vzhledu adminu → návrh modelu a API pro fázi 1 → kurzy, Kdo jsme, výroční zprávy, projekty) v kap. 9.
- **Úkol 21** (`chore/railway-staging` ve všech třech repech) je hotový a čeká na push, pull requesty a sloučení. Na Railway zatím nic neběží.

## Úkol 21: Testovací provoz na Railway (`chore/railway-staging`)

Hotovo 2027-01-02, čeká na sloučení a nasazení. Postup je v [deploy/railway/README.md](../../deploy/railway/README.md). Test poběží na firemním účtu na adresách `*.up.railway.app`, bez vlastní domény.

- **Admin přeposílá `/v1/*` na API** (nginx, `API_UPSTREAM`), takže cookies patří adrese adminu a přihlášení nezávisí na doméně. Stejně to bude v ostrém provozu. `PUBLIC_API_BASE_URL` adminu je jeho vlastní adresa; lokální vývoj se nemění.
- **API:** `STAGING` (noindex, seedy mimo lokální databázi), `TRUST_PROXY` (omezení pokusů o přihlášení podle `X-Real-IP`), log požadavků bez IP. Seedy jsou v obrazu a v testu zakládají jen koncepty se značkou, i články, které lokální seed publikuje.
- **Web:** `STAGING`, `STAGING_USER` a `STAGING_PASSWORD` zamknou web heslem a zakážou indexaci. Bez hesla je vidět stránka s linkou pomoci a Rychlým odchodem. Statické soubory (styly, skripty, obrázky webu) heslo nechrání. Node v obrazu má pevnou verzi.
- **Admin:** hlavička noindex vždy, log bez IP.
- **Omezení testu:** jen jeden účet do adminu (`bootstrap-admin`), zapomenuté heslo nejde obnovit.
- **Pracovní texty:** API odmítne zveřejnit `[PRACOVNÍ TEXT]` i `[WORKING DRAFT]` nově také u článků, kurzů a roků podpory. U roku kontroluje i projekty a jejich poskytovatele; stejně se hlídá uložení toho, co už na webu je. Admin řekne česky, kde značka je. Tyto sekce nemají anglickou verzi.
- **Ověřeno** na dočasných kontejnerech s `ENV=production`: migrace, první účet, všechny seedy, přihlášení, obnova a odhlášení přes admin v Chromiu, nahrání obrázku a PDF 29 MiB, nová privátní adresa API bez restartu adminu, podvržená hlavička. **Neověřeno:** skutečný Railway Bucket, chování proxy Railway k `X-Real-IP` a Safari (kroky v postupu).
- **Pořadí nasazení:** API, potom web a admin. Nový obraz adminu bez `API_UPSTREAM` nenaběhne.

## Úkol 20: Resty webu a adminu (`chore/web-admin-leftovers`)

Hotovo 2026-12-30, sloučeno. API se nemění.

**Admin:**

- **Neuložené změny:** na odchod se ptají všechny formuláře a obrazovky pořadí (`LeaveGuard`), i s vybraným, ještě nenahraným obrázkem; stejně se ptá tlačítko „Odhlásit se“. Vypršené přihlášení se nikdy neblokuje. Každý formulář je v tabulce testu `leave-guard.svelte.spec.ts`.
- **Slova:** všude „Zveřejnit“ a „Zveřejněno“. Starší zápisy v tomto dokumentu ještě mluví o „Publikovat“.
- **Odkaz „Zpět na…“** nad nadpisem je tlačítko se šipkou, 44 px vysoké, na všech detailech.
- **Neúplné datum nebo čas** se neuloží jako prázdné, u pole se ukáže chyba: konec i začátek projektu, platnost stránky, datum výstupu, datum souhlasu, časy úředních hodin. Stejně tak rok na Kdo jsme, když v poli není číslo (např. „2025e“).
- **Seznamy** (všech deset) jsou při šířce seznamu pod 720 px karty, jinak tabulka. Karty jsou na telefonu, tabletu i na 1024 px, kde část okna zabírá menu.
- **Favicon** stejná jako na webu (provizorní, do dodání ikony z grafického manuálu).

**Web:**

- **Odkaz zpět na `/informace/<slug>`** vede na pevné místo podle umístění: jen `help_violence` nebo obě záložky na `/jak-pomahame`, jen `help_anger` na `/jak-pomahame?sluzba=vztek`, jen `education` na `/vzdelavani`, vše ostatní včetně výpadku na `/informace`.
- **Patička:** čtyři sloupce až od 1024 px, na tabletu dva. Telefony a e-maily jsou 44 px vysoké (dřív 23 px, porušení WCAG 2.5.8).
- **`/prohlaseni-o-pristupnosti`** má text v kódu a je v sitemapě. **Text potvrzuje organizace** (K11, [03](03-otevrene-otazky.md), otázka 15).
- **Rychlý odchod** funguje od prvního vykreslení stránky; dřív kliknutí čekalo na načtení JavaScriptu webu. Je to skutečný odkaz, takže odejde i s vypnutým JavaScriptem; Zpět pak ale vede na opuštěnou stránku a trojí Escape nefunguje. Totéž platí pro `error.html`. Říká to věta na `/jak-skryt-navstevu` a `/en/hide-your-visit`, vidět je jen s vypnutým JavaScriptem.
- **Lišta s linkou pomoci** je pro čtečky pojmenovaná oblast „Linka pomoci a Rychlý odchod“ (anglicky „Helpline and quick exit“). Vzhled ani chování se nezměnily.
- **Měření 2026-12-30:** axe 4.14.1 na 16 českých adresách a šířkách 320, 768 a 1280 px bez porušení WCAG i bez doporučení. Kontrast textu na fotkách a přechodech, který axe neumí posoudit, je změřený z vykreslených bodů: nejméně 4,61 : 1, u velkých nadpisů 3,32 : 1.

## Úkol 19: Anglické stránky (`feat/english-pages`)

Hotovo 2026-12-29 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 2, sloučeno. Všech šest anglických stránek existuje. **Angličtina zůstává vypnutá** a žádné výchozí nastavení ji nezapíná.

**Podmínky zapnutí** (`PUBLIC_ENGLISH_ENABLED=true` v produkci), všechny musí platit:

1. Organizace odpověděla na **K18** ([03](03-otevrene-otazky.md), otázka 22): mluví někdo na lince anglicky a kdy. Podle odpovědi se na web doplní jedna ze tří připravených vět (06, kap. 2.6); dnes na webu není žádná.
2. Organizace **schválila anglické texty** a zkontroloval je člověk s odbornou angličtinou, právní pojmy právnička.
3. Překlady Kdo jsme a služeb jsou v produkčním adminu bez značky a zveřejněné. Bez nich stránky fungují, ale místo textu mají větu s odkazem nebo telefonem.

Co je hotové:

- **Web:** úvod `/en` (stejná komponenta jako `/`, bez Aktualit), sjednocená britská angličtina a kratší meta popisy, sitemapa a `hreflang` jen pro existující překlady, EN na stránkách bez překladu vede na `/en` a říká to. `/en/how-we-help` ukazuje anglická PDF a jeden odkaz na české dokumenty.
- **Web, obě jazykové verze:** karta na úvodu má dobu linky jen u linky pomoci; chybová stránka uvádí telefon s dobou; krok „Ozvete se“ už nenabízí formulář, který neexistuje. Nová statická `src/error.html` s linkou a Rychlým odchodem pro případ, že se nevykreslí ani chybová stránka; je dvojjazyčná i s vypnutou angličtinou a na `/en` nevede.
- **API a admin:** značky `[PRACOVNÍ TEXT]` a `[WORKING DRAFT]` se odmítají obě v obou jazycích (06, kap. 1.2). Předtím šel zveřejnit překlad s českou značkou.
- **Obsah:** v lokální databázi jsou přes API opravené anglické koncepty tří služeb, seed má stejné texty. Nic není zveřejněné.
- **K ověření se zapnutím chatu:** název „Privacy & Security“ ve Firefoxu odpovídá nápovědě Mozilly k 2026-12-29, celý postup je ale potřeba projít se skutečnou adresou chatu (K9).

## Úkol 18: Mediální výstupy (`feat/media-items`)

Hotovo 2026-12-29 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 9, sloučeno. Skutečný seznam výstupů a kdo ho bude udržovat, dodá organizace (K17, [03](03-otevrene-otazky.md), otázka 21); do té doby je sekce skrytá.

- **API (hotovo):** migrace `000015`, veřejné `GET /v1/media`, správa v `/v1/admin/media`, `make seed-media`. Jen odkazy s `https`, žádný obrázek ani text článku. Podrobnosti v README.
- **Web (hotovo):** sekce „Mluvíme o tom i jinde“ na `/aktuality` je z API, vymyšlená ukázková data jsou smazaná a výjimka v `placeholder-imports.test.ts` zrušená. Nad seznamem stojí věta, že odkazy vedou mimo web a Rychlý odchod tam nefunguje. Bez zveřejněného záznamu sekce není, při výpadku zůstane nadpis s větou o nenačtení.
- **Admin (hotovo):** položka „Mediální výstupy“ pod Články, jeden seznam a jeden formulář. „Zveřejnit“ uloží a zveřejní najednou, „Vyzkoušet odkaz“ otevře jen adresu, která projde kontrolou tvaru. Před stažením nebo smazáním posledního zveřejněného výstupu admin varuje, že z webu zmizí celá část; odchod s neuloženými změnami se ptá.
- **Obsah:** v lokální databázi jsou jen tři testovací koncepty se značkou `[PRACOVNÍ TEXT]`, zveřejněný není žádný.
- **Pořadí nasazení:** API s migrací `000015` musí běžet dřív než nový web, jinak sekce médií hlásí nenačtení.

## Úkol 17: Vzdělávání (`feat/education-page`)

Hotovo 2026-12-29 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 8, sloučeno. **Žádná zpětná vazba se nezveřejní, dokud organizace neodpoví na K15** ([03](03-otevrene-otazky.md), otázka 19); „Jak kurzy probíhají“ čeká na potvrzení podmínek (K16, otázka 20).

- **API (hotovo):** migrace `000014`; stránka s konceptem a fotkou (`/v1/education-page`), zpětné vazby (`/v1/course-feedbacks`), `make seed-education`. Odvolání souhlasu řádek skutečně smaže, audit nese jen názvy polí. Změna citace, podpisu nebo kurzu potřebuje v témže požadavku nové potvrzení (`confirm_consent`); bez něj koncept potvrzení ztratí a zveřejněný záznam se neuloží. Hlídá to API, admin zaškrtnutí navíc ruší hned při psaní. Podrobnosti v README.
- **Web (hotovo):** fotka, „Jak kurzy probíhají“ a zpětné vazby jsou z API, vymyšlené ukázkové citace jsou smazané. Nezveřejněný obsah se vynechá beze zprávy, dokumenty mají pak vlastní sekci. Při výpadku zůstanou nadpisy s větou o nenačtení, fotka se vynechá.
- **Admin (hotovo):** skupina menu „Vzdělávání“ s položkami Kurzy, Texty stránky a Zpětné vazby. Odvolání je jedno tlačítko „Odvolat souhlas a smazat“, „Stáhnout z webu“ je jen dočasné skrytí. Titulek stránky nese jen číslo záznamu, aby citace nezůstala v historii prohlížeče.
- **Obsah:** v lokální databázi jsou jen čtyři pracovní texty jako koncept, bez fotky a bez zpětných vazeb.
- **Pořadí nasazení:** API s migrací `000014` musí běžet dřív než nový web, jinak „Jak kurzy probíhají“ a zpětné vazby hlásí nenačtení.

## Úkol 16b: oddělená testovací databáze (`chore/test-database`)

Hotovo 2026-12-29, jen API repo, sloučeno. Žádný test nečte ani nezapisuje vývojová data. Postup a pojistky jsou v README, „Integration tests“.

- **PostgreSQL:** databáze `persefona_test` ve stávajícím kontejneru, založí ji `make test-db` (volá ho `make test-integration`), migrace pouští testy samy. Databázi, jejíž název nekončí na `_test`, testy odmítnou. Testy s databází na sebe čekají, takže se neovlivňují.
- **Valkey:** testy používají databázi 1, API databázi 0. **Garage** testy nepoužívají.
- **`make test-db-reset`** smaže a znovu založí jen `persefona_test`; spouští se ručně po přerušeném běhu.
- Chybějící nastavení nebo zbytky dat test shodí, dřív se potichu přeskočil.
- **Lint** kontroluje i integrační testy, obě starší chyby jsou opravené.
- **Ověřeno:** počty řádků, otisky obsahu všech 21 tabulek a hodnoty všech 13 sekvencí vývojové databáze jsou před dvěma běhy `make test-integration` a po nich stejné. Testy projdou i nad prázdnou databází jen s migracemi, žádný se nepřeskočil. `make test` projde i se zablokovanými porty PostgreSQL, Valkey a Garage.

## Úkol 16: Služby (`feat/editable-services`)

Hotovo 2026-12-28 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 7, sloučeno do `main`. **Texty služeb musí před zveřejněním schválit organizace** (K13, body k ověření jsou v [03](03-otevrene-otazky.md), otázka 17).

**Web místo karet ukazuje větu s telefonem,** dokud redakce služby nezveřejní: všech šest je v konceptu se značkou a texty v kódu webu už nejsou. Na novém prostředí je potřeba migrace `000013`; `make seed-services` je jen pro lokální databázi.

- **API:** migrace `000013` (služby a překlady), veřejné `GET /v1/services`, správa v `/v1/admin/services` včetně angličtiny a pořadí po skupinách, `make seed-services`. Podrobnosti v README.
- **Web:** karty i počty v záložkách jsou z API, detail je v dialogu nad stejnou adresou, bez JavaScriptu přímo v kartě. Prázdná záložka i výpadek mají větu s telefonem příslušné skupiny.
- **Společný základ dialogů** (`DetailDialog.svelte`) pro kurzy a služby. Po Rychlém odchodu s otevřeným okénkem se Zpět nevrátí na okénko. **Vpřed v prohlížeči na web vede dál**, to prohlížeče odstranit nedovolí. V Safari utíkal fokus z okénka na stránku pod ním a u služeb se klávesou Tab nedalo dostat k telefonu ani Rychlému odchodu v okénku; opraveno ve společném základu.
- **Admin:** položka „Služby“: seznam po záložkách webu, jeden formulář pro oba jazyky, „Zveřejnit“ jedním kliknutím, samostatná obrazovka pořadí. Před odchodem s neuloženými změnami se admin zeptá.

## Úkol 15: Jak poznám násilí (`feat/recognizing-violence`)

Hotovo 2026-12-28 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 6, sloučeno. **Text musí před zveřejněním schválit organizace** (K14, body k ověření jsou v [03](03-otevrene-otazky.md), otázka 18).

- **API:** `make seed-pages` naplní i systémovou stránku „Jak poznám násilí“ pracovním textem se značkou `[PRACOVNÍ TEXT]` (`cmd/seed-pages/recognise-violence.html`), jen dokud je prázdná. Endpointy, migrace ani kontrakt HTML se nemění.
- **Web:** `/jak-poznam-nasili` ukazuje text z adminu, nad ním obsah složený z nadpisů H2 a pod ním výzvu z kódu (`Zavolat`, `Napsat`, `Skrýt návštěvu`, `Zvládání vzteku`). Kotvy jsou jen čísla (`#cast-7`). Odkaz z úvodu „Jak poznám násilí?“ zůstal beze změny.
- **Bez textu není chybová stránka:** nezveřejněný text i výpadek API ukážou krátkou větu, linku a „Napsat online“ (stav `200`). Nezveřejněná stránka má `noindex`, v sitemapě je jen zveřejněná.
- **Odkazy na vlastní web v textu:** kontrakt HTML nezná relativní odkazy, v textu je proto celá adresa `https://www.persefona.cz/…` a web ji na této stránce převede na relativní. Kdyby se doména změnila, je potřeba upravit `src/lib/recognizing-violence.ts`.
- **Admin:** stránka je znovu v seznamu, nejde smazat a dialog stažení říká, že na adrese zůstane věta s linkou.
- **Tísňová čísla** na stránce nejsou, čeká se na K20.

## Úkol 14: stránky a knihovna dokumentů (`feat/pages-documents`)

Hotovo 2026-12-28 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 5, sloučeno. **Obsah zatím chybí:** všech šest dokumentů organizace je jen osnova v konceptu (K10). Rozhodnutí z 2026-12-28 jsou tamtéž, kap. 5.7.

**Část A, API: hotovo 2026-12-28.**

- **Srovnání HTML při uložení** ve všech profilech `internal/richtext`: neuzavřené značky se uzavřou, chybně vnořené opraví. Opakuje se, dokud se text mění, nejvýš pětkrát; pak API uložení odmítne chybou u pole. **Uložené texty se hromadně nemění**, srovnají se při dalším uložení. Všech 16 textů v lokální databázi už v pořádku je (ověřeno jen čtením).
- **Stránky, dokumenty a umístění** (`internal/pages`, migrace `000012`), endpointy a pravidla jsou v README. Značka `[PRACOVNÍ TEXT]` blokuje publikaci v názvu, perexu a textu stránky a v názvu dokumentu. **Obsah PDF se nekontroluje**, upozorní na to admin.
- **`make seed-pages`** (jen lokálně) založí šest dokumentů organizace jako koncepty se značkou a osnovou nadpisů, bez právního textu.

**Část B, web: hotovo 2026-12-28.**

- **`/informace`** (seznam z umístění `legal`; prázdný má neutrální větu a `noindex` a není v sitemapě) a **`/informace/<slug>`** (`404` pro nepublikovanou stránku, `503` při výpadku). Nová dynamická cesta: větev `preview` pro ni potřebuje `entries`.
- **Seznamy dokumentů** (`DocumentList.svelte`) jsou i na Vzdělávání a v každé záložce Jak pomáháme zvlášť. Na Jak pomáháme se při výpadku nebo pomalém API vynechají beze zprávy, na Vzdělávání zůstane nadpis s větou o nenačtení.
- **Patička:** přibyly „Dokumenty“. Odkaz na zásady zpracování osobních údajů **zapne konstanta `PRIVACY_POLICY_PUBLISHED`** v `site.ts`, až bude stránka publikovaná (podmínka spuštění).
- **Úklid prázdných stránek:** situace a `/podporte-nas` se přesměrují dočasně (`307`), `/projekty`, `/vyrocni-zpravy` a stará adresa zásad trvale (`308`), `/dobrovolnictvi` a `/pro-odborniky` neexistují (`404`). Odkazy webu vedou rovnou na cíl, hlídají to `removed-addresses.test.ts` a `e2e/information-pages.test.ts`. Prázdná zůstává `/prohlaseni-o-pristupnosti` (K11); `/jak-poznam-nasili` má obsah od úkolu 15.
- **„Podpořte nás“, „Darovat“ a „Chci podpořit“** vedou na `/kontakty#dary`. Dokud je `DONATION_ACCOUNT` prázdný, sekce s dary na stránce není a odkaz skončí nahoře na Kontaktech.

- **U PDF** stojí věta, že v něm není Rychlý odchod, s odkazem „Jak je potom smazat“ na `/jak-skryt-navstevu#cast-4`. Seznamy jsou zatím jen na českých stránkách; anglický cíl `#part-4` je připravený v `i18n/routes.ts` pro úkol 19.

**Část C, admin: hotovo 2026-12-28, přepracováno po uživatelském testu.** První podoba (tři obrazovky Stránky, Dokumenty, Umístění) byla pro redakci příliš složitá. Schválený nový postup je v 06, kap. 5.7:

- **Jedna položka menu „Stránky a dokumenty“** se společným seznamem. Dokument i stránka mají jeden formulář včetně PDF, příloh a míst na webu; „Zveřejnit“ uloží a publikuje všechno najednou, i přílohy stránky.
- **„Změnit pořadí“** je samostatná malá obrazovka se šipkami.
- **API:** umístění `help` se rozdělilo na `help_violence` a `help_anger` (úprava migrace `000012`, která není v `main`) a přibylo `PUT …/{id}/placements` pro stránku i dokument. **Kdo už má `000012` spuštěnou, musí ji vrátit a spustit znovu;** přijde jen o stránky a dokumenty, audit zůstane.
- **„Jak poznám násilí“** byla v adminu skrytá, dokud web její text neukazoval; vrátil ji úkol 15.
- Kontrolní seznam upozorňuje, že server obsah PDF nečte, takže nenajde osobní údaje ani pracovní verzi. Podnadpis H3 před prvním H2 ukáže varování. Systémové stránky nejdou smazat, použitý dokument také ne; stažení z webu vyjmenuje místa, odkud odkaz zmizí.
- **Při stažení i smazání zveřejněné stránky** dialog nabízí předem zaškrtnuté „Stáhnout z webu i přílohy“; přílohy použité i jinde vyjmenuje a nechá na webu.
- Všechny nové hlášky API mají český překlad, i hláška o neopravitelném formátování u článků, Kdo jsme a Kontaktů.

## Úkol 13: bezpečné psaní online (`feat/safe-chat-entry`)

Hotovo 2026-12-28 podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 4, sloučeno do `main`. Jen web, v API repu jen dokumentace. **Texty obou stránek musí před spuštěním schválit organizace** (K9), hlavně část o sledovaném zařízení.

- **`/napsat-online` a `/en/write-to-us`** (angličtina za vypínačem): sdílené zařízení, e-mail, telefon a kontakt pro zvládání vzteku. U každé cesty stojí, co po sobě zanechá, s odkazem na návod.
- **`/jak-skryt-navstevu` a `/en/hide-your-visit`:** Rychlý odchod, anonymní okno, historie, soubory a PDF, chat (skrytá část), e-maily, hovory, sledované zařízení. Kroky pro jednotlivé prohlížeče jsou v `<details>`: fungují bez JavaScriptu a nic nepřidají do historie. Kotvy jsou neutrální a pevné, `#cast-1` až `#cast-8` (anglicky `#part-…`); skrytá část 5 číslování nemění.
- **Chat je vypnutý:** `CHAT_URL` v `site.ts` je prázdné a web se o chatu nikde nezmiňuje. Adresu smí použít jen `WriteToUs.svelte`, hlídá to test; ostatní texty se řídí příznakem `CHAT_ENABLED`. `CHAT_HOURS` je `null`, dokud organizace nepotvrdí dobu odpovědi.
- **Podmínky zapnutí chatu:** 1. K8 (citlivé údaje), 2. adresa a nastavení podle K9 a 06, kap. 4.4, 3. prohlédnout skutečnou stránku chatu v nástrojích prohlížeče a **znovu ověřit kroky pro mazání dat webu** v části 5; pro Edge a iPhone zatím chybí.
- **Opravené tvrzení o Rychlém odchodu:** popisek pro čtečky sliboval, že stránka „nezůstane v historii prohlížeče“. Není to pravda, ověřeno v Chromiu: `location.replace` nahradí jen aktuální krok pro tlačítko Zpět, všechny navštívené adresy v historii zůstanou a Zpět může vést na předchozí stránku webu. Opraveno ve slovnících, v komentáři `app.html` a v docs/02 webu.
- **Návody** vycházejí z nápovědy výrobců k 2026-12-28. Ručně zbývá ověřit: smazání jedné stránky v Safari na Macu a v Edgi, smazání souboru v aplikaci Soubory na iPhonu, „Vymazat data pro konkrétní stránky“ ve Firefoxu a anglický název „Select Websites“ v Safari na iPhonu. Prohlížeče se mění, návody je vhodné projít aspoň jednou ročně.

## Úkol 12: kontakty a navigace (`feat/contacts-page`)

Hotovo 2026-12-28 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 3, sloučeno. **Stránka zatím nemá obsah od organizace** (K12): úřední hodiny, cesta, terénní služby ani účet pro dary na webu nejsou vidět, dokud je někdo nezadá.

- **API:** migrace `000011` (`contacts_page` s jedním řádkem a `contacts_page_translations`), veřejné `GET /v1/contacts-page`, admin `GET`/`PATCH` a překlad `PUT`, `DELETE`, `publish`, `unpublish`. Nový profil HTML „text se seznamy“ (`richtext.SanitizeListHTML`). Audit `contacts_page_updated` a události překladu.
- **Angličtina Kontaktů odpovídá vždy `200`:** hodiny jsou společné, nepřeložená cesta a terénní služby se vynechají a poznámka k hodinám se bez aktuálního překladu pošle česky (`office_note_language`), aby nikdo nepřehlédl, že je zavřeno.
- **Značka `[PRACOVNÍ TEXT]`:** API ji odmítne v českých polích Kontaktů i Kdo jsme, protože nemají koncept (06, kap. 1.2).
- **Web:** `/kontakty` a `/en/contacts` (za vypínačem). Telefony, e-maily, adresa, odkaz na mapu (`MAP_URL`, OpenStreetMap) a účet (`DONATION_ACCOUNT`, zatím prázdný, sekce se nevykreslí) jsou v `site.ts`. Při výpadku API zmizí jen editovatelné části. „Kurz na míru“ vede na `/kontakty#vzdelavani`.
- **Navigace:** pátá položka Kontakty; řádková navigace zůstala od `lg`, přesun na `xl` nebyl potřeba. Měření v 06, kap. 3.4. „Potřebuji pomoc“ je na mobilu vždy jen jednou: na světlé české hlavičce od 360 px v řádku, níž v menu.
- **Admin:** stránka Kontakty se záložkami Česky a English. Hodiny jako řádky den, od, do; pořadí řádků určuje API.
- **Ověřeno:** kontroly všech rep, vizuálně 320, 375, 768 a 1280 px včetně krajních hodnot, řetězec admin → API → web (cs i en) → audit. Lokální obsah je vrácený na prázdný.
- **Čeká na schválení:** nové texty v kódu (výpis v závěrečném reportu úkolu).

## Úkol 11: základ angličtiny (`feat/i18n-foundation`)

Hotovo 2026-12-27 ve všech třech repech podle [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 2, sloučeno. Angličtina je na webu **vypnutá** (`PUBLIC_ENGLISH_ENABLED`); podmínky zapnutí jsou u úkolu 19. Postup, jak přidat překlad další sekce, je v `CLAUDE.md` každého repa.

- **API:** balíček `internal/translation` (jazyky, stav, `source_hash`, značka `[WORKING DRAFT]`, anglický zápis čísel), migrace `000010` (`about_page_translations`), `?lang=en` u `GET /v1/about-page` a `/v1/annual-reports`, admin `PUT`, `DELETE`, `publish` a `unpublish` na `/v1/admin/about-page/translations/en`. Audit `translation_updated`, `translation_published`, `translation_unpublished`, `translation_deleted`. Text se značkou nejde publikovat ani uložit do publikovaného překladu. Nová fotka anglický popis vymaže.
- **Web:** typované slovníky `src/lib/i18n/messages/`, mapa adres `routes.ts`, `<html lang>` v `hooks.server.ts`, společné rozvržení v obou jazycích, `/en/about-us`, přepínač bez cookie a bez přesměrování, `hreflang` a canonical. Bez vypínače je `/en/…` česká `404` a přepínač se nezobrazí.
- **Admin:** na Kdo jsme záložky „Česky“ a „English“ se stavem překladu (chybí, koncept, publikováno, k aktualizaci). U každého pole je český originál jen ke čtení. Překlad se ukládá, publikuje, stahuje a maže zvlášť. Po změně češtiny hláška „Český text se změnil, zkontrolujte překlad.“; uložení beze změny překlad potvrdí. Překlady popisků, které v češtině zanikly, admin před uložením ukáže.
- **Odkazy na nepřeložené stránky** vedou z anglického rozvržení na češtinu a mají „(in Czech)“. Které anglické stránky existují, určuje `READY_PAGES` v `routes.ts`; dnes jen `/en/about-us`. Na stránkách bez protějšku je volba EN neaktivní s vysvětlením, dokud nebude hotové `/en` (úkol 19).
- **Pracovní překlad Kdo jsme** je jen v lokální databázi jako koncept se značkou u každého pole. Do produkce se zadá v adminu. Čeká na kontrolu člověkem s odbornou angličtinou (K18).
- **Přepínač a navigace (úprava před pushem):** segmentované „CZ | EN“ na stejném místě hlavičky od 768 px, níž nahoře v menu, vždy i v patičce. Menu i patička mají v obou jazycích stejné položky. Světlá hlavička má pod 1024 px menu jako tmavá. Měření a rezerva pro pátou položku (úkol 12): 06, kap. 3.4.
- **Opraveno cestou:** dlouhé slovo v popisku údaje na Kdo jsme roztahovalo stránku do šířky, i v češtině.
- **Ověřeno:** API `make lint`, unit i integrační testy, `make generate-docs`; web `format`, `lint`, `check`, `build`, 145 testů Vitest a 121 testů Playwright; admin `lint`, `check`, `build`, 549 testů Vitest a 2 testy Playwright. Vizuálně 320, 375, 768 a 1280 px včetně krajních hodnot. Řetězec admin → API → web → audit (koncept, odmítnutá publikace se značkou, publikace, změna češtiny, potvrzení, stažení); české texty jsou vrácené, liší se jen `updated_at`.

## Úkol L: Linka pomoci na mobilu (`fix/mobile-helpline`)

Hotovo 2026-12-27, sloučeno. Jen web, v API repu jen dokumentace. Podmínka spuštění „linka pomoci vidět bez posouvání“ je tím splněná.

**Rozhodnutí:** varianta A, pruh `CrisisBar` na všech stránkách včetně chybových, přilepený nahoře i při posouvání. Zamítnuto: telefon v hlavičce (s pátou položkou a přepínačem se na 1280 px nevejde, chybí 72 px) a linka nad nadpisem v heru (kopie na každé stránce). Návrh ve Figmě není.

- **Pruh je jediné místo linky pomoci pro celý web.** Hery ji už nenesou. Na úvodu zůstává karta se dvěma telefony, protože rozlišuje dvě situace; na 1280 × 800 px jsou obě čísla dál vidět (743–787 px).
- **Výška** 72 px do 639 px, od 640 px 56 px (`--crisis-bar-height` v `app.css`). Telefon i Rychlý odchod mají cíl 44 px a nelámou se ani na 320 px. „Zdarma a anonymně“ je v pruhu od 1024 px.
- **Poloha telefonu** je na všech stránkách a rozměrech stejná: 6–50 px od horního okraje, nezávisle na délce názvů (článek 300, kurz 120 znaků).
- **Kontrast:** číslo a text Rychlého odchodu 16,34:1, popisek a doba 10,79:1, okraj Rychlého odchodu 4,35:1 (dřív 2,66:1).
- **Fokus a kotvy (WCAG 2.4.11):** `scroll-padding-top` stránky se počítá z výšky pruhu. Nové sekce s kotvou (např. pojmy v úkolu 15) vlastní `scroll-margin` nepotřebují.
- **Dialog detailu kurzu** začíná pod pruhem; Rychlý odchod, telefon i trojí Escape fungují i s otevřeným dialogem. Klávesnice zůstává uvnitř dialogu, cestou ven je trojí Escape.
- **Test** `e2e/crisis-bar.test.ts` (86 testů s `homepage.test.ts`, falešné API v `e2e/fake-api.mjs`, bez databáze): `npx playwright test`. V CI neběží.
- **Navigace:** přesunem Rychlého odchodu do pruhu se v tmavé hlavičce uvolnilo 200 px, viz poznámka v [06](06-navrh-faze-2.md), kap. 3.4.

## Úkol 9: podmínka spuštění (`fix/launch-placeholders`)

Hotovo 2026-12-27, sloučeno. Jen web, v API repu jen dokumentace.

- **Časový limit:** každý požadavek klienta API na webu končí po 3 s včetně čtení těla (`REQUEST_TIMEOUT_MS`). Vypršení se chová jako výpadek API: sekce s neutrální větou nebo bez vykreslení, detail článku a kurzu `503`.
- **Souběžné načítání:** Kdo jsme, Vzdělávání, Aktuality a sitemap načítají sekce najednou. Změřeno na produkčním buildu proti API, které neodpovídá: stránky se načtou za 3,1–3,5 s, stránka bez dat z API hned.
- **Aktuality jen z API:** `placeholder-articles.ts` je smazaný. Úvod: bez článků se blok novinek nevykreslí, při chybě nadpis a neutrální věta. `/aktuality`: „Zatím tu nic nového nemáme.“, při chybě „Seznam se teď nepodařilo načíst…“. Detail: `404` jen při skutečném `404` z API, jinak `503`. Dlouhá slova v článcích se zalamují.
- **Stub `sponsors`** je smazaný (endpoint, typ, registrace).
- **Ukázková data:** zbylé ukázkové zpětné vazby smazal úkol 17 a mediální výstupy úkol 18. `placeholder-imports.test.ts` už žádnou výjimku nemá.
- Linka pomoci je na úvodu, `/aktuality` i detailu ve všech stavech (data, prázdno, vypnuté i zaseknuté API). Viditelnost na mobilu vyřešil úkol L.

## Úkol 10: návrh fáze 2 (`docs/phase-2-design`, sloučeno do `main`)

Návrh v [06-navrh-faze-2.md](06-navrh-faze-2.md), **schválený 2026-12-27**; z něj jsou hotové úkoly 11 až 13. Obsah: angličtina pro šest stránek (`/en/…`, překlady v samostatných tabulkách, tabulky fáze 1 se nemění), kontakty a pátá položka navigace, bezpečný vstup do chatu Smartsupp, stránky a dokumenty se sdílenou knihovnou PDF, pojmy (pracovní texty v příloze A), služby, Vzdělávání se zpětnými vazbami, mediální výstupy a rozdělení na úkoly 11–19. Rozhodnutí U13–U28 (všude varianta a)) jsou zapsaná v 06, kap. 13.1; otázky K8–K20 čekají na organizaci ([03](03-otevrene-otazky.md), 12–24).

- **Pořadí úkolů:** 9 → Linka pomoci na mobilu → 11 → 12 → 13 → 14 → 15 → 16 → oddělená testovací databáze (16b, viz výše) → 17 → 18 → 19.
- **Nejdřív vyřešit K8:** smlouva Smartsupp vylučuje zvláštní kategorie osobních údajů. Bez posouzení web chat nenabídne.
- **Změřeno:** pátá položka navigace se na tmavou hlavičku mezi 1024 a 1279 px nevejde (chybí 89 px).
- **Úkol 9 „Podmínka spuštění“ se zmenšil** na Aktuality bez ukázek a smazání stubu `sponsors` a přibyl v něm časový limit klienta API; zpětné vazby a média převzaly úkoly 17 a 18 (obě hotové).
- **Splněný požadavek organizace:** statistiky na Kdo jsme mají volitelné popisky a čísla (0 až 8 údajů), ověřeno v kódu.

## Úkol 8: projekty a roky podpory (`feat/support-years`, sloučeno do `main`)

Hotovo ve všech třech repech podle [05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 1 a 5, s úpravami schválenými po částech A a B; sloučeno do `main` (API `06c01c2`, web `cf413d5`, admin `0d63b1b`).

- **Rozhodnutí v úkolu:**
  - rok podpory smí být **2005 až příští rok**: 2005 je dřívější z obou možných let založení (otázka K7) a nesmí blokovat zadání starších grantů;
  - **publikovaný rok bez projektů** se na webu nezobrazí (veřejné API ho vynechá). Prázdné složení i smazání projektu jsou povolené; admin upozorní, že rok na webu není vidět;
  - **výzva „Chci podpořit“** pod záložkami se ukáže vždy, i bez publikovaného roku a při chybě API; její text zůstává v kódu.
- **API:**
  - migrace `000009` (`funders`, `projects`, `support_years`, `support_year_projects` s odloženou unikátností pořadí);
  - profil obrázku `logo`: PNG, WebP nebo JPEG do 5 MiB a 8000 × 8000 px. Výstup je jeden PNG s průhledností, bez ořezu a bez zvětšení, zmenšený do 760 × 384 px. Klíče `funders/<id>/<uuid>/logo.png`; `/images/*` je vydává jako `image/png`; SVG se odmítá;
  - balíček `internal/support` s endpointy podle kap. 5.4 a 5.5. Složení roku se ukládá jedním `PUT …/projects` i s pořadím; smazání projektu ho ve stejné transakci odebere ze všech let; poskytovatele s projekty nejde smazat (`409`); publikace prázdného roku vrátí `400`;
  - `PATCH` mění jen poslaná pole; `null` maže `ends_on`, `funder_id` a `logo_alt`;
  - audit podle kap. 5.7, navíc `funder_deleted` s `{had_logo}` a `support_year_deleted` s `{was_published}`;
  - lokální `make seed-support`: zástupná data z dřívějších ukázek webu jako koncepty, jen lokálně;
  - OpenAPI přegenerované; do `-d` v cíli `generate-docs` v Makefile přibyl `./internal/support`.
- **Web:**
  - `support_years_api` místo stubů `projects_api`; typ `Project` a pole `slug` a `cover_image_url` odstraněné; `placeholder-support-years.ts` smazaný;
  - loader vrací `SectionState`. Bez publikovaného roku se sekce nevykreslí, při chybě API zůstane nadpis s neutrální větou; rok bez projektů se vynechá;
  - karta projektu udrží široké logo i dlouhé slovo v šířce stránky; box se jménem místo loga roste s délkou jména.
- **Admin:**
  - skupina „Podporují nás“ v menu (Roky podpory, Projekty, Poskytovatelé); navigace se na nízkých obrazovkách posouvá;
  - **Roky podpory:** seznam se stavem, počtem projektů a varováním u publikovaného roku bez projektů. Detail roku: karta Rok (rok, úvod), karta Projekty v roce (`OrderList`, „Odebrat z roku“ s potvrzením, výběr „Přidat projekt“ s nepřiřazenými projekty, „Uložit projekty“ pošle celé složení), karta Zveřejnění (Publikovat jen s uloženými projekty);
  - **Projekty:** seznam (název, poskytovatel, období, roky); sdílený formulář `ProjectForm` (název, popis, poskytovatel přes nativní `<select>`, začátek a konec jako pole data, přehled let). Smazání s potvrzením, které vyjmenuje roky;
  - **Poskytovatelé:** seznam s náhledem loga a počtem projektů. Formulář: jméno, alternativní text, karta Logo s `UploadArea`, náhledem na bílém i šedém podkladu a varováním (ne chybou) u loga užšího než 400 px, širšího než 6 : 1 nebo vyššího než 1 : 2. Odstranění loga s potvrzením; smazání jen bez projektů;
  - všechny hlášky API balíčku `support` převedené do češtiny (`src/lib/support/support-messages.ts`);
  - `Input` umí `type="date"`; nové tokeny `--color-admin-preview-light` a `--color-admin-preview-dark`.
- **Ověřeno:**
  - API: `make lint`, `make test`, `make test-integration`, `make generate-docs` bez rozdílu; ruční kontrola loga (průhledné, velmi široké, velmi vysoké, SVG), projektu ve dvou letech, smazání projektu, `409` u poskytovatele a publikace prázdného roku;
  - web: `format`, `lint`, `check`, `build`, Vitest; Playwright na 320, 375, 768 a 1280 px s 15 roky, rokem s 8 projekty a krajními hodnotami podle kap. 5.10; výpadek API bez ukázek;
  - admin: `lint`, `check`, 496 testů Vitest; Playwright na stejných šířkách včetně klávesnice;
  - napojení admin → API → web → audit (úvod roku 2026, publikace, logo poskytovatele; audit `support_year_updated`, `support_year_published`, `funder_logo_uploaded`, `funder_logo_removed`, `support_year_unpublished`). Změny jsou vrácené a lokálně zůstala jen seedová data jako koncepty.

## Úkol 7: výroční zprávy (`feat/annual-reports`, sloučeno do `main`)

Hotovo ve všech třech repech podle [05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 1 a 4, s úpravami schválenými po částech A a B; sloučeno do `main` (API `252680b`, web `e996b96`, admin `b9ec896`).

- **API:** migrace `000008` (`annual_reports`). Balíček `internal/files`: streamovaná kontrola PDF (limit 30 MiB, dočasný soubor `0600`, sha256 cestou, signatura před zápisem zbytku, `%%EOF`, `startxref`, `/Encrypt` v traileru i ve slovníku xref proudu), brána se 2 sloty, klíče `annual-reports/<id>/<uuid>.pdf`. `GET /files/*` vydá jen soubor **publikované, nesmazané** zprávy (jinak 404) s hlavičkami podle kap. 4.6 (`inline`, neutrální název, `nosniff`, CSP, CORP, `ETag`, `304`). Pro koncepty je `GET /v1/admin/annual-reports/{id}/file` se session cookie a `Cache-Control: no-store`. Rok zprávy 1990 až aktuální rok. Endpointy a audit podle kap. 4.3–4.5 (`annual_report_deleted` s `{was_published}`), objekt se maže až po commitu. `PutStream` v úložišti. Nové proměnné `PUBLIC_FILES_BASE_URL` a volitelná `UPLOAD_TEMP_DIR` (`.env.example`, README, runbook Railway). Lokální `make seed-annual-reports` (2022–2024 jako koncepty s testovacím PDF, odmítne nelokální úložiště). Timeout nahrání 300 s podle kap. 4.6 (kap. 4.4 uvádí 120 s).
- **Web:** typ a endpoint bez PREDBEZNE, loader `SectionState`; `placeholder-annual-reports.ts` smazaný. Bez zveřejněné zprávy se sekce nevykreslí, při chybě API nadpis s neutrální větou. Karta „Starší“ skrytá, popisek karty „Otevřít“, PDF se otevírá ve stejném panelu. Věta pod textem Kdo jsme i odkaz v patičce vedou na `/kdo-jsme#vyrocni-zpravy` (typ `SectionRoutes`, `id` sekce typované); věta se nevykreslí bez zveřejněné zprávy nebo při chybě API. Na `/vyrocni-zpravy` nic neodkazuje (stránka zůstává, v sitemap není).
- **Admin:** položka Výroční zprávy v menu. Seznam (rok, stav, soubor s velikostí a odkazem „Otevřít PDF“, akce Publikovat / Stáhnout z webu / Smazat s potvrzením; Publikovat bez souboru neaktivní). Nová zpráva jen s rokem (vznikne koncept). Úprava: karta Zpráva (rok, Uložit jen při změně), karta Soubor PDF (kontrolní seznam, `UploadArea` s průběhem, nahrání hned po výběru, „Nahradit“), karta Zveřejnění (Publikovat neaktivní bez souboru s vysvětlením). „Otevřít PDF“ vede na admin adresu souboru; před otevřením nového panelu ověří session (obnoví prošlý access token). Všechny hlášky API k roku a souboru převedené do češtiny. Nápověda na stránce Kdo jsme upravená (věta se na webu ukáže jen se zveřejněnou zprávou).
- Ověřeno: API `make lint`, `make test`, `make test-integration`, `make generate-docs` bez rozdílu; web `format`, `lint`, `check`, `build`, Vitest; admin `lint`, `check`, `build`, 427 testů Vitest. PDF z `/files/*` s CSP se zobrazí v Chromiu, Firefoxu (pdf.js) a v systémovém WebKitu (WKWebView). Playwright na 320, 375, 768 a 1280 px včetně klávesnice. Napojení admin → API → web → audit ověřené na zprávě 2021 (vytvoření, nahrání, publikace, zobrazení na webu, smazání; audit `annual_report_created`, `annual_report_file_uploaded`, `annual_report_published`, `annual_report_deleted`). Lokálně zůstaly jen seedové koncepty 2022–2024.

## Úkol 6: Kdo jsme (`feat/about-page`, sloučeno do `main`)

Hotovo ve všech třech repech podle [05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 3; sloučeno do `main` (API `36fac6b`, web `249bd79`, admin `38f271e`).

- **API:** sanitizér přesunutý z `internal/articles` do `internal/richtext` (samostatný refactor commit) a druhý profil HTML pro Kdo jsme (`p`, `br`, `strong`, `em`, `a[href]`). Migrace `000007` s jediným řádkem `about_page` (text z webu, čísla 2020). Profil obrázku `page_photo` (md 960, lg 1920 px, poměr stran zachovaný, menší zdroj se nezvětšuje), klíče `pages/about/<uuid>/…` v allowlistu `/images/*`. Endpointy `GET /v1/about-page`, `GET` a `PATCH /v1/admin/about-page`, `PUT` a `DELETE /v1/admin/about-page/image`. V `PATCH` chybějící pole = beze změny, `null` maže jen `stats_year` (a jen bez čísel), `null` u ostatních polí je `400` „Must not be null.“; `PATCH` bez změny nic nezapíše ani neauditu. Audit `about_page_updated` (`changed_fields`), `about_page_photo_uploaded` (`{replaced, alt_changed}`), `about_page_photo_removed`. OpenAPI přegenerované, README a CLAUDE.md doplněné.
- **Web:** `/kdo-jsme` čte text, čísla a fotku z API (`SectionState`); při chybě API se text, čísla i fotka nevykreslí, hero s linkou pomoci a CTA zůstanou. Fotka se `srcset` (md, lg), pevná věta o výročních zprávách v kódu. `STATISTICS` a TODO u fotky odstraněné. Test, že nový loader neimportuje ukázková data (allowlist v `placeholder-imports.test.ts`). CLAUDE.md webu, sekce „Data“: žádný fallback na ukázková data, dočasné výjimky jen podle allowlistu.
- **Admin:** stránka `/about` „Kdo jsme“ a položka v menu. Karta Fotka poradny (popis pro čtečky, upozornění na soukromí, nahrání hned po výběru i s popisem, varování u fotky menší než 1320 × 880 px, širší než 3 : 1 nebo na výšku, nahrání je dál možné; odstranění přes potvrzovací dialog), karta Text o organizaci (TipTap jen Tučně, Kurzíva, Odkaz; nápověda ke kratším odstavcům a k větě o výročních zprávách), karta Čísla (Rok, `RepeatableGroup` nejvýš 8 údajů). Jedno „Uložit“ posílá v `PATCH` jen změněná pole, vymazaný rok jako `null`. Nová sdílená komponenta `UploadArea` (výběr i přetažení, nápověda k typu a velikosti, průběh, stav pro čtečky; nahrání dělá stránka přes `api_upload`), `Alert` s variantou varování (tokeny `--color-admin-warning-*`), `Input` s `type="number"`. Editor má profil `about` (`src/lib/tiptap/about-editor.ts`), spec test ho drží na podmnožině; kontrola kontraktu je sdílená s editorem článků. Všechny hlášky API stránky převedené do češtiny včetně „Must not be null.“. Nová volitelná proměnná `PUBLIC_WEB_BASE_URL` pro odkaz „Zobrazit na webu“ (bez ní se odkaz nezobrazí).
- Ověřeno: API `make lint`, `make test`, `make test-integration`, `make generate-docs` bez rozdílu; web `format`, `lint`, `check`, `build`, Vitest; admin `lint`, `check`, `build`, 383 testů Vitest; Playwright na 320, 375, 768 a 1280 px včetně klávesnice a krajních hodnot. Napojení admin → API → web ověřené změnou čísla a nahráním testovací fotky (auditní záznamy `about_page_photo_uploaded` a `about_page_updated` v lokální DB, požadavky v logu API); obsah je vrácený, liší se jen `updated_at`.

## Úkol 5: kurzy (`feat/courses-admin`, sloučeno do `main`)

Hotovo ve všech třech repech podle [05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 2; sloučeno do `main` (API `fa5018d`, web `0b1d4b0`, admin `df66afb`).

- **API:** admin endpointy kurzů z `wip/admin-courses` (seznam, detail, založení, úprava, publikace, stažení, soft delete) a nově `PUT /v1/admin/courses/order` (přesně všechna ID nesmazaných kurzů; chybný seznam `400`, změna seznamu mezitím `409`). `position` už nejde poslat v `CourseRequest`, nový kurz jde na konec. Validace podle Q4 b): duplicitní položky, `meta` nesmí opakovat `hours`, `field` ne verzálkami, publikace vyžaduje aspoň jeden blok programu, publikovaný kurz jde uložit jen kompletní. Limity podle rozložení webu: `title` 120 (kvůli lince pomoci v hlavičce detailu), `lead` 300, `hours` a `field` 60, `meta` 6 × 60, `program[].no` 4. Slug `feedbacks` je rezervovaný. Audit `courses_reordered`. Lokální seed `make seed-courses` (šest ukázkových kurzů jako koncepty, jen lokálně). OpenAPI přegenerované.
- **Web:** kurzy jen z API, bez ukázkových dat (`placeholder-courses.ts` smazaný); při chybě API text „Seznam se teď nepodařilo načíst…“, bez kurzů výzva s e-mailem pro objednávky; detail `404` z API vrátí 404, jiná chyba 503. `hours` je první štítek detailu, prázdné „Pro koho“ a „Co si odnesete“ se nevykreslí, nadpis sekce „Kurzy“ (popis čeká na [K6]). Dlouhé texty se zalamují (`wrap-anywhere`, sdílený `Tag` s `leading-tight`). Chybové stránky mají `CrisisBar`. Lokální port webu je pevně 5175 (`--strictPort`).
- **Admin:** položka Kurzy v menu, seznam v pořadí webu s akcemi (publikovat, stáhnout, smazat s potvrzením), režim „Upravit pořadí“ (`OrderList` s tlačítky nahoru/dolů, ohlášení pozice, „Uložit pořadí“ jedním `PUT`). Formulář s kartami Karta kurzu, Detail kurzu, Obsah kurzu; `RepeatableList` (štítky, pro koho, co si odnesete) a `RepeatableGroup` (bloky programu); počítadlo znaků u názvu (120) a věty do karty (300); všechny hlášky API převedené do češtiny. `Input` a `Textarea` umí počítadlo a skrytý popisek, `Button` má velikost `icon-touch` (44 px).
- Ověřeno: API `make lint`, `make test`, `make test-integration`; web `format`, `lint`, `check`, `build`, Vitest; admin `lint`, `check`, `build`, 300 testů Vitest; Playwright na 320, 375, 768 a 1280 px včetně ovládání klávesnicí a kontroly napojení admin → API → web.

## Úkol 4: návrh datového modelu a API pro fázi 1 (`docs/phase-1-design`)

Návrh v [05-navrh-faze-1.md](05-navrh-faze-1.md), **schválený 2026-12-21**; nic není implementované. Obsah: kurzy (úprava modelu podle Q4 b) bez změny schématu, endpoint pro pořadí, převzetí `wip/admin-courses`), Kdo jsme (singleton `about_page`, migrace `000007`), výroční zprávy (PDF přes `/files/*`, migrace `000008`), projekty a roky podpory (poskytovatelé, projekty, roky s ručním přiřazením, migrace `000009`), chování webu při chybě API bez ukázkových dat, přenos obsahu, testy a rozdělení na úkoly 5–9. Rozhodnutí U1–U12 jsou zapsaná v kap. 9.1 návrhu a promítnutá do textu (mj. audit pořadí s ID v novém pořadí, PDF `inline` s popiskem „Otevřít“ a streamovaným nahráním bez načtení do paměti, bez SVG log, poskytovatelé jako samostatná tabulka, prázdné výroční zprávy a roky podpory se nevykreslí). Otázky pro klientku K1–K7 jsou sloučené do [03-otevrene-otazky.md](03-otevrene-otazky.md) (otázky 2, 4–7, 9–11); tam je i nový požadavek na stránku `/jak-skryt-navstevu` (mazání stažených souborů kvůli Chrome na Androidu). Úkol 5 (kurzy) je hotový, viz výše.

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

- API na `main`: tabulka kurzů (migrace `000006`) a veřejné endpointy `GET /v1/courses` a `GET /v1/courses/{slug}`; vracejí jen publikované, nesmazané kurzy v pořadí určeném v administraci. Admin endpointy a pořadí jsou na `main` od úkolu 5.
- Web čte kurzy jen z API. Zpětné vazby ke kurzům řeší úkol 17 (slug `feedbacks` zůstává v API rezervovaný).
- Obsah kurzů pro produkci se zadá ručně v adminu. Texty z `make seed-courses` jsou zčásti ukázkové (anotace, program, pro koho, co si odnesete, lektorky) a do produkce nepatří; obory čekají na potvrzení klientky.

## Aktuality — funkční lokálně

- Admin: seznam konceptů a publikovaných článků, zakládání, editace, formátovaný text v TipTapu, publikace, stažení z webu a soft delete. Vpravo v seznamu jsou tři kompaktní ikony v jedné řadě: Upravit, Publikovat nebo Stáhnout z webu a Smazat. Stažení i smazání vyžadují potvrzení v dialogu.
- API: chráněné administrační endpointy, veřejný seznam `GET /v1/articles` a detail `GET /v1/articles/{slug}`; veřejně se vracejí jen publikované, nesmazané české články. Mutace článků a jejich auditní události jsou v jedné DB transakci. Detail/list používají různé varianty obrázku.
- HTML kontrakt: `p`, `br`, `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, `blockquote`, `a[href]` s protokoly `http`, `https`, `mailto`. Editor i API sanitizer musí zůstat sladěné; žádné `img`, `style`, `id` ani `class`.
- Titulní obrázky: JPEG, PNG a WebP do 10 MiB a 8000 × 8000 px; u JPEG se před ořezem aplikuje EXIF orientace. API znovu zakóduje dva JPEGy bez původních metadat včetně EXIF/GPS: 800 × 500 a 1600 × 1000 px. Pro publikovaný článek s obrázkem je povinný český alternativní text. Privátní S3 bucket se nevystavuje; obrázky vydává `GET /images/*` na API. EXIF orientaci aplikuje `internal/images/process.go` (commit `8f41d61`).
- Uživatelka ručně ověřila celý lokální řetězec od nahrání fotky z telefonu po zobrazení na veřejném webu. Při této kontrole navíc prošly `npm run lint`, `npm run check`, 205 testů Vitest a 1 test Playwright včetně buildu; test seznamu v Chromium měří skutečné rozměry a mezery ikon. Produkční prostředí nebylo ověřováno.

## Lokální spuštění a přihlášení

- API `localhost:3001`, admin `localhost:5174`, web `localhost:5175` (pevný port, `--strictPort`), PostgreSQL `localhost:5434`, Valkey `localhost:6380`, Garage `localhost:9001`. Admin a web lokálně používají `PUBLIC_API_BASE_URL=http://localhost:3001`; lokální CORS pro admin je `http://localhost:5174`.
- Lokálně v API: `docker compose up -d`, `make migrate`, podle potřeby `make seed-admin`, `make seed-articles`, `make seed-courses`, `make seed-annual-reports` a `make seed-support`, potom `make dev`. Migrace `000001`–`000010` zahrnují staff, audit, články/překlady, interní klíč obrázku, verzi relace účtu, kurzy, stránku Kdo jsme, výroční zprávy, projekty s roky podpory a překlady stránky Kdo jsme. Go příkazy běží přes `make` na toolchainu z `go.mod`. Port 9001 nesmí držet jiný kontejner (Devcare MinIO dnes běží na 9000 a 9101 a nekoliduje). Seedy jsou vývojové; seed článků vkládá devět ukázkových článků a nepřepisuje konfliktní záznamy. V každém frontendu slouží ke spuštění `npm run dev`. Dokumentace API se generuje příkazem `make generate-docs`.
- Access (`__Host-persefona_access`, `Path=/`) i refresh cookie (`__Secure-persefona_refresh`, `Path=/v1/auth`) jsou vydané API bez `Domain`, s `Secure`, `HttpOnly`, `SameSite=Lax`. Admin volá API s `credentials: 'include'`, mutace přidávají `X-Requested-With`. Špatné heslo a neexistující účet vracejí stejné `401`; Valkey blokuje dvojici normalizovaný e-mail + IP po pěti chybách v 15 minutách na 15 minut.
- Při `401` klient sdílí jeden probíhající refresh, zopakuje původní požadavek nejvýš jednou a při neúspěchu přesměruje na `/login`. Testy pokrývají i opakovaný multipart upload. Bez ukládání tokenů nebo rozepsaného článku do webového úložiště.

## Před produkcí

- Produkční topologie: `admin.persefona.cz` a `api.persefona.cz` přes HTTPS, soukromé PostgreSQL, Valkey a S3-kompatibilní úložiště. Admin volá API přes vlastní adresu (`/v1/*` přeposílá nginx, úkol 21), cookie proto patří adrese adminu a není sdílená na `persefona.cz`. CORS allowlist zůstává povinný a přesný.
- Produkční migrace a kontrolu verze zajišťují `/bin/api migrate` a `/bin/api migrate status`; první účet založí `/bin/api bootstrap-admin`. Statický admin má produkční Dockerfile a nginx se SPA fallbackem (commit `c3de891`, ověřeno v lokálním Dockeru).
- `/health` ověřuje, že HTTP server odpovídá. Pro Railway nastav `/ready`: kontroluje dostupnost PostgreSQL, Valkey a S3 bucketu souběžně s celkovým limitem 2 s. Odpověď nemá tělo (`200` nebo `503`); podrobnost je jen v logu. Ověřeno na izolovaných lokálních službách. Před nasazením otestovat zálohu a obnovu databáze i objektů.
- **Podmínka spuštění:** každá sekce webu s fallbackem na ukázková data (`PREDBEZNE`) musí mít před produkcí data z API, nebo být skrytá. Ukázková data ani neschválené pracovní texty fáze 2 (pojmy, dokumenty, služby, angličtina) se nesmí zobrazit veřejně. Seznam sekcí je v [SECTIONS.md](SECTIONS.md). Dále musí být na mobilu linka pomoci vidět bez posouvání na všech stránkách (úkol „Linka pomoci na mobilu“, viz výše). Zaseknuté API nesmí zdržet úvod ani žádnou stránku s linkou pomoci: klient API na webu musí mít časový limit (3 s, `AbortSignal.timeout`), po vypršení se sekce chová jako při chybě API a sekce se načítají souběžně, aby se limity nesčítaly. Ověřují to testy loaderů; hotovo v úkolu 9. Ukázková data už web nemá žádná (úkoly 9, 17 a 18).
- **Podmínka spuštění, splněno (úkol 20):** varování před odchodem s neuloženými změnami ve všech formulářích adminu (`beforeNavigate`) a dotaz při odhlášení s neuloženými změnami.
- Veřejný web se přepne až po ověření API/adminu a přípravě produkčního obsahu. Ukázková data web nezobrazuje v žádné sekci.

## Odložené

- Výroční zprávy: archivní stránka (adresa `/vyrocni-zpravy` dnes vede na sekci Kdo jsme); hlubší kontrola PDF na škodlivý obsah (rozhodnutí v [03](03-otevrene-otazky.md)); odstranění metadat PDF (autor, název) API nedělá, admin na ně jen upozorňuje.
- Projekty a roky podpory: skutečný obsah (projekty, poskytovatelé, loga, případné povinné texty publicity) dodá klientka ([K5](03-otevrene-otazky.md)); zda dávat víceletý projekt do všech let ([K1](03-otevrene-otazky.md)). Data z `make seed-support` jsou zástupná a do produkce nepatří.
- HTTP logy Railway (IP návštěvníků) a GDPR: otázka před spuštěním v [03](03-otevrene-otazky.md).
- Angličtina nosných stránek je hotová za vypínačem (úkol 19), zapnutí má podmínky výše. Angličtina Aktualit a automatický překlad jsou dál odložené.
- Admin seznam nemá celkový počet z API; čte po 100 položkách pro každý stav. Při růstu zvážit běžné stránkování.
- Odložené je také obnovení přihlášení bez ztráty rozepsaného formuláře; při selhání obnovy session se dnes přesměruje na `/login`.
- Web: větev `preview` potřebuje `entries` pro `/informace/[page_slug]`.
- Admin: úvodní stránka `/` má jen nadpis; přesměrování na články, nebo jednoduchý přehled (backlog v [00-pracovni-postup.md](00-pracovni-postup.md)).
- Admin: toasty nejsou vyzkoušené se skutečnou čtečkou obrazovky (VoiceOver, NVDA); ověřeno jen ARIA strukturou a klávesnicí v Playwright.
- [Otevřené otázky](03-otevrene-otazky.md) evidují zbývající produkční otázky a možná rozšíření Aktualit. Kroky nasazení jsou v [postupu pro Railway](../../deploy/railway/README.md).

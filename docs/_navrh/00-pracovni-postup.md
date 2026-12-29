# Persefona — společný pracovní postup

Platí pro práci ve všech třech repech Persefony (lidi i Claude Code). Pravidla konkrétního repa jsou v jeho `CLAUDE.md` a doplňují tento dokument. Při rozporu platí: zadání úkolu, tento dokument (git, předávání, vzory), `CLAUDE.md` repa, další dokumentace repa.

## Repa a jejich role

Všechna tři repa leží v `~/Repozitare/Persefona/`. Nadřazená složka není git repo.

| Repo | Role | Lokálně |
|---|---|---|
| `persefona-api` | Go REST API, PostgreSQL, Valkey, S3 úložiště (lokálně Garage); plán a stav projektu v `docs/_navrh/` | API `http://localhost:3001` |
| `persefona-webapp` | veřejný web, SvelteKit SSR (`adapter-node`) | `http://localhost:5175` |
| `persefona-admin` | administrace obsahu webu, SvelteKit SPA (`adapter-static`) | `http://localhost:5174` |

Lokální služby z `persefona-api/docker-compose.yml`: PostgreSQL `5434`, Valkey `6380`, Garage (S3 API) `9001`, vše jen na `127.0.0.1`.

**Porty jsou zvolené tak, aby Persefona běžela současně s projekty Devcare a M2safe** (jejich servery drží např. 3000 a 5173). Dev servery webu i adminu mají pevný port s `--strictPort`: když je port obsazený, nenaběhnou, místo aby si potichu vzaly jiný. Cizí servery a kontejnery nikdy nezastavuj; když blokují port Persefony, zastav se a napiš to uživatelce.

### Spuštění celého řetězce

```sh
cd ~/Repozitare/Persefona/persefona-api
docker compose up -d        # PostgreSQL, Valkey, Garage
make migrate                # jen lokální databáze
make dev                    # API na 3001 (Air)

cd ~/Repozitare/Persefona/persefona-webapp
npm run dev                 # web na 5175

cd ~/Repozitare/Persefona/persefona-admin
npm run dev                 # admin na 5174
```

Web i admin mají v `.env` `PUBLIC_API_BASE_URL=http://localhost:3001`; API má v `.env` `CORS_ALLOWED_ORIGINS=http://localhost:5174`.

**Port Garage 9001:** před spuštěním zkontroluj `docker ps`, že port 9001 na hostu nedrží jiný kontejner. MinIO projektu Devcare dnes (prosinec 2026) běží na portech 9000 a 9101 a s Garage nekoliduje. Když 9001 drží cizí kontejner, zastav se a požádej uživatelku, ať ho zastaví; cizí kontejnery nezastavuj sám.

### Go toolchain

Go příkazy spouštěj přes `make` (`make dev`, `make test`, `make lint`, `make format`, …). Makefile nastavuje `GOTOOLCHAIN` podle řádku `toolchain` v `go.mod`, takže lokálně běží stejná verze jako v Dockerfile (dnes `go1.26.11`), i když je v systému novější Go. Když je nutné volat `go` přímo, tak s `GOTOOLCHAIN=go1.26.11`. Systémové instalace Go ani Homebrew neměň.

## Vzory

Firemní repa slouží jako vzor a smí se jen číst.

| Vzor | Pro co |
|---|---|
| `~/Repozitare/M2safe/m2safe-api` | hlavní vzor pro Go: doménové balíčky, `database.InTx` a `Querier`, audit (subject/entity), swag anotace. Jeho `CLAUDE.md` tyto vzory popisuje. Modul se historicky jmenuje `real-invest-point-api`. |
| `~/Repozitare/Resot/resot-api` | doplňkový vzor pro Go |
| `~/Repozitare/Resot/resot-webapp` | vzor pro veřejný web (balíček se jmenuje `real-invest-point-webapp`). Z něj vychází `persefona-webapp/docs/01-technicke-konvence.md`; „Resot“ v tom dokumentu znamená pro web toto repo. |
| `~/Repozitare/M2safe/m2safe-admin` | vzor pro admin (balíček `real-invest-point-admin`). Stránka `/about` spolu s API modulem `aboutpage` je vzor editace jedné stránky. |
| `~/Repozitare/Resot/resot-admin` | stejná rodina komponent jako M2safe admin |

Mobilní aplikace M2safe není vzor.

**Vzhled adminu:** rozložení a komponenty jako v Resot/M2safe adminu; barvy, písmo a logo jsou Persefony (tokeny z `persefona-webapp/src/app.css`).

### Výjimky: co se ze vzorů nepřebírá

Tato pravidla Persefony mají přednost před vzory, i když to vzory dělají jinak:

- **Přihlášení přes HttpOnly cookies.** Tokeny v `localStorage`, hlavičky `Authorization: Bearer` ani komponenty, které si token čtou samy (např. `UploadArea` ve vzorech), se nepřebírají. Admin volá API jen přes `src/lib/api/fetch.ts` (`credentials: 'include'`, `X-Requested-With` u mutací).
- **Audit každé změny ve stejné DB transakci** jako změna sama; selhání auditu změnu vrátí.
- **Kontrakt povoleného HTML** mezi TipTap editorem v adminu a sanitizérem v API. Obě strany se mění jen společně (viz `CLAUDE.md` API a adminu).
- **Bezpečnost webu:** rychlý odchod, trojí Escape (žádné `stopPropagation()` u Escape), krizové kontakty, odkaz na skrytí návštěvy, žádné služby třetích stran (viz `persefona-webapp/CLAUDE.md`).
- **WCAG 2.2 AA**, kontrastní pravidla webu a jazyk podle `persefona-webapp/docs/02-obsah-a-jazyk.md`.

### Vzor: editace jedné stránky (singleton)

Podle `m2safe-api/internal/aboutpage` a `m2safe-admin/src/routes/about`:

- **API:** tabulka s jediným řádkem (`id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1)`), řádek vložený migrací. Repository bere `Querier`; `Update` mění jen poslané (nenulové) položky a posouvá `updated_at`. Service dělá validaci a zapisuje audit v transakci `InTx`: subject = stránka (SubjectID 1), entity = stránka, u obrázku entity = obrázek. Konstanty událostí jsou v `internal/audit/model.go`. Endpointy: veřejné `GET /v1/<stranka>`, admin `GET` a `PATCH /v1/admin/<stranka>`, pro obrázek `PUT` a `DELETE /v1/admin/<stranka>/image`. Validační chyby jako `{message, errors:[{field, message}]}`; každý handler má swag anotace a po změně se spustí `make generate-docs`.
- **Admin:** jedna routa; načtení v `onMount` s `AbortController`, rozepsané změny (`form_data`) proti kopii ze serveru, `is_dirty` jako `$derived`, tlačítko Uložit aktivní jen při změně. Hlavička stránky, pod ní `Card` pro obrázek a `Card` s formulářem. Po uložení se formulář přepíše odpovědí API. API modul v `src/lib/api/<stranka>.ts`, typy v `src/types/`.
- **Výjimky výše platí i tady:** cookies místo Bearer tokenů (upload jde přes `api_upload`), audit ve stejné transakci, HTML jen v rozsahu kontraktu, WCAG 2.2 AA a čeština podle `docs/02`.

## Plán sjednocení s vzory

Rozdíly zjištěné při srovnání se vzory (prosinec 2026).

**Úkol „základ vzhledu adminu“: hotovo** (úkol 3, větev `feat/admin-ui-foundation`, prosinec 2026). V adminu jsou `Card`, `CardTitle`, `Skeleton`, `PageHeader`, `Dialog` s `ConfirmDialog`, `Sidebar` se `SidebarNavItem`, vlastní `Toaster` a písmo Persefony (`@fontsource-variable/inter` a `@fontsource-variable/source-serif-4`, `^5.3.0` jako web; Inter jako `--font-sans`, Source Serif 4 jen pro logo). Barvy jsou jen přes `--color-admin-*`. Všechna potvrzení (stažení a smazání článku, odstranění úvodního obrázku) jdou přes `Dialog`, žádné `window.confirm`.

Vědomé odchylky od vzorů:

- **Toasty: vlastní `Toaster` místo `svelte-french-toast`.** Vzory používají `svelte-french-toast@2.0.0-alpha.0` (alfa z února 2025 bez další verze; stabilní 1.2.0 je pro Svelte 4). Rozbor zdrojáků: kontejner má napevno `role="alert"` (každý toast se čte důrazně a přeruší čtečku) a uvnitř každé zprávy je další živá oblast `role="status"`, která vzniká až s textem, takže ji čtečky často nepřečtou; toast nemá tlačítko pro zavření a nejde ovládat klávesnicí, pauza je jen při najetí myší; úspěch zmizí po 2 s; barvy jsou napevno (`#fff`, `#363636`). Vlastní `Toaster` (`src/lib/toast.svelte.ts`, `Toaster.svelte`) má stejné volání `toast.success(text)` jako vzor, trvalou oblast `role="status"` přítomnou od načtení, tlačítko „Zavřít oznámení“, pauzu při najetí myší i při fokusu, zobrazení 6 s a tokeny `--color-admin-*`. Toasty jsou jen pro potvrzení úspěchu; průběh zůstává u tlačítek a chyby u polí.
- **`Dialog`:** přístupný název (`aria-labelledby`) a popis, u potvrzení první fokus na „Zrušit“, Escape se během běžící akce blokuje přes událost `cancel` (ve vzoru se dialog zavře a stav zůstane „otevřený“), animace jen bez `prefers-reduced-motion`.
- **`Sidebar`:** odhlášení přes `post_logout` s cookies, ne mazání `localStorage`; bez odkazu „Pomoc“ (kontakt na podporu nemáme); menu vysouvané zleva; zavřené mobilní menu je `inert`, otevřené dělá `inert` zbytek stránky, má tlačítko „Zavřít navigaci“ a po zavření vrací fokus na tlačítko menu. `SidebarNavItem` nastavuje `aria-current="page"`.
- **`Skeleton`:** jen typy `text`, `input` a `card`, animace jen `motion-safe`, skrytý před čtečkami; načítání ohlašuje skrytý text s `role="status"`. **`CardTitle`** má prop `id` pro `aria-labelledby`.
- Nepřebírá se `bits-ui` (`Tooltip.Provider`).

**Jazyk hlášek API (uzavřeno, prosinec 2026):** API vrací hlášky anglicky a nemění se. Admin anglický text z API nikdy nezobrazí: známé hlášky převádí na češtinu (`API_MESSAGES` ve formuláři článku, převod u přihlášení a u nahrání obrázku), neznámá hláška dostane obecný český text k poli. Novou hlášku API je proto vhodné doplnit i do převodu v adminu.

**`UploadArea`: hotovo** (úkol 6, větev `feat/about-page`). Podle vzoru drop zóna a průběh, ale komponenta jen předá vybraný soubor; nahrání dělá stránka přes `api_upload` s cookies, bez `localStorage` a bez `p-queue`. Typ a velikost kontroluje jen jako nápovědu, rozhoduje API. Použijí ji i výroční zprávy a loga.

**Backlog:**

- API a admin: CI, dnes nemá žádné (web má `.github/workflows/test.yml`). `persefona-api`: `make lint`, `make test`. `persefona-admin`: `npm run lint`, `npm run check`, vitest;
- admin: `bits-ui`, `Select`, `Switch` a další komponenty až při potřebě a se schválením závislosti; TipTap aktualizovat, rozšíření ale jen v rozsahu HTML kontraktu (žádné underline, text-align apod.);
- API: testy `internal/server` trvají asi 53 s; před zavedením CI pro API je zrychlit nebo rozdělit;
- API: sdílený helper pro chybové odpovědi místo kopií v každém balíčku (`renderInternalError` v `articles` i `courses`);
- API: `PaginatedResponse` s `total` podle m2safe-api, až admin bude potřebovat stránkování;
- API: ověřit, zda `@Accept json` (5× v handlerech) nerozbíjí výstup swag v2, jak varuje m2safe-api, a případně ho odstranit;
- admin: chybí favicon. Prohlížeč žádá `/favicon.ico` a dostane 404 (chyba v konzoli na každé stránce); doplnit ikonu Persefony, stejnou jako na webu.
- admin: úvodní stránka `/` (sem vede přihlášení) má jen nadpis „Administrace“. Možnosti: přesměrovat na články, nebo jednoduchý přehled.
- admin: „Pro koho je“ a „Co si odnesete“ ve formuláři kurzu jako víceřádková pole (položka smí mít až 1000 znaků);
- admin: sjednotit „Uložit“ aktivní jen při změně i ve formuláři článku (kurzy to už mají);
- admin: přejmenovat `ArticleStatusBadge` na obecný `StatusBadge` (používají ho i kurzy).

Ponechává se, jak je: `app.css` v adminu místo `routes/layout.css`, chi v5, commitované OpenAPI v `docs/` bez swag runtime, cookies místo Bearer.

## Začátek session

- **Nový úkol:** v každém dotčeném repu čistý strom (`git status --porcelain` prázdný) na aktuálním `main` (po `git fetch origin` vrací `git rev-list --left-right --count main...origin/main` hodnotu `0 0`).
- **Pokračování rozpracovaného úkolu:** čistý strom na větvi úkolu.
- Když stav nesedí, zastav se, nic neopravuj a napiš, co jsi našel.
- Ověř `node -v` (24.x). Go se řídí Makefilem (viz výše).

## Git

- Každý úkol má vlastní větev z aktuálního `main`, ve všech dotčených repech se stejným názvem: `feat/…`, `fix/…`, `chore/…`, `docs/…`.
- Commituj průběžně, bez čekání na schválení. Commit message anglicky podle Conventional Commits (`feat:`, `fix:`, `refactor:`, `chore:`, `docs:`, `test:`), jeden řádek v imperativu.
- Schválené změny chování jdou jako samostatné commity.
- Nikdy: `git push`, `merge`, `rebase`, `reset --hard`, `pull` ani `git -C`. Do repa se vstupuje vždy přes `cd`.
- Push, pull request a merge dělá uživatelka. Pořadí merge: API → web → admin.
- Tajemství a `.env` nikdy do gitu.

## Docker

- Nikdy `docker compose down -v` ani mazání volumes. Lokální data jsou jediná kopie testovacích dat.

## Rozsah změn

- Měň jen to, co úkol vyžaduje. Žádné refaktory navíc ani přeformátování nesouvisejících souborů.
- Čeho si všimneš mimo zadání, neopravuj a uveď v reportu v sekci Mimo zadání.
- Nové závislosti (npm, Go) jen se schválením v rámci úkolu.
- Písma, ikony a další grafické zdroje jen s bezplatnou licencí, která umožňuje komerční použití a vlastní hostování (např. SIL OFL, MIT, Apache 2.0). Licenci ověř při přidání (`package.json` a `LICENSE` balíčku) a uveď ji v reportu.
- Chybějící obsah (texty, kontakty, čísla) nevymýšlej. Použij existující placeholder nebo `TODO` podle `CLAUDE.md` repa.
- Testovací data zakládej, měň a maž přes API nebo seed příkazy. Přímé zápisy do databáze (INSERT/UPDATE/DELETE přes SQL, i lokálně) jen po schválení: nejdřív navrhni přesné SQL a důvod. Audit se nikdy nemaže. Hromadná testovací data (např. 20 výročních zpráv) se zakládají skriptem nad API nebo rozšířeným seedem.

## Úkoly s nejasnostmi

1. Nejdřív sepiš rozpory a otázky, u každé možnosti a doporučení.
2. Počkej na rozhodnutí.
3. Pak proveď všechno najednou.

## Plán, rozhodnutí a stav

Zapisují se do `persefona-api/docs/_navrh/`:

- `04-stav-projektu.md`: stav rep a úkolů, rozpracované větve;
- `03-otevrene-otazky.md`: otevřené otázky;
- `SECTIONS.md`: inventura sekcí webu, rozhodnutí o jejich editovatelnosti z adminu a plán úkolů.

Na konci každého úkolu aktualizuj `04-stav-projektu.md` (co je hotové, rozpracované větve, odložené věci) a podle potřeby `03-otevrene-otazky.md`.

## Lokální vývoj a přístupy

- Vývoj jen proti lokálnímu API a lokální databázi, nikdy proti produkci.
- Integrační testy API (`make test-integration`) běží jen nad databází `persefona_test` a oddělenou databází Valkey, vývojových dat se nedotýkají. Po přerušeném běhu testovací databázi obnoví `make test-db-reset`; spouští se jen ručně.
- Lokální testovací přístupy jsou v `~/Repozitare/Persefona/.claude/local-access.md`. Nikdy se nekopírují do rep, commitů ani reportu.

## Vizuální kontrola

- Vizuálně se ověřuje přes Playwright MCP (výstup ve `.playwright-mcp/`, ignorovaný gitem).
- Dev servery a procesy, které spustíš, na konci ukonči.
- Web při chybě API ukázková data nezobrazuje: sekce se nevykreslí nebo ukáže neutrální větu, detail vrátí `503`. Výjimkou jsou zpětné vazby a mediální výstupy, které do úkolů 17 a 18 potichu ukazují data z `src/lib/const/placeholder-*.ts`; u nich stránka, která vypadá správně, nedokazuje napojení na API. Napojení ověřuj změnou, která je vidět jen z API (upravený text v adminu nebo v lokální DB), a ověř, že požadavek do API přišel. API dnes nezapisuje jednotlivé požadavky do logu, příchod požadavku se proto dokládá auditním záznamem v lokální DB (tabulka `audit_logs`, např. `course_updated` s `changed_fields`), až bude logování požadavků, tak i logem API. Po ověření takovou změnu vrať.

## Responzivita

- Web i admin jsou mobile-first (`persefona-webapp/docs/01-technicke-konvence.md`).
- Každá změna UI se vizuálně ověřuje přes Playwright na šířkách **375 px** (mobil), **768 px** (tablet) a **1280 px** (počítač) a navíc na **320 px** kvůli WCAG 1.4.10: žádné vodorovné posouvání, nic se nepřekrývá ani neořezává.
- Na mobilu musí být krizové kontakty vidět bez posouvání (`persefona-webapp/docs/02-obsah-a-jazyk.md`).
- Obsah editovatelný z adminu se testuje i s krajními hodnotami: velmi dlouhý nadpis, dlouhé slovo bez mezer, prázdné volitelné pole, obrázek s jiným poměrem stran. Rozložení se nesmí rozbít na žádné z šířek výše.
- V reportu v sekci „Ke kontrole“ uváděj, na jaké šířce se má bod vyzkoušet.

## Závěrečný report

Česky a stručně, v tomto pořadí:

1. **Co jsem udělal** (po repech)
2. **Rozhodnutí a odchylky**
3. **Mimo zadání**: čeho sis všiml, ale neměnil jsi to
4. **Otevřené otázky**
5. **Kontroly**: výsledek každého příkazu
6. **Commity**: repo → větev → seznam commitů
7. **Ke kontrole**: nejvýš 10 bodů ve tvaru stránka → co se změnilo → jak to vyzkoušet (u UI i na jaké šířce, viz Responzivita)

## Nadřazený CLAUDE.md

`~/Repozitare/Persefona/CLAUDE.md` není v žádném repu. Když chybí, obnov ho s tímto obsahem:

```markdown
# Persefona

@persefona-api/docs/_navrh/00-pracovni-postup.md

Před prací v kterémkoli repu (persefona-api, persefona-webapp, persefona-admin) si nejdřív přečti jeho vlastní CLAUDE.md. Pravidla repa doplňují společný postup výše.
```

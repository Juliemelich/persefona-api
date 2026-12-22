# Persefona — návrh datového modelu a API pro fázi 1

Stav: schváleno 2026-12-21

Podklady k 2026-12-21: `persefona-api` `main` (`a78ac06`), `persefona-webapp` `main`, `persefona-admin` `main`, větev `origin/wip/admin-courses` (`04c6981`, čtená jen přes `git diff`). Rozhodnutí uživatelky jsou zapsaná u otázek v kap. 9.1 a promítnutá do textu; otázky pro klientku jsou v [03-otevrene-otazky.md](03-otevrene-otazky.md). Implementace podle kap. 7, zatím nic není implementované.

Podklady: [SECTIONS.md](SECTIONS.md) (kap. 1.3, 1.6, 1.7, 4.3, 4.4, 5, 6, 8.2, 9), [00-pracovni-postup.md](00-pracovni-postup.md) (vzory, výjimky, singleton), [03-otevrene-otazky.md](03-otevrene-otazky.md), kód API na `main` (články, `internal/images`, kurzy), typy a stuby webu (`src/types`, `src/lib/api/endpoints`, `src/lib/const/placeholder-*.ts`) a vzory `m2safe-api`, `resot-api`, `m2safe-admin`, `resot-admin`.

Fáze 1 v pořadí z SECTIONS.md (Q3): **kurzy → Kdo jsme → výroční zprávy → projekty a roky podpory**.

Otázky k rozhodnutí jsou v kap. 9 a v textu se na ně odkazuje jako **[U1]** (rozhoduje uživatelka) a **[K1]** (rozhoduje klientka). Text popisuje schválenou variantu; u otázek klientky platí, dokud klientka neodpoví.

---

## 1. Společná pravidla

Platí pro všechny čtyři části, pokud kapitola části neříká jinak.

### 1.1 API

- **Balíčky** podle vzoru článků: `internal/<domena>/` s `handlers.go`, `service.go`, `repository.go` (bere `database.Querier`), `model.go`, `validation.go`; veřejné a admin tvary v `internal/domain/`.
- **Migrace** pokračují od `000007`. Každá má `up` i `down`, komentář k tabulce jako `000006` a test v `migrations/migrations_test.go` (up → down → up).
- **Odpovědi** `{data: …}`, chyby `{message}`, validační chyby `400 {message, errors:[{field, message}]}`. Pole se serializují vždy jako `[]`, nikdy `null`. ID jako string (jako články), časy RFC 3339 v UTC, data (`starts_on`) jako `YYYY-MM-DD`.
- **Hlášky API anglicky** (uzavřeno v `00`); každá nová hláška se doplní do převodu na češtinu v adminu. Návrh u každé části uvádí hlášky, které admin musí převést.
- **Admin endpointy** pod `/v1/admin`, cookie session, `NoStore`, `X-Requested-With` u mutací (globální middleware). JSON tělo max. 1 MiB (`maxRequestBodyBytes` jako články).
- **Validace:** texty se ořežou (`TrimSpace`), limity v Unicode znacích, všechny chyby najednou, pole v seznamech jako `meta[1]`, `program[0].no`, `stats[2].value`.
- **Duplicitní položky v seznamech**, které web používá jako klíč `{#each}`, API odmítne: `400`, chyba u druhého výskytu (`for_whom[3]`: „Duplicate item.“). Porovnání po ořezu a bez ohledu na velikost písmen (`strings.EqualFold` po normalizaci mezer), aby neprošly ani skoro stejné položky.
- **Soft delete** (`deleted_at`) u kolekcí; veřejné dotazy smazané vynechají, admin seznamy také. Obnova smazaného se nenavrhuje.
- **Audit** každé mutace ve stejné transakci (`database.InTx`/`InTxResult` + `audit.Service.LogEvent`). Konstanty v `internal/audit/model.go`. Metadata jen názvy změněných polí, příznaky a čísla (ID, rok), nikdy text obsahu, názvy souborů ani klíče úložiště.
- **Zámek řádku** (`SELECT … FOR UPDATE`) u změn, publikace a nahrání souboru, jako `lockArticle` a `lockCourse`.
- **Swag anotace** u každého handleru a `make generate-docs`. Nové handlery bez `@Accept json`, dokud není vyřešený bod backlogu v `00`.
- **Řazení:** kde je ruční pořadí, má tabulka `position INT NOT NULL CHECK (position >= 0)` a pořadí se mění jedním požadavkem s celým seznamem ID (`PUT …/order`) v jedné transakci, ne posíláním `position` v editaci položky (rozhodnuto **[U1]** a)).

### 1.2 Soubory

Dnešní stav (`internal/images`, `internal/storage`): soukromý S3 bucket (lokálně Garage), obrázek se dekóduje z bajtů (ne z přípony ani deklarovaného typu), přepočítá se bez metadat (EXIF/GPS) do dvou JPEG variant 16:10, každé nahrání dostane nový klíč `articles/<id>/<uuid>`, ven vydává jen `GET /images/*` s allowlistem klíčů, `nosniff` a `immutable` cache. Staré objekty se mažou až po potvrzeném commitu, nové se po neúspěšné transakci smažou (`internal/articles/cover.go`). Zpracování běží v jednom slotu (`processingGate`). Žádná externí knihovna (čisté Go, `golang.org/x/image`).

Návrh fáze 1 ten model zachovává a rozšiřuje:

- **Profily obrázků** v `internal/images`: dnešní pevné 16:10 se stane profilem `cover` (beze změny chování), přibudou `page_photo` (fotka poradny) a `logo` (logo poskytovatele), viz kap. 3.6 a 5.6. Allowlist `IsPublicVariantKey` se rozšíří o jejich prefixy (`pages/about/…`, `funders/…`); každý prefix má vlastní regulární výraz, nic jiného z bucketu se nevydá.
- **Dokumenty** (PDF) dostanou samostatný balíček `internal/files` a route `GET /files/*` se stejným principem: allowlist klíčů, pevný `Content-Type`, vlastní hlavičky (kap. 4.6). Veřejná adresa se skládá z nové proměnné `PUBLIC_FILES_BASE_URL` (lokálně `http://localhost:3001/files`), stejně jako `PUBLIC_IMAGES_BASE_URL`.
- **Formáty obrázků:** JPEG, PNG, WebP. **SVG se nepřijímá** (**[U5]** a)), viz kap. 5.6.
- **Upload** jde v adminu přes `api_upload` (cookies, ne Bearer) a komponentu `UploadArea` podle vzoru, bez `localStorage` a `p-queue` (bod „S prvním úkolem s obrázkem stránky“ v `00`). Vzniká v úkolu Kdo jsme a používají ji i výroční zprávy a loga.

### 1.3 Web: chování při chybě API a podmínka spuštění

Dnes každá sekce při jakékoli chybě API (i při skutečném `404`) zobrazí ukázková data z `placeholder-*.ts`. To je v rozporu s podmínkou spuštění (ukázková data se nesmí zobrazit veřejně) a u detailu kurzu může zobrazit smazaný kurz, pokud jeho slug je v ukázkách.

Rozhodnuto **[U2]** a), platí pro sekce fáze 1:

| Situace | Seznam (kurzy, výroční zprávy, roky podpory) | Detail kurzu | Kdo jsme: text, statistiky, fotka |
|---|---|---|---|
| API vrátí data | vykreslit | vykreslit | vykreslit |
| API vrátí prázdný seznam | výroční zprávy a roky podpory: sekce se nevykreslí; kurzy: nadpis sekce a věta „Kurzy teď připravujeme. Napište nám…“ s kontaktem z `EDUCATION_CONTACT` (schváleno **[U9]**) | — | statistiky bez položek a fotka bez obrázku se nevykreslí |
| API vrátí `404` | — | `error(404)` | — (singleton existuje vždy) |
| API nedostupné, `5xx`, chybí `PUBLIC_API_BASE_URL` | sekce s nadpisem a neutrální větou „Seznam se teď nepodařilo načíst. Zkuste to prosím později.“; žádná ukázková data | `error(503)`; `+error.svelte` už nese linku pomoci z konstant | text, statistiky a fotka se nevykreslí; hero s linkou pomoci, CTA a ostatní sekce zůstanou |

- `ApiError` už nese `status`, takže `404` jde odlišit od výpadku. Loader vrací stav sekce (`{status: 'ok' | 'error', data}`), ne prázdné pole, aby šlo odlišit „nic tu není“ od „nepodařilo se načíst“.
- Soubory `placeholder-courses.ts`, `placeholder-annual-reports.ts`, `placeholder-support-years.ts` se smažou ve webové části příslušného úkolu i s importy. Vývoj webu bez API pak jede proti lokálnímu API s lokálním seedem (kap. 2.10 a dál), ne proti ukázkám v kódu.
- Ukázková data mimo fázi 1 (`placeholder-articles.ts`, `placeholder-feedbacks.ts`, `placeholder-media.ts`) a stub `sponsors` řeší samostatný webový úkol „Podmínka spuštění“ (kap. 8): zpětné vazby a média se skryjí, Aktuality dostanou stejné chování jako tabulka výše. Do té doby podmínka spuštění splněná není.
- Vitest (`--project server`) pro každý loader: data, prázdný seznam, `404`, `500`, síťová chyba, chybějící `PUBLIC_API_BASE_URL`. Test, že žádný loader neimportuje `placeholder-*` (jednoduchý test nad zdrojáky přes `import.meta.glob` nebo `fs`).

### 1.4 Admin

- Komponenty z úkolu 3: `PageHeader`, `Card` + `CardTitle` (s `id` pro `aria-labelledby`), `Skeleton` (načítání, `role="status"`), `ConfirmDialog` přes `Confirmation` (každé smazání, stažení z webu, odstranění obrázku nebo souboru, odebrání projektu z roku), `Toaster` (jen potvrzení úspěchu), `Sidebar` + `SidebarNavItem` (nové položky), `Table`, `Input`, `Textarea`, `Label`, `Alert`, `Button`.
- **Nové sdílené komponenty** (bez nových závislostí):
  - `RepeatableList` pro seznam krátkých textů: řádek = `Input` + tlačítka „Posunout nahoru“, „Posunout dolů“, „Odebrat“ (ikony s `aria-label`, cíl min. 44 px), pod seznamem „Přidat položku“. Po přidání jde fokus do nového pole, po odebrání na sousední řádek nebo na „Přidat“. Chyba z API (`meta[1]`) u konkrétního řádku přes `aria-describedby`.
  - `RepeatableGroup` pro položky s více poli (blok programu, statistika); stejné ovládání, položka je `fieldset` s `legend` („Blok 2“).
  - `OrderList` pro ruční pořadí v seznamech (kurzy, projekty v roce): tlačítka nahoru/dolů, ne drag and drop (přístupné klávesnicí bez další knihovny). Po přesunu se fokus drží na přesunutém tlačítku a skrytá oblast `role="status"` ohlásí „Kurz X je na 3. místě ze 6.“. Pořadí se ukládá tlačítkem „Uložit pořadí“ (jeden `PUT …/order`).
  - `UploadArea` (kap. 1.2): výběr souboru i přetažení, `accept` podle typu, kontrola velikosti a typu na klientu jen jako nápověda (rozhoduje API), průběh nahrávání, české hlášky.
- Vzor formuláře jako u článků a aboutpage: rozepsané změny (`form_data`) proti kopii ze serveru, `is_dirty` jako `$derived`, „Uložit“ aktivní jen při změně, po uložení formulář přepíše odpověď API. Varování před opuštěním stránky s neuloženými změnami (`beforeNavigate`) tam, kde ho mají články.
- Chyby: známé hlášky API převádí `API_MESSAGES` na češtinu, neznámé dostanou obecný český text k poli (pravidlo z `00`).

### 1.5 Testy a ověření (společné)

- **API:** unit testy validace a pomocných funkcí; handler testy (`httptest`, falešná služba) na stavové kódy, tvar chyb, hlavičky; integrační testy s tagem `integration` (`make test-integration`) na životní cyklus proti lokální DB v transakci s rollbackem jako `internal/courses/repository_integration_test.go`; test migrace; `make lint`, `make test`, `make generate-docs` bez rozdílu po commitu.
- **Web:** `npm run format`, `lint`, `check`, `build`, `npx vitest run --project server`; Playwright vizuálně na 320, 375, 768 a 1280 px s krajními hodnotami (velmi dlouhý nadpis, dlouhé slovo bez mezer, prázdné volitelné pole, obrázek jiného poměru stran, dlouhé hodnoty statistik).
- **Admin:** `npm run lint`, `check`, Vitest (formuláře, převod hlášek, opakovatelná pole, pořadí); Playwright na stejných šířkách.
- **Napojení podle `00`:** změnit v adminu text, který jinde není (např. perex kurzu nebo hodnota statistiky), ověřit na webu a v logu API, že požadavek přišel; změnu vrátit. Po smazání ukázkových dat navíc zastavit API a ověřit, že web neukáže nic z ukázek a hero s linkou pomoci zůstane.

---

## 2. Kurzy

### 2.1 Výchozí stav

API na `main`: tabulka `courses` (`000006`), veřejné `GET /v1/courses` a `GET /v1/courses/{slug}`; tvar pole po poli odpovídá typům webu (SECTIONS.md, kap. 5.2). Admin endpointy jsou ve `wip/admin-courses` (kap. 2.9). Rozhodnutí Q4 b): `meta` bez duplicity s `hours`, nadpis sekce na webu přestat psát natvrdo, validace duplicit, `field` běžnou velikostí písmen.

### 2.2 Úpravy modelu podle Q4 b)

**Schéma se nemění, mění se význam polí a validace.** Nová migrace pro kurzy proto není potřeba.

| Pole | Dnes (ukázky) | Návrh |
|---|---|---|
| `hours` | „8 vyučovacích hodin“ | **celý rozsah kurzu**, jak se má ukázat v kartě i jako první štítek detailu: „Jednodenní · 8 vyučovacích hodin“. Povinné pro publikaci. |
| `meta` | „Jednodenní · 8 vyučovacích hodin“, „Akreditace MPSV“, „Optimálně 15 účastníků“ | **jen další štítky** bez rozsahu: „Akreditace MPSV“, „Optimálně 15 účastníků“. Položka shodná s `hours` (bez ohledu na velikost písmen) je chyba `meta[i]`: „Must not repeat hours.“ |
| `field` | „PSYCHOLOGIE · PRÁCE S AGRESÍ“ | běžná velikost písmen („Psychologie · práce s agresí“); verzálky dělá CSS webu. |

Veřejný tvar API zůstává stejný (žádná změna kontraktu), mění se jen vykreslení na webu (kap. 2.5).

**Kontrola `field`:** hodnota, která obsahuje aspoň 4 písmena a všechna jsou velká (`strings.ToUpper(v) == v && strings.ToLower(v) != v`), je chyba `field`: „Write the field in normal case; the website capitalises it.“ Zkratky do 3 písmen („PR“) projdou, celý obor verzálkami ne. Kontrola platí při uložení, nejen při publikaci, aby se verzálky do DB vůbec nedostaly. Admin pod polem ukazuje nápovědu „Pište běžně, např. Psychologie · práce s agresí. Velká písmena doplní web.“

### 2.3 Stav publikace a řazení

- Koncept / publikováno beze změny proti `wip`: `published_at` (NULL = koncept), `first_published_at` (slug sleduje titulek jen do první publikace), soft delete.
- Publikace vyžaduje `title`, `field`, `lead`, `hours`, `detail_lead`, `lektor` (jako `wip`). Navíc: aspoň jedna položka `program` (schváleno **[U10]**), protože detail bez programu má prázdnou sekci „Obsah kurzu“. `for_whom` a `outcome` smí být prázdné (web je pak nevykreslí, ověřit při úpravě webu).
- Pořadí: `position` + `PUT /v1/admin/courses/order` (kap. 2.6). Z `CourseRequest` se `position` odstraní (**[U1]** a)). Nový kurz dostane `position = max(position) + 1` mezi nesmazanými, tedy na konec.

### 2.4 Veřejné endpointy

Beze změny: `GET /v1/courses?limit&offset` → `{data: CourseMinimal[]}` (`slug, field, title, lead, hours`), `GET /v1/courses/{slug}` → `{data: Course}` (`… meta[], detail_lead, for_whom[], outcome[], program[{no,title,text}], lektor`). Řazení `position ASC, id ASC`.

Pozn.: stub webu `GET /v1/courses/feedbacks` padá do `/{slug}` (SECTIONS.md, kap. 4.2). Návrh: zakázat slug `feedbacks` (rezervovaný seznam ve `slug.go`, kolize dostane `-2`), aby budoucí endpoint zpětných vazeb nekolidoval; samotné zpětné vazby zůstávají odložené.

### 2.5 Co se musí změnit na webu

- `routes/vzdelavani/[course_slug]/+page.svelte` a `CourseDetailModal.svelte`: štítky v hlavičce = `[course.hours, ...course.meta]`. Klíč `{#each}` zůstává text (API duplicity odmítá); jako pojistku lze klíčovat indexem, rozhodnout při implementaci.
- `routes/vzdelavani/+page.svelte`: nadpis „Jednodenní kurzy“ a popis „Akreditované moduly MPSV, 8 vyučovacích hodin. Klikněte pro detail.“ se nahradí obecným textem v kódu, např. nadpis „Kurzy“ a popis „Akreditované moduly MPSV. Klikněte pro detail.“ (schváleno **[U9]**; že akreditace platí pro všechny kurzy, ověří klientka v **[K6]**, jinak popis bez ní). Editovatelný nadpis sekce je až fáze 2 (`edu.courses` S).
- `types/course.ts`: komentáře u `field` (běžná velikost) a `hours` (celý rozsah), odstranit „PREDBEZNE“ (kontrakt existuje).
- Loadery `vzdelavani/+page.server.ts` a `[course_slug]/+page.server.ts` podle kap. 1.3; smazat `placeholder-courses.ts`. Zpětné vazby na stejné stránce řeší úkol „Podmínka spuštění“ (kap. 8); do té doby se `PLACEHOLDER_FEEDBACKS` dál zobrazují **jen lokálně**.

### 2.6 Admin endpointy

Z `wip` beze změny cest: `GET /v1/admin/courses?status=draft|published&limit&offset` (výchozí limit 25, max. 100; admin čte po 100 jako u článků), `POST /v1/admin/courses`, `GET/PUT/DELETE /v1/admin/courses/{id}`, `POST …/{id}/publish`, `POST …/{id}/unpublish`.

Nově:

- `PUT /v1/admin/courses/order` s tělem `{ "ids": ["7", "3", "12"] }`. Seznam musí obsahovat **přesně** všechna ID nesmazaných kurzů (konceptů i publikovaných), každé jednou. Jinak `400` s polem `ids` („Must list every course exactly once.“) nebo `409`, když se mezitím kurz přidal či smazal („Course list changed; reload and try again.“). V jedné transakci zamkne všechny řádky, nastaví `position = index`, jeden auditní záznam. Vrací seznam ve stejném tvaru jako `GET` seznamu.
- Admin seznam je řazený `position ASC, id ASC` (jako web), ne podle data, aby pořadí v adminu odpovídalo webu.

Limity (z `wip`, beze změny): `title` 300, `field` 100, `hours` 100, `lead` 2000, `detail_lead` 10000, `lektor` 2000, seznamy max. 50 položek po 1000 znacích, `program` max. 50 bloků (`no` 20, `title` 300, `text` 5000). Zpřísní se podle rozložení webu (schváleno **[U10]**): `lead` 300 (věta do karty), `hours` 60, `field` 60, `meta` max. 6 položek po 60 znacích, `program[].no` 4 znaky (delší se v detailu zalomí, SECTIONS.md 1.7).

Nové hlášky k převodu v adminu: „Duplicate item.“, „Must not repeat hours.“, „Write the field in normal case; the website capitalises it.“, „Must list every course exactly once.“, „Course list changed; reload and try again.“, „At least one program block is required for publishing.“ a všechny hlášky z `wip` (`… is required for publishing.`, `Must not exceed %d characters.`, …).

### 2.7 Audit

Z `wip`: `course_created`, `course_updated` (`changed_fields`), `course_published`, `course_unpublished`, `course_deleted`; subject = entity = kurz (`SubjectCourse`, `Course`). Nově `courses_reordered` (rozhodnuto **[U1]**): jedna událost na změnu pořadí, subject `SubjectCourse` bez `SubjectID`, entity `Course` bez `EntityID`, metadata `{count, ids}`, kde `ids` jsou číselná ID kurzů v novém pořadí (čísla, ne text obsahu, takže pravidlo o metadatech je splněné). `AuditLog.Validate` ID subjektu ani entity nevyžaduje. Z `ids` jde dohledat, kdy se který kurz přesunul.

### 2.8 Admin obrazovky

- **Seznam `/courses`:** `PageHeader` „Kurzy“ s tlačítkem „Nový kurz“; `Table` (název, obor, stav, upraveno) s akcemi Upravit / Publikovat nebo Stáhnout z webu / Smazat (ikony jako u článků); přepínač „Upravit pořadí“ zobrazí `OrderList` s „Uložit pořadí“ a „Zrušit“. Stažení a smazání přes `ConfirmDialog`.
- **Formulář `/courses/new` a `/courses/[id]`:**
  - `Card` „Karta kurzu“: Název (`title`), Obor (`field`, nápověda k velikosti písmen), Jedna věta do karty (`lead`, `Textarea` s počítadlem), Rozsah (`hours`, nápověda „např. Jednodenní · 8 vyučovacích hodin“).
  - `Card` „Detail kurzu“: Anotace (`detail_lead`, `Textarea`), Štítky (`meta`, `RepeatableList`, nápověda „Rozsah sem nepište, zobrazí se sám.“), Pro koho je (`for_whom`, `RepeatableList`), Co si odnesete (`outcome`, `RepeatableList`), Lektorky (`lektor`, `Textarea`).
  - `Card` „Obsah kurzu“: bloky programu (`RepeatableGroup`: Číslo, Název, Text).
  - Lišta: Uložit, Publikovat / Stáhnout z webu, Smazat; stav (koncept / publikováno), adresa na webu (`/vzdelavani/<slug>`) u publikovaného.
- Prostý text všude (žádný TipTap).

### 2.9 Převzetí `wip/admin-courses`

Větev `feat/courses-admin` z aktuálního `main` ve všech třech repech (rozhodnutí: varianta 1 v SECTIONS.md, kap. 5.3).

1. `cd persefona-api && git switch -c feat/courses-admin main`.
2. `git cherry-pick -n 04c6981`. Konflikty se čekají jen v `README.md` a `docs/swagger.*` (main od té doby měnil dokumentaci). `docs/swagger.*` se neřeší ručně: vezme se verze z `main` a po úpravách se přegeneruje (`make generate-docs`). `README.md` se sloučí ručně.
3. `make test` a `make lint` nad převzatým stavem; teprve zelený stav se commitne jako `feat: add admin course management endpoints` (bez „WIP, unreviewed“). Pokud testy neprojdou, oprava jde do stejného commitu a je popsaná v reportu.
4. Revize podle checklistu: audit uvnitř transakce, `Querier`, zámky, ošetření `ErrSlugConflict`, žádný text kurzu v metadatech auditu, limity těla, `@Accept json` (2×) podle backlogu.
5. Samostatné commity: `feat: reject duplicate course list items` (meta, for_whom, outcome, program.no) · `feat: require normal case course field` · `feat: keep course hours out of meta` · `feat: add course reorder endpoint` (+ odstranění `position` z `CourseRequest`, nový kurz na konec, admin seznam podle pořadí) · `feat: require a program block to publish a course` (**[U10]**) · `feat: reserve feedbacks course slug` · `docs: regenerate OpenAPI for admin courses` · `docs: update courses status`.
6. Testy: rozšířit `internal/server/admin_courses_*_test.go` o duplicity, verzálky, `hours` v `meta`, pořadí (úplný seznam, chybějící ID, duplicitní ID, cizí ID, souběžná změna → `409`), integrační životní cyklus o pořadí.

7. Po sloučení úkolu 5 do `main` smaže uživatelka vzdálenou větev: `git push origin --delete wip/admin-courses`. Claude Code ji nemaže (push je vyhrazený uživatelce).

**Co z větve zůstane:** handlery, service, repository, slug, rámec validace a `changedFields`, auditní konstanty, router, testy, swag anotace. **Co se upraví:** validace (body 5), `CourseRequest` bez `position`, řazení admin seznamu, `changedFields` bez `position`, README, OpenAPI.

### 2.10 Přenos obsahu

| Položka | Zdroj | Skutečný obsah / ukázka | Návrh |
|---|---|---|---|
| Názvy 6 kurzů | `placeholder-courses.ts` | **skutečné** (hlavička souboru) | do produkce jako koncepty; názvy s „oběť“ čekají na **[K6]** (Q9) |
| Rozsah „8 vyučovacích hodin“, „Jednodenní“, akreditace MPSV, „Optimálně 15 účastníků“ | tamtéž | **skutečné** | `hours` = „Jednodenní · 8 vyučovacích hodin“, `meta` = „Akreditace MPSV“, „Optimálně 15 účastníků“ |
| Obor (`field`) | tamtéž | neuvedeno jako skutečné → ověřit **[K6]** | převést na běžnou velikost; do konceptu, klientka potvrdí |
| Anotace, program, pro koho, co si odnesete | tamtéž | **ukázka** („napsal designér“) | do produkce ne; koncepty bez nich, doplní poradny |
| Věta o lektorkách | tamtéž (`LEKTOR`) | neuvedeno jako skutečné | jen lokálně; v produkci doplní klientka |
| Slugy | tamtéž | provizorní | vzniknou z názvu v adminu |

- **Lokálně:** `make seed-courses` (nový příkaz podle `seed-articles`): vloží 6 kurzů s celým ukázkovým obsahem jako **koncepty**, aby šlo vyvíjet a testovat web i admin; odmítne konfliktní řádky, audit jako systém.
- **Produkce** (rozhodnuto **[U8]** a)): 6 konceptů se skutečnými poli založí redaktorka ručně v adminu (pět polí na kurz; zároveň ověří formulář). Importní příkaz se nedělá. Publikovat lze až po dodání anotace, programu a věty o lektorkách; do té doby web ukáže „Kurzy teď připravujeme“ (kap. 1.3).

### 2.11 Testy a ověření

Kap. 1.5 a 2.9 bod 6. Na webu: karta se dlouhým `hours`, detail se 6 štítky na 320 px, kurz bez `for_whom`/`outcome`, modal i plná stránka. Napojení: změnit `lead` kurzu v adminu, ověřit kartu na `/vzdelavani` a požadavek v logu API, vrátit.

---

## 3. Kdo jsme (pilotní singleton)

### 3.1 Rozsah

Podle Q2 b) a Q8 a): `about.text` (formátovaný text), `about.stats` (rok + čísla s popisky), `about.photo` (fotka poradny + alt). Hero, CTA, linka pomoci, výroční zprávy a „Podporují nás“ nejsou součástí singletonu.

### 3.2 Tabulka (`000007_create_about_page`)

```sql
CREATE TABLE about_page (
    id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    text_html TEXT NOT NULL DEFAULT '',
    stats_year INT CHECK (stats_year BETWEEN 1990 AND 2100),
    stats JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(stats) = 'array'),
    photo_key TEXT,
    photo_alt TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_about_page_photo_alt CHECK (photo_key IS NULL OR btrim(photo_alt) <> ''),
    CONSTRAINT ck_about_page_stats_year CHECK (jsonb_array_length(stats) = 0 OR stats_year IS NOT NULL)
);
INSERT INTO about_page (id, text_html, stats_year, stats) VALUES (1, '<p>…</p>…', 2020, '[…]');
```

- Jediný řádek vložený migrací (vzor singleton v `00`). `stats` je JSONB pole `{value, label}` (stejný přístup jako `courses.program`), API hlídá tvar. Samostatná tabulka statistik by přinesla jen další join.
- `photo_key` je interní klíč úložiště, nikdy se neposílá ven (jako `cover_image_key`).
- Bez `author_id` a `deleted_at` (singleton se nemaže); kdo měnil, je v auditu.
- Obsah `INSERT` viz kap. 3.10.

### 3.3 Stav publikace

**Vždy veřejné**, změna se projeví po uložení (vzor aboutpage). Koncept stránky se nenavrhuje: formulář ukládá až tlačítkem a celý text je vždy jedna hodnota. Invarianty hlídá DB i API: fotka má vždy neprázdný alt, statistiky mají vždy rok.

### 3.4 Formátovaný text (rozhodnuto **[U3]** a))

Text dnes obsahuje odstavce, tučné písmo a jeden odkaz na interní stránku `/vyrocni-zpravy`. Sanitizér článků relativní adresy odmítá (`internal/articles/content.go`) a nadpisy, seznamy a citace by v sazbě do dvou sloupců (`md:columns-2`, `break-inside-avoid` po odstavcích) působily rozbitě.

Schváleno:

- **Podmnožina HTML kontraktu**: `p`, `br`, `strong`, `em`, `a[href]` (http, https, mailto). Sanitizér je stejná `bluemonday` politika jako u článků zúžená o `h2`, `h3`, `ul`, `ol`, `li`, `blockquote`; TipTap v adminu má pro tuto stránku jen tlačítka Tučně, Kurzíva, Odkaz. Podmnožina zaručuje, že cokoli projde zde, projde i sanitizérem článků. Obě politiky se přesunou z `internal/articles` do nového `internal/richtext` (samostatný commit `refactor: move HTML sanitizer to richtext package`) a `CLAUDE.md` API i adminu se doplní o druhý profil kontraktu.
- **Odkaz na výroční zprávy zůstane v kódu webu** jako pevná věta pod editovatelným textem („Co jsme za jednotlivé roky udělali, najdete ve výročních zprávách.“ s `resolve('/vyrocni-zpravy')`). Kontrakt se kvůli relativním odkazům nemění.
- Limit 20 000 znaků HTML a 6 000 znaků viditelného textu (`HasText`); prázdný text je chyba (`text_html`: „Text is required.“), protože stránka bez textu nedává smysl.

### 3.5 Statistiky

- `stats_year`: celé číslo 1990 až aktuální rok + 1; povinné, když je aspoň jedna položka.
- `stats`: max. 8 položek (mřížka 4 sloupce od `lg`, dvě řady jsou ještě čitelné); `value` povinné, max. 12 znaků (víc přeteče sloupec `text-5xl`), jen číslice, mezery, `,`, `.`, `%`, `+`, `–`; API převede běžné mezery mezi číslicemi na nezlomitelné (U+00A0, česká konvence podle komentáře na stránce); `label` povinné, max. 120 znaků. Duplicitní `label` je chyba (`stats[i].label`: „Duplicate item.“), protože web jím klíčuje.
- Web: nadpis „Data za rok {stats_year}“ z API; bez položek se sekce nevykreslí.

### 3.6 Fotka poradny

- **Formáty a limity** jako u článků: JPEG, PNG, WebP do 10 MiB a 8000 × 8000 px, EXIF orientace, přepočet bez metadat.
- **Bez ořezu na pevný poměr.** Slot na webu má pevnou výšku 240/340/440 px a šířku kontejneru, takže poměr se mění od ~1,4 : 1 (mobil) po ~2,8 : 1 (počítač) a ořez dělá stejně `object-cover`. Profil `page_photo`: varianty `md` (šířka 960 px) a `lg` (šířka 1920 px) se zachovaným poměrem stran, JPEG kvalita 82; menší zdroj se nezvětšuje. Admin doporučuje 1320 × 880 a víc, na šířku; ohnisko u kraje fotky se může na mobilu oříznout (rozšíření o ohnisko až při potřebě).
- **Alt** povinný: upload je multipart s poli `file` a `alt` (alt může být i uložený dřív); bez altu `400` (`photo_alt`: „Alt text is required for the photo.“). Smazání altu, když je fotka, je také `400`. Max. 300 znaků.
- **Klíče** `pages/about/<uuid>/md.jpg`, `…/lg.jpg`; allowlist v `IsPublicVariantKey`.
- Souběh a úklid objektů přesně jako `SetCover`/`RemoveCover` (nové objekty před transakcí, staré po potvrzeném commitu).
- Soukromí: admin u uploadu upozorní „Na fotce nesmí být poznat klienti ani návštěvníci poradny.“ (docs/02, SECTIONS.md 1.3).

### 3.7 Endpointy

Podle `00` a cest vzoru `m2safe-api` (`GET /v1/about-page`, `GET`/`PATCH /v1/admin/about-page`, `PUT`/`DELETE /v1/admin/about-page/image`). Na rozdíl od vzoru je veřejný endpoint bez přihlášení a `DELETE` bez fotky je no-op (jako u titulního obrázku článku), ne `404`:

| Metoda a cesta | Účel |
|---|---|
| `GET /v1/about-page` | veřejné: `{data: {text_html, stats_year, stats: [{value, label}], photo_url, photo_url_large, photo_alt, updated_at}}`; bez fotky `photo_*` `null`; bez statistik `stats: []`, `stats_year: null` |
| `GET /v1/admin/about-page` | totéž + `created_at` |
| `PATCH /v1/admin/about-page` | změní jen poslaná pole (`text_html`, `stats_year`, `stats`, `photo_alt`); `stats` se posílá vždy celé; posune `updated_at` |
| `PUT /v1/admin/about-page/image` | multipart `file` (+ volitelně `alt`), timeout 120 s jako u článků |
| `DELETE /v1/admin/about-page/image` | odstraní fotku; alt zůstane uložený |

### 3.8 Audit

Subject `SubjectAboutPage` s `SubjectID = 1`. `about_page_updated` (entity `AboutPage`, `EntityID = 1`, metadata `changed_fields`), `about_page_photo_uploaded` a `about_page_photo_removed` (entity `Image`, bez `EntityID`, protože obrázky nemají vlastní tabulku; metadata `{replaced}`). Vzor `m2safe-api` má tabulku `images` a do `EntityID` dává ID obrázku; tabulka obrázků se kvůli tomu nezavádí, stejně jako u titulních obrázků článků.

### 3.9 Web a admin

**Web:**

- Nový endpoint `about_api.get()` a typ `types/about-page.ts` (`AboutPage`).
- `kdo-jsme/+page.server.ts` načte singleton ve vlastním `try` (kap. 1.3).
- `+page.svelte`: slot fotky → `<img>` s `srcset` (`md`, `lg`), `sizes`, `object-cover`, `alt` z API; čárkovaný rámeček zmizí. Text → `{@html text_html}` v kontejneru se stejnými třídami (HTML je sanitizované v API; styl odstavců a odkazů přes třídy na rodiči, protože HTML nenese `class`). Pod textem pevná věta s odkazem na výroční zprávy (kap. 3.4). Statistiky z API; `STATISTICS` a TODO komentáře k fotce se odstraní.
- `FOUNDED_YEAR` zůstává v heru a meta popisu (kód); v editovatelném textu je rok napsaný přímo.

**Admin `/about` („Kdo jsme“, vzor `m2safe-admin/src/routes/about`):**

- `PageHeader` „Kdo jsme“ s odkazem „Zobrazit na webu“.
- `Card` „Fotka poradny“: náhled, `UploadArea` (JPEG, PNG, WebP, 10 MB), pole „Popis fotky pro čtečky“ (povinné), „Odstranit fotku“ přes `ConfirmDialog`.
- `Card` „Text o organizaci“: TipTap s podmnožinou (Tučně, Kurzíva, Odkaz), poznámka, že věta o výročních zprávách se doplní sama.
- `Card` „Čísla“: Rok (`Input type=number`), `RepeatableGroup` (Číslo, Popisek), max. 8, nápověda „Čísla musí odpovídat výroční zprávě za uvedený rok.“
- Jedno „Uložit“ pro text a čísla (`PATCH` jen se změněnými poli); fotka se ukládá hned po výběru (jako titulní obrázek článku i ve vzoru).
- Odchylky od vzoru: odstranění fotky s potvrzením (vzor bez potvrzení), chyby u polí místo toastu s první chybou, nápověda bez věty „Fotka se ořízne na střed“ (API neořezává, kap. 3.6), načítání přes `Skeleton` místo falešného průběhu.

### 3.10 Přenos obsahu

| Položka | Zdroj | Skutečný obsah / ukázka | Návrh |
|---|---|---|---|
| 4 odstavce textu | `kdo-jsme/+page.svelte` | **skutečný obsah z kódu** (není označený jako ukázka; potvrzení klientkou se neeviduje) | migrace `000007` vloží první tři odstavce a z posledního „Jsme zapsaný spolek.“; rok napsaný jako 2007 podle `FOUNDED_YEAR` (otázka 2005 / 2007 **[K7]**) |
| Věta o registrujícím úřadu a akreditaci | `TODO` v kódu | chybí údaje | nevkládat; doplní redaktorka po **[K7]** |
| Statistiky 2020 (458, 2 859, 105, 2 727) | `STATISTICS` | **skutečné** (výroční zpráva 2020) | migrace s `stats_year = 2020`; aktuální čísla **[K2]** |
| Fotka poradny | — | chybí | prázdné do dodání **[K3]** |

Vložení textu z kódu migrací schválila uživatelka 2026-12-21. Je to v pořádku i podle vzoru: jde o jediný řádek singletonu a migrace ho vkládá i podle vzoru. Ukázková data se nevkládají.

### 3.11 Testy

Unit: podmnožina sanitizéru (zachová povolené, odstraní `h2`, `ul`, relativní odkaz), statistiky (limity, znaky, převod mezer, duplicitní popisky, rok bez položek a naopak), profil `page_photo` (poměr stran zachovaný, menší zdroj se nezvětší, alfa na bílém, metadata pryč), allowlist klíčů. Handler: `PATCH` jen poslaných polí, `400` tvar, upload bez altu, `DELETE` bez fotky. Integrační: migrace vloží řádek, druhý řádek nejde vložit, auditní záznamy. Web: krajní hodnoty (dlouhý odstavec, dlouhé slovo, 8 statistik s 12znakovou hodnotou, fotka na výšku i velmi široká) na 4 šířkách.

---

## 4. Výroční zprávy

### 4.1 Tabulka (`000008_create_annual_reports`)

```sql
CREATE TABLE annual_reports (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    year INT NOT NULL CHECK (year BETWEEN 1990 AND 2100),
    file_key TEXT,
    file_size_bytes BIGINT CHECK (file_size_bytes > 0),
    file_sha256 TEXT,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT ck_annual_reports_file CHECK ((file_key IS NULL) = (file_size_bytes IS NULL)),
    CONSTRAINT ck_annual_reports_published_has_file CHECK (published_at IS NULL OR file_key IS NOT NULL)
);
CREATE UNIQUE INDEX uq_annual_reports_year ON annual_reports (year) WHERE deleted_at IS NULL;
CREATE INDEX idx_annual_reports_public ON annual_reports (year DESC) WHERE published_at IS NOT NULL AND deleted_at IS NULL;
```

- Jeden rok = jedna zpráva (unikátní mezi nesmazanými).
- `title` se neukládá: API ho skládá jako „Výroční zpráva {year}“ (web ho používá jen jako přístupný název karty). Kdyby klientka chtěla jiné názvy (např. „Výroční zpráva 2024 – zkrácená verze“), přidá se sloupec později.
- `file_sha256` slouží k ETagu a ke kontrole, že se nahrál stejný soubor; ven se neposílá.
- Původní název souboru se neukládá (může obsahovat jména nebo interní poznámky).

### 4.2 Stav publikace a řazení

Koncept / publikováno (`published_at`), publikace vyžaduje soubor (DB i API). Řazení podle `year DESC`, bez `position`. Stažení z webu a soft delete jako u článků. Náhrada souboru u publikované zprávy je povolená (oprava překlepu v PDF) a projeví se hned.

### 4.3 Veřejné endpointy

`GET /v1/annual-reports` → `{data: AnnualReport[]}`: `id`, `year`, `title`, `file_url` (`PUBLIC_FILES_BASE_URL` + klíč), `file_size_bytes`, `published_at`. Bez stránkování (desítky položek), řazení `year DESC`.

**Proti typu webu** `AnnualReport { id, year, title, file_url, file_size_bytes|null, published_at }`: shoda pole po poli; `file_size_bytes` z API nikdy není `null` (typ webu může zůstat). Na webu se změní:

- odstranit „PREDBEZNY“ u typu a endpointu, loader podle kap. 1.3, smazat `placeholder-annual-reports.ts`;
- karta „Starší · Celý archiv od {FOUNDED_YEAR}“ vede na prázdnou `/vyrocni-zpravy`. Rozhodnuto **[U7]** a): protože seznam na Kdo jsme ukazuje všechny zprávy, kartu „Starší“ skrýt, dokud archivní stránka nebude mít obsah; odkaz v patičce na `/vyrocni-zpravy` řeší samostatně (stránka teď ukazuje „Obsah teprve vznikne“);
- popisek karty „Otevřít“ místo „Stáhnout“ (**[U6]** a)); přístupný název karty se upraví stejně;
- bez publikovaných zpráv se sekce nevykreslí (kap. 1.3).

### 4.4 Admin endpointy

| Metoda a cesta | Účel |
|---|---|
| `GET /v1/admin/annual-reports` | všechny nesmazané, `year DESC`; `{id, year, title, status, file_url, file_size_bytes, published_at, created_at, updated_at}` |
| `POST /v1/admin/annual-reports` | `{year}` → koncept bez souboru |
| `GET /v1/admin/annual-reports/{id}` | detail |
| `PATCH /v1/admin/annual-reports/{id}` | změna roku (kontrola unikátnosti) |
| `PUT /v1/admin/annual-reports/{id}/file` | multipart `file`, PDF (kap. 4.6), timeout 120 s |
| `POST …/{id}/publish`, `POST …/{id}/unpublish` | publikace / stažení |
| `DELETE /v1/admin/annual-reports/{id}` | soft delete; objekt v úložišti se smaže po commitu |

Chyby: duplicitní rok `400` `year`: „An annual report for this year already exists.“; publikace bez souboru `400` `file`: „Upload the PDF before publishing.“; soubor (kap. 4.6) `400` `file`. Odebrání souboru bez náhrady se nenavrhuje (zprávu lze smazat).

### 4.5 Audit

Subject = entity = výroční zpráva (`SubjectAnnualReport`, `AnnualReport`): `annual_report_created` (`{year}`), `annual_report_updated` (`changed_fields`), `annual_report_file_uploaded` (`{replaced, size_bytes}`), `annual_report_published`, `annual_report_unpublished`, `annual_report_deleted`.

### 4.6 PDF: kontrola, uložení, vydání

**Srovnání se vzory.** Ani `m2safe-api`, ani `resot-api` nemají balíček pro dokumenty. PDF projektů kontrolují nanejvýš podle přípony (`filepath.Ext == ".pdf"`), bez limitu velikosti a bez kontroly obsahu; klíč v S3 skládají z původního názvu souboru bez úpravy; ven je vydávají přes hodinové presigned URL (`inline`, `application/pdf`) bez vlastních hlaviček; po smazání objekt v S3 většinou zůstává (maže ho jen jedno místo v `resot-api`). Persefona proto přebírá jen tvar endpointů (`PUT …/file` s polem `file`) a audit (subject = nadřazený záznam), kontrolu, klíče, vydání a úklid dělá podle vlastního `internal/images`.

**Kontrola při nahrání** (bez nové závislosti):

- velikost max. **30 MiB** (rozhodnuto **[U11]**);
- obsah začíná `%PDF-1.` nebo `%PDF-2.` (signatura z bajtů, ne z přípony ani `Content-Type`), v posledních 1024 bajtech je `%%EOF`;
- šifrované PDF (`/Encrypt` v posledním trailer slovníku nebo ve slovníku posledního xref proudu) se odmítne: veřejná zpráva nemá mít heslo a šifrovaný soubor nejde zkontrolovat ani prohlédnout.

**Zpracování bez načtení celého souboru do paměti** (**[U11]**). Na rozdíl od obrázků (`readCoverUpload` čte celý soubor, protože se dekóduje) se PDF nikdy nenačítá celé:

1. Handler obalí tělo `http.MaxBytesReader` (30 MiB + rezerva na multipart), čte přes `r.MultipartReader()` (ne `ParseMultipartForm`, který by soubor ukládal sám) a najde část `file`.
2. Část se kopíruje `io.Copy` (buffer 32 KiB) přes `io.LimitReader(part, 30 MiB + 1)` do **dočasného souboru** (`os.CreateTemp` v adresáři z konfigurace, výchozí `os.TempDir()`, práva `0600`). Cestou se přes `io.MultiWriter` průběžně počítá **sha256** a velikost. Přesáhne-li velikost limit, kopírování skončí hned a odpověď je `400` (`file`: „The PDF must not exceed 30 MB.“); zbytek těla se nečte.
3. **Signatura** se kontroluje z prvních bajtů hned po jejich přečtení (prvních 8 bajtů se přečte zvlášť před kopírováním zbytku); neplatná signatura ukončí nahrávání dřív, než se zapíše zbytek.
4. Po zápisu se **konec** čte z dočasného souboru přes `ReadAt`: posledních 1024 bajtů pro `%%EOF` a `startxref`. Z offsetu `startxref` se přečte nekomprimovaný slovník traileru nebo xref proudu (max. 64 KiB) a hledá se v něm `/Encrypt`. Šifrované PDF má `/Encrypt` v každém traileru, takže stačí poslední. Neplatný nebo chybějící `startxref` = `400` („The file is not a valid PDF.“).
5. Teprve platný soubor se nahraje do úložiště ze stejného dočasného souboru se **známou velikostí** (nová metoda úložiště `PutStream(ctx, key, r io.Reader, size int64, contentType)`; minio-go pak streamuje po částech a nedrží celý soubor v paměti). sha256 a velikost jdou do DB, sha256 je i `ETag` při vydávání.
6. Dočasný soubor se zavře a smaže v `defer` (i po chybě a panice). Mezi požadavky na disku nic nezůstává.

Proč dočasný soubor a ne přímé streamování do S3: kontrola konce (`%%EOF`, `startxref`, `/Encrypt`) potřebuje náhodný přístup do souboru, a do úložiště se tak nikdy nedostane neplatný objekt, který by se musel mazat. Přímé streamování s neznámou velikostí by navíc nechalo minio-go bufferovat celé části v paměti.

**Souběh:** vlastní brána `pdfUploadGate` se **2 sloty** (stejný mechanismus jako `processingGate` v `internal/images`, ale oddělená, protože práce s PDF je síťová a disková, ne výpočetní, a nesmí blokovat zpracování fotek). Slot se bere před čtením souboru a čekání respektuje `ctx` (zrušený požadavek frontu opustí). Na disku tak leží nejvýš 2 × 30 MiB. Route má delší timeout než upload obrázků (300 s místo 120 s), protože 30 MiB na pomalém připojení trvá déle.
- Hlubší kontrola na škodlivý obsah (JavaScript, `/Launch`, vložené soubory) **není v rozsahu** (rozhodnutí v `03`, Odložené otázky 2). Prosté hledání klíčových slov v bajtech by dávalo falešný pocit bezpečí, protože slovníky mohou být uvnitř komprimovaných objektových proudů. Riziko snižuje způsob vydání níže a to, že zprávy nahrávají pracovnice organizace.
- Ruční kontrolní seznam v adminu u nahrání: „Zkontrolujte, že PDF neobsahuje osobní údaje klientů a že ve vlastnostech souboru (autor, název) není nic interního.“ (metadata PDF API neodstraňuje).

**Uložení:** klíč `annual-reports/<id>/<uuid>.pdf`; nové nahrání = nový klíč (cache nikdy nevydá starý soubor pod novou adresou), starý objekt se smaže po commitu.

**Vydání** `GET /files/{key}` (nový handler v `internal/files`, allowlist `\Aannual-reports/[1-9][0-9]{0,9}/<uuid>\.pdf\z`, nic jiného):

- `Content-Type: application/pdf` (pevně, uložený typ se nepoužije);
- `Content-Disposition: inline; filename="vyrocni-zprava-2024.pdf"` (**[U6]** a)): neutrální název bez jména organizace;
- `X-Content-Type-Options: nosniff`, `Cache-Control: public, max-age=31536000, immutable`, `ETag` (sha256), `If-None-Match` → `304`;
- `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` a `Cross-Origin-Resource-Policy: same-site`; `sandbox` se nenavrhuje, protože vestavěný prohlížeč PDF v Chromiu ho podle dostupných informací nerespektuje dobře (ověřit při implementaci ve třech prohlížečích);
- soubor se streamuje z úložiště přes API (bucket zůstává soukromý, žádné presigned URL), stejně jako `/images/*`.

**Proč `inline` a ne `attachment`** (rozhodnuto **[U6]** a)): `attachment` uloží soubor do složky Stažené a do historie stahování, což je stopa návštěvy, kterou člověk pod dohledem nemusí umět smazat (stránka `/jak-skryt-navstevu`). `inline` otevře PDF v prohlížeči; zůstane jen v historii, kterou návod na skrytí návštěvy pokrývá. Popisek karty je „Otevřít“ místo „Stáhnout“.

**Omezení: Chrome na Androidu** PDF inline nezobrazí a soubor vždy stáhne, bez ohledu na `Content-Disposition`. Na Androidu proto stopa ve Stažených zůstane; neutrální název souboru (`vyrocni-zprava-2024.pdf`) ji jen zmírňuje. Budoucí stránka `/jak-skryt-navstevu` musí zmínit mazání stažených souborů (zapsáno v [03-otevrene-otazky.md](03-otevrene-otazky.md)).

### 4.7 Admin obrazovky

- **Seznam `/annual-reports`:** `PageHeader` „Výroční zprávy“ + „Přidat zprávu“; `Table` (rok, stav, velikost, odkaz „Otevřít PDF“, akce Publikovat / Stáhnout z webu / Smazat). Stažení a smazání přes `ConfirmDialog`.
- **Přidání a úprava `/annual-reports/[id]`:** `Card` „Zpráva“: Rok; `Card` „Soubor PDF“: `UploadArea` (`accept="application/pdf"`, 30 MB, průběh nahrávání), po nahrání velikost a odkaz na soubor, kontrolní seznam (kap. 4.6), „Nahradit soubor“. „Publikovat“ je neaktivní, dokud není soubor (s vysvětlením vedle tlačítka).

### 4.8 Přenos obsahu

Ukázky v `placeholder-annual-reports.ts` (roky 2020–2024, velikosti, `file_url: '#'`) jsou **vymyšlené**; nepřenáší se nic. PDF od roku 2007 (nebo od kterého roku) dodá klientka **[K4]**. Lokálně `make seed-annual-reports` nahraje malé testovací PDF vygenerované v testu (ne skutečné zprávy) jako koncepty.

### 4.9 Testy

Unit: signatura, `%%EOF`, `startxref` a `/Encrypt` (klasický trailer i xref proud), prázdný a příliš velký soubor (kopírování skončí u limitu, dočasný soubor se smaže), sha256 shodný s celým souborem, brána se 2 sloty a zrušení čekání, allowlist klíčů, hlavičky handleru (`inline`, název souboru, `nosniff`, CSP, `304`). Handler: unikátní rok, publikace bez souboru, náhrada souboru u publikované zprávy. Integrační: životní cyklus včetně úklidu objektu po smazání (falešné úložiště) a souběžného nahrání. Web: 1 zpráva, 20 zpráv (vodorovný posun), žádná (sekce skrytá), výpadek API.

---

## 5. Projekty a roky podpory

### 5.1 Rozhodnutí a výchozí stav

Q5 a): rok je samostatná redakční položka s úvodem, projekty se do roků přiřazují ručně a projekt může být ve více letech (zda víceletý projekt dávat do všech let, rozhodne klientka **[K1]**; model podporuje obojí). Q6 b): sponzory nezavádět, poskytovatele pokrývají projekty. Web ukazuje projekty jen na Kdo jsme (záložky po letech); detail projektu ani stránka `/projekty` nejsou.

### 5.2 Tabulky (`000009_create_support_tables`)

```sql
-- Poskytovatel (grant, dotace): jméno a logo se zadávají jednou a sdílí je všechny jeho projekty.
CREATE TABLE funders (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    logo_key TEXT,
    logo_alt TEXT,
    created_at, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX uq_funders_name ON funders (lower(name)) WHERE deleted_at IS NULL;

CREATE TABLE projects (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    funder_id INT REFERENCES funders (id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    perex TEXT NOT NULL DEFAULT '',
    starts_on DATE NOT NULL,
    ends_on DATE,
    created_at, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,
    CONSTRAINT ck_projects_period CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
CREATE INDEX idx_projects_funder_id ON projects (funder_id);

CREATE TABLE support_years (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    year INT NOT NULL CHECK (year BETWEEN 1990 AND 2100),
    intro TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ,
    created_at, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX uq_support_years_year ON support_years (year) WHERE deleted_at IS NULL;

-- Ruční přiřazení projektu do roku s pořadím v roce. Projekt může být ve více letech.
CREATE TABLE support_year_projects (
    support_year_id INT NOT NULL REFERENCES support_years (id) ON DELETE CASCADE,
    project_id INT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    position INT NOT NULL CHECK (position >= 0),
    PRIMARY KEY (support_year_id, project_id),
    CONSTRAINT uq_support_year_projects_position UNIQUE (support_year_id, position) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_support_year_projects_project_id ON support_year_projects (project_id);
```

(Zkrácený zápis `created_at, updated_at` je jen v návrhu; migrace je rozepíše.)

**Poskytovatel jako samostatná tabulka** (rozhodnuto **[U4]** a)): stejní poskytovatelé (kraj, město, ministerstvo, EU) se opakují každý rok v několika projektech. Jedno logo nahrané jednou se nemůže rozejít mezi projekty a redaktorka ho nenahrává znovu. Alternativa (jméno a logo přímo u projektu) je jednodušší o jednu obrazovku, ale vede k duplicitám.

**Pole z typu webu, která se nezavádějí:** `slug`, `cover_image_url`, `content_html`, `updated_at` (`Project`). Web je nepoužívá a detail projektu ani `/projekty` nejsou ve fázi 1. Přidají se migrací až s detailem projektu.

### 5.3 Stav publikace a řazení

- **Publikuje se rok**, ne projekt (schváleno **[U12]**): rok má koncept / publikováno; na webu jsou jen publikované roky a v nich nesmazané projekty. Projekt a poskytovatel stav nemají; změna projektu v publikovaném roce se projeví hned (jako úprava publikovaného článku). Rok lze připravit jako koncept a publikovat najednou.
- Publikace roku vyžaduje aspoň jeden projekt (`400` `projects`: „Add at least one project before publishing.“). Prázdný publikovaný rok by na webu ukázal „Pro tento rok data teprve doplníme.“ Bez publikovaných let se sekce „Podporují nás“ nevykreslí (kap. 1.3); výzva „Chci podpořit“ je mimo panely let, takže o ní rozhodne webová část úkolu 8.
- Pořadí let: `year DESC` (web řadí sám). Pořadí projektů v roce: `support_year_projects.position`.
- Smazání projektu (soft delete) odebere jeho přiřazení ve stejné transakci; potvrzovací dialog v adminu vyjmenuje roky, ze kterých zmizí. Poskytovatele s nesmazanými projekty smazat nejde (`409` „Funder is used by projects.“).

### 5.4 Veřejné endpointy

`GET /v1/support-years` → `{data: SupportYear[]}`:

```json
{ "data": [ { "year": 2026, "intro": "…", "projects": [
  { "id": "12", "title": "…", "perex": "…", "starts_on": "2026-01-01", "ends_on": null,
    "funder_name": "…", "funder_logo_url": "https://api…/images/funders/3/<uuid>/logo.png", "funder_logo_alt": null } ] } ] }
```

Jen publikované, nesmazané roky (`year DESC`), v nich nesmazané projekty v pořadí `position`. Bez stránkování.

**Proti typům a stubům webu** (`types/project.ts`, `types/support-year.ts`, `lib/api/endpoints/projects.ts`):

| Web dnes | API návrh | Změna na webu |
|---|---|---|
| `GET /v1/projects/by-year` | `GET /v1/support-years` | nový endpoint `support_years_api.list()`; stub `projects.by_year` smazat |
| `GET /v1/projects`, `GET /v1/projects/{slug}` (stub, nepoužitý) | nejsou | smazat stuby i typ `Project` |
| `ProjectMinimal.slug`, `cover_image_url` | nejsou | odstranit z typu (nikde se nečtou) |
| `funder_name: string \| null` | `null` bez poskytovatele | beze změny |
| `funder_logo_alt: string \| null` | `null`, když není zvláštní alt | beze změny (fallback na `funder_name` už je v `ProjectSupportCard`) |
| `SupportYear { year, intro, projects }` | stejné | odstranit „PREDBEZNY“, komentář „seskupení je redakční“ zůstává |
| `placeholder-support-years.ts` | — | smazat, loader podle kap. 1.3 |

`ProjectSupportCard` už verzálky dělá CSS a logo vkládá s `object-contain`, takže rozložení se nemění. Logo přichází z API domény; web nemá CSP, která by to blokovala (ověřit při implementaci).

### 5.5 Admin endpointy

| Metoda a cesta | Účel |
|---|---|
| `GET/POST /v1/admin/funders`, `GET/PATCH/DELETE /v1/admin/funders/{id}` | poskytovatelé (`name` max. 200, `logo_alt` max. 300); duplicitní jméno `400` |
| `PUT/DELETE /v1/admin/funders/{id}/logo` | logo (kap. 5.6) |
| `GET/POST /v1/admin/projects`, `GET/PATCH/DELETE /v1/admin/projects/{id}` | projekty; admin tvar obsahuje i `years: [2025, 2026]` (kde je projekt přiřazený) |
| `GET/POST /v1/admin/support-years`, `GET/PATCH/DELETE /v1/admin/support-years/{id}` | roky (`year`, `intro`) |
| `PUT /v1/admin/support-years/{id}/projects` | `{project_ids: [...]}`: celé složení roku a pořadí najednou |
| `POST …/support-years/{id}/publish`, `…/unpublish` | publikace roku |

Validace:

- projekt: `title` povinné, max. 200 (karta má `h3` vedle loga); `perex` max. 600, povinný vždy, protože karta bez popisu je prázdná (schváleno **[U12]**); `starts_on` povinné, `ends_on` ≥ `starts_on`; `funder_id` existující nesmazaný poskytovatel nebo `null`;
- rok: `year` unikátní mezi nesmazanými, `intro` prostý text max. 1000;
- složení roku: každé ID jen jednou (`400` `project_ids[i]`: „Duplicate item.“), jen existující nesmazané projekty (`project_ids[i]`: „Project not found.“), max. 50.

### 5.6 Loga poskytovatelů

- **Formáty:** PNG, WebP, JPEG do 5 MiB a 8000 × 8000 px; dekódování z bajtů jako u fotek.
- **Bez ořezu, se zachováním průhlednosti.** Profil `logo`: zmenšit, aby se vešlo do 760 × 384 px (4× box 190 × 96 px na webu), poměr stran zachovaný, menší zdroj se nezvětšuje; výstup **PNG s alfa kanálem** (bez kompozice na bílé, na rozdíl od JPEG variant). Jedna varianta `logo.png` stačí (malé soubory). Metadata se při přepočtu ztratí.
- **SVG se nepřijímá** (rozhodnuto **[U5]** a)). SVG je dokument, ne obrázek: může obsahovat `<script>`, obslužné atributy (`onload`), `<foreignObject>` s HTML a odkazy na externí zdroje. Logo se vydává z domény API; kdyby ho někdo otevřel přímo, skript by běžel v původu `api.persefona.cz`, kde platí přihlašovací cookie adminu, a mohl by volat admin API jménem přihlášené redaktorky. Bezpečné přijetí SVG by vyžadovalo sanitizér SVG (nová závislost) nebo převod na rastr (pro Go není spolehlivá knihovna bez CGO) a k tomu hlavičky `Content-Security-Policy: sandbox`. Pro loga stačí PNG v dostatečném rozlišení; admin u uploadu napíše „Logo nahrajte jako PNG s průhledným pozadím, aspoň 400 px široké. SVG převeďte na PNG.“
- Klíč `funders/<id>/<uuid>/logo.png`, allowlist; route `/images/*` pro tento prefix vrací `Content-Type: image/png`.
- **Alt:** `funder_name` je povinné, takže logo má vždy přístupný název (publicita EU, SECTIONS.md 1.3); `logo_alt` jen když logo obsahuje víc než jméno (např. „Evropská unie – Evropský sociální fond plus“).

### 5.7 Audit

| Událost | Subject | Entity |
|---|---|---|
| `funder_created`, `funder_updated`, `funder_deleted` | poskytovatel | poskytovatel |
| `funder_logo_uploaded`, `funder_logo_removed` | poskytovatel | `Image` (bez ID) |
| `project_created`, `project_updated`, `project_deleted` (metadata `{removed_from_years: [2025]}`) | projekt | projekt |
| `support_year_created`, `support_year_updated`, `support_year_published`, `support_year_unpublished`, `support_year_deleted` | rok podpory | rok podpory |
| `support_year_projects_changed` (metadata `{added: [ids], removed: [ids], reordered: bool, ids: [ID projektů v novém pořadí]}`) | rok podpory | rok podpory |

### 5.8 Admin obrazovky

V `Sidebar` skupina „Podporují nás“ se třemi položkami:

- **Roky podpory `/support-years`:** seznam (rok, stav, počet projektů, akce Publikovat / Stáhnout z webu / Smazat). Detail roku: `Card` „Rok“ (Rok, Úvod `Textarea`), `Card` „Projekty v roce“: `OrderList` přiřazených projektů s „Odebrat z roku“ (`ConfirmDialog`), pod ním výběr „Přidat projekt“ (nativní `<select>` s nepřiřazenými projekty, bez `bits-ui`) a odkaz „Založit nový projekt“; „Uložit projekty“ pošle celé složení.
- **Projekty `/projects`:** seznam (název, poskytovatel, období, roky). Formulář: Název, Popis (`perex`), Poskytovatel (`<select>` + odkaz na správu), Začátek, Konec (prázdný = bez známého konce), přehled let, kde je projekt zařazený. Smazání přes `ConfirmDialog` s výčtem let.
- **Poskytovatelé `/funders`:** seznam (jméno, logo, počet projektů). Formulář: Jméno, `Card` „Logo“ (`UploadArea`, PNG/WebP/JPEG, 5 MB, náhled na šedém i bílém podkladu, aby byla vidět průhlednost), Alternativní text loga (volitelné), „Odstranit logo“ přes `ConfirmDialog`.

### 5.9 Přenos obsahu

Všechno v `placeholder-support-years.ts` je **zjevně zástupné** („Ukázkový projekt…“, „Ukázkový poskytovatel…“); nepřenáší se nic. Seznam projektů po letech, poskytovatele, loga a případné povinné texty publicity dodá klientka **[K5]**. Lokálně `make seed-support` vloží zástupná data jako koncepty (stejné texty jako dnešní ukázky, aby šly testovat krajní délky).

Text výzvy pod záložkami („Naši práci umožňují granty a dotace…“, „Chci podpořit“) zůstává v kódu (Fáze 2).

### 5.10 Testy

Unit: profil `logo` (průhledný PNG zůstane průhledný, žádný ořez, široké i vysoké logo, menší se nezvětší), validace složení roku (duplicity, smazaný projekt, cizí ID), období. Handler: `409` u mazání použitého poskytovatele, publikace prázdného roku. Integrační: projekt ve dvou letech, smazání projektu odebere přiřazení a zapíše audit, změna pořadí s odloženou unikátností. Web: rok s jedním a s osmi projekty, projekt ve dvou letech, poskytovatel bez loga, velmi široké a velmi vysoké logo, dlouhé jméno poskytovatele, 15 let (vodorovný posun záložek).

---

## 6. Přehled migrací a událostí

| Migrace | Obsah | Úkol |
|---|---|---|
| — | kurzy: beze změny schématu | kurzy |
| `000007_create_about_page` | singleton + vložený řádek | Kdo jsme |
| `000008_create_annual_reports` | výroční zprávy | výroční zprávy |
| `000009_create_support_tables` | `funders`, `projects`, `support_years`, `support_year_projects` | projekty |

Nové konstanty v `internal/audit/model.go`: akce z kap. 2.7, 3.8, 4.5, 5.7; entity `Course`, `AboutPage`, `Image`, `AnnualReport`, `Funder`, `Project`, `SupportYear`; subjekty `SubjectCourse`, `SubjectAboutPage`, `SubjectAnnualReport`, `SubjectFunder`, `SubjectProject`, `SubjectSupportYear`.

Nové proměnné prostředí: `PUBLIC_FILES_BASE_URL` (výroční zprávy), volitelně adresář pro dočasné soubory uploadu PDF (výchozí `os.TempDir()`; na Railway ověřit, že je zapisovatelný a má aspoň 60 MiB místa). Před produkcí doplnit do postupu pro Railway.

---

## 7. Rozdělení implementace

Každý úkol má jednu větev se stejným názvem ve všech dotčených repech, v každém repu pořadí **API → web → admin** a stejné pořadí slučování. Úkoly jdou za sebou (každý další z aktuálního `main` po sloučení předchozího), protože sdílejí `internal/images`, `internal/audit/model.go` a komponenty adminu.

| # | Úkol a větev | API | Web | Admin |
|---|---|---|---|---|
| 5 | **Kurzy** `feat/courses-admin` | převzetí `wip` + úpravy (kap. 2.9), `seed-courses` | štítky `hours` + `meta`, nadpis sekce, loadery bez ukázek, smazat `placeholder-courses.ts` | `RepeatableList`, `RepeatableGroup`, `OrderList`, seznam a formulář kurzů, sidebar |
| 6 | **Kdo jsme** `feat/about-page` | `000007`, `internal/richtext`, profil `page_photo`, endpointy | fotka, text, statistiky z API, loader | `UploadArea`, stránka `/about`, TipTap s podmnožinou |
| 7 | **Výroční zprávy** `feat/annual-reports` | `000008`, `internal/files`, `/files/*`, `PUBLIC_FILES_BASE_URL` | typ a endpoint bez PREDBEZNE, loader, skrytá karta „Starší“, popisek „Otevřít“ | seznam a formulář s PDF |
| 8 | **Projekty a roky podpory** `feat/support-years` | `000009`, profil `logo`, endpointy | `support_years_api`, úprava typů, smazání stubů a ukázek | poskytovatelé, projekty, roky |
| 9 | **Podmínka spuštění** `fix/launch-placeholders` (jen web) | — | skrýt zpětné vazby a média, Aktuality bez ukázek podle kap. 1.3, smazat stub `sponsors` (Q6 b) | — |

Úkol 9 nezávisí na 5–8 a může jít kdykoli; před produkcí musí být hotový. Každý úkol končí aktualizací `04-stav-projektu.md` a `CLAUDE.md` API (rozsah na `main`, seznam migrací a událostí).

---

## 8. Mimo fázi 1, ale souvisí

- **Zpětné vazby a mediální výstupy** (odloženo v `03`, Q7): sekce musí být před spuštěním skryté (úkol 9).
- **Aktuality:** fallback na `placeholder-articles.ts` porušuje podmínku spuštění stejně jako ostatní (úkol 9).
- **Fotka Vzdělávání** (Fáze 2) použije profil `page_photo` z úkolu 6 beze změny.
- **Detail projektu a `/projekty`:** až s rozhodnutím o obsahu; přidá `slug`, `content_html` a obrázek.
- **Archiv `/vyrocni-zpravy`** a odkaz v patičce na prázdnou stránku (souvisí s [U7]).

---

## 9. Otázky a rozhodnutí

### 9.1 Rozhoduje uživatelka (rozhodnuto 2026-12-21)

**U1. Ruční pořadí (kurzy, projekty v roce).**
- a) Samostatný `PUT …/order` s celým seznamem ID, jedna transakce; `position` se z editace položky odstraní. Audit jednou událostí na změnu pořadí.
- b) `position` v editaci položky jako ve `wip`; přesun = dvě úpravy, nejsou atomické a každá zapíše `course_updated`.

Ani jeden vzor endpoint pro pořadí nemá (`m2safe-api` přidává na konec, `resot-api` má číselné pole `display_order` v editaci), takže a) je vědomá odchylka. Doporučuji **a)**. Audit pořadí: jedna událost `courses_reordered` bez ID, nebo `course_updated` na každý přesunutý kurz? Doporučuji jednu událost.

**Rozhodnutí:** a). Audit jednou událostí `courses_reordered` s metadaty `{count, ids}` (číselná ID v novém pořadí); stejně `support_year_projects_changed` nese i `ids` v novém pořadí (kap. 2.7, 5.7).

**U2. Web při chybě API** (kap. 1.3).
- a) Seznamy: neutrální věta „Seznam se teď nepodařilo načíst“; detail kurzu `503`; texty Kdo jsme se nevykreslí.
- b) Sekce při chybě úplně skrýt.
- c) Celá stránka `503`.

Doporučuji **a)**: návštěvník ví, že něco chybí, a hero s linkou pomoci zůstane vždy.

**Rozhodnutí:** a). Výroční zprávy a roky podpory se bez publikovaných záznamů nevykreslí (kap. 1.3).

**U3. Text Kdo jsme.**
- a) Podmnožina kontraktu (`p`, `br`, `strong`, `em`, `a`) a odkaz na výroční zprávy jako pevná věta v kódu.
- b) Celý kontrakt článků; odkaz na výroční zprávy jako absolutní adresa v textu.
- c) Prostý text po odstavcích (bez tučného a odkazů).

Doporučuji **a)**.

**Rozhodnutí:** a). Přenos textu z kódu migrací (kap. 3.10) schválen.

**U4. Poskytovatelé.**
- a) Samostatná tabulka `funders` sdílená projekty.
- b) Jméno a logo přímo u projektu.

Doporučuji **a)**.

**Rozhodnutí:** a).

**U5. Loga ve formátu SVG.**
- a) Nepřijímat; PNG s průhledností.
- b) Přijímat po kontrole podle vzoru `resot-api` (`internal/handlers/developer_logo.go`: striktní `encoding/xml`, kořen `<svg>`, zákaz `script`, `foreignObject`, `on*` atributů, `javascript:` a DOCTYPE/ENTITY; bez nové závislosti), doplněné o zákaz externích odkazů (`href` mimo `#…`, `<use>`, `style` s `url(`) a vydávání s `Content-Security-Policy: sandbox`. Allowlist je přesnější než blocklist vzoru, ale pořád jde o vlastní parser bezpečnostně citlivého formátu.

Doporučuji **a)**.

**Rozhodnutí:** a).

**U6. Otevírání PDF výročních zpráv.**
- a) `inline` (otevře se v prohlížeči), neutrální název souboru `vyrocni-zprava-<rok>.pdf`, popisek karty „Otevřít“ místo „Stáhnout“.
- b) `attachment` (stažení), popisek „Stáhnout“ beze změny.
- c) `inline`, popisek „Stáhnout“ beze změny.

Doporučuji **a)** kvůli stopě ve složce Stažené (kap. 4.6). Popisek je text webu, proto ho uvádím zvlášť.

**Rozhodnutí:** a). Omezení na Androidu a požadavek na `/jak-skryt-navstevu` v kap. 4.6.

**U7. Karta „Starší · Celý archiv“ na Kdo jsme.**
- a) Skrýt, dokud `/vyrocni-zpravy` nemá obsah; na Kdo jsme jsou všechny zprávy.
- b) V úkolu 7 udělat archiv jako mřížku všech zpráv a kartu nechat.
- c) Ponechat (vede na „Obsah teprve vznikne“).

Doporučuji **a)**.

**Rozhodnutí:** a).

**U8. Kurzy do produkce.**
- a) Redaktorka založí 6 konceptů ručně v adminu.
- b) Jednorázový příkaz `api import-course-drafts`.

Doporučuji **a)**. Lokálně v obou případech `make seed-courses`.

**Rozhodnutí:** a).

**U9. Texty webu kolem kurzů** (kap. 2.5, 1.3): nadpis „Kurzy“, popis „Akreditované moduly MPSV. Klikněte pro detail.“, věta při prázdném seznamu „Kurzy teď připravujeme. Napište nám…“. Schválit, nebo upravit. (Pokud akreditace neplatí pro všechny kurzy, popis bez ní.)

**Rozhodnutí:** schváleno. Akreditaci v popisu ověří klientka (K6).

**U10. Limity a podmínky publikace kurzu** (kap. 2.3, 2.6): zpřísnit `lead` 300, `hours` 60, `field` 60, `meta` 6 × 60, `program[].no` 4; publikace jen s aspoň jedním blokem programu. Doporučuji ano.

**Rozhodnutí:** ano.

**U11. Velikost PDF:** 30 MiB (výroční zprávy s fotkami mívají 2–15 MB). Případně 20 / 50 MiB.

**Rozhodnutí:** 30 MiB. Nahrání se nesmí celé načítat do paměti: streamování s tvrdým limitem, průběžný sha256, signatura ze začátku, `%%EOF` a `/Encrypt` z konce přes dočasný soubor, vlastní brána souběhu (kap. 4.6).

**U12. Projekty:** publikace jen na úrovni roku (ne projektu) a povinný perex projektu. Doporučuji ano obojí.

**Rozhodnutí:** ano.

### 9.2 Rozhoduje klientka

Otázky jsou sloučené s dřívějšími v [03-otevrene-otazky.md](03-otevrene-otazky.md), sekce „Otázky pro klientku“. Značky v tomto dokumentu odpovídají číslům tam:

| Značka | Téma | `03`, otázka |
|---|---|---|
| K1 | víceleté projekty ve všech letech | 2 |
| K2 | statistiky Kdo jsme | 9 |
| K3 | fotka poradny | 4 |
| K4 | výroční zprávy (PDF) | 10 |
| K5 | projekty, poskytovatelé, loga, publicita | 11 |
| K6 | obsah kurzů, obory, „oběť“ v názvech, akreditace v popisu | 5 |
| K7 | rok založení, registrující úřad, akreditace | 6, 7 |

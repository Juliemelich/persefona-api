# Persefona — sekce webu a jejich editovatelnost

Stav k 2026-12-18: `persefona-webapp` na `main` (`a21daa6`) a `persefona-api` na `main` (`f9bf2b6`), větev `origin/wip/admin-courses` (`04c6981`). Dokument je inventura a plán, nic z něj zatím není implementované. Sloupec **Editovatelné?** a odpovědi v kap. 8.2 jsou rozhodnutí uživatelky ze 2026-12-18; plán úkolů je v kap. 9.

Cesty k souborům webu jsou relativní k `persefona-webapp/src/`, cesty k API k `persefona-api/`.

## Legenda

**Typ obsahu:** krátký text · formátovaný text (HTML podle kontraktu TipTap/sanitizér) · obrázek + alt · odkaz · seznam položek s poli.

**Zdroj dnes:**

- **kód**: natvrdo v komponentě nebo stránce;
- **const**: konstanta v `lib/const/` (`site.ts`, `entry-points.ts`, `process-steps.ts`);
- **PREDBEZNE**: ukázková data z `lib/const/placeholder-*.ts` a stub endpoint označený `PREDBEZNE`, API ho nemá;
- **API**: endpoint, který API na `main` má (s fallbackem na ukázková data při chybě).

**Citlivost:** **bezpečnostní** (krizové kontakty, rychlý odchod, skrytí návštěvy, směrování lidí v tísni) · **právní** (akreditace, registrace, identifikace organizace, souhlasy, publicita grantů) · **jazyková** (formulace pro lidi v tísni podle `persefona-webapp/docs/02-obsah-a-jazyk.md`) · **běžná**.

**Návrh kategorie:** **K** = kolekce (vlastní typ obsahu se seznamem, jako Aktuality) · **S** = texty stránky (singleton podle vzoru v `00-pracovni-postup.md`). Kde doporučuji sekci needitovat, je to uvedeno v závorce.

**Editovatelné?:** **Ano – fáze 1** = první vlna správy obsahu z adminu · **Fáze 2** = později · **Ne (kód)** = zůstává v kódu webu · **Existuje** = už se spravuje v adminu (Aktuality).

**Nadpisy s kurzívou:** většina nadpisů je složená z běžné části a kurzivní části v `<em>` (např. „S čím se na nás můžete *obrátit?*“). Kdyby byly editovatelné, potřebují dvě pole (nadpis a zdůrazněná část), ne jedno.

---

## 1. Hotové stránky

### 1.1 Úvod `/` (`routes/+page.svelte`, `routes/+page.server.ts`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `home.meta` | `routes/+page.svelte` (`<svelte:head>`) | titulek stránky, `SITE_DESCRIPTION` | krátký text | kód + const (`SITE_DESCRIPTION`) | `SITE_DESCRIPTION` jen tady | běžná | žádné (vyhledávače text nad 160 znaků usekávají) | S | Fáze 2 |
| `home.hero` | `lib/components/Hero.svelte` | horní řádek témat, H1, perex, tlačítko „Chci se poradit“, odkaz „Jak poznám násilí?“, řádek „bezplatně ◆ anonymně ◆ od 16 let ◆ v Brně a JMK“ | krátký text, odkaz | kód | témata v horním řádku = patička „Pomoc“; „od 16 let“ i v kartě terapie na `/jak-pomahame` | jazyková (TODO v kódu: klient potvrdí „v blízkém vztahu“ místo „domácí“) | **vysoké**: šířka H1 (`max-w-136`/`xl:max-w-160`) je kontrastní požadavek, kontrast textu je změřený proti závoji nad fotkou. Delší nadpis přejde přes 3 řádky a posune kartu s linkou; text mimo hustou část závoje nemusí splnit 4,5:1 | S (doporučuji spíš nechat v kódu) | Ne (kód) |
| `home.hero.photo` | `Hero.svelte` + `static/images/poradenstvi.jpg` | fotka v pozadí hera, dekorativní (`alt=""`) | obrázek | statický soubor | ne | právní (licence fotky převzaté ze starého webu podle docs/02) | **vysoké**: závoje v `app.css` jsou změřené proti nejsvětlejšímu místu této fotky; jiná fotka může shodit kontrast H1 pod AA | S (doporučuji statický soubor, viz kap. 6) | Ne (kód) |
| `home.hero.helpline_card` | `Hero.svelte` (snippet `helpline`) | otevírací doba, dva vstupy s popiskem a telefonem („Ubližuje mi někdo blízký“ / „Nezvládám vztek“), tlačítko „Napsat online“ | krátký text, odkaz | kód (popisky) + const (`HELPLINE`, `AGGRESSION_SUPPORT`) | telefony a doba v CrisisBar, patičce a herech všech tmavých stránek; popisky skoro shodné s `home.entry_points` a záložkami na `/jak-pomahame` | **bezpečnostní** | střední: popisky jsou ve sloupcích vedle sebe a čísla se zarovnávají dolů; dlouhý popisek zalomí sloupec, ale rozložení drží. Telefon je `text-2xl`, na 320 px těsně | S (doporučuji nechat v kódu) | Ne (kód) |
| `home.entry_points` | `routes/+page.svelte` + `lib/components/EntryCard.svelte` | nadpis „S čím se na nás můžete obrátit?“ a 4 karty (titulek, popis, cíl, varianta `support`/`change`) | seznam položek s poli (`title`, `description`, `href`, `variant`) | const (`entry-points.ts`) | titulky ≈ názvy prázdných stránek situací a záložky `/jak-pomahame`; text posuvníku v heru opakuje nadpis | **bezpečnostní + jazyková**: první osoba, žádné nálepky; 4. karta vede na `/jak-pomahame?sluzba=vztek` (jediný povolený parametr v URL) | nízké: mřížka 2 sloupce, karty se natahují. Pořadí je kotva `#co-se-vam-deje` | K (docs/02 výslovně: zatím v kódu, prochází revizí) | Ne (kód) |
| `home.entry_points.fallback` | `routes/+page.svelte` | „Nic z toho neodpovídá vaší situaci? Napište nám nebo zavolejte…“ s telefonem a dobou | krátký text, odkaz | kód + const | telefon jako výše | bezpečnostní | nízké (telefon `whitespace-nowrap`) | S (nechat v kódu) | Ne (kód) |
| `home.process_steps` | `lib/components/ProcessSteps.svelte` | „Jak to u nás probíhá“, 3 kroky (titulek, popis) | seznam položek s poli (`title`, `description`, `description_with_service_choice`) | const (`process-steps.ts`) | jen na úvodu (varianta pro `/jak-pomahame` se dnes nepoužívá) | jazyková | nízké: 3 sloupce od `md`; víc kroků mřížka unese | K (docs/02: zatím v kódu) | Ne (kód) |
| `home.news` | `routes/+page.svelte` + `lib/components/ArticleCard.svelte` | „Co je u nás nového“, 3 nejnovější články (hlavní + 2 kompaktní), odkaz „Všechny aktuality“ | seznam položek (z kolekce Aktuality) | API `GET /v1/articles?limit=3` | stejné články na `/aktuality` | běžná | střední: hlavní karta má obrázek 16:10 `object-cover`, jiný poměr se ořízne; dlouhý perex v kompaktní kartě protáhne pravý sloupec (perex se nezkracuje) | K (existuje: Aktuality) | Existuje |
| `home.support_banner` | `lib/components/SupportBanner.svelte` | „Pomozte nám *pomáhat*“, věta, tlačítko „Darovat“ → `/podporte-nas` | krátký text, odkaz | kód | výzva k podpoře i v `kdo-jsme.supporters` | běžná | nízké | S | Fáze 2 |

### 1.2 Jak pomáháme `/jak-pomahame` (`routes/jak-pomahame/+page.svelte`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `help.meta` | stránka (`<svelte:head>`) | titulek, popis | krátký text | kód | ne | běžná | žádné | S | Fáze 2 |
| `help.hero` | stránka | horní řádek, H1 s kurzívou, perex, řádek s linkou pomoci | krátký text, odkaz | kód + const (`HELPLINE`) | řádek s linkou pomoci na všech tmavých herech | **bezpečnostní** (linka musí být v heru, stránka nemá CrisisBar) | **vysoké**: dekorativní kosočtverec v `HelpGroupTabs.svelte` navazuje na hero podle změřené výšky hera (431/461/486 px). Delší H1 nebo perex změní výšku a motiv se rozpojí; komentář v komponentě říká „remeasure“ | S | Ne (kód) |
| `help.tabs` | `lib/components/HelpGroupTabs.svelte` | instrukce „Vyberte svou situaci…“, 2 záložky (horní řádek s počtem služeb, titulek, nápověda) | krátký text | kód (`GROUPS`) | titulky ≈ `home.entry_points` a karta s linkou v heru úvodu | **bezpečnostní**: výběr se nesmí zapisovat do URL (kromě příchozího `?sluzba=vztek`) | střední: dvě záložky na polovinu šířky; dlouhý titulek zvětší výšku. Počet „4 služby“ / „2 programy“ je text a nesedí, když se změní počet karet | S (doporučuji nechat v kódu) | Ne (kód) |
| `help.violence.services` | stránka (`SUPPORT_SERVICES`) + `lib/components/ServiceCard.svelte` | 4 karty služeb (titulek, horní štítek, popis, štítky) | seznam položek s poli (`title`, `eyebrow`, `description`, `tags[]`) | kód | popisy služeb volně opakuje `kdo-jsme.about` | **právní** (štítek „Akreditace MSP ČR“ s TODO ověřit); jazyková | nízké: mřížka 2 sloupce; dlouhý `eyebrow` se v rohu karty zalomí vedle čísla. Štítky jsou klíčem `{#each}`, dva stejné štítky v jedné kartě = chyba duplicitního klíče | K | Fáze 2 |
| `help.violence.strip` | stránka | oranžový pruh „Nevíte, která služba je pro vás?…“, tlačítko, telefon | krátký text, odkaz | kód + const | telefon jako výše | bezpečnostní | nízké | S | Ne (kód) |
| `help.anger.intro` | stránka | úvodní odstavec skupiny zvládání vzteku | krátký text | kód | podobný text v `kdo-jsme.about` (3. odstavec) | **jazyková** (nikdy „agrese“, „agresor“) | nízké | S | Fáze 2 |
| `help.anger.programs` | stránka (`ANGER_SERVICES`) + `ServiceCard.svelte` | 2 tmavé karty programů | seznam položek s poli (`title`, `description`, `tags[]`) | kód | ne | jazyková | nízké (jako služby) | K (společně se službami, s polem „skupina“) | Fáze 2 |
| `help.anger.cta` | stránka | „Ozvat se je první krok…“, telefon `AGGRESSION_SUPPORT`, tlačítko → `/zvladani-vzteku` | krátký text, odkaz | kód + const | telefon v kartě hera na úvodu | **bezpečnostní** | nízké | S | Ne (kód) |

### 1.3 Kdo jsme `/kdo-jsme` (`routes/kdo-jsme/+page.svelte`, `+page.server.ts`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `about.meta` | stránka | titulek, popis (s `FOUNDED_YEAR`) | krátký text | kód + const | rok založení v heru, textu a kartě archivu | běžná | žádné | S | Fáze 2 |
| `about.hero` | stránka | horní řádek, H1 s kurzívou, perex s `FOUNDED_YEAR`, řádek s linkou pomoci | krátký text, odkaz | kód + const | linka pomoci jako výše | bezpečnostní | střední: fotka pod herem je vytažená záporným okrajem přes jeho spodní hranu; delší text jen posune vše dolů | S | Ne (kód) |
| `about.photo` | stránka | slot na fotku poradny (dnes čárkovaný rámeček „dodá klient“) | obrázek + alt | kód (TODO) | podobný slot na `/vzdelavani` | jazyková (alt podle skutečného záběru); soukromí (žádné rozpoznatelné osoby) | střední: pevná výška 240/340/440 px, doporučený formát 1320×880; jiný poměr stran se musí ořezat (`object-cover`) | S (obrázek stránky, vzor aboutpage) | Ano – fáze 1 |
| `about.text` | stránka | 4 odstavce o organizaci ve dvou sloupcích; poslední říká „Jsme zapsaný spolek.“ a odkazuje na výroční zprávy; registrující úřad a akreditace jsou jen jako `TODO` v kódu, na stránce se nezobrazují (úkol 2, viz `04-stav-projektu.md`) | formátovaný text (odstavce, tučné, odkaz) | kód | obsah služeb opakuje `/jak-pomahame` | **právní** (registrace sociální služby, akreditace) | nízké: `md:columns-2`, odstavce se nedělí (`break-inside-avoid`); velmi dlouhý odstavec udělá nevyvážené sloupce | S | Ano – fáze 1 |
| `about.stats` | stránka (`STATISTICS`) + `lib/components/Stat.svelte` | nadpis „Data za rok 2020“, 4 čísla s popisky | krátký text + seznam položek (`value`, `label`) | kód | ne | **právní/věcná** (čísla musí odpovídat výroční zprávě a roku v nadpisu) | střední: hodnota `text-5xl` ve 4 sloupcích od `lg`; dlouhá hodnota (např. „12 345 678“) přeteče sloupec. Rok v nadpisu je samostatný text, musí se měnit spolu s čísly | S (čísla jako opakovatelná pole stránky) | Ano – fáze 1 |
| `about.annual_reports` | stránka + `lib/components/AnnualReportCard.svelte` | „Výroční zprávy“, popis, vodorovný seznam karet (rok, velikost PDF, „Stáhnout“) a karta „Starší · Celý archiv od 2007“ | seznam položek s poli (viz kap. 4.3) | PREDBEZNE `GET /v1/annual-reports` | archivní stránka `/vyrocni-zpravy` (prázdná); odkaz v patičce | **právní** (oficiální dokumenty); otevřená otázka kontroly PDF v `03` | nízké: karty mají pevnou šířku 236 px a vodorovný posun; rok je hlavní text, `title` jen pro čtečky | K | Ano – fáze 1 |
| `about.supporters` | stránka + `lib/components/SupportYears.svelte` + `lib/components/ProjectSupportCard.svelte` | „Podporují nás“, záložky po letech (`?rok=`), u roku úvod a karty projektů (poskytovatel, název, perex, období, logo), pod tím výzva „Chci podpořit“ | seznam položek s poli (viz kap. 4.4) | `GET /v1/support-years` (úkol 8) | `/projekty` (prázdná); výzva k podpoře v `home.support_banner` | **právní** (publicita grantů: jméno poskytovatele v altu loga je povinné u EU projektů) | střední: logo v boxu 190×96 px `object-contain` (široké logo bude drobné); hodně let = vodorovný posun čipů (řešeno). Text výzvy pod záložkami je kód | K (projekty) + S (výzva) | Ano – fáze 1 (projekty a roky; text výzvy: Fáze 2) |
| `about.cta` | `lib/components/CtaBand.svelte` | „Nemusíte nic vysvětlovat dopředu. *Stačí říct, co se děje.*“, tlačítko „Napsat online“, telefon | krátký text, odkaz | kód (props) + const | stejný nadpis v `news.cta` | bezpečnostní | nízké | S | Ne (kód) |

### 1.4 Aktuality `/aktuality` (`routes/aktuality/+page.svelte`, `+page.server.ts`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `news.meta` | stránka | titulek, popis | krátký text | kód | ne | běžná | žádné | S | Fáze 2 |
| `news.hero` | stránka | horní řádek, H1 s kurzívou, perex, řádek s linkou pomoci | krátký text, odkaz | kód + const | linka pomoci jako výše | bezpečnostní | nízké | S | Ne (kód) |
| `news.featured` | `lib/components/FeaturedArticleCard.svelte` | hlavní článek: obrázek, štítek „Hlavní“, titulek, perex, datum, doba čtení | seznam (1 položka z kolekce) | API `GET /v1/articles` (bez `is_featured`, viz kap. 4.1) | článek je i na úvodu | běžná | střední: obrázek `object-cover` min. 420 px vysoký vedle textu; dlouhý perex kartu prodlouží, obrázek se roztáhne a ořízne | K (existuje) | Existuje |
| `news.grid` | stránka + `ArticleCard.svelte` (`grid`) | ostatní články, bez stránkování | seznam položek | API | — | běžná | nízké: obrázek s pevnou výškou 186 px | K (existuje) | Existuje |
| `news.media` | `lib/components/MediaList.svelte` | „Mluvíme o tom i jinde“, řádky výstupů v médiích; sekce je volitelná | seznam položek s poli (viz kap. 4.6) | PREDBEZNE `GET /v1/media` | ne | jazyková (titulky přebírané doslova od redakcí mohou obsahovat „oběť domácího násilí“) | střední: od `md` pevné sloupce 150/auto/130/130 px; dlouhý název média se zalomí. **Klíč `{#each}` je `title`**: dva výstupy se stejným titulkem vyvolají chybu duplicitního klíče | K | Fáze 2 |
| `news.cta` | stránka | „Nemusíte nic vysvětlovat dopředu…“, doba, „Chci se poradit“, telefon | krátký text, odkaz | kód + const | = `about.cta` | bezpečnostní | nízké | S | Ne (kód) |

### 1.5 Detail aktuality `/aktuality/[article_slug]` (`routes/aktuality/[article_slug]/`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `article.header` | stránka | „Zpět na aktuality“, datum, doba čtení, titulek, řádek s linkou pomoci | krátký text (z článku) | API `GET /v1/articles/{slug}` | — | bezpečnostní (linka) | nízké: titulek `text-balance`, dlouhé slovo bez mezer může přetéct na 320 px (bez `break-words`) | K (existuje) | Existuje |
| `article.body` | `lib/components/ArticleDetailBody.svelte` | titulní obrázek, perex, `content_html` | obrázek + alt, formátovaný text | API | — | HTML kontrakt (sanitizace v API) | nízké: obrázek pevná výška 240/340/440 px, `object-cover` | K (existuje) | Existuje |
| `article.advice_box` | `ArticleDetailBody.svelte` | „Zažíváte něco podobného? Ozvěte se, probereme to s vámi.“, tlačítko, telefon | krátký text, odkaz | kód + const | podobné výzvy na dalších stránkách | bezpečnostní | nízké | S (společný text detailu) | Ne (kód) |

### 1.6 Vzdělávání `/vzdelavani` (`routes/vzdelavani/+page.svelte`, `+page.server.ts`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `edu.meta` | stránka | titulek, popis | krátký text | kód | ne | běžná | žádné | S | Fáze 2 |
| `edu.hero` | stránka | horní řádek, H1 s kurzívou, perex, 3 štítky (`HERO_TAGS`), řádek s linkou pomoci | krátký text, seznam štítků | kód + const | „Akreditace MPSV“ i v `meta` každého kurzu a v popisu sekce kurzů | **právní** (akreditace); bezpečnostní (linka, ne kontakt na kurzy) | nízké. Štítky jsou klíčem `{#each}` (duplicitní štítek = chyba) | S | Ne (kód) |
| `edu.photo` | stránka | slot na fotku z kurzu (čárkovaný rámeček) | obrázek + alt | kód (TODO) | podobný slot na `/kdo-jsme` | soukromí (účastníci nerozpoznatelní bez souhlasu) | střední: pevná výška 240/340/400 px, doporučeno 1320×800 | S (obrázek stránky) | Fáze 2 |
| `edu.about` | stránka | 3 odstavce o vzdělávání ve dvou sloupcích | formátovaný text (odstavce) | kód | ne | běžná | nízké | S | Fáze 2 |
| `edu.courses` | stránka + `lib/components/CourseCard.svelte` | nadpis „Jednodenní kurzy“, popis „Akreditované moduly MPSV, 8 vyučovacích hodin. Klikněte pro detail.“, mřížka karet | krátký text + seznam položek (kap. 5) | API `GET /v1/courses` | — | právní (akreditace) | střední: nadpis a popis jsou natvrdo, **přestanou platit**, když admin přidá dvoudenní kurz nebo jiný rozsah | K (kurzy) + S (nadpis, popis) | Ano – fáze 1 |
| `edu.custom_course` | stránka | „Potřebujete něco jiného?“, text, „Kurz na míru“ → `/kontakty` | krátký text, odkaz | kód | ne | běžná | nízké | S | Fáze 2 |
| `edu.how_it_works` | stránka (`HOW_IT_WORKS`) | „Jak kurzy probíhají“, 4 sloupce (titulek, text), pod tím 3 neodkazované názvy dokumentů | seznam položek s poli (`title`, `text`); odkazy na dokumenty (TODO) | kód | ne | **právní** (podmínky účasti, storno, osvědčení) | nízké: 4 sloupce od `lg`. Dokumenty nemají cíl, budou potřebovat PDF (upload) nebo stránku | S (opakovatelná pole) + soubory | Fáze 2 (vč. PDF) |
| `edu.feedbacks` | stránka + `lib/components/FeedbackCard.svelte` | „Co říkají účastníci“, 3 citace (citace, profese, kurz) | seznam položek s poli (kap. 4.2) | PREDBEZNE `GET /v1/courses/feedbacks` | ne | **právní** (souhlasy, identifikovatelnost; odloženo v `03`) | nízké: 3 sloupce, dlouhá citace kartu prodlouží | K (odloženo) | Fáze 2 |
| `edu.order_cta` | stránka | „Chcete kurz pro svůj tým? *Napište nebo zavolejte.*“, „Rádi probereme, co váš tým potřebuje. Ozvat se můžete …“ s dobou z `EDUCATION_CONTACT.hours`, e-mail a telefon `EDUCATION_CONTACT` | krátký text, odkaz | kód + const | doba je v `EDUCATION_CONTACT.hours`, záměrně oddělená od `HELPLINE.hours` (úkol 2, viz `04-stav-projektu.md`) | bezpečnostní (nesmí se plést s linkou pomoci); `EDUCATION_CONTACT.email` i `hours` jsou neověřené (TODO) | nízké: e-mail na tlačítku je dlouhý, na 320 px těsně | S | Ne (kód) |
| `edu.course_modal` | `lib/components/CourseDetailModal.svelte` + `CourseDetailBody.svelte` | detail kurzu jako dialog nad mřížkou (od 640 px) | — (data kurzu) | API | = `course.*` níže | **bezpečnostní** (Escape bez `stopPropagation`, trojí Escape) | jako `course.*` | K | Ano – fáze 1 |

### 1.7 Detail kurzu `/vzdelavani/[course_slug]` (`routes/vzdelavani/[course_slug]/`)

| ID | Komponenta | Co obsahuje | Typ | Zdroj dnes | Opakuje se | Citlivost | Riziko rozložení | Návrh | Editovatelné? |
|---|---|---|---|---|---|---|---|---|---|
| `course.header` | stránka | „Zpět na kurzy“, obor, titulek, štítky `meta`, řádek s linkou pomoci | krátký text, seznam | API `GET /v1/courses/{slug}` | stejná hlavička v modalu | bezpečnostní (linka) | nízké. `meta` je klíčem `{#each}` | K | Ano – fáze 1 |
| `course.lead` | `CourseDetailBody.svelte` | anotace `detail_lead` (zároveň meta description, ořez na 160 znaků) | krátký text (prostý) | API | — | běžná | nízké | K | Ano – fáze 1 |
| `course.for_whom_outcome` | `CourseDetailBody.svelte` | „Pro koho je“ a „Co si odnesete“, dva seznamy vedle sebe | seznam krátkých textů | API | — | jazyková | nízké. **Položky jsou klíčem `{#each}`**: dvě stejné položky = chyba | K | Ano – fáze 1 |
| `course.program` | `CourseDetailBody.svelte` | „Obsah kurzu“, bloky (`no`, `title`, `text`) | seznam položek s poli | API | — | běžná | nízké: číslo bloku ve sloupci 3 rem; delší `no` (víc než ~4 znaky) se zalomí. **`no` je klíčem `{#each}`** | K | Ano – fáze 1 |
| `course.lektor_box` | `CourseDetailBody.svelte` | „Lektorky“, věta `lektor`, „Objednat kurz“ a e-mail `EDUCATION_CONTACT` | krátký text, odkaz | API + const | e-mail jako `edu.order_cta` | běžná | nízké | K | Ano – fáze 1 (e-mail a telefon z konstant) |

---

## 2. Prázdné stránky (`PagePlaceholder`)

Stránky jen s nadpisem, popisem a větou „Obsah této stránky teprve vznikne…“ (`lib/components/PagePlaceholder.svelte`):

| Cesta | Nadpis (dnes) | Poznámka |
|---|---|---|
| `/nasili-v-blizkem-vztahu` | Ubližuje mi člověk, se kterým žiju | v patičce; nadpis předpokládá společnou domácnost, vstupní karta na úvodu říká „někdo blízký“ (viz kap. 8) |
| `/sexualizovane-nasili` | Mám zkušenost se sexualizovaným násilím | v patičce |
| `/pomoc-blizkym` | Bojím se o někoho blízkého | v patičce |
| `/zvladani-vzteku` | Nezvládám vztek v blízkých vztazích | v patičce, cíl tlačítka „Chci to řešit“ |
| `/jak-poznam-nasili` | Jak poznám násilí | odkaz v heru úvodu |
| `/jak-skryt-navstevu` | Jak skrýt návštěvu tohoto webu | **bezpečnostní**, v patičce, nesmí zmizet |
| `/napsat-online` | Napsat online | cíl hlavních výzev na celém webu |
| `/kontakty` | Kontakty | cíl „Kurz na míru“ |
| `/podporte-nas` | Podpořte nás | cíl „Darovat“, „Chci podpořit“ |
| `/dobrovolnictvi` | Dobrovolnictví | odkaz z webu nevede |
| `/pro-odborniky` | Pro odborníky | cíl nepoužité `ProfessionalsBanner.svelte` |
| `/projekty` | Projekty | v patičce |
| `/vyrocni-zpravy` | Výroční zprávy | archiv, cíl z `/kdo-jsme` |
| `/prohlaseni-o-pristupnosti` | Prohlášení o přístupnosti | právní, v patičce |
| `/zasady-zpracovani-osobnich-udaju` | Zásady zpracování osobních údajů | právní; odkaz z webu nevede |

---

## 3. Sdílené prvky

### 3.1 Rozvržení (`routes/+layout.svelte`)

Odkaz „Přejít na hlavní obsah“, pak `CrisisBar` (jen na světlých stránkách), `Navbar`, obsah, `Footer`. Tmavý hlavičkový pruh mají cesty v `DARK_HEADER_ROUTES` (`/`, `/jak-pomahame`, `/kdo-jsme`, `/vzdelavani`, `/aktuality`) a podstromy `/vzdelavani/`, `/aktuality/`. Ty CrisisBar **nevykreslují**, proto každá z nich nese linku pomoci ve vlastním heru. Prázdné stránky CrisisBar mají.

### 3.2 Navigace (`lib/components/Navbar.svelte`, `MAIN_NAVIGATION` v `lib/const/site.ts`)

- Logo (dočasně textové, `lib/components/Logo.svelte`; čeká se na SVG), 4 položky hlavní navigace, tlačítko „Potřebuji pomoc“ → `/jak-pomahame`, na tmavé hlavičce i `QuickExitButton`, mobilní menu.
- Zdroj: const. Odkazy typované jako `Routes`, překlep zachytí `npm run check`.
- Citlivost: **bezpečnostní** (rychlý odchod v tmavé hlavičce musí být vidět i na mobilu).
- Riziko: na tmavé hlavičce se položky vejdou až od `lg`; pátá položka nebo delší popisky by se nevešly vedle tlačítek.
- Návrh: needitovat (odkazy na stránky, které existují jen v kódu).
- **Editovatelné:** Ne (kód).

### 3.3 Patička (`lib/components/Footer.svelte`, `CONTACT`, `HELPLINE`, `FOOTER_NAVIGATION` v `site.ts`)

- Název, adresa, IČ, datová schránka, oba telefony a e-maily linky pomoci, 3 skupiny odkazů (Pomoc, Organizace, Kontakt), copyright s aktuálním rokem.
- Citlivost: **bezpečnostní** (odkaz „Jak skrýt návštěvu webu“ je na úvodu jediná cesta na tu stránku a nesmí zmizet bez náhrady); **právní** (identifikace organizace).
- Riziko: 4 sloupce od `md`; dlouhé e-maily se na 320 px zalomí uprostřed jen tam, kde to prohlížeč dovolí.
- Návrh: identifikace organizace a kontakty jako S (viz 3.5), odkazy needitovat.
- **Editovatelné:** Ne (kód), včetně kontaktů (Q1).

### 3.4 CrisisBar a rychlý odchod

- `lib/components/CrisisBar.svelte`: „Linka pomoci {HELPLINE.phones[0]} · {HELPLINE.hours}“ a `QuickExitButton`.
- `lib/components/QuickExitButton.svelte` + inline skript v `app.html`: trojí Escape, `location.replace` na `https://www.pocasi.cz` (URL natvrdo v `app.html`, záložně `PUBLIC_QUICK_EXIT_URL`).
- Citlivost: **bezpečnostní**. Musí fungovat před hydratací a nezávisle na API.
- Návrh: **needitovat**. Text i cílová URL zůstávají v kódu.
- **Editovatelné:** Ne (kód).

### 3.5 Kontakty a otevírací doba (`lib/const/site.ts`)

| Konstanta | Obsah | Kde se používá |
|---|---|---|
| `SITE_NAME`, `SITE_DESCRIPTION` | název, popis webu | titulky všech stránek, meta úvodu |
| `FOUNDED_YEAR` | 2007 | `/kdo-jsme` (meta, hero, text, karta archivu) |
| `CONTACT` | organizace, ulice, PSČ, město, IČ, datová schránka | patička |
| `HELPLINE` | 2 telefony, 2 e-maily, `hours` „po–pá 9:00–17:00“ | CrisisBar, hero úvodu, hery tmavých stránek, výzvy, patička, chybová stránka (úkol 2, viz `04-stav-projektu.md`) (první telefon skoro všude, druhý a e-maily jen v patičce) |
| `OPENING_HOURS` | strojová podoba doby (dny, od, do) | jen `lib/helpline-status.ts`, který web dnes nevykresluje (zmínka jen v komentáři `app.css`); TODO v kódu: editovat spolu s `HELPLINE.hours` |
| `EDUCATION_CONTACT` | e-mail (TODO: neověřený), telefon (stejný jako 2. telefon linky), `hours` doba pro objednávky kurzů (TODO: neověřená) (úkol 2, viz `04-stav-projektu.md`) | `/vzdelavani` (výzva), detail kurzu (jen e-mail) |
| `AGGRESSION_SUPPORT` | telefon, e-mail (e-mail se nikde nevykresluje) | hero úvodu, `/jak-pomahame` |
| `MAIN_NAVIGATION`, `FOOTER_NAVIGATION` | navigace | Navbar, patička |

Kontakty natvrdo mimo konstanty už nejsou: `routes/+error.svelte` bere telefon z `HELPLINE.phones[0]`, doba na `/vzdelavani` je v `EDUCATION_CONTACT.hours` (úkol 2, viz `04-stav-projektu.md`).

**Citlivost:** **bezpečnostní**. Kdyby kontakty šly z API, výpadek API nesmí nechat web bez čísla. Návrh: S („Kontakty organizace“, jeden singleton) jen s povinným fallbackem na konstanty a s validací formátu telefonu; jinak ponechat v kódu (doporučení v kap. 8).

**Editovatelné:** Ne (kód), rozhodnutí Q1 a). Otevírací dobu ověřit u klientky; pokud se mění často, později varianta c).

### 3.6 Ostatní

- `routes/+error.svelte`: texty chyb 404/500, telefon z `HELPLINE`. Needitovat (stránka musí fungovat i bez API). **Editovatelné:** Ne (kód); telefon se bere z konstant (hotovo v úkolu 2, viz `04-stav-projektu.md`).
- `lib/components/ContactBanner.svelte` a `lib/components/ProfessionalsBanner.svelte`: hotové, ale nikde nepoužité.
- `routes/sitemap.xml/+server.ts`: seznam stránek odpovídá skutečným cestám (hotovo v úkolu 2, viz `04-stav-projektu.md`).

---

## 4. Seznamy položek

Formát odpovědí webu je vždy `{ data: … }`, stejně jako v API.

### 4.1 Aktuality

- **Typ:** `types/article.ts`: `ArticleMinimal { id, slug, title, perex, published_at, reading_minutes, cover_image_url, cover_image_alt, is_featured? }`, `Article` navíc `content_html`, `updated_at`.
- **Web:** výpis na `/aktuality` (hlavní + mřížka, bez stránkování a filtrů), 3 nejnovější na úvodu, detail podle slugu. Hlavní článek = `is_featured`, jinak první z výpisu. Pořadí bere od API (nejnovější první).
- **Endpointy:** `GET /v1/articles` (`limit`, `offset`), `GET /v1/articles/{slug}`. **API je má.**
- **Rozdíl:** API nevrací `is_featured` (pole je v typu webu volitelné, web proto vždy vezme nejnovější). Ruční „hlavní aktualita“ by potřebovala sloupec a pole v adminu.

### 4.2 Zpětné vazby ke kurzům

- **Typ:** `types/feedback.ts`: `Feedback { id, quote, role, course }`. `course` je název kurzu jako text (ne vazba), `role` je profese, nikdy jméno.
- **Web:** 3 karty na `/vzdelavani`, bez detailu, slugu, řazení a filtru (vypíše, co přijde).
- **Endpoint:** `GET /v1/courses/feedbacks` (`limit`). **API ho nemá.** Pozor: na `main` by požadavek padl do `GET /v1/courses/{slug}` se slugem `feedbacks` a vrátil 404. Kdyby někdy vznikl kurz se slugem `feedbacks`, endpoint by kolidoval; při implementaci volit jinou cestu (např. `/v1/course-feedbacks`) nebo slug rezervovat.
- **Stav:** odloženo v `03-otevrene-otazky.md` (souhlasy, identifikovatelnost kombinace profese + kurz).

### 4.3 Výroční zprávy

- **Typ:** `types/annual-report.ts`: `AnnualReport { id, year, title, file_url, file_size_bytes|null, published_at }`.
- **Web:** vodorovný seznam na `/kdo-jsme`, řadí sám podle `year` sestupně; karta je přímý odkaz na PDF; `title` je jen přístupný název; `published_at` se nezobrazuje. Archiv `/vyrocni-zpravy` je prázdný. Bez slugu a detailu.
- **Endpoint:** `GET /v1/annual-reports`. **API ho nemá.**
- **Pro admin:** upload PDF (ne obrázku), velikost dopočítá API; otázka kontroly PDF v `03`.

### 4.4 Projekty a „Podporují nás“

- **Typy:** `types/project.ts`: `ProjectMinimal { id, slug, title, perex, starts_on, ends_on|null, funder_name|null, funder_logo_url|null, funder_logo_alt|null, cover_image_url|null }`, `Project` navíc `content_html`, `updated_at`. `types/support-year.ts`: `SupportYear { year, intro, projects: ProjectMinimal[] }`; podle komentáře je seskupení po rocích redakční (rok má vlastní úvod), ne odvozené z dat projektu.
- **Web:** jen `/kdo-jsme`: záložky po letech (sestupně, výběr v `?rok=`), v roce úvod a karty projektů. Karta není odkaz. `slug` a `cover_image_url` se nepoužívají, `/projekty` je prázdná, typ cest `/projekty/${string}` existuje, ale stránka detailu ne.
- **Endpointy:** `GET /v1/projects/by-year` (používá se), `GET /v1/projects` a `GET /v1/projects/{slug}` (stub, nepoužívá se). **API nemá žádný.**
- **Otevřené:** projekt běžící 2026–2028 se má ukázat v jednom roce, nebo ve všech? Kdo určuje rok (ruční přiřazení vs. odvození z dat)?

### 4.5 Sponzoři

- **Typ:** žádný; stub `sponsors` (typ, endpoint a registrace v klientu) je smazaný v úkolu 9.
- **Web:** **nikde se nepoužívá**. docs/02 sponzory uvádí mezi editovatelným obsahem.
- **Endpoint:** žádný, API ho nemá.
- **Otevřené:** jsou „sponzoři“ samostatná kolekce, nebo je pokrývá `funder_*` u projektů?

### 4.6 Mediální výstupy

- **Typ:** `types/media.ts`: `MediaItem { outlet, title, date, kind, url }` (bez `id`; prázdné `url` = neklikací řádek).
- **Web:** řádkový seznam na `/aktuality`, pořadí od API, bez detailu a slugu. Sekce je volitelná a snadno odstranitelná.
- **Endpoint:** `GET /v1/media`. **API ho nemá.**
- **Riziko:** klíč seznamu je `title`; API by mělo vracet `id` a web klíčovat podle něj.

### 4.7 Další seznamy natvrdo v kódu

Vstupní body (`entry-points.ts`), kroky (`process-steps.ts`), služby a programy (`/jak-pomahame`), statistiky (`/kdo-jsme`), „Jak kurzy probíhají“ (`/vzdelavani`), štítky v heru `/vzdelavani`. Nemají endpoint ani typ v `types/`.

---

## 5. Kurzy: API vs. web

### 5.1 Co je na `main` v API

- **Schéma** (`migrations/000006_create_courses_table.up.sql`): `id`, `author_id`, `slug` (unikátní i mezi smazanými), `field`, `title`, `lead`, `hours` (text), `meta TEXT[]`, `detail_lead`, `for_whom TEXT[]`, `outcome TEXT[]`, `program JSONB` (pole bloků), `lektor`, `position`, `published_at`, `first_published_at`, `created_at`, `updated_at`, `deleted_at`. Jen čeština, bez tabulky překladů.
- **Veřejné endpointy** (`internal/courses/handlers.go`): `GET /v1/courses` (`limit` 1–100, výchozí 100, `offset`; pořadí `position ASC, id ASC`) a `GET /v1/courses/{slug}` (404 pro neexistující, koncept i smazaný kurz).
- **Admin endpointy:** na `main` nejsou.

### 5.2 Porovnání s webem

| Oblast | Web (`types/course.ts`, `lib/api/endpoints/courses.ts`) | API `main` | Shoda |
|---|---|---|---|
| Seznam | `CourseMinimal { slug, field, title, lead, hours }` | stejná pole a názvy | ano |
| Detail | `Course` + `meta[], detail_lead, for_whom[], outcome[], program[{no,title,text}], lektor` | stejná pole; pole vždy `[]`, nikdy `null` | ano |
| Identifikátor | kurz nemá `id`, klíčem je `slug` | `id` veřejně nevrací | ano |
| Řazení | web neřadí, bere pořadí z API | `position`, pak `id` | ano |
| Stránkování | `list()` bez parametrů | výchozí limit 100 | ano (víc než 100 kurzů web neuvidí) |
| Zpětné vazby | `GET /v1/courses/feedbacks` | chybí; spadne do `/{slug}` → 404 | **ne** (odloženo, viz 4.2) |
| Obrázek kurzu | nemá | nemá | ano |
| Formát textu | vše prostý text (žádné `{@html}`) | prostý text | ano |
| Fallback | při chybě i při skutečném 404 hledá slug v ukázkových datech | — | riziko: smazaný kurz se slugem z ukázek se dál zobrazí z ukázek |

Ukázková data kurzů (`lib/const/placeholder-courses.ts`) jsou podle hlavičky souboru „VZOROVÝ OBSAH, NEPUBLIKOVAT“; názvy kurzů a rozsah jsou reálné, anotace, program a citace napsal designér.

### 5.3 Větev `origin/wip/admin-courses`

Jeden commit `04c6981 feat: add admin course management endpoints (WIP, unreviewed)` nad `b3e64c0`. `main` od té doby změnil jen dokumentaci a `Makefile`, v kódu se nerozcházejí (sloučení nebylo zkoušeno). Testy větve nebyly spuštěny: podle zadání se větev jen četla přes `git diff`.

**Co pokrývá** (19 souborů, +3963/−14, z toho ~1270 řádků testů a ~1450 řádků OpenAPI):

- `GET/POST /v1/admin/courses`, `GET/PUT/DELETE /v1/admin/courses/{id}`, `POST …/{id}/publish`, `POST …/{id}/unpublish`; seznam s filtrem `status` a stránkováním (výchozí 25);
- validace všech polí s limity délky a počtu položek, chyby po polích (`meta[1]`, `program[0].no`), tělo max. 1 MiB; publikace vyžaduje `title`, `field`, `lead`, `hours`, `detail_lead`, `lektor`;
- slug podle pravidel článků (`articles.Slugify`, záloha `kurz`), sleduje titulek do první publikace, pak pevný; souběžná kolize slugu se opakuje až 5×, pak `409`;
- zámek řádku (`FOR UPDATE`) u změn, soft delete, `position` nastavitelná v `PUT`;
- audit `course_created/updated/published/unpublished/deleted`, subject = entity = kurz, metadata jen názvy polí a příznaky;
- swag anotace, přegenerované `docs/swagger.*`, README, unit, handler a integrační testy (životní cyklus proti lokální DB).

**Soulad s pravidly v `00` a `CLAUDE.md` API:**

| Pravidlo | Stav |
|---|---|
| Audit ve stejné transakci, selhání vrátí změnu | ano (`database.InTx`/`InTxResult`, `logEvent` uvnitř) |
| Konstanty událostí v `internal/audit/model.go` | ano |
| Repository přes `Querier` | ano (zápisy s `*sql.Tx` u zámku) |
| `X-Requested-With` u mutací | ano (globální `auth.RequireXRequestedWith` v routeru) |
| Session cookie, `no-store` | ano (skupina `/v1/admin`) |
| Chyby `{message, errors:[{field,message}]}` | ano; hlášky anglicky (otevřená otázka jazyka v `00`) |
| Swag anotace + `make generate-docs` | ano; `@Accept json` 2× (backlog v `00`: ověřit, zda nerozbíjí swag v2) |
| HTML kontrakt | netýká se (prostý text) |
| Nové tabulky jen se schválením | žádná nová migrace |
| Conventional Commits, jeden řádek | zpráva obsahuje „(WIP, unreviewed)“; před sloučením přepsat |

**Co chybí nebo je sporné:**

- žádná správa kurzů v adminu (formulář s opakovatelnými poli a bloky programu, řazení);
- validace nehlídá **duplicitní položky** v `meta`, `for_whom`, `outcome` a duplicitní `program[].no`; web je používá jako klíče `{#each}` a duplicita vyvolá chybu duplicitního klíče;
- `field` se v ukázkách ukládá verzálkami („PSYCHOLOGIE · PRÁCE S AGRESÍ“), ačkoli ho web převádí na verzálky v CSS; verzálky v datech čtečky mohou hláskovat (stejný důvod uvádí `ProjectSupportCard.svelte`). Admin by měl vést k zápisu běžnou velikostí;
- `hours` a „Jednodenní · 8 vyučovacích hodin“ v `meta` nesou stejnou informaci dvakrát; nadpis sekce na webu „Jednodenní kurzy“ je natvrdo;
- výchozí limit seznamu 25 (admin u článků čte po 100);
- zpětné vazby (odloženo), obrázek kurzu (web nemá).

**Možnosti:**

1. **Převzít po revizi (doporučuji).** Až schválíš: nová větev `feat/admin-courses` z aktuálního `main`, převzetí `04c6981` (cherry-pick), revize, doplnění validace duplicit, přepsání commit message, `make test`, `make lint`, `make generate-docs`; v adminu správa kurzů ve stejné větvi. Kód odpovídá vzoru článků i pravidlům v `00`, testy jsou rozsáhlé a přepsat to znovu by stálo víc než revize.
2. **Zahodit a napsat znovu** podle výsledku této analýzy. Smysl dává jen při zásadní změně modelu kurzu (např. sloučení `hours` a `meta`, překlady, obrázky).
3. **Nechat stranou** do úkolu „základ vzhledu adminu“. Větev nic nestojí, ale bude dál zastarávat proti `main`.

Doporučení: varianta 1, ale až po rozhodnutí otázek k modelu kurzu (kap. 8, Q4). Formulář v adminu na tvaru dat přímo závisí.

**Rozhodnutí (2026-12-18):** varianta 1, po úpravě modelu kurzu podle Q4 b). Úprava modelu je součástí úkolu 4 (kap. 9).

---

## 6. Obrázky a soubory

| Obrázek / soubor | Kde | Dnes | Návrh |
|---|---|---|---|
| Fotka v heru úvodu | `Hero.svelte` | statický `static/images/poradenstvi.jpg` (1920×606, převzatý; licence k ověření) | **statický soubor**. Kontrast textu je změřený proti konkrétní fotce a závojům v `app.css`; výměna je designový zásah s novým měřením. Plán v TODO: 2880×1500 přes `@sveltejs/enhanced-img` (optimalizace při buildu, ne z adminu) |
| Logo | `Logo.svelte` | textová varianta, čeká se na SVG | statický soubor |
| Favicon | `static/favicon.svg` | statický | statický |
| Titulní obrázky článků | Aktuality | upload v adminu, API zpracuje na 800×500 a 1600×1000 | existuje |
| Fotka poradny | `/kdo-jsme` | prázdný slot | upload jako obrázek stránky (vzor aboutpage: `PUT/DELETE /v1/admin/<stránka>/image`), povinný alt. Alternativa: statický soubor, protože se mění zřídka |
| Fotka z kurzu | `/vzdelavani` | prázdný slot | stejně jako fotka poradny |
| Loga poskytovatelů | projekty (`funder_logo_url`) | null (textový fallback) | upload v adminu; loga potřebují průhlednost a nesmí se ořezávat, takže jiné zpracování než u fotek (zachovat PNG/SVG, bez ořezu na 16:10) |
| Titulní obrázek projektu | `ProjectMinimal.cover_image_url` | v typu, web ho nezobrazuje | až s detailem projektu |
| Loga sponzorů | `Sponsor.logo_url` | nepoužité | podle rozhodnutí o sponzorech |
| PDF výročních zpráv | `AnnualReport.file_url` | `#` v ukázkách | upload PDF v adminu (otázka kontroly v `03`) |
| PDF k vzdělávání | „Přihláška“, „Storno podmínky“, „Závazné podmínky účasti“ | jen text bez odkazu | upload PDF nebo stránka; nejdřív zjistit, zda dokumenty existují |

---

## 7. Shrnutí návrhu kategorií

Původní návrh kategorií z analýzy. Platná rozhodnutí jsou ve sloupci Editovatelné? a v kap. 8.2 a 9.

**Kolekce (K):**

- Aktuality (existuje);
- Kurzy (API veřejně, admin ve `wip`);
- Zpětné vazby (odloženo);
- Výroční zprávy;
- Projekty (+ roky s úvodem pro „Podporují nás“);
- Mediální výstupy (volitelné);
- Sponzoři (nepoužité na webu);
- Služby a programy `/jak-pomahame`;
- Vstupní body a kroky (docs/02: zatím v kódu).

**Texty stránky (S):** úvod, Jak pomáháme, Kdo jsme (vč. fotky a statistik), Aktuality, Vzdělávání (vč. fotky, „Jak kurzy probíhají“, výzvy), společný text detailu článku, Kontakty organizace.

**Doporučuji needitovat:** CrisisBar, rychlý odchod, navigace a odkazy patičky, chybová stránka, popisky a čísla v kartě hera úvodu, záložky `/jak-pomahame`, fotka hera úvodu.

---

## 8. Riziková místa a otázky

### 8.1 Riziková místa

**Bezpečnost**

- Kontakty z API: výpadek nebo chybná hodnota z adminu by vzala lidem v tísni číslo. Bez fallbacku na konstanty se kontakty nesmí přesunout do API; telefon potřebuje validaci formátu (`tel:` se skládá odstraněním mezer).
- Linka pomoci je v herech tmavých stránek kódem každé stránky. Editovatelný hero nesmí dovolit řádek s linkou odstranit.
- `HelpGroupTabs` a vstupní body: URL smí nést jen `?sluzba=vztek`. Editovatelné cíle odkazů by to mohly obejít; cíle vybírat z pevného seznamu, ne psát.
- Výzvy na `/vzdelavani` a v detailu kurzu vedou na kontakt pro objednávky, ne na linku pomoci. Kdyby byly editovatelné, hrozí záměna.
- Modal kurzu: Escape bez `stopPropagation` (dnes správně, `stopPropagation` je jen u kliknutí do karty).

**Přístupnost**

- Klíče `{#each}` z textu (štítky, seznamy kurzu, `program.no`, média podle `title`): duplicita z adminu = chyba stránky. Řešit validací v API, nebo klíčováním podle indexu/`id` na webu.
- Kontrast hera úvodu závisí na délce nadpisu a na fotce (kap. 1.1, 6).
- Text verzálkami v datech (`field` kurzů, `outlet` médií podle komentáře v typu) čtečky mohou hláskovat; zapisovat běžnou velikostí, verzálky dělá CSS.
- Alt texty: povinné u obrázků stránek a log (u log název instituce); u fotky hera prázdný (dekorace).
- Dlouhá slova bez mezer: nadpisy detailu článku a kurzu nemají `break-words`, na 320 px mohou přetéct.

**Jazyk (docs/02)**

- Názvy kurzů v ukázkách obsahují „oběť(mi) domácího násilí“ (`placeholder-courses.ts`) a média „Proč oběť domácího násilí neodejde hned“. docs/02 připouští odborné termíny v textech pro odborníky, ale „oběť“ je ve sloupci „Nepoužívat“. U editovatelného obsahu to admin nijak nehlídá.
- Nadpis prázdné stránky `/nasili-v-blizkem-vztahu` „Ubližuje mi člověk, se kterým žiju“ předpokládá společnou domácnost (kontrolní otázka 3 v docs/02); karta na úvodu říká „Ubližuje nebo ubližoval mi někdo blízký“.
- docs/02 uvádí založení „od roku 2005“, `FOUNDED_YEAR` je 2007 (podle komentáře potvrzeno klientem).
- ~~Na `/kdo-jsme` jsou v UI vidět texty „TODO: doplnit registrující úřad“ a „TODO: ověřit akreditaci“.~~ Vyřešeno: na stránce se nezobrazují, zůstaly jako `TODO` v kódu (úkol 2, viz `04-stav-projektu.md`).
- Hlášky API jsou anglicky; admin je dnes zobrazuje (otevřená otázka v `00`).

**Responzivita**

- Pevné výšky slotů na fotky (240/340/440 px) a `object-cover`: jiný poměr stran se ořízne, chybí volba ohniska.
- Statistiky `text-5xl` ve 4 sloupcích; dlouhá hodnota přeteče.
- Výška hera `/jak-pomahame` je zadrátovaná do pozice dekorace v záložkách.
- Média: pevné sloupce od `md`.
- Nadpis „Jednodenní kurzy“ a popis „8 vyučovacích hodin“ přestanou platit při jiném rozsahu kurzu.

### 8.2 Otázky pro tebe

**Q1. Kontakty a otevírací doba: editovat z adminu?**
- a) Ponechat v kódu (`site.ts`), změna přes commit.
- b) Singleton „Kontakty organizace“ v API, web s fallbackem na konstanty a s validací telefonu.
- c) Editovat jen otevírací dobu (text + strojová podoba), čísla v kódu.

Doporučuji **a)**. Mění se zřídka a chyba je bezpečnostní. Pokud se doba mění často (svátky, provoz), pak **c)**.

**Rozhodnutí:** a). Otevírací dobu ověřit u klientky (jak často se mění); případně později c).

**Q2. Texty hlavních stránek: rozsah prvního singletonu?**
- a) Jeden singleton na stránku (Úvod, Kdo jsme, Vzdělávání, Jak pomáháme, Aktuality), každý s poli podle tabulek výše.
- b) Začít jednou stránkou jako pilotem (např. **Kdo jsme**: text, fotka, statistiky, s TODO, která stejně čekají na klienta) a ostatní podle zkušenosti.
- c) Texty hlavních stránek zatím needitovat, nejdřív kolekce.

Doporučuji **b)** s Kdo jsme: odpovídá vzoru aboutpage (text + obrázek) a doplní údaje, které čekají na klienta (viditelná TODO už skryl úkol 2, viz `04-stav-projektu.md`). Úvod nechat v kódu nejdéle kvůli kontrastu hera a docs/02.

**Rozhodnutí:** b) Kdo jsme (`about.text`, `about.stats`, `about.photo`).

**Q3. Pořadí kolekcí?**
- a) Kurzy (dokončit `wip`) → výroční zprávy → projekty a roky podpory → média.
- b) Výroční zprávy → projekty → kurzy.

Doporučuji **a)**: API pro kurzy je napůl hotové a web je už čte z API.

**Rozhodnutí:** a), pilot Kdo jsme hned po kurzech: kurzy → Kdo jsme → výroční zprávy → projekty (média ve fázi 2).

**Q4. Model kurzu před převzetím `wip`?**
- a) Ponechat model jako dnes (`hours` + `meta` volně).
- b) Upravit: `meta` bez duplicity s `hours`, nadpis sekce na webu přestat psát natvrdo (např. „Kurzy“), validace duplicit.

Doporučuji **b)**, s převzetím `wip` podle varianty 1 v kap. 5.3.

**Rozhodnutí:** b). Admin navíc vede k zápisu `field` běžnou velikostí písmen (verzálky dělá CSS webu).

**Q5. Projekty v „Podporují nás“: jak přiřadit rok?**
- a) Ručně: rok je samostatná položka s úvodem, projekty se do roků přiřazují (i do více let).
- b) Automaticky z `starts_on`/`ends_on`, úvod roku jako samostatný text.

Doporučuji **a)**, protože tak to popisuje typ webu (seskupení je redakční). Potvrď ale, zda má víceletý projekt být v každém roce.

**Rozhodnutí:** a), s možností přiřadit projekt do více let. Potvrdí klientka.

**Q6. Sponzoři?**
- a) Samostatná kolekce (logo, odkaz, pořadí) a nová sekce na webu.
- b) Nezavádět; poskytovatele pokrývají projekty (`funder_*`). Stub na webu smazat v samostatném úkolu.

Doporučuji **b)**, dokud klient sponzory mimo projekty nemá.

**Rozhodnutí:** b).

**Q7. Mediální výstupy?**
- a) Kolekce v adminu.
- b) Sekci zatím skrýt (klient zvažuje).

Rozhodnutí klienta; technicky doporučuji počkat (**b**).

**Rozhodnutí:** b). Mediální výstupy jsou otázka pro klientku (`03-otevrene-otazky.md`).

**Q8. Fotky poradny a z kurzu?**
- a) Upload v adminu (vzor aboutpage), s povinným altem.
- b) Statické soubory v repu webu.

Doporučuji **a)** jen pokud je bude organizace měnit. Jinak **b)**, které nevyžaduje novou práci na API.

**Rozhodnutí:** a) pro Kdo jsme (fáze 1); fotka Vzdělávání až ve fázi 2.

**Q9. Slova „oběť“ a „domácí násilí“ v obsahu pro odborníky (názvy kurzů)?**
- a) Ponechat, pokud jde o oficiální názvy akreditovaných kurzů.
- b) Přeformulovat podle docs/02.

Rozhodnutí klienta. Doporučuji zjistit, zda jsou názvy vázané na akreditaci MPSV; pokud ano, **a)**.

**Rozhodnutí:** rozhodne klientka. Pokud jsou názvy vázané na akreditaci MPSV, ponechat (a).

---

## 9. Plán úkolů

Pořadí podle rozhodnutí z 2026-12-18. Každý úkol má vlastní větev podle `00-pracovni-postup.md`.

1. **Úkol 2: drobné opravy webu** (`persefona-webapp`), **hotovo**, viz `04-stav-projektu.md`:
   - viditelná TODO na `/kdo-jsme` (registrující úřad, akreditace) skrýt podle pravidel `CLAUDE.md` webu, dokud klientka nedodá údaje;
   - telefon v `routes/+error.svelte` a „9–17 h“ na `/vzdelavani` brát z konstant v `lib/const/site.ts`;
   - `routes/sitemap.xml/+server.ts` podle skutečných cest;
   - zastaralý komentář v `routes/aktuality/+page.server.ts`.
2. **Úkol 3: základ vzhledu adminu** podle plánu v `00-pracovni-postup.md`, **hotovo** (větev `feat/admin-ui-foundation`), viz `04-stav-projektu.md`.
3. **Úkol 4: návrh datového modelu a API pro fázi 1**: kurzy (úprava modelu podle Q4 b), převzetí `wip/admin-courses` podle kap. 5.3), Kdo jsme (singleton: text, statistiky, fotka), výroční zprávy (PDF), projekty a roky podpory (víceleté projekty podle Q5). Výstup je návrh ke schválení, ne implementace.
4. **Implementace fáze 1** v pořadí: kurzy (úkol 5, **hotovo**, viz `04-stav-projektu.md`) → Kdo jsme (úkol 6, **hotovo**, sloučeno) → výroční zprávy (úkol 7, **hotovo**, sloučeno; sekce na Kdo jsme, odkazy z věty a patičky vedou na `/kdo-jsme#vyrocni-zpravy`, archiv `/vyrocni-zpravy` odložený) → projekty a roky podpory (úkol 8, **hotovo**, sloučeno, viz `04-stav-projektu.md`; roky 2005 až příští rok, publikovaný rok bez projektů se na webu nezobrazí, výzva „Chci podpořit“ je vidět vždy). **Obsahová část fáze 1 je tím hotová**; před spuštěním zbývají úkol „Linka pomoci na mobilu“ (bod 5), zpětné vazby a média (bod 7) a skutečný obsah od klientky (K1–K7 v `03-otevrene-otazky.md`). Pořadí změněno 2026-12-23: nejdřív se dokončí obsahové úkoly 6–8, linka pomoci na mobilu jde až po nich spolu s úkolem 9 „Podmínka spuštění“ (oba jsou podmínkou spuštění).
5. **Úkol „Linka pomoci na mobilu“** (před spuštěním, po úkolech 6–8, spolu s úkolem 9 „Podmínka spuštění“): na mobilu není linka pomoci vidět bez posouvání na `/`, `/kdo-jsme`, `/vzdelavani` a na detailu kurzu (porušuje `docs/02` webu). Řeší se společně pro všechny stránky s tmavým herem. Podmínka spuštění.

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

   Měření z úkolu 9 (2026-12-27, produkční build, stejná metoda; na 768 px výška okna 1024 px, na 1280 px 800 px). Hodnoty úvodu jsou stejné s daty, bez dat i při vypnutém a zaseknutém API:

   | Stránka | 320 × 568 px | 375 × 667 px | 768 × 1024 px | 1280 × 800 px |
   |---|---|---|---|---|
   | `/` | 948–992, není vidět | 824–868, není vidět | 750–794, vidět | 735–779, vidět |
   | detail článku, název na limitu 300 znaků s dlouhým slovem | 768–812, není vidět | 714–758, není vidět | 579–623, vidět | 916–960, **není vidět** |

   U článku s názvem na limitu je tedy linka pod okrajem i na počítači (1280 × 800 px); řešení jen pro mobil nestačí.

   Varianty k posouzení (rozhodnutí před implementací):

   - kompaktní linka nebo `CrisisBar` i na stránkách s tmavým herem, jen na mobilu;
   - linka pomoci v hlavičce u tlačítka Rychlý odchod;
   - přeskládání hera (linka nad nadpisem nebo hned pod ním).

   Do úkolu patří i detail článku: název článku smí mít až 300 znaků a dlouhý název na mobilu odsune linku pomoci v hlavičce detailu pod okraj obrazovky. U kurzů se limit názvu zkrátil na 120 znaků (úkol 5), na 320 × 568 px to samo nestačí. Ověřit hlavičku detailu článku s názvem na limitu na 320 × 568 a 375 × 667 px a vyřešit ji stejnou variantou jako ostatní stránky (případně zkrátit limit názvu článku v API).

6. **Fáze 2** (úkoly 11–19) podle [06-navrh-faze-2.md](06-navrh-faze-2.md), **schváleno 2026-12-27**, v pořadí 9 → Linka pomoci na mobilu → 11 až 19: základ angličtiny → kontakty a navigace → bezpečné psaní online → stránky a dokumenty → pojmy → služby → vzdělávání → mediální výstupy → zapnutí angličtiny.
7. **Úkol 9 „Podmínka spuštění“, hotovo** (větev `fix/launch-placeholders`, čeká na sloučení), viz `04-stav-projektu.md`: Aktuality bez ukázkových dat (úvod, výpis, detail), smazaný stub `sponsors` (kap. 4.5), časový limit klienta API 3 s a souběžné načítání sekcí (06, kap. 1.4). Zpětné vazby a média odstraní z ukázek úkoly 17 a 18. Kdyby se web spouštěl dřív, musí se obě sekce skrýt.

**Podmínka spuštění:** před produkcí musí mít každá sekce s fallbackem na ukázková data (`PREDBEZNE`) data z API, nebo být skrytá. Ukázková data (vymyšlené citace, mediální výstupy) ani neschválené pracovní texty (pojmy, dokumenty, služby) se nesmí zobrazit veřejně. Dále musí být na mobilu linka pomoci vidět bez posouvání na všech stránkách (bod 5) a zaseknuté API nesmí zdržet žádnou stránku s linkou pomoci (bod 7). Zapsáno i v `03-otevrene-otazky.md` a `04-stav-projektu.md`.

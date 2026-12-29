# Persefona — návrh fáze 2

Stav: schváleno 2026-12-27

Rozhodnutí uživatelky jsou zapsaná u otázek v kap. 13.1 a promítnutá do textu. Zatím nic není implementované, pořadí úkolů je v kap. 11.

Podklady k 2026-12-27: `persefona-api` `main` (`06c01c2`), `persefona-webapp` `main` (`cf413d5`), `persefona-admin` `main` (`0d63b1b`); [SECTIONS.md](SECTIONS.md), [05-navrh-faze-1.md](05-navrh-faze-1.md) (dál jen „05“), [03-otevrene-otazky.md](03-otevrene-otazky.md), `persefona-webapp/docs/02-obsah-a-jazyk.md` (dál „docs/02“). Vnější zdroje jsou uvedené u tvrzení; co se nepodařilo ověřit, je tak označené.

Rozsah určila uživatelka: Vzdělávání, mediální výstupy, stránky a dokumenty, kontakty, chat, vysvětlení pojmů, služby a angličtina pro nosné stránky.

Otázky jsou v kap. 13. Číslování navazuje na 05, aby se značky nepletly: **[U13]** a dál rozhoduje uživatelka, **[K8]** a dál organizace. Text popisuje schválenou variantu; u otázek organizace platí, dokud organizace neodpoví.

**Splněný požadavek organizace: statistiky na Kdo jsme.** Ověřeno v kódu (`internal/aboutpage/validation.go`, `kdo-jsme/+page.svelte`): 0 až 8 údajů v libovolném pořadí, u každého vlastní číslo (do 12 znaků) a vlastní popisek (do 120 znaků), rok 1990 až příští rok. Bez údajů se sekce nezobrazí. Ve fázi 2 se nic nemění, přibude jen překlad popisků (kap. 2.4).

---

## 1. Společná pravidla

Platí kap. 1 v 05 (balíčky, odpovědi `{data}`, chyby, limity, duplicity, soft delete, audit ve stejné transakci, zámky, pořadí přes `PUT …/order`, soubory, chování webu bez ukázkových dat, komponenty adminu, testy). Níže je jen to, co je nové.

### 1.1 Profily HTML

| Profil | Prvky | Kde |
|---|---|---|
| článek (existuje) | `p br strong em h2 h3 ul ol li blockquote a[href]` | články, **stránky a dokumenty** (kap. 5), „Jak poznám násilí“ (kap. 6) |
| Kdo jsme (existuje) | `p br strong em a[href]` | Kdo jsme |
| **text se seznamy** (nový) | `p br strong em ul ol li a[href]` | detail služby, texty kontaktů |

Nový profil `richtext.SanitizeListHTML` je podmnožina článku: detail služby je uvnitř dialogu, kde by `h2` z editoru rozbil osnovu nadpisů. Editor dostane spec test nad sdíleným `contract-report.ts`. Protokoly odkazů zůstávají `http`, `https`, `mailto`. Odkaz na vlastní web se píše celou adresou. `tel:` ani relativní odkazy se nepřidávají, telefony patří do `site.ts`.

### 1.2 Pracovní texty se nesmí dostat na web

Pojmy, dokumenty, služby i pracovní překlady vzniknou jako koncepty k revizi. Dvě pojistky:

1. Seedy (`make seed-pages`, `make seed-services`) běží jen lokálně a vkládají jen **koncepty**.
2. Pracovní text obsahuje značku `[PRACOVNÍ TEXT]`, v angličtině `[WORKING DRAFT]`. API odmítne publikaci i uložení publikovaného záznamu, dokud značka v některém poli zůstává: `400`, „Remove the working text marker before publishing.“ (schváleno **[U26]** a)). Schválení organizací tak znamená vědomé odstranění značky.

   **Kde značka platí** (upřesněno 2026-12-28 v úkolu 12):

   | Obsah | Kdy API značku odmítne |
   |---|---|
   | záznamy s konceptem (pojmy, dokumenty, služby) | při publikaci a při uložení publikovaného záznamu; v konceptu smí být |
   | anglické překlady | při publikaci a při uložení publikovaného překladu; v konceptu smí být |
   | vždy veřejné stránky **Kontakty** a **Kdo jsme**, česká pole | **při každém uložení**, i u popisu fotky: nemají koncept a text by byl hned veřejný |

   **Platí obě značky v obou jazycích** (upřesněno 2026-12-29 v úkolu 19): API i formuláře adminu odmítnou `[PRACOVNÍ TEXT]` i `[WORKING DRAFT]` v češtině i v překladu. Původní kontrola hledala jen značku daného jazyka a překlad s českou značkou by šel zveřejnit.

   Lokální testovací obsah vždy veřejných stránek se proto vkládá bez značky; lokální databáze není veřejná.

**Podmínka spuštění** z 03 se rozšiřuje: veřejně nesmí být ani neschválené pracovní texty (pojmy, dokumenty, služby, angličtina).

### 1.3 Chování webu podle stavu dat

| Část | Prázdné / nepublikované | Chyba API |
|---|---|---|
| Zpětné vazby, média, „Jak kurzy probíhají“, dokumenty v sekcích | sekce se nevykreslí | nadpis a „Seznam se teď nepodařilo načíst…“ |
| Fotka z kurzu | nevykreslí se | nevykreslí se |
| Služby | místo karet věta „Popis služeb připravujeme. Zavolejte nám, probereme, co by vám pomohlo.“ s linkou příslušné skupiny | stejná věta o nenačtení, vždy s telefonem |
| Kontakty | adresa, telefony a e-maily z kódu jsou vidět **vždy**; editovatelné části se vynechají | stejně |
| Stránka | `404` | `503` |
| `/jak-poznam-nasili` | krátký text z kódu s telefonem a odkazem na Jak pomáháme, `noindex` | stejně, bez `noindex` |

Služby, kontakty a pojmy čtou lidé v tísni. Žádný z těchto stavů proto nesmí skončit bez telefonu.

### 1.4 Zaseknuté API nesmí zdržet stránku

Klient API na webu (`src/lib/api/client.ts`) dnes nemá časový limit: když API spojení přijme a neodpoví, čeká celá stránka i s linkou pomoci. Od úkolu 9 platí:

- **Limit 3 s** na každý požadavek (`AbortSignal.timeout(3000)` v `#request`), včetně čtení těla odpovědi. Hodnota je jedna konstanta.
- **Vypršení = chyba API.** Sekce se chová podle tabulky výše a kap. 1.3 v 05: nadpis s neutrální větou, nebo se nevykreslí. Detail článku, kurzu a stránky vrátí `503` s linkou pomoci. Vypršení nikdy neznamená „nic tu není“.
- **Sekce se načítají souběžně** (`Promise.all` nad nezávislými bloky, každý s vlastním `try`). Dnes je loadery čekají jednu po druhé, na Kdo jsme tři: limit by se sečetl až na 9 s. Souběžně se stránka načte nejpozději zhruba za 3 s. Platí i pro Vzdělávání, Aktuality a sitemap.
- **Kořenové rozvržení API nevolá**, takže hlavička, patička, CrisisBar a Rychlý odchod na něm nezávisí. Stránky bez dat z API (Napsat online, Jak skrýt návštěvu) se načtou hned.
- **Testy na loaderech** (`--project server`): API, které nikdy neodpoví → stav `error` do limitu; hlavičky přijdou, ale tělo se zasekne → totéž; zaseknutá jedna sekce → ostatní mají data; všechny zaseknuté → celý loader skončí v jednom limitu, ne v součtu; detail → `503`. S falešnými časovači nebo zkráceným limitem, aby testy nečekaly.
- Pravidlo platí pro všechny nové loadery fáze 2.

---

## 2. Angličtina

### 2.1 Rozsah

| Česky | Anglicky | Poznámka |
|---|---|---|
| `/` | `/en` | bez bloku Aktualit |
| `/jak-pomahame` | `/en/how-we-help` | `?sluzba=vztek` → `?service=anger`; dokumenty: jen anglická PDF s upozorněním na Rychlý odchod, místo českých jeden odkaz „More documents (in Czech)“, výpadek beze zprávy (rozhodnuto 2026-12-29) |
| `/kontakty` | `/en/contacts` | |
| `/kdo-jsme` | `/en/about-us` | |
| `/jak-skryt-navstevu` | `/en/hide-your-visit` | bezpečnostní, nutná |
| `/napsat-online` | `/en/write-to-us` | cíl hlavní výzvy, nutná |

Poslední dvě stránky nejsou mezi čtyřmi nosnými, ale bez nich by anglická tlačítka a patička vedly do češtiny právě v bezpečnostních krocích. Aktuality, Vzdělávání, dokumenty a „Jak poznám násilí“ zůstávají jen česky. V anglickém heru se odkaz „Jak poznám násilí?“ vynechá, dokud překlad nebude.

### 2.2 Adresy, přepínač, vyhledávače

- **Adresy:** čeština beze změny a bez prefixu, angličtina `/en/…` s anglickými slugy (schváleno **[U15]** a)). České odkazy se nerozbijí. Mapa dvojic je jedna typovaná konstanta (`src/lib/i18n/routes.ts`), ze které čte přepínač, `hreflang` i sitemap.
- **Žádné automatické přesměrování** podle jazyka prohlížeče a **žádná cookie** ani `localStorage` s volbou jazyka. Jazyk určuje jen adresa. Odpovídá to pravidlu, že návštěva nezanechává stopu.
- **Přepínač:** segmentované přepínátko „CZ | EN“ (bez vlajek). Obě volby jsou vždy vidět, aktuální je vyplněná a má `aria-current`; každá má `lang`, `hreflang`, cíl 44 px a přístupný název „CZ Čeština“ nebo „EN English“ (obsahuje viditelný text, WCAG 2.5.3). Vede na protějšek stránky a dělá plné načtení (`data-sveltekit-reload`), aby se změnil i `<html lang>`.
- **Stránka bez anglické verze** (schváleno **[U16]** a)): EN vede na `/en` a přístupný název to říká („EN English (home page)“). Totéž říká popisek po najetí myší „English (home page)“.
- **Umístění:** od 768 px v hlavičce, vždy na stejném místě na světlé i tmavé (poslední v řádku, pod 1024 px před tlačítkem menu); pod 768 px nahoře v otevřeném menu; na všech šířkách v patičce.
- **Menu a patička** mají v obou jazycích stejné položky ve stejném pořadí. Položka na stránku bez anglické verze má v angličtině označení „in Czech“ a `hreflang="cs"`. `lang="cs"` nemá, protože její popisek je anglický (WCAG 3.1.2).
- **`<html lang>`:** dnes napevno `cs` v `app.html`. Nahradí ho zástupný text `%lang%`, který doplní nový `src/hooks.server.ts` (`transformPageChunk`) podle cesty; funguje i při prerenderu větve `preview`. Český úsek na anglické stránce dostane `lang="cs"` (WCAG 3.1.1 a 3.1.2).
- **`hreflang`:** v `<svelte:head>` jen u stránek, které mají obě verze: `cs`, `en` a `x-default` = čeština, absolutní adresy, vždy vzájemně a včetně sebe. Google bere značky v HTML a v sitemap jako rovnocenné, stačí jedny ([Google](https://developers.google.com/search/docs/specialty/international/localized-versions)). Každá verze má vlastní `canonical`. Sitemapa má anglické adresy jen se zapnutou angličtinou a jen u stránek, které existují.
- **Vypínač:** `PUBLIC_ENGLISH_ENABLED`. Bez něj `/en/…` vrací `404` a přepínač se nezobrazí. Angličtina se tak může stavět po částech a zapnout najednou.

### 2.3 Texty v kódu

| Možnost | Licence, stav | Hodnocení |
|---|---|---|
| **Vlastní typované slovníky** (schváleno) | bez závislosti | `messages/cs.ts` a `messages/en.ts` typu `typeof cs`: chybějící překlad zachytí `npm run check`. Pár desítek řádků kódu, nic se neukládá, funguje v SSR i prerenderu. Nevýhoda: při 3. jazyku nebo překladu celého webu začne chybět nástroj pro překladatele |
| Paraglide JS 3.5.1 | MIT, aktivní | Kvalitní standardní volba s překladem adres. Návod dnes cílí na SvelteKit 3, web je na 2. Výchozí nastavení zapisuje **cookie** a při buildu stahuje pluginy z **cdn.jsdelivr.net**; obojí jde obejít, druhé je ověřené jen čtením zdrojáku ([návod](https://paraglidejs.com/sveltekit)) |
| Wuchale 0.26.7 | MIT, před verzí 1.0 | zajímavé, ale nestabilní rozhraní |
| sveltekit-i18n 3.8.1 | MIT, aktivní | běhové načítání slovníků, slabší typování klíčů |
| svelte-i18n, typesafe-i18n | MIT | vydání z 2024, resp. nejistá podpora Svelte 5; nedoporučuji |

Schváleno **[U14]** a). U šesti stránek převažuje jednoduchost, nulová závislost a jistota, že nevzniká cookie.

- **Stránky:** routy v `src/routes/en/…` jsou tenké a vykreslují stejné komponenty jako česká verze. Loadery sdílejí funkci s parametrem `locale`.
- **Kontakty jen jednou:** telefony, e-maily, adresa a účet zůstávají v `site.ts`, slovník je nikdy neobsahuje. Test hlídá, že ve slovnících není telefon ani `@`.
- **Doba linky:** dnes je dvakrát, jako text `HELPLINE.hours` a jako `OPENING_HOURS`. Text se bude skládat z `OPENING_HOURS` v obou jazycích („po–pá 9:00–17:00“, „Mon–Fri 9:00–17:00“), takže se nemohou rozejít.
- **Formáty:** `format_date_long`, `format_period` a `format_file_size` dostanou `locale`; anglicky `en-GB`.
- `DARK_HEADER_ROUTES` v `+layout.svelte` musí obsahovat i anglické stránky s tmavým herem, jinak by měly dvojí hlavičku.

### 2.4 Editovatelný obsah: datový model překladů

Schváleno **[U13]** a): **čeština zůstává v hlavní tabulce, překlad je řádek v tabulce `<entita>_translations`.**

```sql
CREATE TABLE about_page_translations (
    about_page_id INT NOT NULL REFERENCES about_page (id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('en')),
    text_html TEXT NOT NULL DEFAULT '',
    stats_labels JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(stats_labels) = 'array'),
    photo_alt TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (about_page_id, language)
);
```

- **Tabulky fáze 1 se nemění a data se nepřesouvají.** Migrace jen přidá novou tabulku, české dotazy, limity i podmínky publikace zůstanou. Odchylka od článků, které mají v `article_translations` i češtinu; články zůstávají, jak jsou.
- **Nové tabulky fáze 2** stačí držet dvou pravidel: texty k překladu jsou v samostatných sloupcích a jazykově neutrální údaje (časy, data, čísla, pořadí, skupina, soubory) jsou strukturované, ne napsané v textu.
- **Další jazyk** (např. ukrajinština) = rozšíření `CHECK` a slovník, ne nová struktura.
- **Zastaralý překlad:** `source_hash` je sha256 českých polí k překladu ve chvíli, kdy redaktorka překlad uložila. Liší-li se od dnešního hashe, je překlad „k aktualizaci“. `updated_at` by nestačilo, posouvá se i změnou pořadí nebo fotky.
- **Stavy v adminu:** chybí · koncept · publikováno · publikováno, k aktualizaci.
- **Viditelnost:** překlad je veřejný, jen když je publikovaný on **i** český záznam. Zastaralý překlad na webu zůstává a admin na něj upozorní; výjimkou je poznámka k úředním hodinám (kap. 3.2).

| Obsah | V angličtině |
|---|---|
| Kdo jsme: text | překlad; chybí-li, věta „This section is only available in Czech.“ s odkazem |
| Kdo jsme: statistiky | čísla se nepřekládají, jen přeformátují („2 859“ → „2,859“, „4,5“ → „4.5“). `stats_labels` je seznam `{source_label, label}` spárovaný podle českého popisku (popisky jsou jedinečné). Údaj bez překladu se vynechá |
| Kdo jsme: fotka | stejná; nahrání nové fotky anglický alt vymaže ve stejné transakci, bez altu se v EN nezobrazí |
| Služby, texty kontaktů | překlad (kap. 3 a 7) |
| Výroční zprávy | ukázat, název skládá API („Annual report 2024“), u karty „in Czech, PDF“ a `hreflang="cs"`; databáze se nemění |
| Projekty a roky podpory | v EN vynechat a odkázat jednou větou na českou stránku (schváleno **[U17]** a)). Jde o desítky rychle stárnoucích textů, které angličtinu pro lidi v tísni neposouvají |

### 2.5 API a admin

- **Veřejně:** `?lang=en` u `GET /v1/about-page`, `/v1/contacts-page`, `/v1/services`, `/v1/annual-reports`. Bez parametru čeština, neznámý jazyk `400`. Kolekce vrací jen přeložené položky. Jediná stránka bez překladu vrátí `404` „Translation not available.“, aby se chybějící překlad odlišil od výpadku. **Čeština se nikdy nevrací potichu místo angličtiny.**
- **Admin:** detail záznamu nese `translations.en` se stavem. `PUT …/translations/en` uloží celý překlad, `POST …/translations/en/publish` a `/unpublish`, `DELETE …/translations/en`.
- **Sdílený kód:** `internal/translation` (jazyky, hash, stav). Každá doména má vlastní dotazy a validaci.
- **Audit:** `translation_updated`, `translation_published`, `translation_unpublished`, `translation_deleted`; subject = překládaný záznam, entity = `translation` bez ID, metadata `{language, changed_fields}`.
- **Obrazovka:** záložky „Česky“ a „English“ na stejné stránce. V anglické je u každého pole český originál jen ke čtení, stav a po změně češtiny hláška „Český text se změnil, zkontrolujte překlad.“ Každý jazyk se ukládá a publikuje zvlášť. Anglická pole mají `lang="en"` kvůli kontrole pravopisu a čtečkám. V seznamech přibude sloupec se stavem EN.

### 2.6 Bezpečnostní prvky

- **Rychlý odchod** je v `app.html` a funguje na všech cestách. Nahradí jen aktuální stránku pro tlačítko Zpět, historii prohlížeče nesmaže; žádný text nesmí tvrdit opak (ověřeno v úkolu 13). Přeloží se jen popisek („Quick exit · Esc“) a text pro čtečky. Cíl i titulek „Počasí“ zůstávají stejné: jedna cesta kódem znamená méně míst, kde se může rozbít.
- **CrisisBar** platí stejně (od úkolu L jediné místo linky pomoci, hery ji nenesou). **Jestli se na lince domluví anglicky, musí potvrdit organizace** ([K18]); do té doby web anglickou pomoc po telefonu neslibuje. **Odpověď je podmínkou zapnutí angličtiny.** Připravené věty, dnes na webu není žádná:

  | Odpověď organizace | Věta |
  |---|---|
  | ano, po celou dobu linky | You can speak English with us on the helpline. |
  | jen někdy | Someone who speaks English is available [dny a hodiny]. |
  | ne | We cannot promise that someone on the helpline speaks English. You can write to us in English. |

  Druhá věta u „ne“ platí jen tehdy, když organizace na anglické e-maily odpovídá.
- **`/en/hide-your-visit` je podmínkou zapnutí angličtiny**, ne doplněk.
- Odkazy na jen české stránky nesou „(in Czech)“.

### 2.7 Slovník pro angličtinu

Pravidla docs/02 platí stejně: popisujeme situaci, neslibujeme, nepředpokládáme rod („they“), britský pravopis.

| Česky | Anglicky | Nepoužívat |
|---|---|---|
| osoba ohrožená násilím v blízkém vztahu | person experiencing, or at risk of, violence in a close relationship | victim, battered woman |
| násilí v blízkém vztahu | violence in a close relationship | domestic violence jako výchozí termín |
| domácí násilí (zavedený právní termín) | domestic violence | |
| sexualizované násilí | sexualised violence | sexual violence |
| osoba se zkušeností se sexualizovaným násilím | person with experience of sexualised violence | rape victim |
| osoba s problémem se zvládáním vzteku v blízkých vztazích | person who struggles with anger in close relationships | abuser, perpetrator, aggressor |
| klienti | clients, people who contact us | |
| vykázání | an order that removes the violent person from the home (vykázání) | removal order |
| trestní oznámení | report to the police | criminal complaint |
| péče o děti (po rozchodu) | arrangements for the children | care of children |
| diskrétně | in confidence | confidential, discreet |
| předběžné opatření | interim protection order (*předběžné opatření*) | |

„Violence in a close relationship“ není v angličtině zažité. Navrhuji ho při prvním výskytu na stránce doplnit: „…, often called domestic abuse“, aby ho lidé i vyhledávače poznali. České právní pojmy ponechat v závorce, **bez `lang="cs"`** (rozhodnuto 2026-12-29): kontrakt HTML v API povoluje jen `href`, popis služby je prostý text a WCAG 3.1.2 odborné termíny vyjímá; anglický ekvivalent potvrdí právnička ([K18]).

| Prvek | Česky | Anglicky |
|---|---|---|
| vstup 1 | Ubližuje nebo ubližoval mi někdo blízký | Someone close to me is hurting me, or used to |
| vstup 2 | Mám zkušenost se sexualizovaným násilím | I have experienced sexualised violence |
| vstup 3 | Bojím se o někoho blízkého | I am worried about someone close to me |
| vstup 4 | Nezvládám vztek v blízkých vztazích | I struggle with anger in my close relationships |
| tlačítko | Potřebuji pomoc | I need help |
| linka | Linka pomoci | Helpline |
| linka | Linka pro zvládání vzteku | Anger support line (nikdy „aggression“) |
| tlačítko | Rychlý odchod | Quick exit |
| odkaz | Jak skrýt návštěvu webu | How to hide your visit |
| tlačítko | Napsat online | Write to us online |

### 2.8 Kdo překládá

1. Pracovní překlad připraví Claude Code v úkolu: texty v kódu jako commit, editovatelné jako koncepty se značkou `[WORKING DRAFT]`. Žádná automatická překladová služba se nezapojuje, texty tak neopustí organizaci.
2. Redaktorka porovná v adminu s originálem a upraví.
3. Člověk s odbornou angličtinou zkontroluje slovník, bezpečnostní texty a právní pojmy ([K18]).
4. Redaktorka odstraní značku a publikuje. `PUBLIC_ENGLISH_ENABLED` se zapne, až když je hotových všech šest stránek (splněno v úkolu 19), organizace odpověděla na [K18] a texty schválila.

---

## 3. Kontakty a navigace

### 3.1 Stránka `/kontakty`

Světlá stránka s `CrisisBar`, takže linka je vidět hned nahoře i na mobilu. Pořadí podle docs/02:

1. **Zavolejte nebo napište:** linka pomoci s dobou, linka pro zvládání vzteku, e-maily, „Napsat online“.
2. **Kde nás najdete:** adresa, úřední hodiny, jak se k nám dostat, odkaz na mapu.
3. **Terénní služby.**
4. **Vzdělávání:** `EDUCATION_CONTACT`, oddělený od linky pomoci. Míří sem tlačítko „Kurz na míru“, dostane kotvu `/kontakty#vzdelavani`.
5. **Podpořte nás:** účet pro dary (`#dary`).
6. **Údaje organizace:** IČ, datová schránka.

### 3.2 Co je editovatelné

| Údaj | Kde | Proč |
|---|---|---|
| telefony, e-maily, adresa, IČ, datová schránka, doba linky | kód | rozhodnuto (Q1); chyba je bezpečnostní |
| **číslo účtu** | kód, `DONATION_ACCOUNT` | změna účtu v napadeném adminu by přesměrovala dary. V kódu projde kontrolou a je dohledatelná. Bez hodnoty se sekce nevykreslí |
| **úřední hodiny** | admin, strukturovaně | mění se častěji (svátky, dovolené) |
| poznámka k hodinám, jak se k nám dostat, terénní služby | admin | běžné texty |

Úřední hodiny (osobní návštěva) a doba linky jsou dvě různé věci a stránka je musí jasně pojmenovat. V adminu bude u hodin poznámka: „Doba linky pomoci se tady nemění.“

```sql
CREATE TABLE contacts_page (
    id INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    office_hours JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(office_hours) = 'array'),
    office_note TEXT NOT NULL DEFAULT '',
    directions_html TEXT NOT NULL DEFAULT '',
    outreach_html TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- contacts_page_translations: office_note, directions_html, outreach_html + společné sloupce z kap. 2.4
```

- `office_hours`: nejvýš 14 řádků `{day: 1–7, opens_at, closes_at}`, konec po začátku, intervaly jednoho dne se nepřekrývají (polední pauza = dva řádky). Web skládá text sám v obou jazycích, hodiny se tedy nepřekládají.
- `office_note` (do 300 znaků, prostý text): „24. 12. – 1. 1. zavřeno“. Chybí-li aktuální překlad, anglická stránka ukáže **český** text s `lang="cs"`. Zastaralá informace o zavřené poradně je horší než česká; je to jediná výjimka z kap. 2.5 a API ji označí polem `office_note_language`.
- `directions_html`, `outreach_html`: profil „text se seznamy“, do 5 000 znaků.
- Vždy veřejné jako Kdo jsme, migrace vloží prázdný řádek. Endpointy `GET /v1/contacts-page`, `GET` a `PATCH /v1/admin/contacts-page`. Audit `contacts_page_updated` (`changed_fields`).
- **Terénní služby a bezpečnost:** zveřejněné místo a čas schůzek může využít i násilná osoba. Admin upozorní: „Nepište konkrétní místa a časy, kde se scházíte s klienty.“ Rozsah určí [K12].

### 3.3 Mapa

**Textový popis cesty a obyčejný odkaz na mapu** (schváleno **[U25]** a)). Vložená mapa třetí strany je vyloučená: předala by IP adresu při každém zobrazení. Odkaz pošle data až po kliknutí. Bude mít `rel="noreferrer"` a text „Otevřít mapu (jiný web)“; konkrétní mapovou službu a tvar adresy ověří implementace. Statický obrázek je možný později: vyžaduje licenci (OpenStreetMap s uvedením autorství), textovou alternativu a ruční aktualizaci. Větší přínos pro první kontakt má fotka vchodu (docs/02, [K12]).

### 3.4 Pátá položka navigace: měření

Změřeno v Playwright na běžícím webu, položka a přepínač dočasně vložené do stránky. Hodnota = volné místo v řádku hlavičky v px, záporná znamená, že se položky zalomí.

| Šířka okna | Hlavička | 4 položky (dnes) | 5 položek | 5 položek + přepínač |
|---|---|---|---|---|
| 768 | světlá | **−45** | −145 | −222 |
| 1024–1279 | tmavá | 11 | **−89** | −165 |
| 1024–1279 | světlá | 211 | 111 | 34 |
| 1280 a víc | tmavá | 267 | 167 | 91 |
| 1280 a víc | světlá | 467 | 367 | 290 |

**Pátá položka se na tmavou hlavičku mezi 1024 a 1279 px nevejde.** Zmenšení mezer z 32 na 20 px nestačí, i bez přepínače by chybělo asi 41 px. Světlá hlavička se na 768 px zalamuje už dnes.

Řešení (schváleno **[U24]** a)): řádková navigace na tmavé hlavičce až od `xl` (1280 px), na světlé od `lg` (1024 px); níž menu. „Potřebuji pomoc“ a „Rychlý odchod“ zůstávají na všech šířkách jako dnes. Přepínač jazyka: viz poznámka z úkolu 11 níže. Do mobilní hlavičky se nevejde: na 320 px je na jeden řádek potřeba 337 px a k dispozici jen 288 už dnes. Alternativa, vyhodit z hlavičky „Potřebuji pomoc“, by ubrala nejdůležitější tlačítko.

Úkol **Linka pomoci na mobilu** mění stejnou hlavičku. Udělá se proto dřív (kap. 11), jinak by se hlavička přeměřovala dvakrát (schváleno **[U27]** a)).

> **Poznámka po úkolu L (2026-12-27): úkol 12 má navigaci přeměřit, U24 nemusí být potřeba.** Rychlý odchod je teď v pruhu nad hlavičkou na všech stránkách, tabulka výše proto pro tmavou hlavičku neplatí. Měření z návrhu úkolu L (tmavá hlavička): čtyři položky mají na 1024 px volných 211 px a na 1280 px 467 px, pět položek 110 px na 1024 px, pět položek s přepínačem 283 px na 1280 px. Na 1024 px s přepínačem by zbývalo asi 33 px (odhad, neměřeno). Řádková navigace by tak na tmavé hlavičce mohla zůstat od `lg`.

> **Přeměřeno v úkolu 11 (2026-12-27):** obě hlavičky mají řádkovou navigaci od `lg` (1024 px) a níž menu; přepínač „CZ | EN“ (88 px) je v hlavičce od 768 px. Se čtyřmi položkami a přepínačem zbývá na 1024 px 111 px (cs) a 121 px (en), na 1280 px 367 px a 377 px, na světlé i tmavé stejně. Řádková navigace by se na 768 px na světlou hlavičku nevešla (chybí 145 px), proto je tam teď menu jako na tmavé. Pátá položka zabere asi 100 px, na 1024 px by tedy zbývalo jen asi 10 px (odhad). Úkol 12 to přeměří; když se nevejde, přesune se řádková navigace na `xl`.

> **Výsledek úkolu 12 (2026-12-28): pátá položka se vešla, U24 se nepoužilo.** Řádková navigace zůstává na obou hlavičkách od `lg`. S pěti položkami, přepínačem a mezerou 32 px zbývalo na 1024 px 10 px (cs) a 26 px (en), to je méně než posuvník ve Windows. Mezi 1024 a 1279 px je proto mezera 24 px a zbývá 42 px (cs) a 58 px (en); od 1280 px 266 px a 282 px. Světlá i tmavá hlavička vycházejí stejně. „Potřebuji pomoc“ se na světlou českou hlavičku na 320 px nevejde na jeden řádek (chybí 41 px), pod 360 px je proto jen v menu jako na tmavé; od 360 px zůstává v řádku.

### 3.5 Přenos obsahu a testy

Přenáší se jen kontakty z `site.ts`; hodiny, cestu, terénní služby a účet dodá organizace ([K12]). Testy: překryv a pořadí intervalů, skládání hodin v obou jazycích („po–čt 9:00–17:00, pá 9:00–12:00“), výpadek API (telefony a adresa zůstanou), `CONTACT` a účet jen na jednom místě, navigace na 1023, 1024, 1279 a 1280 px.

---

## 4. Chat Smartsupp

### 4.1 Vstupy

Všechny výzvy už dnes vedou na `/napsat-online`: karta v heru, blok pod vstupními kartami, Jak pomáháme, Kdo jsme, Aktuality a detail článku. Přidá se odkaz z Kontaktů. Mění se jen stránka samotná; na webu není žádný skript Smartsupp.

Smartsupp nabízí samostatnou **Chat page** s vlastní adresou, podle ceníku ve všech tarifech ([nápověda](https://help.smartsupp.com/en/articles/17277175-chat-page-a-direct-link-to-your-chat)). Konstanta `CHAT_URL` v `site.ts` je zatím prázdná: stránka pak chat vůbec nenabídne a ukáže e-mail a telefon. Test hlídá, že `CHAT_URL` se používá jen na této stránce.

### 4.2 Rizika

| Riziko | Zjištění | Opatření |
|---|---|---|
| **Smluvní vyloučení citlivých údajů** | Zpracovatelská smlouva (čl. 2.2) říká, že služba není určená pro zvláštní kategorie osobních údajů a uživatel je přes ni zpracovávat nemá ([DPA](https://help.smartsupp.com/en/articles/12647343-dpa-data-processing-terms)). V poradně pro násilí se v chatu mohou objevit údaje o zdraví a sexuálním životě | **vyřešit před spuštěním** s pověřencem nebo právníkem ([K8]) |
| **Konverzace zůstane v zařízení** | widget ukládá do `localStorage` identifikátor návštěvníka bez vypršení a i **rozepsanou neodeslanou zprávu** ([přehled](https://help.smartsupp.com/en_US/privacy/)). Kdo stránku na sdíleném počítači otevře znovu, může konverzaci nejspíš vidět (odvozeno, na Chat page neověřeno) | doporučit anonymní okno přímo na `/napsat-online`; návod na smazání v `/jak-skryt-navstevu` |
| **E-mail je povinný mimo provozní dobu** | kontaktní formulář e-mail vždy vyžaduje a odpověď přijde i do schránky ([nápověda](https://help.smartsupp.com/en/articles/12647313-chat-box-contact-form)); to odporuje „anonymně“ a je to riziko u sdílené schránky | upozornit; odkaz na chat mimo dobu nenabízet jako první |
| **Rychlý odchod tam nefunguje** | cizí stránka: ani tlačítko, ani trojí Escape | říct to předem |
| Sběr dat | podle dodavatele i IP, země, město, zařízení, navštívené adresy; část zpracovatelů mimo EU, u funkcí AI OpenAI | nastavení v kap. 4.4, zásady zpracování údajů |

Co Chat page sama ukládá a načítá, se bez skutečného odkazu ověřit nedá. **Po dodání adresy se prohlédne v nástrojích prohlížeče a teprve pak se doplní do kódu.**

**Stejný panel, ne nový** (schváleno **[U23]** a)): kdyby se chat otevřel v novém panelu, Rychlý odchod na webu Persefony by nahradil jen jeden z nich a chat by zůstal otevřený vedle. Ve stejném panelu stačí zavřít jeden. Cena: zpět na web se jde tlačítkem Zpět. Odkaz má `rel="noreferrer"`.

### 4.3 Pracovní text `/napsat-online`

> **Po úkolu 13 (2026-12-28):** platné znění je ve slovnících webu (`src/lib/i18n/messages/`), text níže je výchozí návrh. Zapnutí chatu má vedle K8 ještě jednu podmínku: se skutečnou adresou znovu ověřit kroky pro mazání dat webu v části o chatu na `/jak-skryt-navstevu`.

> **Napište nám**
>
> Můžete napsat, co se děje, nebo se jen zeptat. Nemusíte uvádět jméno.
>
> **Než otevřete chat**
>
> - Chat běží na jiné stránce, kterou provozuje společnost Smartsupp. Tlačítko Rychlý odchod ani trojí Escape tam nefungují. Když budete potřebovat rychle pryč, zavřete celý panel.
> - Konverzace může v prohlížeči zůstat uložená. Pokud zařízení používá i někdo jiný, otevřete si web v anonymním okně. Jak na to
> - Pokud vyplníte e-mail, může vám odpověď přijít i do schránky. Uveďte jen adresu, ke které nemá přístup nikdo další.
>
> **Otevřít chat** · Na zprávy odpovídáme {doba}.
>
> **Radši jinak?** Zavolejte na {linka} nebo napište na {e-mail}. Odeslaný e-mail zůstává ve složce Odeslané.

Stránka zůstává v kódu (bezpečnostní text). Schválí organizace ([K9]).

### 4.4 Co nastavit ve Smartsupp

1. Neukládat IP adresy (u nových účtů výchozí) a vypnout nahrávání návštěv, pokud je v účtu dostupné; dnešní stav funkce potvrdit u podpory.
2. Vypnout AI a automatické odpovědi: na lidi v tísni má odpovídat člověk.
3. Nepožadovat e-mail ani jiný údaj před začátkem chatu. Podle nápovědy se navíc první zpráva nedoručí, když člověk úvodní formulář zavře.
4. Provozní dobu shodnou s tím, kdy někdo skutečně odpovídá. Tarif Free provozní dobu nemá a pustí jen jednu pracovnici.
5. Čeština a angličtina, uvítací text podle docs/02, u pracovnic neutrální obrázek místo fotografie.
6. Domluvit, kdo má přístup k historii, jak dlouho se drží a jak se smaže. Doba závisí na tarifu (14 dní až 3 roky); zda jde o skutečné smazání, není ověřené. **Zrušení předplatného data nemaže**, jen zrušení účtu.
7. Omezit upozornění e-mailem tak, aby neobsahovala text zpráv.

### 4.5 `/jak-skryt-navstevu`

Zůstává v kódu. Dnes je prázdná, přestože na ni vede bezpečnostní odkaz v patičce. Obsah musí vzniknout spolu s chatem. Osnova: co Rychlý odchod dělá a nedělá (předchozí stránky v historii zůstanou) · anonymní okno · mazání historie jednotlivě, ne celé (prázdná historie může být nápadná) · stažené soubory a otevřená PDF (požadavky z 03) · chat a uložená konverzace · e-maily ve složce Odeslané · hovory v seznamu volání · při podezření, že zařízení někdo sleduje, použít jiné, například v knihovně nebo u někoho blízkého. Návody pro konkrétní prohlížeče se ověří při implementaci.

---

## 5. Stránky a dokumenty

### 5.1 Vzor a proč HTML místo PDF

`profem.cz/cs/stiznost` je dlouhá stránka s nadpisy, odrážkami a tučným písmem (asi 300 až 350 slov) a jedním PDF formulářem odkázaným z textu. Přebíráme tuto podobu. Nepřebíráme odkaz na Google Forms (třetí strana), přeskakování úrovní nadpisů ani přepínač jazyka, který bez upozornění vede na anglický úvod.

| | HTML stránka | PDF |
|---|---|---|
| Rychlý odchod a trojí Escape | **fungují** | **nefungují**, zobrazuje ho prohlížeč mimo web |
| Stopa | položka v historii | navíc soubor ve Stažených (Chrome na Androidu vždy) |
| Linka pomoci | stále nahoře | chybí |
| Mobil, čtečky, zvětšení | přizpůsobí se | záleží na autorovi, často špatně |
| Překlad a oprava překlepu | v adminu | nový soubor |

Pravidlo: **text k přečtení je stránka, PDF je jen to, co se tiskne, vyplňuje nebo podepisuje.** U odkazu na PDF bude „(PDF, 240 kB)“ a věta, že se otevře mimo web.

### 5.2 Datový model

```sql
CREATE TABLE documents (            -- sdílená knihovna PDF
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    language TEXT NOT NULL DEFAULT 'cs' CHECK (language IN ('cs', 'en')),
    file_key TEXT, file_size_bytes BIGINT, file_sha256 TEXT,   -- jako annual_reports
    published_at, created_at, updated_at, deleted_at
);
CREATE TABLE pages (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT REFERENCES staff (id) ON DELETE RESTRICT,    -- NULL jen u systémové stránky
    system_key TEXT UNIQUE,                                    -- 'privacy', 'recognise_violence'
    slug TEXT NOT NULL UNIQUE CHECK (slug <> ''),
    title TEXT NOT NULL, lead TEXT NOT NULL DEFAULT '',
    content_html TEXT NOT NULL DEFAULT '',
    effective_on DATE,                                         -- „Platné od“
    published_at, first_published_at, created_at, updated_at, deleted_at
);
CREATE TABLE page_documents (       -- přílohy stránky v pořadí
    page_id, document_id, position, PRIMARY KEY (page_id, document_id)
);
CREATE TABLE placement_items (      -- kde se odkaz na stránku nebo PDF ukáže
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    placement TEXT NOT NULL CHECK (placement IN ('legal', 'help_violence', 'help_anger', 'education')),
    page_id INT REFERENCES pages (id), document_id INT REFERENCES documents (id),
    position INT NOT NULL CHECK (position >= 0),
    CHECK (num_nonnulls(page_id, document_id) = 1)
);
```

(Zkrácený zápis; migrace ho rozepíše včetně jedinečnosti pořadí a položky v umístění, odloženě jako u `support_year_projects`.)

- **Jeden dokument na více místech** řeší vazby: soubor se nahraje jednou a jeho náhrada se projeví všude.
- **Stav:** stránka i dokument mají vlastní koncept / publikováno. `/files/documents/<id>/<uuid>.pdf` se vydá, jen když je dokument publikovaný. Redaktorka tak u každého PDF vidí, zda je veřejné, a nemusí to odvozovat z jeho použití.
- **Vazba na koncept:** koncept se na webu z příloh i umístění vynechá a admin to u něj ukáže. Použitý dokument nebo stránku nejde smazat (`409` „Document is in use.“); stažení z webu vyjmenuje místa, odkud zmizí.
- **Publikace stránky** vyžaduje název, perex (meta popis) a text; dokumentu soubor. Limity: název 120, perex 300, HTML 100 000 znaků.
- **Slug** podle pravidel článků. Systémová stránka má slug pevný a nejde smazat. Migrace vloží obě systémové stránky jako prázdné koncepty.
- **Kontrola nadpisů:** `h3` bez předchozího `h2` admin označí jako varování.
- **PDF:** kontrola, streamování, brána a hlavičky z `internal/files` beze změny; přibude vzor klíče a vyhledání podle prefixu, protože `Lookup` dnes zná jen výroční zprávy. Neutrální jméno souboru ze slugu názvu.
- **Překlady:** `page_translations` (název, perex, text, slug) a `document_translations` (název) se přidají, až bude překlad potřeba; díky kap. 2.4 je to jen nová tabulka.

### 5.3 Adresy a umístění

- **Adresa `/informace/[page_slug]`** (schváleno **[U18]** a)). Jeden prefix pokryje dokumenty i stránky jako Dobrovolnictví a nemůže se srazit s cestami v kódu ani s `/en`. Adresa přímo v kořeni (`/stiznost`) je hezčí, ale vyžaduje seznam zakázaných slugů v API shodný s webem a každá neznámá adresa by znamenala dotaz do API. Nová dynamická cesta: větev `preview` potřebuje `entries`.
- **Jak pomáháme:** v každé záložce vlastní sekce „Dokumenty“ pod službami (umístění `help_violence` a `help_anger`, rozděleno po uživatelském testu, kap. 5.7).
- **Vzdělávání:** místo tří neodkazovaných názvů (umístění `education`), např. závazné podmínky jako stránka, přihláška jako PDF.
- **Patička:** dva pevné odkazy v kódu, „Zásady zpracování osobních údajů“ a „Dokumenty“ → `/informace` se seznamem z umístění `legal` (schváleno **[U19]** a)). Seznam přímo v patičce by znamenal dotaz do API na každé stránce a při jeho výpadku by zdržel i úvod s linkou pomoci (kap. 1.4).
- Odkaz na zásady se do patičky přidá, až bude stránka publikovaná. Její zveřejnění je podmínkou spuštění.

### 5.4 Endpointy, audit, admin

| Endpoint | Účel |
|---|---|
| `GET /v1/pages` | slug, název a datum změny publikovaných stránek, pro sitemapu (doplněno v úkolu 14) |
| `GET /v1/pages/{slug}` | veřejná stránka s publikovanými přílohami |
| `GET /v1/placements/{placement}` | `[{kind: 'page'\|'document', title, slug \| file_url, file_size_bytes, language}]` |
| `/v1/admin/pages…` | seznam, založení, detail, `PUT`, publish, unpublish, `DELETE`, `PUT …/{id}/documents` |
| `/v1/admin/documents…` | totéž, `PUT …/{id}/file`, `GET …/{id}/file`; detail nese `used_in` |
| `PUT …/{id}/placements` u stránky i dokumentu | všechna místa jednoho záznamu najednou, nový odkaz na konec (doplněno po uživatelském testu) |
| `GET`/`PUT /v1/admin/placements/{placement}` | celé složení i s pořadím |

Audit: `page_*` a `document_*` podle vzoru výročních zpráv, `page_documents_changed` a `placement_changed` s `{added, removed, reordered, ids}`.

Admin: jedna položka menu „Stránky a dokumenty“ se společným seznamem a jedním formulářem pro každý záznam, viz kap. 5.7. Původní návrh tří obrazovek (Stránky, Dokumenty, Umístění) byl po uživatelském testu nahrazen.

### 5.5 Které prázdné stránky budou tohoto typu

| Cesta | Návrh |
|---|---|
| `/zasady-zpracovani-osobnich-udaju` | **typ stránka**, systémová `privacy`, nově `/informace/zasady-zpracovani-osobnich-udaju` |
| `/jak-poznam-nasili` | **typ stránka**, systémová, na vlastní adrese (kap. 6) |
| `/dobrovolnictvi` | **typ stránka**, až bude obsah; do té doby cestu odstranit (nic na ni nevede) |
| `/pro-odborniky` | odstranit, téma pokrývá Vzdělávání; případně později typ stránka |
| `/kontakty` | kód + singleton (kap. 3) |
| `/napsat-online`, `/jak-skryt-navstevu` | **kód** (bezpečnost) |
| `/prohlaseni-o-pristupnosti` | kód: popisuje stav webu, který se mění s kódem; povinnost ověřit [K11] |
| `/podporte-nas` | zatím přesměrovat na `/kontakty#dary`; samostatná stránka s obsahem později |
| `/projekty`, `/vyrocni-zpravy` | přesměrovat na sekce Kdo jsme, odkaz „Projekty“ v patičce změnit |
| `/nasili-v-blizkem-vztahu`, `/sexualizovane-nasili`, `/pomoc-blizkym`, `/zvladani-vzteku` | kód. Do dodání obsahu je přesměrovat na `/jak-pomahame`, u vzteku na `?sluzba=vztek` (schváleno **[U20]** a)) |

Poslední řádek je důležitý: tyto stránky jsou v patičce ve skupině „Pomoc“ a na `/zvladani-vzteku` vede tlačítko „Chci to řešit“. Člověk v tísni tam dnes najde jen „Obsah této stránky teprve vznikne“.

### 5.6 Přenos obsahu a testy

Šest dokumentů (GDPR, Podmínky poskytování služeb, Standardy, Smlouva o poskytování služeb, Stížnosti, Provozní řád) založí `make seed-pages` jako koncepty se značkou a jen s osnovou nadpisů. **Právní text se nevymýšlí.** Osnova Stížností podle vzoru: kdo a jak může stížnost podat · jak ji řešíme · lhůta · na co se můžete spolehnout · když s vyřízením nesouhlasíte. Texty a PDF dodá organizace ([K10]).

Testy: jeden dokument na dvou stránkách a v umístění, náhrada souboru, koncept v příloze, `409` při použití, `/files` pro koncept `404`, systémová stránka bez smazání, dlouhý text a dlouhé slovo na 320 px, trojí Escape na stránce.

### 5.7 Rozhodnutí při implementaci (2026-12-28)

- **Srovnání HTML:** parser `golang.org/x/net/html` jako přímá závislost, nejvýš 5 průchodů, pak srozumitelná chyba u pole. Uložené texty se hromadně nemění, srovnají se při dalším uložení.
- **Patička:** „Dokumenty“ vedou na `/informace` vždy. Bez obsahu má stránka neutrální větu a `noindex` a není v sitemapě. Odkaz na zásady zapne konstanta v `site.ts`, až budou publikované.
- **Úklid prázdných stránek** podle kap. 5.5 je součástí úkolu 14.
- **Obsah PDF** se na značku nekontroluje, admin na to upozorní.
- **Publikuje a maže se ve formuláři,** ne v seznamu: jen formulář umí říct, co publikování nebo smazání brání.

**Změna po uživatelském testu (schváleno 2026-12-28).** Tři obrazovky a oddělené kroky (uložit, nahrát, publikovat, zařadit) byly pro redakci příliš složité. Nový postup v adminu:

- **Jeden formulář pro dokument:** PDF → název → zaškrtnout, kde se ukáže → „Zveřejnit“. **Jeden formulář pro stránku:** název, perex, text, přílohy (nové PDF, nebo z knihovny) a místa.
- **Dvě tlačítka:** „Zveřejnit“ a „Uložit jako koncept“, u zveřejněného „Uložit změny“ a „Stáhnout z webu“. Obě uloží celý formulář. Vyměněné PDF se na web dostane až s „Uložit změny“.
- **Přílohy se zveřejní se stránkou.** U už zveřejněné stránky jen nově přidané, ne dokument, který někdo záměrně stáhl.
- **Přílohy se stáhnou se stránkou.** Potvrzovací dialog nabízí předem zaškrtnuté „Stáhnout z webu i přílohy“. Týká se jen příloh, které nejsou použité jinde (v jiné stránce, i v konceptu, ani v umístění); ostatní dialog vyjmenuje i s místem použití a nechá na webu. Nejdřív se stáhne stránka, pak přílohy, a použití se těsně předtím ověří znovu. Když se příloha stáhnout nepodaří, admin ji jmenuje. Nové zveřejnění stránky přílohy zase zveřejní. **Smazání zveřejněné stránky** nabízí totéž se stejnými pravidly; přílohy zůstanou v administraci jako samostatné dokumenty.
- **Společný seznam** stránek a dokumentů; Umístění z menu zmizelo. Nový odkaz jde na konec seznamu na webu, pořadí se mění na malé obrazovce „Změnit pořadí“ šipkami (44 px, prstem i klávesnicí).
- **Zveřejnění bez zaškrtnutého místa** je dovolené, formulář na to upozorní.
- **Méně častá pole** (jazyk PDF, „Platí od“) jsou pod „Další možnosti“.
- **Jak pomáháme** má dva seznamy, jeden v každé záložce.
- **„Jak poznám násilí“** se v adminu neukazuje, dokud web její text nezobrazuje. Vrátil ji úkol 15.
- **Uložení je posloupnost požadavků,** publikuje se jako poslední. Když některý selže, nic rozepsaného se neztratí a nové uložení pokračuje bez duplicit.

---

## 6. Vysvětlení pojmů

**Forma: jedna stránka** `/jak-poznam-nasili` typu „stránka“ (schváleno **[U21]** a)).

| Možnost | Hodnocení |
|---|---|
| **stránka** (schváleno) | souvislý text s nadpisy, koncept, revize v adminu a publikace jsou hotové z kap. 5; žádný nový typ obsahu |
| kolekce pojmů | nová tabulka, obrazovka a pořadí pro asi deset položek, které se skoro nemění; svádí ke slovníku definic, kde docs/02 chce popis situací |
| kód | nejpevnější kontrola, ale každá připomínka organizace by šla přes programátora |

- **Adresa** zůstává; `/informace/jak-poznam-nasili` na ni přesměruje. Stránka má `CrisisBar`, nahoře obsah s odkazy na pojmy (kotvy doplňuje web, HTML kontrakt `id` nedovoluje) a na konci výzvu s telefonem z kódu. Kotva zůstává v historii prohlížeče, proto bude neutrální (`#cast-7`, ne `#sexualizovane-nasili`).
- **Úvod:** bez nového bloku. Odkaz „Jak poznám násilí?“ je už v heru a další blok by soupeřil se vstupními kartami. Žádné vyskakovací okno.
- Pracovní texty jsou v příloze A. Vloží je lokální seed jako koncept, zreviduje a schválí organizace ([K14]).

---

## 7. Služby na `/jak-pomahame`

> **Hotovo 2026-12-28 (úkol 16, větev `feat/editable-services`).** Vlastní Rychlý odchod a telefon záložky uvnitř dialogu zůstaly: z klávesnice se k pruhu `CrisisBar` s otevřeným dialogem nedá dostat. Jsou na konci dialogu, ne v hlavičce. Dokumenty zůstávají po záložkách, ne u jednotlivých služeb. Stav je v [04](04-stav-projektu.md).

### 7.1 Datový model

```sql
CREATE TABLE services (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    group_key TEXT NOT NULL CHECK (group_key IN ('violence', 'anger')),
    title TEXT NOT NULL, eyebrow TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL, tags TEXT[] NOT NULL DEFAULT '{}',
    detail_html TEXT NOT NULL DEFAULT '',
    position INT NOT NULL CHECK (position >= 0),
    published_at, created_at, updated_at, deleted_at
);
-- service_translations: title, eyebrow, description, tags, detail_html + společné sloupce
```

- Limity: název 80, horní štítek 30, popis 400, nejvýš 5 štítků po 40 znacích bez duplicit, detail 10 000 znaků HTML (profil „text se seznamy“). Název jedinečný ve skupině.
- Pořadí v rámci skupiny: `PUT /v1/admin/services/order` s `{group, ids}`. Přesun do jiné skupiny zařadí službu na její konec.
- `GET /v1/services` → publikované služby podle skupiny a pořadí, rovnou s detailem (je jich málo a nevzniká druhý požadavek).
- Bez slugu. Audit `service_*` a `services_reordered` jako kurzy, s `group` v metadatech.
- Počty v záložkách („4 služby“) se dopočítají z dat včetně českého tvaru; bez dat se vynechají. Texty záložek, hero, pruh i výzvy zůstávají v kódu.

### 7.2 Detail v dialogu

Vzor `CourseDetailModal` (Escape bez `stopPropagation`, trojí Escape, past na fokus, návrat fokusu) se třemi vědomými rozdíly:

1. **Bez vlastní adresy** (schváleno **[U22]** a)). Kurz při otevření mění adresu na `/vzdelavani/<slug>`. Záložky na Jak pomáháme naopak záměrně nezapisují nic, aby v historii nezůstalo, co si člověk četl. Detail služby se proto otevře přes `pushState` na **stejnou** adresu: Zpět na mobilu dialog zavře a název služby se do historie nedostane.
2. **Rychlý odchod a linka uvnitř dialogu.** Dialog překrývá hlavičku a telefon nemá klávesu Escape, takže na mobilu by nebylo jak rychle odejít. Hlavička dialogu ponese `QuickExitButton` a telefon skupiny (u vzteku `AGGRESSION_SUPPORT`).

   > **Poznámka pro úkol 16 (po úkolu L, 2026-12-27):** dialog služby začne pod pruhem `CrisisBar` stejně jako dialog kurzu (`--crisis-bar-height`), i na telefonu přes celou obrazovku. Rychlý odchod a linka pomoci jsou proto vidět a klepnutelné i s otevřeným dialogem a důvod výše už neplatí. Vlastní tlačítko odchodu uvnitř dialogu posoudit znovu: mluví pro něj hlavně klávesnice a čtečky, protože past na fokus k pruhu nepustí (na klávesnici zbývá trojí Escape). Telefon skupiny u vzteku má v dialogu smysl dál, v pruhu je jen linka pomoci.
3. **Bez JavaScriptu** je detail v kartě jako `<details>`; dialog je vylepšení. Na telefonu dialog přes celou obrazovku.

Karta bez detailu se neotevírá. Tlačítko má název „Více o službě: Právní poradenství“. Společnou část obou dialogů vytáhnout do jedné komponenty, aby se obsluha Escape neudržovala dvakrát.

### 7.3 Přenos obsahu a testy

Dnešních 6 textů z kódu vloží `make seed-services` jako koncepty se značkou; konečné texty dodá organizace ([K13]). **Štítek „Akreditace MSP ČR“ se nepřenáší**, je to právní údaj bez potvrzení (K7). Admin u horního štítku upozorní: „Akreditaci uvádějte jen ověřenou a v přesném znění.“ Texty v kódu se smažou až ve stejném úkolu.

Testy: 1, 4 a 7 služeb ve skupině, prázdná skupina, dlouhý název a štítky na 320 px, trojí Escape s otevřeným dialogem, Zpět zavře dialog, adresa se nezmění, Rychlý odchod z dialogu na 375 px, čtečka a vypnutý JavaScript.

---

## 8. Vzdělávání

### 8.1 Stránka (singleton)

Upřesněno a schváleno 2026-12-29 při úkolu 17.

`education_page` podle Kdo jsme: `photo_key`, `photo_alt` a `steps` JSONB (`{title, text}`, 0 až 8, název 60, text 400, bez duplicit), navíc `published_at`. Fotka používá profil `page_photo` beze změny, klíč `pages/education/<uuid>/…`; metadata (EXIF s polohou, XMP, IPTC) se odstraní překódováním, alternativní text je povinný. Admin upozorní: bez rozpoznatelných účastníků, nebo jen s jejich souhlasem. Bez fotky se na webu nezobrazí ani prázdný rámeček.

„Jak kurzy probíhají“: **stránka má koncept a „Zveřejnit“**, na rozdíl od Kdo jsme. Texty obsahují podmínky (90% účast, maturita, týdenní lhůty), které musí organizace potvrdit ([K16]). Migrace proto vloží prázdný řádek, dnešní čtyři texty vloží jen `make seed-education` se značkou `[PRACOVNÍ TEXT]`. Podtitul „Čtyři věci, na které…“ se změní na „Na co se nejčastěji ptáte.“

Dokumenty kurzů řeší umístění `education` (kap. 5.3). Ukážou se i bez zveřejněných kroků. Text o vzdělávání, „Kurz na míru“ a hero zůstávají v kódu.

### 8.2 Zpětné vazby

Upřesněno a schváleno 2026-12-29 při úkolu 17.

```sql
CREATE TABLE course_feedbacks (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    quote, signature, course TEXT NOT NULL,
    consent_given_on DATE, consent_form TEXT,  -- paper | email | online_form
    consent_confirmed_at TIMESTAMPTZ,
    position INT NOT NULL, published_at, created_at, updated_at
    -- bez deleted_at; zveřejněný řádek musí mít celý souhlas
);
```

- **Veřejně** `GET /v1/course-feedbacks` → `{id, quote, signature, course}`, nejvýš 6 prvních. Mimo `/v1/courses/{slug}`; slug `feedbacks` zůstává rezervovaný. Kurz je text, ne vazba (citace platí, i když kurz z nabídky zmizí).
- **Podpis bez jména:** jedno pole do 80 znaků s nápovědou „profese nebo obecné označení, bez jména“. Kdyby organizace v [K15] chtěla jména, změní se jen nápověda.
- **Souhlas:** doklad je u organizace. Systém ukládá jen datum, formu a potvrzení, že souhlas platí přesně pro toto znění; bez nich nejde publikovat, hlídá API i databáze. Interní značka dokladu z původního návrhu se neukládá. Změna citace, podpisu nebo kurzu u zveřejněného záznamu se bez nového potvrzení odmítne.
- **Neidentifikovatelnost:** profese i kurz dohromady mohou člověka prozradit, zvlášť z malé skupiny. Admin to připomene: obecná profese („sociální pracovnice“, ne „vedoucí terénního týmu“), bez pracoviště, města a data, bez příběhu klienta. Počet účastníků se neuvádí, dokud ho neurčí [K15]. `quote` nejvýš 400 znaků.
- **Odvolání souhlasu:** řádek se **skutečně smaže** (změna **[U28]**), jedinou akcí „Odvolat souhlas a smazat“. „Stáhnout z webu“ je jen dočasné skrytí. V zálohách text zůstane do jejich vypršení, viz [03](03-otevrene-otazky.md), otázka 2.
- Žádný veřejný formulář ani sběr přes web. Do odpovědi na [K15] se nic nezveřejní.
- Pořadí `PUT …/order`, audit `course_feedback_*` jen s názvy změněných polí, nikdy s texty ani údaji o souhlasu.

Přenos: `placeholder-feedbacks.ts` je vymyšlený, nepřenáší se nic a maže se i s fallbackem a stubem `courses.feedbacks()`. Seed zpětné vazby nezakládá.

---

## 9. Mediální výstupy

Upřesněno a schváleno 2026-12-29 při úkolu 18.

```sql
CREATE TABLE media_items (
    id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    author_id INT NOT NULL REFERENCES staff (id) ON DELETE RESTRICT,
    outlet TEXT NOT NULL, title TEXT NOT NULL, kind TEXT NOT NULL,
    published_on DATE NOT NULL, url TEXT NOT NULL,
    published_at, created_at, updated_at, deleted_at
);
```

- `GET /v1/media` → `{id, outlet, title, date, kind, url}`, řazení `published_on DESC, id DESC`, bez ručního pořadí. Web klíčuje podle `id`, ne podle titulku.
- Limity: médium 60, titulek 200, druh 30, adresa 2000. Všechna pole jsou povinná i v konceptu, datum je 2005 až dnešek. Název média je vlastní jméno a píše se tak, jak ho píše médium (MF DNES, DVTV, iROZHLAS): API velká písmena nekontroluje, web je nemění a v adminu je jen nápověda.
- **Adresa jen `https`** (dřív i `http`), s názvem domény, bez jména uživatele, portu a IP adresy. API ověří jen tvar a cizí stránku nikdy neotevře. Stejná adresa smí být v seznamu jednou.
- **Jen odkazy:** žádný přehrávač, `iframe`, obrázek, logo ani náhled, žádný text článku. Vlastní popis záznam nemá.
- **Titulek se přebírá doslova**, i se slovem „oběť“ (docs/02 mluví o našem hlasu, ne o citacích). Admin to vysvětlí v nápovědě.
- Odkaz se dnes otevírá v novém panelu. Změní se na stejný panel, ze stejného důvodu jako chat, a dostane `rel="noopener noreferrer"`.
- **Nad seznamem** stojí: „Odkazy vedou mimo tento web. Tlačítko Rychlý odchod tam nefunguje, zavřete celý panel.“ s odkazem na „Jak skrýt návštěvu“. U PDF je věta pod seznamem; seznam médií poroste a pod ním by si jí člověk všiml až po kliknutí.
- Web ukáže všechny zveřejněné záznamy. Sekce bez položek se nevykreslí. Angličtina není, Aktuality se nepřekládají. Audit `media_item_*`. `make seed-media` vkládá jen testovací koncepty se značkou. `placeholder-media.ts` se maže, první skutečné položky dodá organizace ([K17]).

---

## 10. Přehled migrací

| Migrace | Obsah | Úkol |
|---|---|---|
| `000010` | `about_page_translations` | 11 |
| `000011` | `contacts_page` + překlady | 12 |
| `000012` | `documents`, `pages`, `page_documents`, `placement_items`, dvě systémové stránky | 14 |
| `000013` | `services` + překlady | 16 |
| `000014` | `education_page`, `course_feedbacks` | 17 |
| `000015` | `media_items` | 18 |

Existující tabulky se nemění. Nová proměnná `PUBLIC_ENGLISH_ENABLED` (web). Nové konstanty webu: `CHAT_URL`, `DONATION_ACCOUNT`. Žádná nová závislost ([U14] a)).

---

## 11. Rozdělení implementace

Pravidla z 05, kap. 7: jeden úkol = jedna větev, pořadí API → web → admin, další úkol až po sloučení.

**Schválené pořadí:** 9 → L → 11 → 12 → 13 → 14 → 15 → 16 → 17 → 18 → 19.

| # | Úkol a větev | API | Web | Admin |
|---|---|---|---|---|
| 9 | **Podmínka spuštění** `fix/launch-placeholders` (zmenšený) | — | Aktuality bez ukázek (úvod, výpis, detail), smazat stub `sponsors`, **časový limit klienta API a souběžné načítání sekcí** s testy loaderů (kap. 1.4) | — |
| L | **Linka pomoci na mobilu** (existující úkol) | — | hlavička a hero | — |
| 11 | **Základ angličtiny** `feat/i18n-foundation` | `internal/translation`, `lang`, překlad Kdo jsme | slovníky, `hooks.server.ts`, mapa adres, sdílené rozvržení v obou jazycích, `/en/about-us` za vypínačem | záložky jazyků, stav překladu (pilot Kdo jsme) |
| 12 | **Kontakty a navigace** `feat/contacts-page` | singleton, profil „text se seznamy“ | `/kontakty`, pátá položka, `DONATION_ACCOUNT` | stránka Kontakty |
| 13 | **Bezpečné psaní online** `feat/safe-chat-entry` | — | `/napsat-online`, `/jak-skryt-navstevu`, `CHAT_URL` | — |
| 14 | **Stránky a dokumenty** `feat/pages-documents` | **část A: srovnání HTML při uložení** (viz níže); knihovna, stránky, umístění, seed | `/informace`, sekce Dokumenty, patička, úklid prázdných stránek | společný seznam, dva formuláře, pořadí (kap. 5.7) |
| 15 | **Jak poznám násilí** `feat/recognise-violence` | seed textů | stránka s obsahem a výzvou | znovu ukázat systémovou stránku (`is_hidden_page`) |
| 16 | **Služby** `feat/editable-services` | kolekce, seed | karty z API, dialog | seznam, formulář, pořadí |
| 17 | **Vzdělávání** `feat/education-page` | singleton, zpětné vazby | fotka, kroky, dokumenty, zpětné vazby z API | dvě obrazovky |
| 18 | **Mediální výstupy** `feat/media-items` | kolekce | seznam z API | seznam a formulář |
| 19 | **Angličtina: obsah** `feat/english-pages` (hotovo, zapnutí čeká na K18 a schválení textů) | — | zbylých pět stránek, přepínač, `hreflang`, sitemap | — |

**Proč v tomto pořadí** (schváleno **[U27]** a)):

- **Základ angličtiny před novými tabulkami.** Schéma na něm díky kap. 2.4 nezávisí, ale kontakty a služby pak vzniknou rovnou s překladem a texty nových stránek rovnou ve slovníku. Jinak by se úkoly 12, 13 a 16 otevíraly dvakrát.
- **12 až 14 před 16 až 18**, protože nahrazují prázdné stránky, na které web vede.
- **13 nezávisí na 12** a nečeká na Smartsupp; bez `CHAT_URL` funguje s e-mailem a telefonem.
- **19 až nakonec**, překládá hotové texty.

**Úkol 14, část A: srovnání HTML při uložení (před spuštěním).** API při uložení srovná HTML ve všech profilech: uzavře neuzavřené značky a opraví chybně vnořené. Prohlížeč si takové HTML jinak opraví sám, výsledek pak nesedí s tím, co čeká Svelte, a při hydrataci se překreslí celá stránka: na okamžik zmizí pruh s linkou pomoci a ztratí se fokus. Patří do sanitizéru (`internal/richtext`), protože kontrakt HTML je společný pro API a editor v adminu; součástí je i rozhodnutí, co s už uloženými texty.

**Úkol L, měření z úkolu 9** (svislá pozice linky pomoci, podrobně v [04-stav-projektu.md](04-stav-projektu.md)): na úvodu začíná na 320 × 568 px až na 948 px a na 375 × 667 px na 824 px, tedy pod okrajem. U článku s názvem na limitu 300 znaků je pod okrajem na mobilu i na 1280 × 800 px (916–960 px), řešení jen pro mobil proto nestačí.

**Úkol 9 se mění:** přibyl časový limit klienta API (kap. 1.4), ubyly zpětné vazby a média. Zpětné vazby a média odstranily z ukázek úkoly 17 a 18, seznam výjimek v `placeholder-imports.test.ts` je prázdný.

**Nejmenší rozsah pro spuštění:** 9, L, 12, 13 a 14 s publikovanými zásadami zpracování údajů, dále schválené služby (16, nebo potvrzení dnešních textů v kódu bez štítku akreditace). Ostatní se může bez náhrady skrýt a doplnit později.

---

## 12. Mimo rozsah

- Zůstávají v kódu a editovatelné nebudou, i když je SECTIONS.md řadí do fáze 2: meta popisy, banner podpory na úvodu, text o vzdělávání, „Kurz na míru“, výzva „Chci podpořit“, úvodní odstavec skupiny zvládání vzteku.
- Obsah čtyř stránek situací a Podpořte nás ([K19]).
- Aktuality anglicky; `article_translations` na to zůstává připravené.
- Vlastní kontaktní formulář (docs/02: nejdřív zjistit, proč byl na starém webu vypnutý).

---

## 13. Otázky a rozhodnutí

### 13.1 Rozhoduje uživatelka (rozhodnuto 2026-12-27)

**U13. Model překladů.**
- a) Čeština v hlavní tabulce, překlad v `<entita>_translations`.
- b) Oba jazyky v `_translations` jako u článků: jednotné, ale znamená přesun dat a přepis dotazů všech tabulek fáze 1.
- c) Sloupce `_en`: nejrychlejší, ale bez stavu překladu a každý další jazyk mění schéma.

Doporučuji **a)**.

**Rozhodnutí:** a).

**U14. Texty v kódu.** a) vlastní typované slovníky · b) Paraglide JS (nová závislost, bez cookie a s lokálními pluginy). Doporučuji **a)**.

**Rozhodnutí:** a). Žádná nová závislost.

**U15. Anglické adresy.** a) `/en/about-us` · b) `/en/kdo-jsme` · c) samostatná doména. Doporučuji **a)**.

**Rozhodnutí:** a).

**U16. Přepínač na stránce bez angličtiny.** a) vede na `/en` a říká to · b) skrýt · c) česká stránka s anglickou lištou. Doporučuji **a)**.

**Rozhodnutí:** a).

**U17. Projekty a výroční zprávy v angličtině.** a) zprávy ukázat s označením „in Czech“, projekty vynechat s odkazem · b) obojí česky s označením · c) překládat i projekty. Doporučuji **a)**.

**Rozhodnutí:** a).

**U18. Adresa stránek.** a) `/informace/<slug>` · b) kořen `/<slug>` · c) `/dokumenty/<slug>`. Doporučuji **a)**.

**Rozhodnutí:** a).

**U19. Právní stránky v patičce.** a) dva pevné odkazy (zásady, Dokumenty) · b) celý seznam z API na každé stránce. Doporučuji **a)**.

**Rozhodnutí:** a).

**U20. Prázdné stránky situací do dodání obsahu.** a) přesměrovat na Jak pomáháme (dočasně, `307`) · b) odstranit z patičky · c) nechat. Doporučuji **a)**.

**Rozhodnutí:** a), dočasné přesměrování `307`.

**U21. Pojmy.** a) jedna stránka v adminu, na úvodu jen dnešní odkaz · b) kolekce · c) kód · d) a) a krátký blok na úvodu. Doporučuji **a)**.

**Rozhodnutí:** a). Na úvodu jen dnešní odkaz.

**U22. Detail služby.** a) dialog bez vlastní adresy · b) vlastní adresa jako u kurzů (jde sdílet, ale zůstane v historii). Doporučuji **a)**.

**Rozhodnutí:** a).

**U23. Chat.** a) stejný panel · b) nový panel. Doporučuji **a)**.

**Rozhodnutí:** a).

**U24. Navigace.** a) řádkové menu na tmavé hlavičce až od 1280 px, na světlé od 1024 px · b) vyřadit „Potřebuji pomoc“ · c) Kontakty jen v patičce. Doporučuji **a)**.

**Rozhodnutí:** a).

**U25. Kontakty.** a) editovat hodiny, poznámku, cestu a terénní služby, mapa jako odkaz ven · b) totéž a statický obrázek mapy · c) vše v kódu. Doporučuji **a)**.

**Rozhodnutí:** a).

**U26. Značka pracovního textu blokuje publikaci.** a) ano · b) jen upozornění v adminu. Doporučuji **a)**.

**Rozhodnutí:** a).

**U27. Pořadí.** a) podle kap. 11, Linka pomoci na mobilu před úkolem 12 · b) angličtina celá až po spuštění, základ (11) přesunout za 18: rychlejší spuštění, ale úkoly 12, 13 a 16 se budou otevírat znovu. Doporučuji **a)**; pokud je termín spuštění blízko, **b)**.

**Rozhodnutí:** a). Pořadí 9 → L → 11 → 12 → 13 → 14 → 15 → 16 → 17 → 18 → 19 (kap. 11).

**U28. Smazání zpětné vazby.** a) vyprázdnit texty · b) běžný soft delete. Doporučuji **a)**.

**Rozhodnutí:** a), 2026-12-29 změněno na **c) skutečné smazání řádku** (úkol 17): po odvolání souhlasu nemá v databázi zůstat ani datum a forma souhlasu. Co se stalo, dokládá audit bez textů.

### 13.2 Rozhoduje organizace

Stejné otázky jsou v [03-otevrene-otazky.md](03-otevrene-otazky.md), „Otázky pro klientku“, 12 až 24.

| Značka | Otázka | Možnosti a doporučení | `03` |
|---|---|---|---|
| **K8** | Smí poradna vést chat přes Smartsupp, když jeho smlouva vylučuje zvláštní kategorie údajů? | a) posouzení pověřencem nebo právníkem a písemné vyjádření Smartsupp · b) jiný nástroj · c) bez chatu. Doporučujeme **a)** a do té doby c) | 12 |
| **K9** | Adresa Chat page, tarif, kdo a kdy odpovídá, nastavení podle kap. 4.4; schválení textů `/napsat-online` a `/jak-skryt-navstevu` | — | 13 |
| **K10** | Texty šesti dokumentů a PDF k tisku | text jako stránka, PDF jen k podpisu; doporučujeme | 14 |
| **K11** | Zásady zpracování údajů včetně chatu a logů; vztahuje se na organizaci povinnost prohlášení o přístupnosti? | ověřit s právníkem; prohlášení doporučujeme zveřejnit i dobrovolně | 15 |
| **K12** | Úřední hodiny, cesta a bezbariérovost, terénní služby, účet pro dary, fotka vchodu | u terénních služeb jen oblast a způsob domluvy, ne místa a časy | 16 |
| **K13** | Texty služeb a detailů, štítky, přesné znění akreditace | bez ověření akreditaci neuvádět | 17 |
| **K14** | Revize pojmů (příloha A) | a) schválit po úpravách · b) napsat vlastní. Doporučujeme **a)** | 18 |
| **K15** | Zpětné vazby: jak získáváte a dokládáte souhlas, od kolika účastníků kurzu je zveřejnit | písemný souhlas s konkrétním zněním; navrhujeme aspoň 10 účastníků | 19 |
| **K16** | Fotka z kurzu, podmínky v „Jak kurzy probíhají“, závazné podmínky, přihláška, storno | podmínky jako stránka, přihláška jako PDF | 20 |
| **K17** | Mediální výstupy: seznam s odkazy a kdo ho bude udržovat | bez správy sekci raději nezapínat | 21 |
| **K18** | Mluví někdo na lince a v poradně anglicky a kdy? Kdo zkontroluje překlad a právní pojmy? | na webu slíbit jen to, co platí; pokud ne, uvést „Call or write, we will arrange an interpreter“ jen když je to pravda | 22 |
| **K19** | Obsah čtyř stránek situací, Podpořte nás a Dobrovolnictví | do dodání přesměrování | 23 |
| **K20** | Má web uvádět tísňová čísla 158 a 112 (Jak poznám násilí, Kontakty, angličtina)? | doporučujeme ano | 24 |

---

## Příloha A: pracovní texty pojmů

> **Nahrazeno 2026-12-28 (úkol 15):** platný text k revizi je v `cmd/seed-pages/recognise-violence.html` a v adminu. Přibyly varovné signály, cyklus násilí a „Není to vaše vina“. Příloha zůstává jako původní podklad.

**Koncept k revizi organizací, veřejně až po schválení.** Každý oddíl je `h2`. V adminu začíná text značkou `[PRACOVNÍ TEXT]`.

**Název:** Jak poznám násilí
**Perex:** Násilí nemusí být vidět a často nezačíná fyzicky. Popisujeme tu, jak může vypadat. Nemusíte nic pojmenovávat ani dokazovat. Když v některém popisu poznáte svou situaci nebo situaci někoho blízkého, můžete se ozvat.

### Násilí v blízkém vztahu

Chování, kterým jeden člověk získává nad druhým moc a kontrolu. Může se dít mezi partnery i bývalými partnery, mezi lidmi, kteří spolu teprve začali chodit, mezi rodiči a dospělými dětmi nebo mezi sourozenci. Nezáleží na tom, jestli spolu bydlí ani jestli vztah ještě trvá.

Většinou nejde o jednu událost, ale i jedna je dost na to, abyste se ozvali. Různé podoby se často prolínají. Na úřadech a v zákonech se můžete setkat s pojmem domácí násilí.

### Hádka, nebo násilí?

Neshody jsou ve vztazích běžné. Rozdíl bývá v tom, jestli oba můžou říct svůj názor beze strachu z toho, co přijde. Pozornost si zaslouží, když:

- si předem rozmýšlíte každé slovo, abyste druhého nerozčílili,
- ustupujete, protože se bojíte reakce, ne protože souhlasíte,
- po omluvě a klidnějším období se všechno opakuje,
- slýcháte, že si za to můžete sami.

### Psychické násilí

Slova a chování, která člověka postupně připravují o jistotu a sebedůvěru. Může to být:

- ponižování, urážky a zesměšňování, doma i před ostatními,
- vyhrožování, třeba odebráním dětí, zveřejněním soukromých věcí nebo tím, že si druhý něco udělá,
- popírání toho, co se stalo, takže přestáváte věřit vlastní paměti,
- dlouhé mlčení jako trest.

### Kontrola a omezování kontaktů

Druhý chce vědět, kde jste, s kým a proč. Rozhoduje, s kým se můžete vídat, co si obléknete nebo jestli smíte pracovat. Návštěvy rodiny a přátel provázejí výčitky, až je začnete omezovat sami. Navenek to může vypadat jako starost nebo žárlivost.

### Ekonomické násilí

Peníze slouží jako nástroj moci. Může to být:

- zákaz pracovat nebo studovat,
- povinnost vysvětlovat každý výdaj,
- zabavování výplaty nebo dávek,
- dluhy a smlouvy, které vznikly na vaše jméno pod tlakem nebo bez vašeho vědomí,
- odpírání peněz na jídlo, léky nebo děti.

### Fyzické násilí

Strkání, bití, kopání, škrcení, pevné držení nebo házení věcí. Patří sem i bránění v odchodu, odpírání léků nebo spánku a ubližování zvířatům, na kterých vám záleží. Zranění nemusí být vidět, aby na něm záleželo.

Škrcení může mít vážné následky i po několika hodinách nebo dnech, i když není nic vidět. Je dobré nechat se po něm prohlédnout u lékaře.

### Sexualizované násilí

Jakékoli sexuální jednání proti vaší vůli. Říkáme „sexualizované“, protože nejde o sexualitu, ale o moc, která ji používá jako nástroj. Dít se může ve vztahu, v manželství i od cizího člověka. Může to být:

- nucení k sexu nebo praktikám, které nechcete,
- naléhání tak dlouho, až ustoupíte,
- doteky, o které nestojíte,
- odstranění ochrany bez vašeho vědomí,
- pořizování nebo sdílení intimních snímků bez vašeho svolení.

Nezáleží na tom, kdy se to stalo, jestli jste se bránili nebo jestli jste o tom někomu řekli.

### Souhlas

Souhlas je svobodné ano. Dá se kdykoli vzít zpátky a jedno ano neplatí napořád. Mlčení, strach, spánek nebo silná opilost souhlas nejsou. Mnoho lidí v ohrožení ztuhne a nedokáže nic říct ani udělat. Je to běžná reakce těla, ne svolení.

### Násilí přes telefon a internet

Druhý čte vaše zprávy, vyžaduje hesla, sleduje vaši polohu nebo vám píše tak často, že nemáte klid. Může vystupovat vaším jménem nebo hrozit zveřejněním fotek.

Pokud máte obavu, že někdo sleduje váš telefon nebo počítač, zkuste se nám ozvat z jiného zařízení. Více na stránce Jak skrýt návštěvu tohoto webu.

### Pronásledování

Někdo vás opakovaně kontaktuje, čeká na vás, sleduje vás nebo se vyptává vašich známých, i když jste dali najevo, že o to nestojíte. Často začíná nebo zesílí po rozchodu. Pomáhá zapisovat si, kdy a co se stalo, a zprávy nemazat. Záznamy si uložte tam, kam se druhý nedostane.

### Když jsou v rodině děti

Děti násilí vnímají, i když u něj přímo nejsou. Můžou být úzkostné, uzavřené nebo naopak výbušné, hůř spát nebo se zhoršit ve škole. Není to vaše selhání. Můžeme spolu probrat, co by jim pomohlo.

### Co násilí dělá s člověkem

Strach, stud, vina, únava, potíže se spánkem nebo pocit, že přeháníte. Můžete mít druhého rádi a zároveň se ho bát. Odejít nebo zůstat je vaše rozhodnutí a na žádné z nich není jeden správný čas.

### Poznáváte tu vlastní chování?

Když vám dochází, že svým blízkým ubližujete, můžete se ozvat také. Nabízíme programy pro zvládání vzteku, bez odsuzování.

*(Závěr z kódu, ne z adminu: výzva s linkou pomoci, linkou pro zvládání vzteku a odkazem „Napsat online“. Po schválení [K20] i „Když jde o život nebo zdraví, volejte 158 nebo 112.“)*

**K ověření při revizi:** tvrzení o následcích škrcení (zdravotní), formulace souhlasu proti dnešnímu znění trestního zákoníku (právní), rada zapisovat události (bezpečnost), věta o programech (rozsah služby).

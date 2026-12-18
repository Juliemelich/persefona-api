# Persefona — otevřené otázky

## Před produkčním nasazením

1. Produkční úložiště je zvolené: Railway Bucket. Klient už podporuje virtual-hosted adresování; před nasazením zbývá ověřit na skutečném bucketu podpis, přístup a čtení, zápis i mazání objektů.
2. Jakou retenci budou mít zálohy PostgreSQL a objektů a jak ověříme obnovu obou úložišť před spuštěním?
3. Podmínka spuštění webu: každá sekce s fallbackem na ukázková data (`PREDBEZNE`) musí mít před produkcí data z API, nebo být skrytá. Ukázková data (vymyšlené citace, mediální výstupy) se nesmí zobrazit veřejně. Seznam sekcí je v [SECTIONS.md](SECTIONS.md).

## Poznámka pro příští audit adminu (uzavřeno)

Plný `npm audit` našel 23 nálezů, `npm audit --omit=dev` žádný. Samotné `--omit=dev` ale zkoumá závislosti podle manifestu, ne výsledný JavaScript; i kód z balíčku v `devDependencies` může skončit v prohlížeči. Kritický nález `GHSA-ghv9-86vm-4v8m` se týkal `cross-spawn@7.0.6` a spouštění dávkových souborů na Windows. `npm explain cross-spawn` ho zařadil pod vývojový ESLint; finální image kopíruje pouze statický `build/`, ne `node_modules`. Hledání `cross-spawn` a `node:child_process` v sestaveném JavaScriptu nenašlo žádný výskyt.

## Budoucí rozšíření Aktualit

1. Má redaktorka mít možnost ručně upravit slug, nebo stačí současné automatické generování?
2. Kterou službu použijeme pro automatický překlad? Kdy překlad znovu vytvořit a jak přitom chránit ruční úpravy po změně českého originálu?
3. Jak budou vypadat jazykové adresy veřejného webu a co má vidět návštěvník, když anglická verze ještě není dostupná?
4. Jak rozšíříme publikační model, veřejné endpointy a kontrolu alternativního textu, aby se čeština a angličtina daly publikovat nezávisle?

## Odložené otázky k novým sekcím

1. Zpětné vazby ke kurzům: jak organizace získá a doloží souhlas se zveřejněním citace? Kombinace profese a názvu kurzu může člověka identifikovat i bez jména. Do vyřešení nezavádět formulář, sběr ani publikaci zpětných vazeb.
2. Výroční zprávy: zda a jak před zveřejněním kontrolovat PDF na škodlivý obsah. Automatická kontrola není součástí aktuálního rozsahu; zprávy nahrávají pracovnice organizace a jde o jejich vlastní dokumenty.

## Otázky pro klientku

Vyplývají z rozhodnutí k [SECTIONS.md](SECTIONS.md) (kap. 8.2).

1. Otevírací doba: jak často se mění (svátky, provoz)? Podle toho zůstane v kódu, nebo bude později editovatelná (Q1).
2. Víceleté projekty v „Podporují nás“: má se projekt zobrazit ve všech letech, kdy běží (Q5)?
3. Mediální výstupy: chce je organizace na webu? Do rozhodnutí je sekce skrytá (Q7).
4. Fotky poradny (Kdo jsme) a z kurzů (Vzdělávání): dodá je organizace, s jakými souhlasy a jak často se budou měnit (Q8)?
5. Názvy kurzů se slovem „oběť“: jsou vázané na akreditaci MPSV? Pokud ano, zůstanou (Q9).
6. Rok založení: docs/02 uvádí 2005, web `FOUNDED_YEAR` 2007. Který platí?
7. Registrující úřad sociální služby a akreditace pro text na `/kdo-jsme`.
8. Kontakt pro vzdělávání: e-mail (`EDUCATION_CONTACT.email`) a doba pro objednávky kurzů (`EDUCATION_CONTACT.hours`, dnes „každý pracovní den 9–17 h“ převzaté ze stávajícího textu) jsou neověřené.

## Budoucí správa redaktorských účtů

1. Jak oprávněná správkyně bezpečně založí a spravuje účty dalších redaktorek? Bootstrap je určený jen pro první účet v prázdné tabulce `staff` a administrace zatím správu uživatelů nemá.

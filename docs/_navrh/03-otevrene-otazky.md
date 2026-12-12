# Persefona — otevřené otázky

## Před produkčním nasazením

1. Produkční úložiště je zvolené: Railway Bucket. Klient už podporuje virtual-hosted adresování; před nasazením zbývá ověřit na skutečném bucketu podpis, přístup a čtení, zápis i mazání objektů.
2. Jakou retenci budou mít zálohy PostgreSQL a objektů a jak ověříme obnovu obou úložišť před spuštěním?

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

## Budoucí správa redaktorských účtů

1. Jak oprávněná správkyně bezpečně založí a spravuje účty dalších redaktorek? Bootstrap je určený jen pro první účet v prázdné tabulce `staff` a administrace zatím správu uživatelů nemá.

# Persefona — otevřené otázky

## Před produkčním nasazením

1. Produkční úložiště je zvolené: Railway Bucket. Klient už podporuje virtual-hosted adresování; před nasazením zbývá ověřit na skutečném bucketu podpis, přístup a čtení, zápis i mazání objektů.
2. Jakou retenci budou mít zálohy PostgreSQL a objektů a jak ověříme obnovu obou úložišť před spuštěním? Týká se i **odvolaných souhlasů** (úkol 17): smazaná zpětná vazba zmizí z webu i z databáze hned, ale ve starších zálohách zůstane, dokud nevyprší. Rozhodnout:
   - jak dlouho se zálohy drží (návrh: nejvýš 30 dní) a že se to organizaci řekne, aby to mohla uvést v textu souhlasu a v zásadách ochrany osobních údajů;
   - postup po obnově ze zálohy: před zpřístupněním webu znovu smazat zpětné vazby odvolané po datu zálohy. Audit (`course_feedback_deleted`, ID záznamu) je ve stejné databázi a obnovou se vrátí také, seznam odvolaných ID s datem proto musí být i mimo ni (návrh: vede ho organizace u dokladů o souhlasu, bez textu citace);
   - stejně tak fotku z kurzu odstraněnou po datu zálohy;
   - logy PostgreSQL: když databáze odmítne řádek kvůli omezení, zapíše do logu jeho hodnoty. API proto vše kontroluje předem, přesto nastavit krátkou retenci i pro logy.
3. Podmínka spuštění webu: každá sekce s fallbackem na ukázková data (`PREDBEZNE`) musí mít před produkcí data z API, nebo být skrytá. Ukázková data se nesmí zobrazit veřejně; po úkolech 17 a 18 už na webu žádná nejsou a jejich návrat hlídá test. Seznam sekcí je v [SECTIONS.md](SECTIONS.md). Totéž platí pro neschválené pracovní texty fáze 2 (pojmy, dokumenty, služby, angličtina), viz [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 1.2. Dále musí být na mobilu linka pomoci vidět bez posouvání na všech stránkách, jak vyžaduje `persefona-webapp/docs/02-obsah-a-jazyk.md`; řeší ji úkol „Linka pomoci na mobilu“ (viz [04-stav-projektu.md](04-stav-projektu.md)). Zaseknuté API nesmí zdržet úvod ani žádnou stránku s linkou pomoci: klient API na webu musí mít časový limit (3 s, `AbortSignal.timeout`), po vypršení se sekce chová jako při chybě API a sekce se načítají souběžně, aby se limity nesčítaly. Ověřují to testy loaderů; řeší úkol 9 ([06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 1.4).
4. Produkční adresa veřejného webu pro admin (`PUBLIC_WEB_BASE_URL`, odkaz „Zobrazit na webu“ u Kdo jsme): kterou doménu web použije? Bez proměnné se odkaz v adminu nezobrazí.
5. **Logy u veřejných souborů a ochrana návštěvníků** (souvisí s lidmi pod dohledem). **Část vyřešil úkol 21 (leden 2027):** log API ani adminu už neobsahuje IP, prohlížeč, odkazující stránku ani (v API) query; (a) je tím rozhodnuté. Zbývá (b) a (c): HTTP logy Railway ukládají IP adresu, prohlížeč a navštívenou adresu webu 7 dní (Hobby) nebo 30 dní (Pro) a v dokumentaci není způsob, jak je vypnout. Původní zjištění z prosince 2026: router používá `chi` `middleware.Logger` (chi v5.5.0) pro každý požadavek včetně veřejných `GET /images/*` a `GET /files/*`. Řádek logu obsahuje ID požadavku (název hostitele + pořadové číslo), metodu, celou URL (`schéma://Host` + cesta s query, tedy i klíč souboru nebo obrázku), protokol, „from“ adresu přímého protějšku spojení (`r.RemoteAddr`, IP a port), stavový kód, počet bajtů a dobu zpracování; User-Agent, Referer ani cookies nezapisuje. API tehdy nepoužívalo `RealIP` ani jiný middleware klientské IP, takže za proxy Railway je v tomto logu pravděpodobně adresa proxy, ne návštěvníka. IP návštěvníka ale nejspíš zaznamenávají HTTP logy edge proxy Railway (ověřit v nastavení projektu). Odděleně: login a refresh ukládají IP přímého protějšku do throttlu a k refresh tokenu (`created_by_ip`). Rozhodnout před spuštěním: (a) minimalizace u veřejných souborů a obrázků (nelogovat je, logovat bez IP, nebo se zkrácenou IP), (b) retence logů aplikace i HTTP logů na Railway a kdo k nim má přístup, (c) soulad s GDPR (právní základ, informace v zásadách ochrany osobních údajů). Podle toho případně upravit logování v API a zmínit to na stránce `/jak-skryt-navstevu`.
6. **Číslo účtu pro dary** (podmínka spuštění, dodá organizace, K12): konstanta `DONATION_ACCOUNT` v `site.ts` webu. Dokud je prázdná, sekce „Podpořte nás“ na Kontaktech není a odkazy „Darovat“ (úvod), „Chci podpořit“ (Kdo jsme) a „Podpořte nás“ (patička) končí nahoře na Kontaktech.

## Poznámka pro příští audit adminu (uzavřeno)

Plný `npm audit` našel 23 nálezů, `npm audit --omit=dev` žádný. Samotné `--omit=dev` ale zkoumá závislosti podle manifestu, ne výsledný JavaScript; i kód z balíčku v `devDependencies` může skončit v prohlížeči. Kritický nález `GHSA-ghv9-86vm-4v8m` se týkal `cross-spawn@7.0.6` a spouštění dávkových souborů na Windows. `npm explain cross-spawn` ho zařadil pod vývojový ESLint; finální image kopíruje pouze statický `build/`, ne `node_modules`. Hledání `cross-spawn` a `node:child_process` v sestaveném JavaScriptu nenašlo žádný výskyt.

## Budoucí rozšíření Aktualit

1. Má redaktorka mít možnost ručně upravit slug, nebo stačí současné automatické generování?
2. Kterou službu použijeme pro automatický překlad? Kdy překlad znovu vytvořit a jak přitom chránit ruční úpravy po změně českého originálu?
3. Jak budou vypadat jazykové adresy veřejného webu a co má vidět návštěvník, když anglická verze ještě není dostupná? (Rozhodnuto pro celý web 2026-12-27: `/en/…` a přepínač na anglický úvod, [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 2.2, U15 a U16. Aktuality zůstávají jen česky.)
4. Jak rozšíříme publikační model, veřejné endpointy a kontrolu alternativního textu, aby se čeština a angličtina daly publikovat nezávisle?

## Odložené otázky k novým sekcím

1. Zpětné vazby ke kurzům: jak organizace získá a doloží souhlas se zveřejněním citace? Kombinace profese a názvu kurzu může člověka identifikovat i bez jména. **Rozhodnuto 2026-12-29 (úkol 17):** správa v adminu se staví, ale **do odpovědi na otázku 19 se žádná zpětná vazba nezveřejní** (podmínka spuštění). Veřejný formulář ani sběr přes web nebude. Pravidla jsou v [06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 8.2.
2. Výroční zprávy: zda a jak před zveřejněním kontrolovat PDF na škodlivý obsah. Automatická kontrola není součástí aktuálního rozsahu; zprávy nahrávají pracovnice organizace a jde o jejich vlastní dokumenty.

## Otázky pro klientku

Vyplývají z rozhodnutí k [SECTIONS.md](SECTIONS.md) (kap. 8.2) z návrhu fáze 1 [05-navrh-faze-1.md](05-navrh-faze-1.md) (kap. 9.2, značky K1–K7) a z návrhu fáze 2 [06-navrh-faze-2.md](06-navrh-faze-2.md) (kap. 13.2, značky K8–K20).

1. Otevírací doba: jak často se mění (svátky, provoz)? Podle toho zůstane v kódu, nebo bude později editovatelná (Q1).
2. Víceleté projekty v „Podporují nás“: má se projekt zobrazit ve všech letech, kdy běží, nebo jen v roce zahájení (Q5, K1)? Model zvládne obojí.
3. Mediální výstupy: chce je organizace na webu? Správa v adminu je hotová (úkol 18), sekce se ukáže s prvním zveřejněným výstupem. Zbývá otázka 21.
4. Fotky poradny (Kdo jsme) a z kurzů (Vzdělávání): dodá je organizace, kdy, s jakými souhlasy a jak často se budou měnit (Q8, K3)? Fotka poradny aspoň 1320 × 880 px, na šířku, bez rozpoznatelných klientů a návštěvníků.
5. Kurzy (K6): anotace, program, „pro koho je“, „co si odnesete“, věta o lektorkách a obory (dnešní texty kromě názvů a rozsahu jsou ukázka). Názvy se slovem „oběť“: jsou vázané na akreditaci MPSV? Pokud ano, zůstanou (Q9). Platí akreditace MPSV pro všechny kurzy (popis sekce „Akreditované moduly MPSV“)?
6. Rok založení: docs/02 uvádí 2005, web `FOUNDED_YEAR` 2007. Který platí (K7)? Roky podpory proto API přijímá už od 2005, aby šly zadat i starší granty; po rozhodnutí se dolní hranice nemusí měnit.
7. Registrující úřad sociální služby a akreditace pro text na `/kdo-jsme` (K7).
8. Kontakt pro vzdělávání: e-mail (`EDUCATION_CONTACT.email`) a doba pro objednávky kurzů (`EDUCATION_CONTACT.hours`, dnes „každý pracovní den 9–17 h“ převzaté ze stávajícího textu) jsou neověřené. Telefon (`EDUCATION_CONTACT.phone`) je stejný jako druhé číslo linky pomoci (545 245 996), na `/kontakty` je proto uvedený dvakrát: je to tak správně, nebo má vzdělávání vlastní číslo?
9. Statistiky na Kdo jsme (K2): za který rok a jaká čísla (4, nejvýš 8)? Dnes jsou na webu čísla z výroční zprávy 2020.
10. Výroční zprávy (K4): od kterého roku je zveřejnit a dodat PDF. Jsou bez osobních údajů klientů a bez interních údajů ve vlastnostech souboru (autor, název)?
11. Projekty a poskytovatelé po letech (K5): názvy, popisy, období realizace, poskytovatelé a jejich loga v PNG s průhledným pozadím. Vyžaduje některý poskytovatel (zejména EU) povinnou větu nebo určitou podobu loga?
12. Chat a citlivé údaje (K8): zpracovatelská smlouva Smartsupp (čl. 2.2) uvádí, že služba není určená pro zvláštní kategorie osobních údajů. Smí ji poradna používat? Prosíme o posouzení pověřencem nebo právníkem **před spuštěním**; do té doby web chat nenabídne.
13. Chat, provoz (K9): adresa samostatné stránky chatu (Chat page), tarif, kdo a kdy odpovídá, nastavení podle 06, kap. 4.4. Dále:
    - **Texty `/napsat-online` a `/jak-skryt-navstevu` (česky i anglicky) musí organizace schválit před spuštěním webu**, hlavně poslední část „Když máte podezření, že zařízení někdo sleduje“; ta nevychází z nápovědy výrobců, ale z obecných doporučení.
    - Který e-mail uvést na `/napsat-online`? Předběžně `poradna@persefona.cz`, organizace má i `domacinasili@persefona.cz`.
    - V jaké době se na chatu odpovídá? Dokud to není potvrzené, web dobu neuvádí.
    - Podmínka zapnutí chatu vedle K8: se skutečnou adresou znovu ověřit kroky pro mazání dat webu v části o chatu na `/jak-skryt-navstevu` a doplnit je pro Edge a iPhone.
14. Dokumenty (K10): texty GDPR, Podmínek poskytování služeb, Standardů, Smlouvy, Stížností a Provozního řádu a PDF, která se tisknou nebo podepisují.
15. Právní stránky (K11): zásady zpracování osobních údajů včetně chatu a logů. Text prohlášení o přístupnosti je na webu (`/prohlaseni-o-pristupnosti`, úkol 20); **organizace potvrdí jeho znění a kontakt** (`poradna@persefona.cz`, +420 545 245 996). Vztahuje se na organizaci zákonná povinnost? Podle § 3 písm. e) zákona 99/2019 Sb. může dopadat i na spolek ve veřejném zájmu financovaný převážně z veřejných peněz; posoudí organizace s právníkem. Pokud ano, doplní se důvody nesouladu a možnost podnětu u DIA. Mají být zásady i anglicky (otázka 22)?
16. Kontakty (K12): úřední hodiny pro osobní návštěvu, jak se k nám dostat (i bezbariérově), terénní služby (jen oblast a způsob domluvy, ne místa a časy schůzek), číslo účtu pro dary, fotka vchodu.
17. Služby (K13): schválení textů šesti karet česky i anglicky, texty detailů a přesné znění akreditace (souvisí s otázkou 7). Texty jsou v adminu jako koncepty (Služby), zdroj je `cmd/seed-services/seed.go`; detaily jsou prázdné a štítek „Akreditace MSP ČR“ se nepřenesl. Dokud je organizace neschválí, web místo karet ukazuje větu s telefonem. K ověření:
    - **„bez čekacích listin“** (Sociální poradenství): platí to vždy?
    - **„anonymně“** a **„plná diskrétnost“**: mají výjimky, například oznamovací povinnost?
    - **„od 16 let“** (Terapeutické služby): je hranice správně a co mladší lidé?
    - **„dva terapeuti“** a **„pravidelná setkání“** (Skupinový program): odpovídá to dnešnímu provozu?
    - **Rozsah právní pomoci:** „pomůžeme sepsat návrhy“ a „doprovod“.
    - **„Pomůžeme“** je v rozporu s pravidlem v docs/02 webu neslibovat, co nejde splnit. Ponechat, nebo přeformulovat?
    - **Věty pro prázdnou záložku a výpadek** na `/jak-pomahame` jsou v kódu webu, prosíme schválit i je.
18. Pojmy (K14): schválení textu „Jak poznám násilí“. Text je v adminu jako koncept (Stránky a dokumenty → Jak poznám násilí), zdroj je `cmd/seed-pages/recognise-violence.html`. Dokud ho organizace neschválí, web ukazuje jen krátkou větu s linkou; i tu a závěrečnou výzvu prosíme schválit. K ověření:
    - **Škrcení** (zdravotní): následky i po hodinách nebo dnech a příznaky, kdy je potřeba lékařská pomoc hned. Opírá se o britský nemocniční zdroj, měl by potvrdit zdravotník.
    - **Souhlas** (právní): jde o vysvětlení, ne o výklad zákona. České právo stojí na poznatelném nesouhlasu a zneužití bezbrannosti (například spánek, opilost, ochromující stres); znění § 119a trestního zákoníku je ověřené jen z neoficiálního webu.
    - **Zapisování událostí a schovávání zpráv** (bezpečnost): vládní příručka radí důkazy uchovávat, na sledovaném zařízení to ale může být riziko. Text má proto podmínku „pokud je to pro vás bezpečné“.
    - **Digitální násilí, děti a část příkladů ekonomického násilí** vycházejí hlavně z přílohy A v 06, samostatný zdroj k nim není dohledaný.
    - **Rozsah služby:** platí, že si lidé s poradnou můžou promluvit i o dětech?
19. Zpětné vazby (K15): jak organizace získává a dokládá písemný souhlas s konkrétním zněním a od kolika účastníků kurzu je možné citaci zveřejnit (návrh: aspoň 10)? Stačí podpis profesí nebo obecným označením bez jména (tak je systém nastavený)? Kdo přijímá odvolání souhlasu a do kdy citaci smaže?
20. Vzdělávání (K16): fotka z kurzu, potvrzení podmínek v „Jak kurzy probíhají“, závazné podmínky účasti, přihláška a storno podmínky.
21. Mediální výstupy (K17): seznam s odkazy (jen adresy s `https`, u každého médium, titulek, datum a druh) a kdo ho bude udržovat, včetně kontroly, že starší odkazy ještě fungují: systém to sám neověřuje.
22. Angličtina (K18). **Bez odpovědi a bez schválení textů se angličtina na webu nezapne.** Stránky jsou hotové (úkol 19), vypínač zůstává vypnutý.
    - **Mluví někdo na lince a v poradně anglicky a kdy?** Web na několika místech vyzývá k volání, člověk bez češtiny to musí vědět předem. Věty pro všechny tři odpovědi jsou připravené v [06](06-navrh-faze-2.md), kap. 2.6. Odpovídáte na anglické e-maily?
    - **Schválení všech anglických textů** organizací, hlavně bezpečnostních (`/en/hide-your-visit`, `/en/write-to-us`), a kontrola člověkem s odbornou angličtinou. Kdo to udělá?
    - **Pro právničku:** je „an order that removes the violent person from the home (vykázání)“ přesné, když vykázání vydává policie, ne soud? Je „report to the police“ dost přesné pro trestní oznámení?
    - Platí „from the age of 16“ a „free of charge“ pro všechny služby? Je samotný hovor na linku za běžnou cenu? Pruh říká „free and anonymous“ (česky „zdarma a anonymně“), což jde číst i jako bezplatný hovor.
    - Zásady zpracování osobních údajů jsou jen česky (otázka 15). Mají být i anglicky, když budou lidé psát anglicky?
23. Obsah stránek situací (násilí v blízkém vztahu, sexualizované násilí, pomoc blízkým, zvládání vzteku), Podpořte nás a Dobrovolnictví (K19).
24. Má web uvádět tísňová čísla 158 a 112 (K20)?
25. **Hosting ostrého provozu (Railway, region EU Amsterdam):** na čím účtu web, administrace a databáze poběží? Testovací provoz (úkol 21) poběží na účtu naší firmy na adresách `*.up.railway.app`, bez domény organizace, a na rozhodnutí nečeká.

    | | Vlastní účet Persefony (Hobby) | Účet naší firmy (Pro) |
    |---|---|---|
    | Cena (odhad, USD měsíčně bez daně) | asi 9–19; tarif 5 je v tom, zahrnuje spotřebu za 5 | spotřeba asi 9–19, přefakturovaná, nebo jako dar |
    | Platba | kartou organizace | naše firma |
    | Vlastnictví dat a smlouva o zpracování údajů | organizace přímo s Railway | naše firma je další zpracovatel, je potřeba smlouva i mezi námi |
    | Přístup | účet má organizace, nás pozve do projektu | účet máme my, organizace je závislá na nás |
    | Záznamy o návštěvách (IP adresa, prohlížeč, navštívená adresa) | Railway je drží 7 dní | 30 dní |
    | Práce pro organizaci | založit účet, hlídat platbu a přístupy | téměř žádná |

    - **Doporučení:** test na našem účtu, ostrý provoz na vlastním účtu organizace. Data i smlouva zůstanou jí a záznamy o návštěvách se drží kratší dobu. Přihlášení k účtu má patřit organizaci (ne jednomu člověku), s dvoufázovým ověřením a aspoň dvěma lidmi, kteří se k němu dostanou.
    - **Web nepatří na server organizace, na kterém je databáze klientů.** Web je veřejný a je terčem útoků; při napadení by útočník byl na stejném počítači jako údaje klientů. Platí to i pro dočasné řešení.
    - Ostrý provoz se založí jako nový projekt s prázdnou databází, testovací data se nepřenášejí.
    - Ověřeno v dokumentaci Railway (leden 2027): do projektu jde pozvat další lidi e-mailem; na tarifu Hobby nejsou plánované zálohy databáze zapnuté samy, musí se nastavit (na Pro ano). Hotový projekt jde mezi účty převést. Zálohy úložiště souborů Railway nenabízí na žádném tarifu, kopii je potřeba zajistit zvlášť.
    - Pro ostrý provoz organizace přidá v DNS záznamy pro adresy webu, administrace a API. Do té doby se na jejich doméně nic nemění.
    - Rozhodne organizace: kdo účet založí, čí karta se použije a kdo bude mít přístup.

## Požadavky na budoucí obsah webu

Body 1 až 3 splnil úkol 13 (část o chatu se zobrazí až se zapnutým chatem). Platí i pro další úpravy stránky.

1. Stránka `/jak-skryt-navstevu` musí kromě historie prohlížeče zmínit i **mazání stažených souborů**. Chrome na Androidu PDF výročních zpráv vždy stáhne do složky Stažené, i když je API posílá k zobrazení v prohlížeči ([05-navrh-faze-1.md](05-navrh-faze-1.md), kap. 4.6). Text podle `persefona-webapp/docs/02-obsah-a-jazyk.md`, nejspíš s ověřením u klientky.
2. Stránka `/jak-skryt-navstevu` musí upozornit i na **otevřené PDF výroční zprávy**. Karta na „Kdo jsme“ otevírá PDF ve stejném panelu (bez `target="_blank"`) a prohlížeč ho zobrazí vlastním prohlížečem PDF, mimo stránku webu. Tam nefunguje tlačítko Rychlý odchod ani trojí Escape. PDF navíc zůstává v historii prohlížeče jako samostatná položka (adresa `/files/annual-reports/…`). Text podle `persefona-webapp/docs/02-obsah-a-jazyk.md`.
3. Stránka `/jak-skryt-navstevu` musí zmínit i **chat**: běží na cizí stránce, kde Rychlý odchod nefunguje, a konverzace může zůstat uložená v prohlížeči ([06-navrh-faze-2.md](06-navrh-faze-2.md), kap. 4.5).

## Budoucí správa redaktorských účtů

1. Jak oprávněná správkyně bezpečně založí a spravuje účty dalších redaktorek? Bootstrap je určený jen pro první účet v prázdné tabulce `staff` a administrace zatím správu uživatelů nemá.

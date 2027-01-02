# Persefona — postup pro Railway (zatím nic nenasazeno)

Aktualizováno 2. ledna 2027 (úkol 21). Kroky v Railway provádí uživatelka. Testovací provoz má vlastní postup hned níže, ostrý provoz navazuje za ním.

## Uspořádání (test i ostrý provoz stejně)

- **Admin a API jsou pro prohlížeč jeden web.** nginx v obrazu adminu přeposílá `/v1/*` na privátní adresu API (`API_UPSTREAM`), cestu ani cookies nemění. Cookies proto patří adrese adminu a přihlášení funguje na jakékoli doméně, i na `*.up.railway.app`. Ta je na seznamu veřejných přípon, takže přímé volání API z adminu na jiné adrese by cookie `SameSite=Lax` neposlalo.
- `PUBLIC_API_BASE_URL` **adminu** je jeho vlastní adresa, `PUBLIC_API_BASE_URL` **webu** je veřejná adresa API.
- Web volá API jen ze serveru. Obrázky a PDF načítá prohlížeč přímo z veřejné adresy API (`/images`, `/files`).
- `TRUST_PROXY=true` v API: omezení pokusů o přihlášení počítá adresu z `X-Real-IP`, kterou zapisuje proxy Railway a nginx adminu ji předá dál. `X-Forwarded-For` se nikdy nečte.
- Logy API a adminu neobsahují IP návštěvníka. HTTP logy Railway ji ale ukládají (spolu s prohlížečem a adresou stránky) 7 dní na Hobby a 30 dní na Pro.

## Testovací provoz krok za krokem

Začít až po sloučení větve `chore/railway-staging` do `main` ve všech třech repech. Tajné hodnoty vytváří `openssl rand -hex 32 | pbcopy`: nic nevypíše, hodnota se vloží rovnou do Railway a do správce hesel.

1. **Projekt.** Ve firemním workspace nový projekt `persefona-test`. Railway musí mít na GitHubu přístup ke třem repům. Všude region EU West (Amsterdam).
2. **PostgreSQL.** Create → Database → PostgreSQL, název `Postgres`. Veřejný přístup vypnutý. V Backups nechat jen Daily: měsíční zálohy se drží 89 dní, návrh pro odvolané souhlasy je nejvýš 30.
3. **Valkey.** Create → Docker Image `valkey/valkey:9.1.0-alpine3.23`, název `Valkey`, volume na `/data`, bez domény. Proměnná `VALKEY_PASSWORD` (vygenerovat). Start Command je v kroku 2 ostrého provozu níže.
4. **Bucket.** Create → Bucket, název `Bucket`, region Amsterdam (později nejde změnit).
5. **Tři služby z GitHubu**, větev `main`: `Api` (`persefona-api`), `Web` (`persefona-webapp`), `Admin` (`persefona-admin`). První sestavení bez proměnných může selhat, to nevadí. U každé Settings → Networking → Generate Domain s portem `3001` (Api), `3000` (Web) a `80` (Admin).
6. **Proměnné** podle tabulek. Odkazy `${{…}}` se opisují přesně, názvy služeb musí sedět.

   `Api`:

   | Proměnná | Hodnota |
   |---|---|
   | `ENV`, `PORT` | `production`, `3001` |
   | `STAGING`, `TRUST_PROXY` | `true`, `true` |
   | `DB_CONNECTION_STRING` | `${{Postgres.DATABASE_URL}}` |
   | `VALKEY_ADDRESS` | `${{Valkey.RAILWAY_PRIVATE_DOMAIN}}:6379` |
   | `VALKEY_USERNAME`, `VALKEY_PASSWORD` | `default`, `${{Valkey.VALKEY_PASSWORD}}` |
   | `JWT_SECRET`, `HMAC_SECRET_KEY` | dvě různé vygenerované hodnoty |
   | `S3_ENDPOINT`, `S3_BUCKET`, `S3_REGION` | `${{Bucket.ENDPOINT}}`, `${{Bucket.BUCKET}}`, `${{Bucket.REGION}}` |
   | `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` | `${{Bucket.ACCESS_KEY_ID}}`, `${{Bucket.SECRET_ACCESS_KEY}}` |
   | `S3_ADDRESSING_STYLE` | `virtual-hosted` |
   | `PUBLIC_IMAGES_BASE_URL` | `https://${{RAILWAY_PUBLIC_DOMAIN}}/images` |
   | `PUBLIC_FILES_BASE_URL` | `https://${{RAILWAY_PUBLIC_DOMAIN}}/files` |
   | `CORS_ALLOWED_ORIGINS` | `https://${{Admin.RAILWAY_PUBLIC_DOMAIN}}` |

   `Web`:

   | Proměnná | Hodnota |
   |---|---|
   | `PORT` | `3000` |
   | `PUBLIC_SITE_URL` | `https://${{RAILWAY_PUBLIC_DOMAIN}}` |
   | `PUBLIC_API_BASE_URL` | `https://${{Api.RAILWAY_PUBLIC_DOMAIN}}` |
   | `PUBLIC_QUICK_EXIT_URL` | `https://www.pocasi.cz` |
   | `PUBLIC_ENGLISH_ENABLED`, `PUBLIC_DEFAULT_THEME` | `true`, `light` |
   | `STAGING`, `STAGING_USER` | `true`, jméno pro přihlášení na web |
   | `STAGING_PASSWORD` | vygenerovat (stačí `openssl rand -hex 12 \| pbcopy`) |

   `Admin`:

   | Proměnná | Hodnota |
   |---|---|
   | `PORT` | `80` |
   | `API_UPSTREAM` | `http://${{Api.RAILWAY_PRIVATE_DOMAIN}}:3001` |
   | `PUBLIC_API_BASE_URL` | `https://${{RAILWAY_PUBLIC_DOMAIN}}` (adresa adminu, ne API) |
   | `PUBLIC_WEB_BASE_URL` | `https://${{Web.RAILWAY_PUBLIC_DOMAIN}}` |

   Obě `PUBLIC_*` adresy adminu se zapisují při sestavení: po jejich změně je nutné nové sestavení.
7. **Deploy nastavení.** `Api`: Pre-deploy Command `/bin/api migrate`, timeout `300`, Healthcheck Path `/ready`. `Web`: Healthcheck `/health`. `Admin`: Healthcheck `/login`.
8. **Nasadit** nejdřív `Api`, potom `Web` a `Admin`. V logu před nasazením API má být `migrations completed`, `https://<api>/ready` vrací `200`.
9. **První účet a koncepty.** `railway login`, `railway link`, potom `railway ssh --service Api` a uvnitř:

   ```sh
   /bin/api migrate status      # dirty=false
   /bin/api bootstrap-admin     # e-mail, jméno a dvakrát heslo, nevypisuje se
   for s in articles courses support annual-reports pages services education media; do /bin/seed-$s; done
   exit
   ```

   Seedy zakládají jen koncepty, web zůstane bez nich. Spouštějí se jednou: po úpravě konceptů další běh `seed-articles` a `seed-courses` odmítne a nic nezmění.
10. **Ověřit:**
    - web chce jméno a heslo; po zrušení je vidět linka pomoci, odkaz na skutečný web a Rychlý odchod; `robots.txt` má `Disallow: /`;
    - přihlášení do adminu v Chrome i v Safari, po 20 minutách stále funguje (obnova relace), odhlášení;
    - nahrání fotky a PDF, zveřejnění, zobrazení na webu, smazání. Tím se poprvé ověří skutečný bucket;
    - podvržená adresa neobejde omezení pokusů. Pro adresu adminu i API spustit s vymyšleným e-mailem (skutečný by se na 15 minut zablokoval):

      ```sh
      for i in 1 2 3 4 5 6; do curl -s -o /dev/null -w '%{http_code} ' -H 'X-Requested-With: x' -H "X-Real-IP: 192.0.2.$i" --data '{"email":"test-limitu@example.com","password":"spatne"}' https://ADRESA/v1/auth/staff/login; done
      ```

      Správně je pětkrát `401` a pak `429` (druhá adresa může vracet `429` hned). Když `429` nepřijde, nastavit `TRUST_PROXY=false` a vyřešit to před ostrým provozem.
11. **Spotřeba.** Nastavit jen e-mailové upozornění. Tvrdý limit by při překročení vypnul všechny projekty ve workspace.

## Ostrý provoz

Nový projekt s prázdnou databází, bez `STAGING`, `STAGING_USER` a `STAGING_PASSWORD` a bez seedů. Uspořádání i proměnné jsou stejné jako v testu, liší se adresy (`admin.persefona.cz`, `api.persefona.cz`, doména webu) a `PUBLIC_ENGLISH_ENABLED`. Adresy v proměnných se vypisují přímo, ne přes `RAILWAY_PUBLIC_DOMAIN`. Healthcheck API zvážit na `/health`: Railway kontroluje zdraví i po nasazení a s `/ready` by při výpadku Valkey nebo úložiště restartovala i jinak funkční veřejné API.

Podklady (prosinec 2026): lokální repozitáře, veřejné DNS a HTTPS odpovědi adminů a veřejná dokumentace. Bez přístupu do účtů Railway a GitHubu a bez čtení `.env`. Nastavení uvnitř projektů (připojený zdroj, build override, interní názvy, proměnné a region běhu) nebylo ověřeno.

Pre-deploy běží na privátní síti před startem služby, bez připojených svazků.[3] Proměnné a build args se nastavují pro konkrétní službu.[4][5]

## Co je převzaté ze vzorů a co ne

- Veřejně ověřeno 8. prosince 2026: `admin.resot.cz` vrací statickou aplikaci přes Cloudflare před Railway a jeho `/_app/env.js` ukazuje na `https://api.resot.cz`. `admin.m2safe.cz` má veřejný CNAME na `*.up.railway.app`, vrací aplikaci z Railway a `/_app/env.js` ukazuje na `https://api.m2safe.cz`. Cloudflare je u Resotu pozorovaná odlišnost, ne společná podmínka.
- Persefona používá samostatnou službu `Admin` z Dockerfile, SvelteKit statický build a nginx na portu 80, vlastní HTTPS `admin.persefona.cz` a veřejné `api.persefona.cz` na portu API 3001. Na rozdíl od vzorů volá admin API přes vlastní adresu (viz Uspořádání). DNS nastav podle M2safe jako přímý CNAME a ověřovací TXT vygenerované pro danou službu. Pokud firemní správce DNS trvá na Cloudflare proxy, potvrď s ním firemní nastavení a zkontroluj vydání TLS; nepřebírej hostname jiného projektu. Při buildu zkontroluj v logu detekci Dockerfile a po nasazení `/_app/env.js`.[5][6]

- Resot a M2safe: API v Dockeru, statický admin v nginxu (port 80, fallback na `index.html`), `PUBLIC_API_BASE_URL` vstupuje do buildu přes `ARG`/`ENV`. Lokální Compose v obou případech dokládá PostgreSQL, Valkey a Garage; Resot navíc Mailpit lokálně a README popisuje externí Railway cron pro webhooks. Persefona ani jedno z toho navíc nepotřebuje. Obě vzorová API načítají `DB_CONNECTION_STRING`, `VALKEY_*` a `S3_*` z prostředí.
- Resot (`resot-api/README.md`): na Railway `/bin/api migrate` jako Pre-deploy Command po buildu a před startem nové verze, používá `DB_CONNECTION_STRING`, SQL je součástí binárky. M2safe README popisuje `golang-migrate` a odkazuje na `make migrate`, ale aktuální Makefile tento target nemá, Dockerfile migrace nekopíruje a `cmd/api/main.go` je nespouští; konkrétní produkční postup z lokálních podkladů neplyne.
- Adminy Resot a M2safe neposílají sdílenou cookie: `src/lib/api/fetch.ts` čte access token z `localStorage`, posílá `Authorization: Bearer …`; refresh token posílá v JSON. `cmd/api/main.go` v obou API má explicitní seznam produkčních origins, povoluje `Authorization` a má `AllowCredentials: false`. Cookies případného veřejného webu jsou jiný tok; tento model adminu nekopírovat.

Cookie bez `Domain` zůstává u svého hostitele,[1] tedy u adresy adminu. CORS[2] admin nepotřebuje, protože volá vlastní adresu; seznam v API zůstává povinný a přesný.

## Pořadí nasazení a kritéria úspěchu

1. **Připrav vydatelný zdroj.** Odešli schválené commity. API musí obsahovat `f16b76a`, `708ea2c`, `4e73de2`, `9da1890` a `1e96596`, admin `c3de891`. Ve stávajícím firemním workspace založ projekt Persefony (ne nový placený workspace) a vyber jeho prostředí `production`; připoj repozitáře `persefona-api` a `persefona-admin` jako služby `Api` a `Admin`, větev `main`, Dockerfile v kořeni. Nasazení potvrď až po nastavení níže; web zatím nepřepínej. Nepoužívej produkčně `make migrate`, `make seed-admin` ani `make seed-articles`.[5][20] **Hotovo:** obě služby staví správnou větev a verzi, každá ze svého Dockerfile.
2. **Připrav soukromá data.** Přidej PostgreSQL jako `Postgres`, nech šablonu vygenerovat heslo, ověř trvalý svazek a privátní `DATABASE_URL`; veřejný TCP proxy nepoužívej.[9][10] Přidej `Valkey` z obrazu `valkey/valkey:9.1.0-alpine3.23`, připoj volume na `/data`, nevystavuj doménu ani TCP proxy. Nastav službě `Valkey` vlastní `VALKEY_PASSWORD` z `openssl rand -hex 32` a následující Custom Start Command (AOF je záznam změn na disku, ACL vyžaduje heslo):[22][23][26]

   ```sh
   /bin/sh -ec 'test -n "$VALKEY_PASSWORD"; umask 077; printf "user default on >%s ~* &* +@all\n" "$VALKEY_PASSWORD" > /tmp/persefona-valkey.acl; exec valkey-server --port 6379 --bind 0.0.0.0 :: --dir /data --appendonly yes --aclfile /tmp/persefona-valkey.acl'
   ```

   Založ privátní Railway Bucket podle části níže. Produkční nasazení počká na integrační ověření klienta proti skutečnému bucketu. Zálohuj PostgreSQL i objekty; záloha databáze nenahrazuje kopii objektů. Vestavěné denní zálohy Railway mají retenci 6 dní a obnovují se jen ve stejném projektu a prostředí. Pro zkoušku obnovy mimo produkci si připrav přenositelný databázový dump a samostatnou kopii objektů.[7] **Hotovo:** privátní adresy DB/Valkey jsou k dispozici a obnovená DB i objekty jsou čitelné.
3. **Vyplň `Api → Variables`.** Reference níže předpokládají názvy služeb z kroku 2 a stejné prostředí `production`.[4][9]

   | Proměnná | Hodnota |
   |---|---|
   | `ENV`, `PORT` | `production`, `3001` |
   | `DB_CONNECTION_STRING` | `${{Postgres.DATABASE_URL}}` — přímá privátní adresa, ne transakční pooler |
   | `VALKEY_ADDRESS` | `${{Valkey.RAILWAY_PRIVATE_DOMAIN}}:6379` |
   | `VALKEY_USERNAME`, `VALKEY_PASSWORD` | `default`, `${{Valkey.VALKEY_PASSWORD}}` |
   | `JWT_SECRET`, `HMAC_SECRET_KEY` | Pro každou zvlášť spusť `openssl rand -hex 32`, hodnoty musejí být různé |
   | `S3_ENDPOINT` | HTTPS endpoint z Credentials Railway Bucketu, bez cesty; skutečný tvar ověř v integračním testu níže |
   | `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`, `S3_BUCKET` | Nový klíč a skutečné jméno vybraného produkčního bucketu |
   | `S3_ADDRESSING_STYLE`, `S3_REGION` | `virtual-hosted`, přesná hodnota `REGION` z Credentials Railway Bucketu |
   | `PUBLIC_IMAGES_BASE_URL` | `https://api.persefona.cz/images` |
   | `PUBLIC_FILES_BASE_URL` | `https://api.persefona.cz/files` (PDF výročních zpráv, vydává je route `GET /files/*` tohoto API) |
   | `UPLOAD_TEMP_DIR` | Nepovinné, absolutní cesta. Prázdné = systémový dočasný adresář (`os.TempDir()`, v kontejneru `/tmp`). Nahrání PDF se ukládá do dočasného souboru; při dvou souběžných nahráních tam leží nejvýš 2 × 30 MiB. Před prvním nahráním výroční zprávy ověř přes `railway ssh`, že adresář je zapisovatelný a má aspoň 60 MiB volného místa (`df -h /tmp`); soubory se po každém požadavku mažou. |
   | `CORS_ALLOWED_ORIGINS` | `https://admin.persefona.cz` |
   | `TRUST_PROXY` | `true`, po ověření podle kroku 10 testovacího provozu |

   **Hotovo:** `DB_CONNECTION_STRING` je přímá privátní DSN, Valkey endpoint je privátní (současný klient nepoužívá Valkey TLS), v CORS nejsou vývojové adresy ani `*` a žádná tajná hodnota není v klientu, v Docker build args ani v Gitu.
4. **Nasaď API.** V `Api → Settings → Deploy` nastav **Pre-deploy Command** `/bin/api migrate`, **Pre-deploy Timeout** `300` s a **Healthcheck Path** `/ready`. Start ponech z Dockerfile (`/bin/api`). Nastav vlastní doménu `api.persefona.cz`, cílový port `3001` a CNAME i ověřovací TXT podle dashboardu. Potvrď nasazení.[3][6][11]

   - Migrace potřebují jen `DB_CONNECTION_STRING`, neběží při běžném startu. V pre-deploy logu očekávej `applied migration` pro každou dosud neprovedenou migraci z `migrations/` a `migrations completed`; při opakování `no migrations to apply`. Nenulový exit zastaví rollout. Při `dirty` použij postup níže.
   - Po nasazení spusť `curl -sS -o /dev/null -w '%{http_code}\n' https://api.persefona.cz/ready` (čekej `200`), `curl -fsS https://api.persefona.cz/health` (`OK`) a `curl -fsS https://api.persefona.cz/v1/articles` (JSON, na prázdné DB `{"data":[]}`). `/ready` kontroluje PostgreSQL, Valkey a S3 bucket v paralelním dvousekundovém rozpočtu, ale ne verzi schématu ani zápis objektu. Při `503` hledej `readiness check failed` a pole `check` a `reason` v serverovém logu. Docker `HEALTHCHECK` ponech na `/health`. Railway kontroluje zvolenou cestu i po nasazení a neodpovídající službu restartuje.[11]
   - Nainstaluj Railway CLI (`brew install railway`, pokud chybí), spusť `railway login` a `railway link`, vyber správný projekt a `production`. Potom spusť `railway ssh --environment production --service Api` a podle výzvy zaregistruj SSH klíč. V otevřeném shellu kontejneru spusť `/bin/api migrate status`, pak `exit`. Nepoužívej lokální `railway run`: databáze je soukromá.[18][21]

   **Hotovo:** služba je aktivní, HTTPS funguje, `/ready` vrací prázdné `200` a příkaz status vypíše číslo poslední migrace z `migrations/` nasazené verze a `dirty=false` s exitem `0`. `version=none dirty=false` není připravená DB; `dirty=true` končí kódem `1`.

   **Návrat na starší verzi API:** migrace `000005` jen přidává sloupec `staff.session_version`, takže předchozí binárka během pre-deploy funguje. Binárka starší než tato verze ale verze relací ignoruje: po změně hesla by návrat znovu zplatnil ukončené relace (access token do expirace, refresh token až 7 dní). Po první změně hesla v produkci proto na starší verzi nevracej. Pokud je návrat nevyhnutelný, změň zároveň `JWT_SECRET` i `HMAC_SECRET_KEY`, čímž odhlásíš všechny.
5. **Založ první účet.** Po čistém statusu otevři znovu `railway ssh --environment production --service Api` a uvnitř spusť `/bin/api bootstrap-admin`. Zadej e-mail, jméno a heslo dvakrát bez zobrazení. Heslo vygeneruj ve správci, např. 24 náhodných ASCII znaků (minimum 12 Unicode znaků, maximum 72 bajtů). Není to start command ani pre-deploy.[18]

   Bez terminálu použij `railway ssh` s přesměrovaným stdin: CLI v tomto režimu nepřiděluje pseudo-terminál. Ukázkové jméno a e-mail nahraď skutečnými hodnotami. Heslo předej jedním řádkem z chráněného souboru podle příkladu nebo přímo ze stdout správce hesel. **Nepoužívej `echo`, here-string, heslo v argumentu ani proměnné služby.**[18]

   ```sh
   (
     umask 077
     secret_file=$(mktemp) || exit 1
     trap 'rm -f -- "$secret_file"' EXIT
     printf 'Ulož jeden řádek hesla do %s a pak stiskni Enter.\n' "$secret_file"
     read -r unused || exit 1
     test -s "$secret_file" || exit 1
     railway ssh --environment production --service Api -- /bin/api bootstrap-admin --email admin@example.com --full-name 'Example Admin' < "$secret_file"
   )
   ```

   **Hotovo:** `Created initial staff account …` potvrdí e-mail a ID. Opakování účet nepřidá ani nepřepíše. Přihlášení ověř v kroku 7.
6. **Nasaď admin.** V `Admin → Variables` nastav `PORT=80`, `API_UPSTREAM=http://${{Api.RAILWAY_PRIVATE_DOMAIN}}:3001`, `PUBLIC_API_BASE_URL=https://admin.persefona.cz` (vlastní adresa adminu) a `PUBLIC_WEB_BASE_URL`, vše bez koncového lomítka. `PUBLIC_*` čte Dockerfile jako build argumenty, po jejich změně musí proběhnout nový build. Bez `API_UPSTREAM` se kontejner nespustí. Start ponech z image. Přidej doménu `admin.persefona.cz` s cílovým portem `80` a zadej CNAME i TXT od Railway. Potvrď deployment.[4][5][6]

   ```sh
   curl -fsS -D - -o /dev/null https://admin.persefona.cz/articles/15
   curl -fsS https://admin.persefona.cz/_app/env.js
   curl -sS -o /dev/null -w '%{http_code}\n' https://admin.persefona.cz/missing.js
   curl -fsS https://admin.persefona.cz/v1/articles
   ```

   **Hotovo:** první příkaz vrátí `200` a `Cache-Control: no-cache`, druhý obsahuje adresu adminu jako `PUBLIC_API_BASE_URL`, třetí vrátí `404`, čtvrtý JSON z API. Přímé otevření vnořené cesty v prohlížeči funguje (bez přihlášení vede na `/login`).
7. **Ověř session.** V DevTools ověř, že požadavky adminu jdou na `https://admin.persefona.cz/v1/…`. Z nepovoleného originu nesmí API poslat povolující CORS hlavičku; mutace bez `X-Requested-With` má vrátit `403`. Login musí vydat dvě cookies pro adresu adminu: `__Host-persefona_access` (`Path=/`) a `__Secure-persefona_refresh` (`Path=/v1/auth`); obě `Secure`, `HttpOnly`, `SameSite=Lax`, bez `Domain`. `Domain=.persefona.cz` nepřidávej, rozbil by prefix `__Host-`; neměň ani na `SameSite=None`. **Hotovo:** `userinfo` vrátí 200, po expiraci access cookie proběhne jeden úspěšný refresh + retry, logout cookies odstraní a další `userinfo` je 401. Hodnoty cookies neukládej ani nesdílej.
8. **Ověř obsah a teprve potom přepni web.** Nahraj orientovaný JPEG z telefonu k dočasnému článku, publikuj ho s unikátním slugem a otevři seznam i detail bez přihlášení. Ověř obě URL obrázku (síťové odpovědi `200`, `Content-Type: image/jpeg`). V adminu fotku odeber; obnov seznam a detail bez cache a ověř, že už ji neobsahují. U vlastních testovacích URL z kroku výše ověř přes `curl` bez podmíněných hlaviček, že obě vrátí `404`; dříve stažená kopie může zůstat v cache prohlížeče. Pokud staré objekty stále odpovídají, zkontroluj log a nemaž produkční objekty naslepo. Potom stáhni testovací článek a ověř, že zmizel ze seznamu a detail vrací `404`. Zelené `/ready` není důkaz uploadu ani smazání. Připrav schválený produkční obsah před přepnutím veřejného webu. Veřejný web má již `adapter-node` a vlastní Dockerfile (`node build`, port 3000); na stávajícím hostingu změň jeho runtime `PUBLIC_API_BASE_URL` na `https://api.persefona.cz`, případně jej z existujícího Dockerfile hostuj jako samostatnou službu. Změnu domény webu nedělej automaticky. **Hotovo:** nový slug se objeví na veřejném webu skutečně z API, není vidět po stažení a obrázky jdou načíst bez session. Výchozí ukázkové články nejsou důkaz: detail má fallback i pro API 404, shoduje-li se slug s ukázkou. Měj zaznamenanou předchozí konfiguraci webu pro návrat při selhání.

## Jak získat tajné hodnoty

V `Api → Variables` použij `DB_CONNECTION_STRING=${{Postgres.DATABASE_URL}}`, `VALKEY_ADDRESS=${{Valkey.RAILWAY_PRIVATE_DOMAIN}}:6379`, `VALKEY_USERNAME=default` a `VALKEY_PASSWORD=${{Valkey.VALKEY_PASSWORD}}`. Reference musí ukazovat na služby ve stejném prostředí.[4][9][10]

- `JWT_SECRET`, `HMAC_SECRET_KEY`: pro každý zvlášť spusť `openssl rand -hex 32`, výstupy musí být různé; bezpečně ulož přímo do příslušných proměnných API. Změna klíčů ovlivní existující session.
- DB: nech vytvořit unikátní heslo službou PostgreSQL nebo pro vlastního DB uživatele vygeneruj `openssl rand -hex 32`. `DB_CONNECTION_STRING` odkazuje na privátní DSN produkční služby (žádný veřejný proxy URL, žádná lokální kopie). V aktuálním nastavení pre-deploy i běžný start čtou stejnou proměnnou; účet musí mít práva pro migrace i běh API. Oddělení účtů by vyžadovalo změnu konfigurace nasazení nebo kódu a není součástí tohoto postupu.
- `VALKEY_PASSWORD`: vlastní výstup `openssl rand -hex 32` nastav na serveru i jako runtime referenci pro API, nebo použij nově vygenerované heslo služby. `VALKEY_USERNAME` je netajné jméno ACL účtu, ne heslo.
- `S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY`: použij údaje vydané poskytovatelem v Credentials jediného produkčního bucketu. Neukládej klíče do repozitáře ani do administračního buildu.[8]
- Heslo prvního správce: unikátní náhodné heslo v password manageru, například 24 znaků ASCII (bcrypt v tomto API přijímá nejvýš 72 bajtů); zadat skrytým vstupem schváleného bootstrapu. Žádný lokální `.env`, argument příkazu ani záznam v logu.

## Když migrace skončí ve stavu dirty

1. Zastav rollout a další pokusy, pořiď zálohu a zjisti dotčenou verzi v logu nebo přes `/bin/api migrate status` (ze shellu služby, pokud běží; jinak z oprávněného prostředí s přístupem k DB).
2. Srovnej přesné SQL dotčené verze se skutečným schématem a daty. Na izolované kopii ověř obnovu nebo opravu do skutečně známé čisté verze. Nehádej, zda se změny rollbackovaly.
3. Pouze pokud po ověřené obnově nebo opravě nesedí samotná metadata, použije oprávněný operátor CLI `migrate` s `force <ověřená-verze>` proti správné databázi, schématu a tabulce historie. **`force` mění jen evidenci verze a příznak `dirty`; nespouští SQL a neopravuje schéma.** Pokud stav neumíš doložit, nepokračuj.
4. Zkontroluj status, zopakuj pre-deploy a ověř schéma i API.

## Produkční obrázky: Railway Bucket

Zvolený je Railway Bucket; vlastní Garage ani R2 se pro produkci neplánují. Lokální Garage zůstává pro vývoj a testy. V projektu vyber Create → Bucket, zvol region a v Credentials zkontroluj URL style. Pro nový virtual-hosted bucket je `ENDPOINT` základní doména (např. `https://t3.storageapi.dev`), `BUCKET` skutečné jméno včetně přiděleného suffixu. Do API patří `ENDPOINT`, `BUCKET`, `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY` pod odpovídajícími názvy `S3_*` z kroku 3. `REGION` předej jako `S3_REGION` a nastav `S3_ADDRESSING_STYLE=virtual-hosted`. Bucket zůstane neveřejný; obrázky vydává API.[8]

API podporuje volitelný virtual-hosted režim a explicitní region pro podpis; bez těchto voleb používá stejné path-style adresování jako dřív. Automatický test ověřuje výslednou adresu a region podpisu bez sítě. Závislosti, obrazové endpointy, databáze ani admin se nemění. Na izolované lokální Garage prošel pokus se stávajícím SDK: HEAD bucketu a zápis, čtení i smazání objektu, vše přes `persefona.s3.garage.localhost`. Skutečný Railway Bucket musí ještě potvrdit HTTPS, region/podpis, přístup a celý krok 8. Před produkcí ověř na testovacím bucketu; samotné `/ready` neověří zápis a smazání.

## Přírůstek nákladů na stávajícím firemním účtu

Model pro nízkou návštěvnost a pár změn obsahu ročně. Jedna trvale běžící instance na službu, jen produkce, USD za měsíc bez daně. RAM a CPU jsou odhadované měsíční průměry, nikoli rezervované limity nebo naměřená spotřeba. Sazby: $10/GB RAM, $20/vCPU, $0.15/GB svazku či přírůstkových záloh, $0.05/GB veřejného odchozího provozu a $0.015/GB-měsíc bucketu.[7][12][13]

| Položka | Klidný měsíc | Rezerva |
|---|---:|---:|
| Go API | $2.20 (0.20 GB RAM, 0.01 vCPU) | $4.10 (0.35 GB, 0.03 vCPU) |
| Statický admin | $0.34 (0.03 GB, 0.002 vCPU) | $0.80 (0.07 GB, 0.005 vCPU) |
| PostgreSQL | $3.35 (0.30 GB, 0.01 vCPU, 1 GB svazek) | $6.40 (0.55 GB, 0.03 vCPU, 2 GB svazek) |
| Valkey | $0.74 (0.06 GB, 0.003 vCPU, 0.5 GB svazek) | $1.55 (0.12 GB, 0.01 vCPU, 1 GB svazek) |
| Odchozí provoz služeb včetně obrázků a uploadů | $0.15 (3 GB) | $0.60 (12 GB) |
| Bucket včetně kopie objektů | $0.03 (2 GB) | $0.06 (4 GB) |
| Přírůstkové zálohy svazků | $0.30 (2 GB) | $0.60 (4 GB) |
| Přírůstek spotřeby bez veřejného webu | **$7.11** | **$14.11** |
| Veřejný SSR web navíc | $2.10 (0.18 GB, 0.01 vCPU, 2 GB egress) | $4.70 (0.35 GB, 0.04 vCPU, 8 GB egress) |
| Přírůstek spotřeby včetně veřejného webu | **$9.21** | **$18.81** |

**Rozpočet pro organizaci: $20 měsíčně navíc za celý projekt, pokud na Railway poběží i veřejný web; $15 bez veřejného webu.** Nepřičítat další tarif. Pokud ostatní projekty už vyčerpají zahrnutou spotřebu, model se celý přičte k faktuře; jinak je přírůstek o nevyčerpanou část nižší, nejméně nula. Skutečná faktura workspace nebyla ověřena. Odhad nezahrnuje doménu, práci, druhé prostředí ani případný dražší režim zálohování. Četnost editací není návštěvnost; po prvním měsíci porovnej skutečné RAM, CPU, svazky a přenos s odhadem.[13]

Veřejný web na `main` není statický: `adapter-node`, lokálně sestavený `build/index.js`, v Dockerfile `node build`. Statická větev `preview` není produkční. Obrázky se účtují u API, ne podruhé u SSR webu.

## Proč ponechat Valkey

Valkey není cache článků. API ho vyžaduje při startu i v `/ready`. Používá ho k omezení pokusů o přihlášení a ke správě obnovovacích tokenů včetně rotace, detekce opětovného použití a revokace při odhlášení. Bez služby současné API nenasadíš. Při výpadku za běhu vrací `/ready` `503`, nové přihlášení ani obnova relace nefungují a odhlášení s tokenem sice smaže cookies v prohlížeči, ale nemůže potvrdit serverovou revokaci. Už vydaný access token může do expirace fungovat, pokud je PostgreSQL dostupný. Články, účty a audit zůstávají v PostgreSQL, obrázky v bucketu; veřejné čtení při samotném výpadku Valkey běžící API dál umí. Ztráta dat Valkey znamená nové přihlášení a vynulování počitadel. Vynechat Valkey by znamenalo navrhnout a otestovat náhradu těchto bezpečnostních funkcí, například v PostgreSQL. Za modelových $0.74–$1.55 měsíčně ji necháváme.

## Sources

[1] https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/Cookies — MDN — Using HTTP cookies
[2] https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS — MDN — CORS
[3] https://docs.railway.com/deployments/pre-deploy-command — Railway — Add a Pre-Deploy Command
[4] https://docs.railway.com/variables — Railway — Using Variables
[5] https://docs.railway.com/builds/dockerfiles
[6] https://docs.railway.com/networking/public-networking
[7] https://docs.railway.com/volumes/backups
[8] https://docs.railway.com/storage-buckets
[9] https://docs.railway.com/networking/private-networking/how-it-works
[10] https://docs.railway.com/databases/postgresql
[11] https://docs.railway.com/deployments/healthchecks
[12] https://docs.railway.com/storage-buckets/billing
[13] https://docs.railway.com/pricing/plans
[18] https://docs.railway.com/cli/ssh
[20] https://docs.railway.com/quick-start
[21] https://docs.railway.com/cli
[22] https://valkey.io/topics/persistence
[23] https://docs.railway.com/volumes
[26] https://docs.railway.com/deployments/start-command

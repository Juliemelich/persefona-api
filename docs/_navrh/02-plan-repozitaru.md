# Plán repozitářů Persefony

> Historický návrh. Aktuální stav: 04-stav-projektu.md, postup: 00-pracovni-postup.md.

Stav: upravený návrh podle rozhodnutí uživatelky; repozitáře zatím nevytvářím. Administrace vychází z M2safe/m2safe-admin, zejména UX, SPA/adapter-static a TipTap. Auth se záměrně odchýlí od jeho localStorage tokenů a použije HttpOnly cookies dle rozhodnutí uživatelky.

## persefona-api

### Zásady

Go 1.26.x a dependency versions podle aktuálního M2safe/m2safe-api vzoru; modul je `github.com/Juliemelich/persefona-api`. Zachovat vzorovou službovou architekturu (Chi, PostgreSQL, Valkey, S3/Garage, govips, JWT, swaggo) bez zjednodušení. Vzorové `go.mod` má starý import prefix `github.com/lemonitech/real-invest-point-api`; nový projekt použije výše schválený Persefona prefix.

### Navržená struktura

```text
persefona-api/
  cmd/api/                 # vstupní bod a sestavení serveru
  internal/
    articles/              # handlers.go, service.go, repository.go, model.go
    auth/                  # login staff, JWT/session a middleware
    images/                # upload, metadata a veřejné varianty obrázků
    audit/                 # auditní události a zápisy
    database/              # PostgreSQL, Querier a transakce
    domain/                # Response[T], chybové a sdílené typy
    config/                # konfigurace z prostředí
    s3/                    # klienti S3/MinIO
    valkey/                # Valkey integration; required service per reference stack
  migrations/              # sekvenční golang-migrate SQL up/down
  docs/                    # generované OpenAPI
  deploy/                  # lokální/deployment infrastruktura dle potvrzení

  Makefile
  go.mod, go.sum
  Dockerfile
  docker-compose.yml
  .golangci.yml
  .env.example
  README.md
  CLAUDE.md
```

Struktura je doménová a přidání další sekce má být rutina: přidá se doménový balíček a odpovídající tabulky/endpoints v pozdější etapě. Teď se nezakládají další entity, tabulky ani prázdné obrazovky. První etapa neobsahuje e-mail ani Sentry. Staff tabulka je víceuživatelská, ale seed target vytvoří jediný účet.

### Závislosti a nástroje

Závislosti a verze opsat z m2safe-api `go.mod`, bez svévolného zjednodušení: Chi, PostgreSQL driver, golang-migrate, Valkey, S3 SDK, govips, JWT, swaggo, godotenv a všechny ostatní vzorové služby potřebné pro konzistentní stack. Testovací závislosti také podle vzoru. Žádné nové závislosti bez schválení; HTML sanitizer vybrat z existujících závislostí nebo předem předložit jako rozhodnutí.

### Lokální spuštění

Compose dle m2safe-api: PostgreSQL 17.11 na 5432, Valkey 9.1.0 na 6379, Garage S3 API na 9000 a persistent volumes. API port 3000, Air přes `make dev`; migrace jen lokálně. Zachovat vzorové make targety (`test`, `lint`, `format`, `generate-docs`) a doplnit `make seed-admin` pro jediný počáteční účet. Lokální Docker smím spustit až ve fázi, kdy bude repozitář schválen a vytvořen; nyní nic nezakládám/spouštím.

## persefona-admin

### Zásady

SvelteKit 2, Svelte 5 runes, TypeScript strict, Vite, Tailwind 4, bits-ui, svelte-remixicon, ESLint, Prettier, Vitest, Playwright; `adapter-static`, fallback `index.html`, SPA/nginx dle M2safe admin. UX a komponentní vzory z M2safe admin; auth mechanika bude cookies, nikoli localStorage.

### Navržená struktura

```text
persefona-admin/
  src/
    app.css                 # lokální fonty, tokeny Persefony a Tailwind 4
    app.html
    lib/
      api/                  # fetch.ts + endpointy articles/auth/images
      components/           # převzaté/přizpůsobené sdílené admin komponenty
      const/                # konfigurace
      errors/               # ApiError / validační chyby dle vzoru
      stores/               # auth/session state (bez tokenů v localStorage)
      tiptap/extensions/    # TipTap konfigurace/extensiony dle potřeby článků
      utils/
    routes/
      +layout.ts            # ssr=false a auth guard
      +layout.svelte        # administrační shell
      login/
      articles/             # výpis, vytvoření, editace aktualit
    types/
  static/
  e2e/
  package.json, package-lock.json
  svelte.config.js, vite.config.ts, tsconfig.json
  eslint.config.js, .prettierrc
  Dockerfile, nginx.conf
  .env.example
  README.md
  CLAUDE.md
```

První etapa zpřístupní jen Aktuality. Další entity (kurzy, projekty, výroční zprávy, média, sponzoři a zpětná vazba) nejsou součástí implementace; případná budoucí rozšiřitelnost se má držet doménových endpointů a modulární struktury, ne vytvářet prázdné obrazovky nyní.

### Závislosti a konfigurace

Základní verze závislostí se převezmou z aktuálního M2safe adminu, nikoli odhadem nebo z paměti. Zahrnuje TipTap 3 balíčky používané vzorem, Tailwind 4, bits-ui, SvelteKit/Svelte, Prettier/ESLint, Vitest/Playwright. Konkrétní extensiony TipTapu pro články je nutné určit z existujících konfigurací obou vzorů; novou knihovnu nepřidávat bez schválení.

Prettier a skripty se převezmou přesně z vybrané M2safe admin konfigurace. Zachovat projektové konvence Svelte `snake_case`, typy PascalCase, komponenty PascalCase. Produkční origins admin `https://admin.persefona.cz`, API `https://api.persefona.cz`; requesty credentialed cookies, API CORS pouze explicitní allowlist. Jednoduchý minimalistický shell připravit tak, aby přidání další obsahové sekce bylo rutinní, ale nyní vytvořit jen Aktuality.

Převzít barevné tokeny z `@theme` veřejného webu a zachovat názvy. Nad nimi nadefinovat role pro admin plochy. Jednoduchý, čitelný minimalistický vzhled bez dekorací navíc; dodržet kontrastní pravidla webu (značková oranžová je plocha, ne text na světlém podkladu). WCAG 2.2 AA platí pro celý admin.

### Lokální spuštění

Na Macu bude třeba Node.js 24 a npm. Při instalaci nástrojů neinstalovat globální či nové závislosti bez schválení; `npm ci` použít až při přípravě schváleného repozitáře a jeho lockfile. Lokálně: vyplnit `.env` z `.env.example` s `PUBLIC_API_BASE_URL` a případným dalším veřejným nastavením; `npm run dev` spustí Vite. Produkční sestavení `npm run build` vytvoří statickou SPA a `npm run preview` ji lokálně zobrazí. Konkrétní další PUBLIC proměnné se odvodí z implementace; nepřebírat automaticky `PUBLIC_STORAGE_PREFIX` ani `PUBLIC_WEBAPP_BASE_URL`, pokud je Persefona skutečně nepotřebuje.

## Co musí být k dispozici na Macu

Na Macu ověřit Node/npm a Go 1.26.x dle vzoru, Docker Desktop + Compose, migrate, Air, golangci-lint, swag, libvips/govips prerequisites. Přesné dependency/toolchain verze převzít m2safe-api/admin. Nic neinstaluji ani nesetuju v této etapě.

Produkční prostředí bude Railway. Uživatelka vytvoří/nastaví Railway služby, bucket a přístupy; agent se nepřipojuje k internetovým službám. Před nasazením připomenout nastavení a otestování záloh PostgreSQL i objektového úložiště a obnovy. Není to úkol první etapy, ale je to checklist před spuštěním.

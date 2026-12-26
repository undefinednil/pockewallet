# Pockewallet

A simple PWA to track your expenses. Data lives in the browser (localStorage), so the app works offline and without any server. Optional cross-device sync is provided by the self-hosted Go backend in [`backend/`](./backend), which stores data in SQLite and authenticates users through a myoauth OIDC provider.

## Features

- Expense records with amount, time, and category.
- A separate Big Expenses list with the same records, views, and filters. A settings toggle can also show big expenses on the regular Expenses page.
- Customizable categories.
- Multiple wallets management, including wallet-to-wallet exchanges.
- Recurring expenses with automatic tracking, including creating upcoming occurrences early (records a payment before its due date and updates the recurrence amount if the price changed).
- View by day/month/year, plus a filterable view (date range, category, amount, and description search) that shows everything by default.
- Pie and bar chart views.
- Synonyms and recent-description completion (up to 1000 descriptions per wallet).
- Memo and settings.
- Cross-device sync protected by OIDC login (push/pull/backup per year).
- Local JSON export/import of all data from the Sync page.

## Screenshots

![demo1](./demo/demo1.jpg)

![demo2](./demo/demo2.png)

![demo3](./demo/demo3.png)

## Architecture

- **Frontend** — React 19 + Vite 7 PWA. All data is stored locally in the browser; sync is opt-in.
- **Backend** (`backend/`) — Go 1.26 service using only `net/http`, plus a pure-Go SQLite driver (`glebarez/go-sqlite`) and `golang-jwt/jwt/v5`. It serves both the built SPA (`STATIC_PATH`) and the JSON API from the same origin, so browsers call relative `/api/...` paths with cookies.
- **Auth** — myoauth acts as the OIDC provider. The browser performs the authorization-code + PKCE flow; the backend exchanges the code and keeps access/refresh tokens in HttpOnly cookies. The user id is the verified JWT `sub`; the username comes from the id_token `name` claim.
- **Production topology** — the Go server serves the static PWA and the API; nginx on the VPS is a pure TLS-terminating reverse proxy and **no longer serves static files**.

## Development

### Prerequisites

- [Node.js](https://nodejs.org/) 20.19+ or 22.12+ (Vite 7 requirement)
- [Go](https://go.dev/) 1.26+ (only needed for the backend)

### Install

```bash
npm install
```

### Frontend environment variables

Copy `.env.dev` to `.env` and fill in the values (`.env` is git-ignored):

| Variable                | Required | Description                                                                                                                                           |
| ----------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `VITE_OAUTH_ISSUER`     | for sync | Public issuer URL of the myoauth server, e.g. `https://auth.example.com`. The browser fetches `/.well-known/openid-configuration` from this origin.   |
| `VITE_CLIENT_ID`        | for sync | OAuth client id registered in the myoauth admin console.                                                                                              |
| `VITE_REDIRECT`         | no       | Redirect URI for the OAuth flow. Defaults to `window.location.origin` when empty. Must be registered on the OAuth client.                             |
| `VITE_BACKEND_ENDPOINT` | dev only | Target of the Vite dev proxy for `/api/*`, e.g. `http://localhost:8080`. Production builds call same-origin relative `/api/...` and do not need this. |

### Dev server

```bash
npm run dev
```

Vite starts at `http://localhost:5173` with HMR. Requests to `/api/*` are proxied to `VITE_BACKEND_ENDPOINT`, and the `/api` prefix is rewritten away (the Go backend accepts both prefixed and bare paths, so `VITE_BACKEND_ENDPOINT=http://localhost:8080` works).

### Build

```bash
npm run build
```

Output goes to `dist/` (TypeScript compiled via `tsc -b`, then Vite). The Go backend can serve this directory.

### Backend (local)

```bash
cd backend
cp .env.example .env   # set OAUTH_ISSUER, OAUTH_CLIENT_ID, OAUTH_CLIENT_SECRET
go run .
```

The server listens on `:8080` and serves the API. To also serve the built SPA, point `STATIC_PATH` at the repo build output, e.g. `STATIC_PATH=../dist go run .`. See [`backend/README.md`](./backend/README.md) for the full configuration reference.

## OAuth client setup (operators)

1. In the myoauth admin console, register a client: clientId (e.g. `pockewallet`), secret, redirect URIs = the PWA origins (e.g. `http://localhost:5173` and `https://wallet.example.com`), and access/refresh token ages.
2. Set backend `OAUTH_CLIENT_ID` / `OAUTH_CLIENT_SECRET` and frontend `VITE_CLIENT_ID`. Set `VITE_REDIRECT` if the redirect URI is not the page origin.
3. Add the PWA origins to `MYOAUTH_ALLOWED_ORIGINS` on the myoauth server: the browser fetches `/.well-known/openid-configuration` cross-origin.
4. If the OAuth server is only reachable internally from the backend (e.g. inside Docker), set `OAUTH_BASE_URL` to the internal base URL (e.g. `http://localhost:20476`). Leave it empty when the public issuer is directly reachable.

## Sync and data model

- **Local-first.** The backend never pulls data on its own; you choose Push/Pull per year on the Sync page. The SQLite schema is fresh — there is no legacy server data to migrate.
- **Timezone bucketing.** The client sends its `getTimezoneOffset()` (minutes, e.g. `-480` for UTC+8); the server buckets expenses into local years using that offset.
- **Expenses.** Each user has a live set and a backup set of expenses.
  - **Push** replaces the target local year's live expenses with the uploaded payload.
  - **Pull** returns the live expenses for that year and replaces the local year's expenses.
  - **Backup** snapshots the live year into the backup copy.
  - **Offload** is client-side only: it removes the local year's expenses to free browser storage, no server call.
- **Other data.** Categories, wallets, recurrences, synonyms, exchanges, big expenses, recent descriptions, settings, and memo are stored as a single JSON payload per user (live plus backup). Push uploads the local state; pull overwrites local state.
- **Uploading existing data.** After upgrading, a user's existing browser data is not on the server yet — log in and use **Push** on the Sync page for each year plus **Push** for the other data.
- **Local JSON backup.** The Sync page can export all local data (expenses across all years plus big expenses, categories, wallets, recurrences, synonyms, exchanges, recent descriptions, settings, and memo) to one JSON file, and import it back. Importing replaces all local data and works without logging in.

## Deployment

The Docker image is a multi-stage build (Node builds the PWA, Go compiles the backend, Alpine runtime). The build context is the repository root.

```bash
cp backend/.env.example backend/.env   # edit OAUTH_ISSUER, OAUTH_CLIENT_ID, OAUTH_CLIENT_SECRET, ...
docker compose -f backend/docker-compose.yml up --build
```

- Compose reads `backend/.env` (`env_file` is relative to the compose file) and maps `backend/data` to `/data` inside the container for SQLite persistence. The container entrypoint repairs ownership of the bind-mounted directory automatically (Docker creates it as root). Container paths (`STATIC_PATH`, `SQLITE_PATH`) are pinned by the compose file; the same keys in `backend/.env` only affect non-Docker runs.
- The PWA is compiled inside the image: put `VITE_OAUTH_ISSUER` and `VITE_CLIENT_ID` (plus optional `VITE_REDIRECT`) in `backend/.env` before building — they are passed as build args. `VITE_CLIENT_ID` must equal `OAUTH_CLIENT_ID`. Rebuild the image after changing them.
- The container binds `127.0.0.1:8080`; put nginx in front for TLS.
- Alternatively: `docker build -f backend/Dockerfile -t pockewallet .`

nginx is now a **pure reverse proxy** to `127.0.0.1:8080` — it no longer serves static files, because the Go server serves both the SPA and the API. `client_max_body_size` must match the backend's 10 MB body limit. See [`backend/deploy/nginx.conf.example`](./backend/deploy/nginx.conf.example).

Behind Cloudflare, set the zone's **Browser Cache TTL** to _Respect Existing Headers_: the default (4 hours) overrides the origin's `no-cache` on `index.html`/`sw.js`, so a recently visited browser can reuse a stale app shell. After a deploy that changes `sw.js`, purging the cache makes the rollout immediate. The backend answers missing asset URLs with a JSON 404 (never the SPA index), so an outdated page can no longer cache HTML in place of a chunk.

## Troubleshooting

- **"OAuth is not configured in this build" on login** — the image was built without `VITE_OAUTH_ISSUER` / `VITE_CLIENT_ID`. Set them in `backend/.env` and rebuild the image (`up -d --build`); changing them requires a rebuild because they are inlined into the bundle.
- **Login says it could not reach the OAuth server** — the browser fetches OIDC discovery cross-origin, so the app origin must be listed in `MYOAUTH_ALLOWED_ORIGINS` on the myoauth server, and the container restarted after changing it. Verify by opening `https://<issuer>/.well-known/openid-configuration` in a browser tab — if that works but login does not, it is the allowed-origins list.
- **"Login requires HTTPS"** — cookies, WebCrypto, and the service worker need a secure context; serve the app over HTTPS (localhost is exempt).
- **Every route fails with "Failed to fetch dynamically imported module" / "A new version of the app was deployed", and asset or API calls return `403 origin not allowed`** — the reverse proxy is not forwarding the original `Host` header, so the backend sees its own loopback address as the origin and rejects the browser's `Origin` header (sent on every module-script fetch and POST). Add `proxy_set_header Host $host;` (and keep `X-Forwarded-Proto $scheme`) to nginx and reload it. Recent backend builds also tolerate the mismatch via the browser's `Sec-Fetch-Site` header, but the proxy must forward `Host` for proxied deployments to behave correctly.
- **Old build keeps loading on a device** — the service worker self-updates: fully close and reopen the app (if it was installed before the auto-update fix, it may take two launches). New deploys activate automatically once a device has picked up this release.
- **"Failed to fetch dynamically imported module" on every route right after a deploy** — the tab was running the previous build, whose chunk files no longer exist on the server. Current builds recover on their own (the page reloads once); a tab opened by an older build needs one manual refresh.
- **Every page returns a JSON `not found`** — the backend could not find `STATIC_PATH`; the startup log prints the resolved path.

## API reference

All wallet/auth routes exist under both `/api/...` and bare `/...` paths. Auth is a cookie session (`accessToken`/`refreshToken` cookies, HttpOnly) verified server-side against myoauth.

| Method | Path                              | Auth           | Description                                                                                                                 |
| ------ | --------------------------------- | -------------- | --------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/authorize`                      | no             | Exchange an OAuth code. Body: `{code, codeVerifier, redirectUri, state}`. Sets session cookies.                             |
| POST   | `/refresh`                        | refresh cookie | Refresh the access token via the refresh_token grant; rotates the stored refresh token when the provider returns a new one. |
| GET    | `/check`                          | yes            | `{ok:true}` if the session is valid.                                                                                        |
| GET    | `/me`                             | yes            | `{sub, username}`.                                                                                                          |
| GET    | `/logout`                         | no             | Clears session cookies.                                                                                                     |
| GET    | `/health`                         | no             | `{ok:true}` health probe (not prefixed).                                                                                    |
| GET    | `/wallet/info?tz=`                | yes            | Per-year live/backup counts and latest timestamps, plus other-data presence.                                                |
| GET    | `/wallet/expenses/pull?year=&tz=` | yes            | `{expenses:[...]}` live expenses for the local year.                                                                        |
| POST   | `/wallet/expenses/push`           | yes            | Body: `{year, tz, expenses:[...]}`. Replaces the year's live expenses.                                                      |
| POST   | `/wallet/expenses/backup`         | yes            | Body: `{year, tz}`. Snapshots the live year into backup.                                                                    |
| GET    | `/wallet/other/pull`              | yes            | Categories/wallets/etc. JSON payload.                                                                                       |
| POST   | `/wallet/other/push`              | yes            | Body: other-data fields plus `timestamp` (number) and `settings` (JSON string).                                             |
| POST   | `/wallet/other/backup`            | yes            | Snapshots live other data into backup.                                                                                      |

## PWA

- `public/manifest.json` — web app manifest (name, icons, display mode).
- `public/sw.js` — service worker **template**. The `swPrecache` Vite plugin ([`vite.config.ts`](./vite.config.ts)) rewrites `CACHE_NAME` (a hash of the precache list plus `index.html` and `manifest.json`) and fills `PRECACHE_URLS` with the built asset URLs at build time; the build fails if the template markers are missing. Do not edit the cache version by hand.
- Caching strategy: navigations are network-first (falling back to the cache when offline), hashed `/assets/*` JS/CSS bundles are cache-first, and other GET requests use stale-while-revalidate. All API requests (`/api/*`, `/wallet/*`, and the bare `/authorize`, `/refresh`, `/check`, `/me`, `/logout`, `/health`) and Vite dev-server modules bypass the service worker entirely. Error responses and HTML served under a script/style URL are never cached, and missing asset URLs (a path with a file extension or under `/assets/`) return a real 404 — stale pages after a deploy can never poison the cache with the SPA index.
- Precaching is atomic where it matters: if the app shell (`index.html`, entry JS/CSS) cannot be fetched, the new worker's install fails and the old worker keeps serving; only optional entries (icons, manifest) may be skipped.
- Stale-tab recovery: when a lazy route chunk fails to load (a tab still running the previous build after a deploy), the app reloads automatically — at most once per minute, so a persistent failure cannot reload-loop. A boot watchdog does the same if the entry module never runs, and after that shows a retry screen instead of leaving the splash spinner up forever.
- The registration script in `index.html` checks for updates on load and hourly while visible; new workers activate immediately on install and take control (`skipWaiting` + `clients.claim`). A page reloads once when a _replacement_ worker takes over — the first install that claims an uncontrolled page is adopted without a reload — while pages in the middle of the OAuth callback are never reloaded. Deploys roll out automatically without unregistering the service worker.
- `index.html` registers the service worker and links the manifest.

## Lint / Format

```bash
npm run check   # report
npm run fix     # report and fix
```

Uses [Biome](https://biomejs.dev/) for linting and formatting.

## Backend tests

```bash
cd backend
go test ./...
go vet ./...
```

The 20 tests are fully offline (no OAuth server or network needed).

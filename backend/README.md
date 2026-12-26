# Pockewallet Backend

Go server for Pockewallet. It replaces the wallet-sync portion of the old Node "side-back" service and also serves the built PWA, so the same origin handles both the static files and the `/api` endpoints.

- Go 1.26, standard-library `net/http` only.
- SQLite via `github.com/glebarez/go-sqlite` (pure Go, no cgo), WAL mode.
- JWT verification via `github.com/golang-jwt/jwt/v5`.
- OIDC discovery, token exchange, and JWKS against a myoauth server.
- The frontend API contract is unchanged; see the root [README](../README.md) for the frontend, development workflow, and deployment overview.

## Requirements

- Go 1.26+

## Configuration

All configuration is via environment variables. `OAUTH_ISSUER`, `OAUTH_CLIENT_ID`, and `OAUTH_CLIENT_SECRET` are required; the server refuses to start without them.

| Variable              | Required | Default                 | Description                                                                                                                                                                                                                |
| --------------------- | -------- | ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `HTTP_ADDRESS`        | no       | `:8080`                 | Listen address for the HTTP server.                                                                                                                                                                                        |
| `SQLITE_PATH`         | no       | `./data/pockewallet.db` | SQLite database file. Parent directories are created automatically.                                                                                                                                                        |
| `STATIC_PATH`         | no       | `./dist`                | Directory containing the built PWA. If missing, the server logs a warning and serves the API only.                                                                                                                         |
| `OAUTH_ISSUER`        | yes      | —                       | Public OAuth issuer URL. Access tokens must carry this `iss` claim.                                                                                                                                                        |
| `OAUTH_BASE_URL`      | no       | = `OAUTH_ISSUER`        | Optional internal base URL used for discovery / JWKS / token calls when the network path differs from the public issuer (e.g. `http://localhost:20476` inside Docker).                                                     |
| `OAUTH_CLIENT_ID`     | yes      | —                       | OAuth client id. Also the expected access-token audience.                                                                                                                                                                  |
| `OAUTH_CLIENT_SECRET` | yes      | —                       | OAuth client secret (used as HTTP Basic auth at the token endpoint).                                                                                                                                                       |
| `CORS_ORIGINS`        | no       | empty                   | Extra exact allowed origins for cross-origin dev setups. Same-origin requests (matched against the request `Host` and `X-Forwarded-Proto`) are always allowed, and requests without an `Origin` header are always allowed. |

## Running locally

```bash
cd backend
cp .env.example .env   # edit the values
go run .
```

Notes:

- To serve the built SPA (from the repository root `dist/`), run with `STATIC_PATH=../dist go run .` — the default `./dist` is relative to the backend directory.
- Cookie sessions require HTTPS or `localhost` (cookies are `Secure`).

## Tests

```bash
go test ./...   # 20 tests, entirely offline
go vet ./...
```

## API

Every route below is registered under both `/api/...` and bare `/...` (e.g. `POST /api/authorize` and `POST /authorize`). `GET /health` exists only at the root. Unknown paths under `/api` and `/wallet` return a JSON 404; all other unknown paths fall back to the SPA `index.html`.

| Method | Path                              | Auth           | Request / response                                                       |
| ------ | --------------------------------- | -------------- | ------------------------------------------------------------------------ |
| POST   | `/authorize`                      | no             | `{code, codeVerifier, redirectUri, state}` → sets cookies, `{ok:true}`   |
| POST   | `/refresh`                        | refresh cookie | uses the `refreshToken` cookie → sets cookies, `{ok:true}`               |
| GET    | `/check`                          | yes            | `{ok:true, msg:"ok"}`                                                    |
| GET    | `/me`                             | yes            | `{sub, username}`                                                        |
| GET    | `/logout`                         | no             | clears cookies, `{ok:true}`                                              |
| GET    | `/health`                         | no             | `{ok:true}`                                                              |
| GET    | `/wallet/info?tz=`                | yes            | per-year live/backup counts and latest timestamps; other-data presence   |
| GET    | `/wallet/expenses/pull?year=&tz=` | yes            | `{expenses:[...]}`                                                       |
| POST   | `/wallet/expenses/push`           | yes            | `{year, tz, expenses:[...]}` → replaces the local year's live expenses   |
| POST   | `/wallet/expenses/backup`         | yes            | `{year, tz}` → copies the live year to backup                            |
| GET    | `/wallet/other/pull`              | yes            | JSON payload of categories/wallets/etc.                                  |
| POST   | `/wallet/other/push`              | yes            | other-data fields plus `timestamp` (number) and `settings` (JSON string) |
| POST   | `/wallet/other/backup`            | yes            | copies live other data to backup                                         |

Auth errors: `401` when the session is missing/invalid (access + username cookies are cleared), `503 "server is starting up"` while OAuth discovery/JWKS have not loaded yet. Request bodies are limited to 10 MB.

## Sync semantics

- **Timezone bucketing.** The client sends `getTimezoneOffset()` in minutes (e.g. `-480` for UTC+8); the server converts timestamps to local time with that offset and buckets expenses into local years.
- **Expenses.** Stored per user with a `live` or `backup` tag. Push deletes the target local year's live rows and inserts the payload (transactional); pull returns the live rows for that year ordered by timestamp; backup deletes the backup rows for the range and copies the live rows in.
- **Other data.** Categories, wallets, recurrences, synonyms, exchanges, big expenses, recent descriptions, settings, and memo are stored as one JSON payload per user per tag; push replaces the live payload, pull returns it (missing fields are normalized to empty defaults).
- **Fresh schema.** There is no legacy server data and no migration. A user's existing browser data is uploaded simply by logging in and using Push on the Sync page.

## OAuth flow

- **Discovery.** At startup the server fetches `<OAUTH_BASE_URL>/.well-known/openid-configuration` and the JWKS, retrying every 5 seconds until both load (auth-protected routes return `503` until then). When `OAUTH_BASE_URL` differs from the public issuer, the authorization/token/JWKS endpoints from discovery are rewritten to the internal origin.
- **Login.** The browser does authorization-code + PKCE against myoauth and POSTs the code to `/authorize`; the server exchanges it (`code_verifier`, HTTP Basic client auth), then sets `accessToken`, `refreshToken`, and `oauthUsername` cookies (HttpOnly, `Secure`, `SameSite=Lax`, 30-day max age). The username is decoded from the id_token `name` claim; it falls back to `"unknown"`.
- **Access-token verification.** RS256 via JWKS keys, checking `iss` (discovery issuer), `aud` (client id), required `exp`, and `token_use == "access"`. On an unknown `kid` the JWKS is refetched once per verification. The user id is the verified `sub`.
- **Refresh.** `POST /refresh` uses the `refreshToken` cookie with the refresh_token grant. If the provider rotates the refresh token it is stored; otherwise the existing one is kept. Failures clear all auth cookies.

## SQLite schema

Database file: `SQLITE_PATH` (default `./data/pockewallet.db`; `/data/pockewallet.db` in the Docker image). WAL journal mode, a 5 s busy timeout, and a single connection.

- `expenses` — `(user_id, id, amount, description, category_id, wallet_id, timestamp, recurrence_id, tag)`, primary key `(user_id, id, tag)`, index on `(user_id, tag, timestamp)`. `tag` is `live` or `backup`.
- `other_data` — `(user_id, tag, data, timestamp)`, primary key `(user_id, tag)`. `data` is the raw JSON payload.

## Static serving

When `STATIC_PATH` exists, the server serves it at `/`:

- Unknown route-like paths fall back to `index.html` (SPA fallback), covering client routes like `/sync` and `/settings` and the OAuth callback `/?code=...&state=...`.
- Missing **file-like** paths (anything under `assets/`, anything under `.well-known/`, or a final path segment with a dot) return a JSON `404` instead of the SPA. Serving `index.html` for a missing bundle would make the browser execute HTML as a module and poison caches; dotted paths are therefore reserved for files, and client routes must not contain dots.
- Cache headers: `/assets/*` → `public, max-age=31536000, immutable`; `index.html`, `sw.js`, `manifest.json` → `no-cache`; everything else → `public, max-age=86400`. JSON responses (including errors) are `no-store`.
- Only GET/HEAD are served; other methods get a JSON `405` with `Allow`. CORS preflight `OPTIONS` requests are answered by the CORS middleware (see `CORS_ORIGINS`); all other `OPTIONS` requests fall through to the 405 path.

## Docker

The Dockerfile builds the PWA (Node), the Go binary (static, `CGO_ENABLED=0`), and a small Alpine runtime that runs the server as a non-root user (`uid 10001`) with `/data` as a volume. Build context is the repository root:

```bash
# from the repository root
cp backend/.env.example backend/.env   # edit

docker build -f backend/Dockerfile \
  --build-arg VITE_OAUTH_ISSUER=https://auth.example.com \
  --build-arg VITE_CLIENT_ID=pockewallet \
  -t pockewallet .
docker run --env-file backend/.env -p 8080:8080 -v pockewallet-data:/data pockewallet

# or via compose (binds 127.0.0.1:8080, maps backend/data to /data)
docker compose -f backend/docker-compose.yml up --build
```

The image sets `HTTP_ADDRESS=:8080`, `STATIC_PATH=/app/dist`, and `SQLITE_PATH=/data/pockewallet.db`, and has a healthcheck against `/health`. The compose file pins `HTTP_ADDRESS`, `STATIC_PATH`, and `SQLITE_PATH` through `environment` (which overrides `env_file`), so those keys in `.env` only affect bare-metal runs — changing `HTTP_ADDRESS` in `.env` would otherwise break the `8080:8080` port mapping and the healthcheck. If every page returns a JSON `not found`, the static directory was missing — the startup log prints the resolved path.

The container entrypoint starts as root only to repair ownership of `/data` — Docker creates a missing bind-mount directory as root — and then drops privileges to the `app` user via `su-exec`, so a `./data:/data` bind mount works without a manual `chown`. If the database still fails to open with a permission error, make the host directory writable by uid 10001: `sudo chown -R 10001:10001 backend/data`.

The PWA is compiled inside the image, so `VITE_OAUTH_ISSUER`, `VITE_CLIENT_ID`, and `VITE_REDIRECT` are read as build args (compose interpolates them from `backend/.env`; with plain `docker build` pass `--build-arg`). `VITE_CLIENT_ID` must match `OAUTH_CLIENT_ID` — the authorization code is exchanged by that client — and `VITE_OAUTH_ISSUER` must be reachable from the browser. Changing them requires rebuilding the image.

## nginx reverse proxy

In production the Go server serves both the SPA and the API, so nginx only terminates TLS and proxies to `127.0.0.1:8080`. See [`deploy/nginx.conf.example`](./deploy/nginx.conf.example). Keep `client_max_body_size` at `10m` to match the backend's request body limit.

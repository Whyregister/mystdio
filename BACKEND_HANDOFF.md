# Backend Handoff Specification (for Codex)

This document defines the exact API contract, data schema, and verification checklist for the **MyStdio Deck** Go backend (`backend/`), so it can be audited, hardened, compiled, and tested independently while the frontend stays decoupled.

## 1. Existing Backend Structure

All backend starter code is located under `backend/`:
- `backend/go.mod` — Go 1.23, `gin-gonic/gin`, `shirou/gopsutil/v4`, `golang.org/x/net`, `modernc.org/sqlite` (pure-Go SQLite, `CGO_ENABLED=0`)
- `backend/main.go` — Server bootstrap, graceful shutdown, 2s background telemetry collector
- `backend/internal/db/db.go` — SQLite WAL store, schema migration, seed data, CRUD + Dock recents/pinning
- `backend/internal/monitor/monitor.go` and `services.go` — `gopsutil/v4` host metrics, bounded HTTP service probes, and the status cache
- `backend/internal/targethttp/client.go` — shared outbound HTTP policy for icon retrieval and service probes
- `backend/internal/icons/icons.go` and `content.go` — icon discovery and downloads, content validation, and local storage under `DATA_DIR/icons`
- `backend/internal/translate/translate.go` — Youdao free translate proxy + optional official Youdao Open API (`YOUDAO_APP_KEY` / `YOUDAO_APP_SECRET`) + MyMemory fallback
- `backend/internal/api/router.go` — Gin HTTP router, optional `ADMIN_PASSWORD` header auth (`X-Admin-Password`), static `/uploads/icons` & SPA serving

## 2. Frontend API Contract (Must Keep Compatible)

Frontend client: `frontend/src/api/client.ts`

| Method | Path | Auth | Request / Query | Response JSON |
| :--- | :--- | :---: | :--- | :--- |
| `GET` | `/api/health` | No | — | `{ "status": "ok", "authEnabled": boolean }` |
| `GET` | `/api/apps` | No | — | `{ "items": AppItem[] }` |
| `POST` | `/api/apps` | Admin | `AppItem` (without `id`) | `201` `AppItem` |
| `PUT` | `/api/apps/:id` | Admin | `AppItem` | `200` `AppItem` |
| `DELETE` | `/api/apps/:id` | Admin | — | `{ "deleted": number }` |
| `POST` | `/api/apps/:id/open` | No | — | `200` updated `AppItem` (`openCount+1`, `lastOpenedAt=nowMs`) |
| `POST` | `/api/apps/:id/pin` | Admin | `{ "pinned": boolean }` | `200` updated `AppItem` |
| `POST` | `/api/apps/:id/clear-recent` | No | — | `200` updated `AppItem` (`lastOpenedAt=0`) |
| `GET` | `/api/monitor/system` | No | — | `SystemSnapshot` (CPU, Mem, Disks, Net Rx/Tx bps & totals, Host, Uptime, `history[<=30]`) |
| `GET` | `/api/monitor/services` | No | — | `{ "items": ServiceStatus[] }` (for apps where `monitor === true`) |
| `POST` | `/api/icons/fetch` | Admin | `{ "url": string }` | `{ "iconType": "local", "iconValue": "/uploads/icons/...", "source": string, "title": string }` |
| `GET` | `/api/icons/search` | No | `?q=&limit=36` | `{ "items": [{ "name": string, "url": string }] }` |
| `POST` | `/api/icons/cache` | Admin | `{ "url": string }` | `{ "iconType": "local", "iconValue": "/uploads/icons/..." }` |
| `POST` | `/api/icons/upload` | Admin | `multipart/form-data` (`file`) | `{ "iconType": "local", "iconValue": "/uploads/icons/..." }` |
| `POST` | `/api/translate` | No | `{ "text": string, "from": string, "to": string }` | `{ "sourceText", "translatedText", "from", "to", "provider", "webUrl" }` |
| `GET` | `/uploads/icons/:file` | No | — | Static cached/uploaded icon file |

## 3. Backend limits and configuration

- `ALLOW_PRIVATE_TARGETS` defaults to `true`, allowing LAN and loopback HTTP(S) targets. Set it to `false` to block RFC1918, loopback, and IPv6 ULA addresses in icon downloads and service probes. Link-local, unspecified, multicast, and known cloud metadata addresses are blocked in either mode, including the IPv6 metadata address in Google Compute Engine. These clients validate DNS answers before dialing and apply the same policy on redirects. [Google Cloud metadata endpoints](https://docs.cloud.google.com/compute/docs/metadata/overview#metadata_server_endpoints)
- Icon uploads and downloads accept PNG, JPEG, GIF, WebP, ICO, and validated SVG up to 2 MiB. Served icons use `nosniff`, a sandboxed CSP, and a one-day public cache. The serving route also validates files written by older versions.
- The per-IP limits per minute are 30 for translation, 20 each for icon fetch, cache, and upload, 120 for recording app opens, and 60 for service status. The limits use the connection IP. Clients behind a reverse proxy with a shared source address share that address's quota. Limit responses use HTTP `429` with `Retry-After`.
- Translation accepts up to 5,000 Unicode characters after trimming. Service status is cached for 15 seconds with up to eight concurrent probes. Creating, updating, or deleting an app invalidates cached status.

From `backend/`, verify Go 1.23 with `go mod tidy`, `go vet ./...`, `go test ./...`, and `go build .`. The unit and HTTP tests use temporary SQLite databases, temporary icon storage, and local HTTP servers.

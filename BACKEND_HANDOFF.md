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
- `backend/internal/todo/` — Synmensis Markdown editing, Forgejo and local storage, and SHA-based conflict replay
- `backend/internal/api/` — Gin routes, per-device web sessions, settings unlock sessions, independent GPT Bearer authentication, proxy trust, and SPA serving
- `backend/internal/synmensis/` — Unified Forgejo/local repository, revision checks, and SQLite FTS5 incremental indexing

## 2. Frontend API Contract (Must Keep Compatible)

The original Deck routes retain their request and response contracts. The authentication column is conditional on device authentication being enabled. The frontend uses same-origin cookies.

| Method | Path | Auth | Request / Query | Response JSON |
| :--- | :--- | :---: | :--- | :--- |
| `GET` | `/api/health` | No | — | `{ "status": "ok", "authEnabled": boolean, "needsBootstrap": boolean }` |
| `GET` | `/api/apps` | Device | — | `{ "items": AppItem[] }` |
| `POST` | `/api/apps` | Device | `AppItem` (without `id`) | `201` `AppItem` |
| `PUT` | `/api/apps/:id` | Device | `AppItem` | `200` `AppItem` |
| `DELETE` | `/api/apps/:id` | Device | — | `{ "deleted": number }` |
| `POST` | `/api/apps/:id/open` | Device | — | `200` updated `AppItem` (`openCount+1`, `lastOpenedAt=nowMs`) |
| `POST` | `/api/apps/:id/pin` | Device | `{ "pinned": boolean }` | `200` updated `AppItem` |
| `POST` | `/api/apps/:id/clear-recent` | Device | — | `200` updated `AppItem` (`lastOpenedAt=0`) |
| `GET` | `/api/monitor/system` | Device | — | `SystemSnapshot` (CPU, Mem, Disks, Net Rx/Tx bps & totals, Host, Uptime, `history[<=30]`) |
| `GET` | `/api/monitor/services` | Device | — | `{ "items": ServiceStatus[] }` (for apps where `monitor === true`) |
| `POST` | `/api/icons/fetch` | Device | `{ "url": string }` | `{ "iconType": "local", "iconValue": "/uploads/icons/...", "source": string, "title": string }` |
| `GET` | `/api/icons/search` | Device | `?q=&limit=36` | `{ "items": [{ "name": string, "url": string }] }` |
| `POST` | `/api/icons/cache` | Device | `{ "url": string }` | `{ "iconType": "local", "iconValue": "/uploads/icons/..." }` |
| `POST` | `/api/icons/upload` | Device | `multipart/form-data` (`file`) | `{ "iconType": "local", "iconValue": "/uploads/icons/..." }` |
| `POST` | `/api/translate` | Device | `{ "text": string, "from": string, "to": string }` | `{ "sourceText", "translatedText", "from", "to", "provider", "webUrl" }` |
| `GET` | `/api/todo` | Device | Optional `If-None-Match: "<sha>"` | `200` `Document` or `304` with an empty body |
| `POST` | `/api/todo/ops` | Device | `{ "expectedSha": string, "ops": Operation[] }` | `200` `Document` or `409` `{ "error": string, "latest": Document }` |
| `PUT` | `/api/todo` | Device | `{ "content": string, "expectedSha": string, "message": string }` | `200` `Document` or `409` `{ "error": string, "latest": Document }` |
| `GET` | `/api/afflatus` | Device | — | `{ "items": string[], "mode": "forgejo" or "local", "repo"?: string, "branch"?: string }` |
| `GET`, `POST`, `PUT`, `DELETE` | `/api/afflatus/file` | Device | URL-encoded relative `path`; POST/PUT take `content`; PUT/DELETE require `expectedSha` | File `Document` (`201` on create); DELETE returns `{ "ok": true }` |
| `GET` | `/uploads/icons/:file` | Device | — | Static cached/uploaded icon file |

### TODO.md

- `Document` has `content` (Markdown), `sha` (revision), `mode` (`forgejo` or `local`), `path`, and `updatedAt` (Unix milliseconds, or `0` when unavailable). Forgejo documents also include `repo` and `branch`. Successful responses include `ETag: "<sha>"` and `Cache-Control: no-store`. Send the quoted ETag on conditional reads and the unquoted document `sha` as `expectedSha` on writes.
- Operations run in request order in one write. An operation has `op` (`add`, `toggle`, or `delete`), optional `section` (heading text following `## `), `text` for `add`, and exact `rawLine` plus an optional zero-based `lineIndex` for `toggle` and `delete`. The index breaks ties between identical lines. Add defaults to `近期`. Toggle with `completed: true` moves the task and its indented lines to the top of `已完成`. Toggle with `completed: false` moves the block to the end of `近期`.
- The operations route accepts 1–50 operations in up to 128 KiB of JSON. Add text is trimmed, line breaks become spaces, and the resulting text is limited to 500 Unicode characters. The service can replay the batch once against the latest revision. An unresolved conflict returns `TODO.md 已被其他端更新，请刷新后再试` and the latest document.
- The raw route accepts up to 520 KiB of JSON and 512 KiB of UTF-8 content. It removes a leading BOM, converts line endings to LF, and ensures one final newline. The optional commit message defaults to `todo(deck): edit TODO.md`. A stale revision returns `TODO.md 已被其他端更新，请刷新后再保存` and the latest document.
- Invalid requests return `400`. The two write routes each allow 60 requests per minute per IP and use the device session for both reads and writes.

### Synmensis 灵感

- Deck lists Markdown under `afflatus/` recursively and skips `_index.md`. The Dashboard and knowledge-base page share the configured Forgejo repository or local fallback.
- File writes accept up to 2 MiB of UTF-8 content. Duplicate creates and stale updates or deletes return `409`. Each route allows 60 requests per minute per IP. All routes use the device session when enabled.

## 3. Backend limits and configuration

- `ALLOW_PRIVATE_TARGETS` defaults to `true`, allowing LAN and loopback HTTP(S) targets. Set it to `false` to block RFC1918, loopback, and IPv6 ULA addresses in icon downloads and service probes. Link-local, unspecified, multicast, and known cloud metadata addresses are blocked in either mode, including the IPv6 metadata address in Google Compute Engine. These clients validate DNS answers before dialing and apply the same policy on redirects. [Google Cloud metadata endpoints](https://docs.cloud.google.com/compute/docs/metadata/overview#metadata_server_endpoints)
- Icon uploads and downloads accept PNG, JPEG, GIF, WebP, ICO, and validated SVG up to 2 MiB. Served icons use `nosniff`, a sandboxed CSP, and private no-store caching in device-authenticated deployments. Open-mode icons retain their one-day cache. The serving route also validates files written by older versions.
- The per-IP limits per minute are 30 for translation, 20 each for icon fetch, cache, and upload, 120 for recording app opens, and 60 for service status. Limits use Gin client IP resolution through the proxies in `TRUSTED_PROXIES`. Limit responses use HTTP `429` with `Retry-After`.
- Translation accepts up to 5,000 Unicode characters after trimming. Service status is cached for 15 seconds with up to eight concurrent probes. Creating, updating, or deleting an app invalidates cached status.
- Set `FORGEJO_BASE_URL`, `FORGEJO_DECK_TOKEN` (or `FORGEJO_TOKEN`), and `FORGEJO_REPO` (`owner/repo`) together to enable Forgejo. Use a personal access token with `write:repository` scoped to that repository. The optional `FORGEJO_BRANCH` and `FORGEJO_TODO_PATH` default to `main` and `TODO.md`. `FORGEJO_AUTHOR_NAME` and `FORGEJO_AUTHOR_EMAIL` default to `MyStdio Deck` and `deck@mystdio.local`. [Forgejo token scopes](https://forgejo.org/docs/latest/user/authentication/token-scope/)
- Put Deck and Forgejo on a shared Docker network to use a service URL such as `http://forgejo:3000`. With no `FORGEJO_BASE_URL`, the local repository is `SYNMENSIS_LOCAL_DIR` or `DATA_DIR/synmensis`. The first local TODO read seeds `TODO.md`. A missing Forgejo file returns `404` on reads and can be created with a raw `PUT /api/todo` using an empty `expectedSha`.

From `backend/`, verify Go 1.23 with `go vet ./...`, `go test ./...`, and `CGO_ENABLED=0 go build ./...`. The unit and HTTP tests use temporary SQLite databases, temporary icon storage, and local HTTP servers.

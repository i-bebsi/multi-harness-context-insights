# Harness Insights

Local-first, read-only observability for AI coding agents. One Go binary reads
Hermes Agent, OpenCode, Claude Code and DeepSeek data, normalizes it into a single SQLite
database, and serves a dark web dashboard plus a JSON/SSE API.

The harness databases/files are opened read-only. The app never writes to,
locks, or repairs them.

## Features

- **Unified schema** for sessions, tool/command events, per-file Claude totals,
  ingest cursors and daily rollups.
- **Incremental ingestion** with byte/line cursors, truncation/rotation reset,
  and idempotent re-syncs. Incomplete trailing JSONL lines are ignored.
- **Hermes**: `state.db` (including `profiles/*/state.db`), schema-tolerant.
- **OpenCode**: `opencode.db` v2 (`session_message`) and legacy (`message`)
  schemas, with automatic fallback.
- **Claude Code**: recursive `.jsonl` scan, usage/cache tokens, tool_use/tool_result
  pairing, thinking/text extraction, command heads, append/truncate handling.
- **DeepSeek**: zstd-compressed `session.v4.jsonl` under `sessions/` (read-only).
- **Pricing**: editable JSON table per model, default fallback, `harness` vs
  `estimated` cost source; CSV download/upload with a used-model list and
  recalculation of local estimates.
- **Dashboard**: a single Overview layout — KPI row (sessions, tokens, est./actual
  cost, cache hit, tool calls, active time, API key), daily tokens+cost chart, 365-day
  activity heatmap, Token/Timing Stats donuts, By Project / Skill Loaded /
  Tool Calls / Command Executions panels, recent-session cards, a merged
  Harness & Paths panel, live SSE refresh and filters (time range, harness,
  project, search). Backed by `GET /api/overview-v2`; `/api/overview` and
  `/api/sessions` remain available for scripts.
- **Theme**: light/dark toggle in the header, persisted in the browser and
  initialised from the OS color-scheme preference.
- **PDF export**: renders the whole Overview dashboard scaled to fit a
  **single** A4-landscape page; filenames include the selected range and a
  timestamp.
- **API**: `/api/health`, `/api/version`, `/api/overview`, `/api/overview-v2`,
  `/api/sessions`, `/api/adapters/status`, `/api/pricing`, `/api/pricing.csv`,
  `/api/aigateway/*` (status, models, keyinfo, health, spend, logs, proxyhealth,
  modelhealth), `/api/events` (SSE), `/public/*` downloads, plus the embedded SPA.
- **Quality gates**: synthetic fixtures for all four harnesses, `go test -race`,
  and cross-compilation for linux/amd64, linux/arm64, darwin/amd64,
  darwin/arm64 and windows/amd64.

## Quick start

Requirements: Go 1.26+ (the module toolchain is auto-fetched if needed),
Node 20+ / npm for the frontend build, and internet access for the first
build (Go modules and npm packages). No Docker is required.

The project includes cross-platform launcher scripts:

| OS | Build | Build + run |
| --- | --- | --- |
| macOS / Linux | `./build.sh` | `./run.sh` |
| Windows (PowerShell) | `\build.ps1` | `\run.ps1` |

First run builds `web/` and the Go binary, then starts the server.

macOS / Linux:

```bash
./run.sh
```

Windows PowerShell:

```powershell
.\run.ps1
```

Open <http://127.0.0.1:9120/>.

Script options (both platforms):

- `./build.sh` / `.\build.ps1` — build only (frontend + binary).
- `./run.sh --no-build` / `.\run.ps1 --no-build` — run the existing binary.
- `./run.sh --build-only` / `.\run.ps1 --build-only` — build and exit.
- App flags are forwarded, e.g. `./run.sh --host 192.168.1.13 --port 9120`,
  `.\run.ps1 --host 192.168.1.13 --port 9120`, or `./run.sh --once`.
- If PowerShell blocks the script:
  `powershell -ExecutionPolicy Bypass -File .\run.ps1`.
- If `./run.sh` reports a permission error:
  `chmod +x run.sh build.sh`.

The scripts check for Go and Node and print install hints; they do not
install them automatically. On macOS/Linux, `make build` still works for
developers:

```bash
make build
./bin/agent-context-insights
```

### Accessing from a phone or other device on the LAN

The default bind address is loopback-only (`127.0.0.1`), so other devices
cannot reach it. To expose it on the machine's LAN IPv4, restart with:

macOS / Linux:

```bash
./run.sh --host 192.168.1.13 --port 9120
```

Windows PowerShell:

```powershell
.\run.ps1 --host 192.168.1.13 --port 9120
```

then open `http://192.168.1.13:9120/` from a device on the same subnet.
Use the actual LAN IPv4 (`hostname -I`); do not use `0.0.0.0` unless you also
control the firewall/router. The dashboard has no login, so keep it on a
trusted LAN or use an SSH tunnel/VPN for remote access.

### Deployment (Docker)

Deploy the whole dashboard to a server so users only open a URL in their browser —
no clone or local build needed. The server serves a **snapshot** of the ingested data.

1. Prepare the data directory on the server (copy from your dev machine):
   ```
   mkdir -p data
   cp ~/.agent-context-insights/insights.db data/
   cp ~/.agent-context-insights/pricing.json data/   # optional
   ```
   Copy `insights.db` while the source app is stopped (see Backup in user-manual).
2. Build & run:
   ```
   make docker        # docker build -t harness-insights:latest .
   make docker-run    # docker compose up -d   (mounts ./data, port 9120)
   ```
3. Open <http://SERVER_IP:9120/>.

Notes:
- Data is read-only in the container: the harness files are NOT available on the
  server, so the "Harness & Paths" panel shows "not found". All other panels/API
  work from the snapshot. Re-sync by copying a fresh `insights.db` and restarting.
- No authentication by design (internal/trusted LAN only). For anything beyond a
  trusted LAN, put a reverse proxy / VPN in front (not part of this change).
- Handle: `docker compose logs -f harness-insights`; stop: `docker compose down`.
- The container runs as a non-root user and binds `0.0.0.0` (needed for Docker
  port publishing). Data lives in the mounted `./data` volume on the host.

Resync after the snapshot grows stale (e.g. after new Hermes/Claude sessions):

```bash
./sync.sh                 # copy source DB -> ./data, restart the container
./sync.sh --once          # copy only, no restart
./sync.sh --remote user@server   # copy to a remote server + restart there
```

`sync.sh` takes a consistent SQLite backup (so it is safe to run while the
source app is running) and copies it to `./data/insights.db`, then restarts the
container. Data is a static snapshot — run `sync.sh` whenever you want the
dashboard to reflect newly ingested sessions.

### Desktop app (Tauri, local-per-user)

Kami rekomendasikan aplikasi desktop **Tauri** (bukan Electron) untuk paket standalone
macOS & Windows, model **lokal-per-user**: tiap user menginstal app di laptopnya sendiri,
dan app membaca data harness **di laptop itu sendiri** (Hermes/OpenCode/Claude/DeepSeek) — jadi tiap
user lihat data miliknya tanpa server dan tanpa upload. Ini menyelesaikan batasan browser
yang tidak bisa membaca file lokal: data dibaca oleh proses **native** (binary Go), bukan
oleh browser.

Prasyarat: Node 20+, Go 1.26+, Rust toolchain (`rustup`), dan CLI Tauri.

```bash
cd desktop
npm install
npm run dev     # jendela desktop; app auto-spawn Go engine (sidecar) dan tampilkan dashboard
```

Build installer:
```bash
cd desktop
npm run build   # menghasilkan .dmg (macOS) / .exe (NSIS, Windows) di
                # desktop/src-tauri/target/release/bundle/
```
- Engine Go disediakan sebagai sidecar; data disimpan di app data dir
  (mis. `~/Library/Application Support/com.harnessinsights.desktop/`).
- Untuk develop di mesin yang juga menjalankan app lokal di `:9120`, set `ACI_PORT=9121`
  dan sesuaikan `devUrl`/`frontendDist` di `desktop/src-tauri/tauri.conf.json`.
- Build installer: `cd desktop && npm run build` (macOS `.dmg` / Windows `.exe` NSIS) di mesin tujuan OS — tanpa CI (workflow GitHub Actions sudah dihapus).

One-shot sync (no server):

macOS / Linux:

```bash
./run.sh --once
```

Windows PowerShell:

```powershell
.\run.ps1 --once
```

Useful flags: `--config`, `--port`, `--db-path`, `--pricing`, `--public-dir`,
`--host`, `--once`, `--no-watch`, `--version`. Run `--help` on the binary for the full list; the
launcher scripts forward these flags.

Default data/app locations:

- App DB: `~/.agent-context-insights/insights.db` (WAL, `synchronous=NORMAL`)
- Pricing: `~/.agent-context-insights/pricing.json`
- Config: `~/.agent-context-insights/config.json` (optional)

## Data sources

| Harness | Default locations |
| --- | --- |
| Hermes | `~/.hermes/state.db`, `$HERMES_HOME/state.db`, `%LOCALAPPDATA%\hermes\state.db`, plus `profiles/*/state.db` |
| OpenCode | `$XDG_DATA_HOME/opencode/opencode.db`, `~/.local/share/opencode/opencode.db`, `~/Library/Application Support/opencode/opencode.db`, `%USERPROFILE%\.local\share\opencode\opencode.db` |
| Claude Code | `~/.claude/projects/**/*.jsonl`, `$CLAUDE_CONFIG_DIR/projects/**/*.jsonl`, `%USERPROFILE%\.claude\projects\**\*.jsonl` |
| DeepSeek | `$DSH_HOME/sessions` (default `~/.dsh/sessions`), `session.v4.jsonl.zstd` |

Override a source with `hermes.path`, `opencode.path`, `claude.path`,
`deepseek.path` in `config.json`, or
`AGENT_CONTEXT_INSIGHTS_HERMES_PATH`,
`AGENT_CONTEXT_INSIGHTS_OPENCODE_PATH`,
`AGENT_CONTEXT_INSIGHTS_CLAUDE_PATH`,
`AGENT_CONTEXT_INSIGHTS_DEEPSEEK_PATH`.
For Claude, the path is the projects root (or a directory/file containing
`.jsonl` files); the scanner is recursive.

Missing harnesses are reported as `offline`/`not installed`, not as errors.

## Configuration

`config.json` (all fields optional; defaults are used when absent):

```json
{
  "port": 9120,
  "db_path": "~/.agent-context-insights/insights.db",
  "pricing_path": "~/.agent-context-insights/pricing.json",
  "debounce_ms": 500,
  "hermes": { "path": "", "enabled": true },
  "opencode": { "path": "", "enabled": true },
  "claude": { "path": "", "enabled": true },
  "deepseek": { "path": "", "enabled": true }
}
```

`pricing.json` uses USD per 1,000,000 tokens:

```json
{
  "default": {
    "input_per_mtok": 1,
    "output_per_mtok": 3,
    "cache_read_per_mtok": 0.1,
    "cache_write_per_mtok": 1.25
  },
  "models": {
    "claude-sonnet-4-5": {
      "input_per_mtok": 3,
      "output_per_mtok": 15,
      "cache_read_per_mtok": 0.3,
      "cache_write_per_mtok": 3.75
    }
  }
}
```

The built-in default table ships from `docs/pricing - pricing.csv` (GLM and
DeepSeek rates) plus representative Claude/OpenAI/Qwen list prices and zero
rates for known free models; `pricing.json` entries override these defaults.

Reasoning tokens are billed as output. Harness-provided costs take precedence;
otherwise the local table produces an `estimated` cost. Unknown models fall
back to `default`.

The Pricing view can export the full effective table (fallback, configured
models, and every model used in sessions) as `pricing.csv`, and upload a CSV
to merge/upsert rows. Uploads write `pricing.json` atomically and recalculate
`estimated`/`unknown` session costs with the new rates; harness-provided costs
are kept. Manual edits to `pricing.json` still require a restart.

Environment overrides: `AGENT_CONTEXT_INSIGHTS_CONFIG`,
`AGENT_CONTEXT_INSIGHTS_PORT`, `AGENT_CONTEXT_INSIGHTS_DB`,
`AGENT_CONTEXT_INSIGHTS_PRICING`, `AGENT_CONTEXT_INSIGHTS_HERMES_PATH`,
`AGENT_CONTEXT_INSIGHTS_OPENCODE_PATH`,
`AGENT_CONTEXT_INSIGHTS_CLAUDE_PATH`, `AGENT_CONTEXT_INSIGHTS_DEEPSEEK_PATH`,
`AGENT_CONTEXT_INSIGHTS_DEBOUNCE_MS`.

## API

- `GET /api/health` — liveness and total row counts.
- `GET /api/overview?range=today|7d|30d|all|custom&from=&to=&harness=&project=`
  — KPIs, token stats, daily series, heatmap, breakdowns, top tools/commands,
  recent sessions.
- `GET /api/overview-v2?range=...` — same query parameters as `/api/overview`;
  KPIs, token stats, timing stats, daily series, heatmap, by-harness/by-project,
  top tools/commands, loaded skills and recent sessions for the Overview v2 tab.
- `GET /api/sessions?range=...&harness=&project=&q=&sort=&limit=&offset=` —
  paginated sessions (`items`, `total`).
- `GET /api/adapters/status` — per-harness paths, found state, last sync,
  errors and counts.
- `GET /api/pricing` — effective pricing table (default fallback + sorted
  model rates) plus `used` (models in sessions with counts, stored cost and
  price source) for estimated costs.
- `GET /api/pricing.csv` — download the full effective table, including used
  models that currently fall back to the default rate.
- `POST /api/pricing` — upload a CSV (`model`, four rate columns, optional
  `source`); merges/updates rows, writes `pricing.json`, and recalculates
  local estimates. Invalid CSV returns 400 without changes.
- `GET /api/version` — application version (shown in the Info & Istilah modal).
- `GET /api/aigateway/status`, `/models`, `/keyinfo`, `/health`, `/spend`,
  `/logs`, `/proxyhealth`, `/modelhealth` — AIGateway relay for the API-key
  cards (the browser sends the key as `Authorization`; the server never stores it).
- `GET /public/*` — static files from the `public/` dir (e.g. the macOS `.dmg`);
  404 for missing files.
- `GET /api/events` — Server-Sent Events; the dashboard refreshes on new data.

Timestamps in the API are Unix seconds. `/index.html` and unknown SPA routes
serve the dashboard with HTTP 200.

## Development

```bash
make test      # go test ./...
make race      # go test -race ./...
make cross     # binaries for all five targets in dist/
make clean
```

Tests use synthetic fixtures only (`internal/testutil`): Hermes SQLite,
OpenCode v2/legacy/mixed schemas, and Claude JSONL with append, no-op,
partial-line and truncation cases. They assert source hashes are unchanged,
cumulative totals in SQL (not just adapter results), idempotent re-syncs, and
FK-safe insert ordering.

### Project structure

Source vs generated: `bin/`, `dist/`, `data/`, `web/node_modules/`,
`web/dist/`, `desktop/node_modules/`, `desktop/src-tauri/target/`,
`desktop/src-tauri/binaries/` and `desktop/src-tauri/gen/` are build/generated and
gitignored (regenerate via `make build`/`make cross`, `npm install`, `cargo build`,
or the Docker build). `internal/api/static/dist/` is the **committed** embedded SPA
bundle (built by the web build; `go:embed` ships it in the binary). `PRD.md` is a
local, gitignored product doc.

```
.                               repo root
├── cmd/auditd/main.go           CLI entrypoint (flags, --version, config, server/watch)
├── deploy/config.example.json   example runtime config (port/db/pricing/harness paths)
├── desktop/                     Tauri app (local-per-user installer)
│   └── src-tauri/
│       ├── build-engine.sh      builds frontend + Go sidecar → binaries/auditd-<triple>[.exe]
│       ├── build.rs             tauri_build entrypoint
│       ├── Cargo.toml/lock      Rust deps (tauri 2)
│       ├── tauri.conf.json      product/identifier/devUrl(:9120)/beforeBuildCommand/bundle(dmg,nsis)/externalBin
│       ├── gen/                 tauri-generated schemas (generated, gitignored)
│       ├── icons/               app icons (icon.icns, icon.ico, icon.png)
│       ├── src/main.rs          Tauri entry (window, sidecar lifecycle, devUrl :9120)
│       └── binaries/            staged Go sidecar (gitignored, regenerable)
├── docs/
│   ├── istilah-dan-definisi.md  glossary (cards/KPIs/terms, Bahasa Indonesia)
│   ├── pricing - pricing.csv    built-in default pricing source (GLM/DeepSeek)
│   └── user-manual.md           install/usage/troubleshooting
├── internal/                    Go backend
│   ├── adapters/                per-harness readers + normalization + registry
│   │   ├── hermes/ opencode/ claudecode/ dsh/   one pkg per harness (state.db / opencode.db / *.jsonl / zstd jsonl)
│   │   ├── common/              shared adapter logic
│   │   ├── normalize/           tool/command + token normalization
│   │   └── registry.go          adapter registry + /api/adapters/status (+ integration_test.go)
│   ├── api/                     HTTP handlers + embedded SPA
│   │   ├── api.go               routes (health, overview, sessions, pricing, events, adapters/status)
│   │   ├── overview_v2.go       /api/overview-v2 handler
│   │   ├── aigateway.go         AIGateway relay (status/models) for the API-key cards
│   │   ├── static/dist/         embedded SPA (go:embed; rebuilt by web build; committed)
│   │   └── *_test.go
│   ├── config/                  config/env loading (defaults: ~/.agent-context-insights)
│   ├── db/                      SQLite schema, upserts, cursors, per-file totals, rollups (+db_test.go)
│   ├── model/                   data models
│   ├── paths/                   OS-aware harness data-path resolution (+paths_test.go)
│   ├── pricing/                 pricing table (default_pricing.csv + JSON) + cache-hit (+csv/tests)
│   ├── testutil/                synthetic fixtures for tests
│   └── watcher/                 fsnotify watcher + fingerprint fallback + debounce + SSE hub (+tests)
├── web/                         React + TypeScript frontend (Vite)
│   ├── src/                     App.tsx (view/filter state), OverviewV2.tsx, ModelsView.tsx
│   │                        (models+pricing), InfoModal.tsx (info/terms + version),
│   │                        SessionCard.tsx, Donut.tsx, format.ts (formatters),
│   │                        main.tsx (entry), styles.css
│   ├── index.html, package.json, package-lock.json, tsconfig.json, vite.config.ts
│   └── (node_modules/, dist/ gitignored; vite builds → ../internal/api/static/dist)
├── scripts/
│   ├── build-app.sh             canonical build (frontend + Go, consistent flags)
│   ├── bump-version.sh          bump VERSION across 5 locations + CHANGELOG
│   ├── changelog-check.sh       enforce CHANGELOG entry for VERSION/tag
│   └── smoke-test.sh            smoke-test per run mode (script/docker/desktop engine)
├── .dockerignore                excludes build/data/secrets/VCS from Docker context
├── .gitignore                   ignores build outputs, data, secrets, OS junk
├── Makefile                     build/test/race/cross/clean/lint/smoke/changelog-check/docker*
├── Dockerfile                   3-stage image (frontend → Go embed → alpine runtime, :9120, snapshot --no-watch)
├── docker-compose.yml           run snapshot server (mounts ./data, :9120, healthcheck)
├── VERSION                      single source of truth for the version
├── CHANGELOG.md                 Keep a Changelog; release gate (changelog-check.sh)
├── go.mod / go.sum              Go module + dependencies
├── build.sh / run.sh            macOS/Linux build-only / build+run launchers
├── build.ps1 / run.ps1          Windows PowerShell equivalents
├── sync.sh                      copy source DB → ./data + restart container (docker resync)
├── README.md                    this document
├── PRD.md                       local, gitignored product doc (not source)
├── bin/  dist/  data/           (gitignored) build outputs / docker snapshot data
└── internal/                    Go backend (see above)
```

Key backend packages:

- `internal/adapters/` — read each harness read-only and normalize into the unified
  schema: `hermes/` (`state.db` incl. `profiles/*/state.db`), `opencode/`
  (`opencode.db` v2 `session_message` + legacy `message`, with fallback),
  `claudecode/` (recursive `.jsonl`, usage/cache tokens, tool_use/tool_result
  pairing, thinking/text, command heads), `dsh/` (zstd `session.v4.jsonl`),
  `normalize/` (tool/command + token
  normalization), `common/` (shared logic), `registry.go` (registry + status).
- `internal/db/` — SQLite schema and upserts/cursors/rollups; idempotent re-sync.
- `internal/paths/` — OS-aware resolution of harness data dirs.
- `internal/pricing/` — default table (`default_pricing.csv`) + `pricing.json`
  overrides + cache-hit pricing.
- `internal/api/` — REST/SSE (`api.go`, `overview_v2.go`, `aigateway.go`) and the
  embedded SPA (`static/dist`).
- `internal/watcher/` — fsnotify (+ fingerprint fallback) debounce and SSE hub.
- `internal/config/` — config/env loading; `internal/model/` — data models;
  `internal/testutil/` — synthetic fixtures.

Root launchers & commands:

- `build.sh` / `run.sh` — macOS/Linux build-only / build+run; `build.ps1` /
  `run.ps1` — Windows PowerShell equivalents.
- `make build` / `make cross` / `make test` / `make race` / `make clean` /
  `make lint` / `make smoke` / `make changelog-check` / `make docker`,
  `make docker-run`, `make docker-down` — Makefile targets.
- `./sync.sh` — resync the docker snapshot (`./data`) from the source DB + restart.
- `scripts/build-app.sh` is the canonical build used by the launchers/Docker.

## Notes and limits

- The default bind address is `127.0.0.1`. For other devices, use an SSH tunnel
  (`ssh -L 9120:127.0.0.1:9120 user@host`) rather than exposing the service.
- `active_seconds` sums per-session wall-clock spans; it is not wall-clock
  activity across overlapping sessions.
- `throughput_tps` is non-cache work tokens divided by summed active seconds.
- Tool/command names are normalized (`bash`, `read`, `edit`, `write`, `grep`,
  `glob`, `compress`, `other`); command heads are extracted from shell input.
- OpenCode adapter supports both the v2 (`session_message`) and legacy
  (`message`) schemas with automatic fallback; its tests cover both paths.
- This is a local monitoring tool, not an accounting/billing system. Treat
  `estimated` costs as estimates.

See [docs/user-manual.md](docs/user-manual.md) for installation, services,
configuration, usage and troubleshooting.
# Agent Context Insights — User Manual

This manual covers installation, configuration, daily use, metrics and
troubleshooting for the local Agent Context Insights dashboard.

## 1. Quick start

1. Build (or use a prebuilt binary from `dist/`):

   macOS / Linux:

   ```bash
   ./build.sh
   # or: make build
   ```

   Windows PowerShell:

   ```powershell
   .\build.ps1
   ```

2. Run:

   macOS / Linux:

   ```bash
   ./run.sh
   ```

   Windows PowerShell:

   ```powershell
   .\run.ps1
   ```

3. Open <http://127.0.0.1:9120/>.

The first start performs an initial sync of all enabled harnesses and then
watches for changes (default 500 ms debounce). To sync once and exit:

```bash
./run.sh --once
```

Windows PowerShell:

```powershell
.\run.ps1 --once
```

To start the API/dashboard without watching files:

```bash
./run.sh --no-watch
```

Windows PowerShell:

```powershell
.\run.ps1 --no-watch
```

Useful flags:

| Flag | Meaning |
| --- | --- |
| `--config PATH` | Config file (default: `~/.agent-context-insights/config.json`) |
| `--port N` | HTTP port (default 9120) |
| `--db-path PATH` | Unified SQLite DB |
| `--pricing PATH` | Pricing JSON |
| `--host ADDR` | Bind address (default `127.0.0.1`) |
| `--once` | One sync, print a summary, exit |
| `--no-watch` | Sync once at startup, no watcher |
| `--version` | Print version |

Check the sync summary: each harness shows sessions, events and files, or
`not synced` with a reason (for example `not found` when the harness is not
installed).

## 2. Installation

### Linux (build from source)

Requirements: Go 1.26+ and Node 20+/npm.

```bash
git clone <repo> multi-harness-context-insights
cd multi-harness-context-insights
make build
./bin/agent-context-insights
```

Prebuilt binaries (if provided in `dist/`):

```bash
install -m 755 dist/agent-context-insights-linux-amd64 ~/.local/bin/agent-context-insights
agent-context-insights
```

For ARM/ARM64 Linux use `linux-arm64`.

### macOS

Build or use `dist/agent-context-insights-darwin-arm64` (Apple Silicon) or
`darwin-amd64` (Intel):

```bash
chmod +x dist/agent-context-insights-darwin-arm64
./dist/agent-context-insights-darwin-arm64
```

If macOS blocks the binary, run `xattr -d com.apple.quarantine <binary>` or
allow it in System Settings → Privacy & Security.

### Windows

Use `dist/agent-context-insights-windows-amd64.exe` in a normal folder, for
example `%LOCALAPPDATA%\AgentContextInsights\`. Run it from PowerShell or CMD.
The app defaults to `%USERPROFILE%\.agent-context-insights\insights.db`.

To run at startup, create a Task Scheduler task (Action: start the `.exe`,
trigger: At startup) or use a service wrapper such as NSSM. The binary does
not install itself as a service.

### Background service — Linux (systemd)

Create `/etc/systemd/system/agent-context-insights.service` (adjust paths/user):

```ini
[Unit]
Description=Agent Context Insights
After=network-online.target

[Service]
Type=simple
User=ibra
WorkingDirectory=/home/ibra/Develop/multi-harness-context-insights
ExecStart=/home/ibra/Develop/multi-harness-context-insights/bin/agent-context-insights \
  --config /home/ibra/.agent-context-insights/config.json
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
```

Then:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now agent-context-insights
systemctl status agent-context-insights
journalctl -u agent-context-insights -f
```

If you prefer not to use sudo for the app, run the unit as your user with a
user-level unit (`systemctl --user`) and `loginctl enable-linger $USER`.

### Background service — macOS (launchd)

Create `~/Library/LaunchAgents/com.ibra.agent-context-insights.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.ibra.agent-context-insights</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Users/ibra/Develop/multi-harness-context-insights/bin/agent-context-insights</string>
    <string>--config</string>
    <string>/Users/ibra/.agent-context-insights/config.json</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/tmp/agent-context-insights.out</string>
  <key>StandardErrorPath</key><string>/tmp/agent-context-insights.err</string>
</dict>
</plist>
```

Load it:

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.ibra.agent-context-insights.plist
launchctl list | grep agent-context-insights
```

To stop: `launchctl bootout gui/$(id -u)/com.ibra.agent-context-insights`.

### Windows service

Use NSSM or a scheduled task at startup. Example NSSM:

```bat
nssm install AgentContextInsights "C:\path\to\agent-context-insights-windows-amd64.exe"
nssm set AgentContextInsights AppDirectory C:\path\to
nssm start AgentContextInsights
```

Or Task Scheduler: Create Task → At startup → Action: Start a program → the
`.exe`. Check the task's History and any log output.

## 3. Configuration

Config file: `~/.agent-context-insights/config.json` (optional). Missing file
is fine; defaults are used. An explicitly passed missing config is an error.

```json
{
  "port": 9120,
  "db_path": "~/.agent-context-insights/insights.db",
  "pricing_path": "~/.agent-context-insights/pricing.json",
  "debounce_ms": 500,
  "hermes": { "path": "", "enabled": true },
  "opencode": { "path": "", "enabled": true },
  "claude": { "path": "", "enabled": true }
}
```

- `port`: HTTP port (1–65535).
- `db_path`: unified app database (WAL). Do not point this at a harness DB.
- `pricing_path`: editable price table.
- `debounce_ms`: watcher debounce (default 500).
- `hermes.path` / `opencode.path`: a `state.db`/`opencode.db` file, or a
  directory containing it (Hermes also checks `profiles/default` and other
  `profiles/*`; OpenCode checks `opencode.db`). Empty means auto-detect.
- `claude.path`: a projects directory (scanned recursively for `.jsonl`), or a
  single `.jsonl` file. Empty means auto-detect.

Environment overrides (useful for services/systemd):

```bash
export AGENT_CONTEXT_INSIGHTS_CONFIG="$HOME/.agent-context-insights/config.json"
export AGENT_CONTEXT_INSIGHTS_PORT=9120
export AGENT_CONTEXT_INSIGHTS_DB="$HOME/.agent-context-insights/insights.db"
export AGENT_CONTEXT_INSIGHTS_PRICING="$HOME/.agent-context-insights/pricing.json"
export AGENT_CONTEXT_INSIGHTS_HERMES_PATH="$HOME/.hermes/state.db"
export AGENT_CONTEXT_INSIGHTS_OPENCODE_PATH="$HOME/.local/share/opencode/opencode.db"
export AGENT_CONTEXT_INSIGHTS_CLAUDE_PATH="$HOME/.claude/projects"
export AGENT_CONTEXT_INSIGHTS_DEBOUNCE_MS=500
```

### Pricing

`pricing.json` is USD per 1,000,000 tokens. The file is created with defaults
if missing. `default` is used for unknown models; `models` overrides by exact
model id, model name without provider, or suffix.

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
    },
    "deepseek-chat": {
      "input_per_mtok": 0.3,
      "output_per_mtok": 0.8,
      "cache_read_per_mtok": 0.03,
      "cache_write_per_mtok": 0
    }
  }
}
```

The built-in defaults come from `docs/pricing - pricing.csv` (GLM/DeepSeek
rates) plus representative Claude/OpenAI/Qwen list prices; `pricing.json`
entries override them.

Reasoning tokens are billed as output. If a harness supplies a cost, that value
wins (`cost_source: harness`); otherwise the calculated value is
`estimated`. Editing pricing requires restarting the server.

## 4. Using the dashboard

### Filters

- **Time range**: Today, Last 7 days, Last 30 days, All, or Custom (two date
  inputs). The default is 7 days.
- **Harness**: All, Hermes, OpenCode, Claude Code.
- **Project**: populated from the current range; choose All or one project.
- **Search**: title, project, external session id or model (substring).
- **Sort**: last updated, started, tokens, or title.

Changes apply immediately. The session table pages 50 at a time.

### Theme and PDF export

- Use the **Light/Dark** button in the header to switch themes. The choice is
  stored in the browser and used on the next visit; the first visit follows the
  OS color-scheme setting.
- **Export PDF** (Overview only) renders the current overview, including the
  active filters, to a print-friendly light PDF. The filename includes the
  range (`today`, `7-days`, `30-days`, `all`, or `custom_FROM_TO`) and a local
  timestamp, for example
  `agent-context-insights-overview_7-days_20261212-183149.pdf`. Long dashboards
  paginate across multiple A4 landscape pages.
- **Export PDF** (Overview v2) captures the whole Overview v2 dashboard —
  KPIs, chart, heatmap, donuts, panels, recent sessions and Harness & Paths —
  scaled to fit a **single** A4-landscape page
  (`agent-context-insights-overview-v2_<range>_<timestamp>.pdf`).

### KPI cards

- **Sessions**: total sessions and archived count (when present).
- **Tokens used**: total plus input/output split. Total includes reasoning and
  cache read/write.
- **Est. cost**: total estimated USD and the cost source (`harness`,
  `estimated`, `mixed` or `unknown`).
- **Cache hit**: `cache_read_tokens / (input_tokens + cache_read_tokens)` when
  the denominator is nonzero; otherwise `n/a`. The formula is shown as a tooltip.
- **Tool calls**: normalized tool_call events, plus shell command count.
- **Active time**: sum of per-session `updated_at - started_at` (minutes), and
  throughput in tok/s when timestamps exist (non-cache work tokens / active
  seconds).

### Charts and breakdowns

- **Daily tokens**: bars for the range (last 400 days maximum in the API; the
  dashboard shows the selected range), with cost in the tooltip.
- **Token composition**: input, output, reasoning, cache read and cache write
  shares.
- **By harness / By project**: session counts, tokens and cost.
- **Top tools / Top commands**: normalized names and command heads.
- **Activity heatmap**: 365 days, intensity by sessions per day; hover for
  sessions and tokens.

### Overview v2

The **Overview v2** tab is an alternative dashboard layout. It shares the same
filter bar as the main Overview (range chips, harness, project and search; the
Sort field is Overview-only), and shows the same topbar. The **Harness & Paths**
panel at the bottom of the page merges the per-harness read-only source paths
with their usage in the selected range (sessions, tokens and cost). Card widths
in the KPI, donut and ranking grids are fixed (equal columns), so long model or
project names are truncated with an ellipsis instead of stretching a card.

- **KPI row**: Sessions, Tokens Used, Est. Cost ("N of M priced"), Cache Hit,
  Tool Calls and Active Time.
- **Chart & Activity**: daily tokens and estimated cost bars, plus the 365-day
  activity heatmap.
- **Token Stats donut** uses the real token taxonomy collected from the
  harnesses — Input (system·user·context), Output (answers), Reasoning, Cache
  read and Cache write — not estimated message-level attribution.
- **Timing Stats donut** has two real segments: *Tool runs* (summed
  `tool_result` durations, guarded against invalid values) and *Model & other*
  (session lifetime minus tool runs — this includes model time plus any gaps
  the harnesses do not report separately, such as reasoning latency or TTFT).
  If no lifetime data exists it shows "n/a".
- **Panels**: By Project, Skill Loaded, Tool Calls and Command Executions
  ranked lists (skill loads are excluded from the command list — they are not
  shell commands).
- **Skill Loaded**: skills invoked through their harness skill tools (Hermes
  `skill_view`, Claude Code `Skill`), with load counts and session counts per
  skill.
- **Recent sessions**: the six most recently updated sessions as cards —
  harness badge, project, title, last-message preview, turns/steps, tokens,
  cost, tool/command counts and model.

Switching any filter (range chips, dates, harness, project) shows an
"Updating…" pill and dims the Overview v2 content until the fresh data
arrives; background live-refreshes from SSE do not trigger it. The daily chart
bars and the Activity heatmap both stretch to fill their cards' heights.

Schema version 2: on the first start after upgrading, existing ingest cursors
are dropped once and every source is re-parsed (idempotent) so past skill
invocations are backfilled into the new events.

### Sessions

- **Recent sessions** cards show title/harness badge/project, last update,
  turns/steps, total tokens, cost, tool/command counts, model and a preview of
  the last message.
- **All sessions** is a searchable/sortable/paginated table with the same
  metrics.

### Harness status

Each card shows whether the harness was found, its resolved path, enabled
state, last sync, session/event/file counts and any last error. A missing
harness is normal (`offline` / `not installed`); it does not fail the dashboard.

### Live updates

The dashboard opens `/api/events` (SSE) and refreshes when the app ingests new
data. If SSE is unavailable it shows `Polling`; use Refresh manually.

### Opening it from a phone or other device

By default the server listens on `127.0.0.1` (loopback only). To let a
phone/other device on the same LAN open it, restart with the machine's LAN
IPv4:

```bash
./bin/agent-context-insights --host <LAN_IP> --port 9120
```

Then open `http://<LAN_IP>:9120/` on the phone. Replace `<LAN_IP>` with the
result of `hostname -I` on the machine and make sure both are on the same
subnet. Use `http://`, not `https://`.

This has no authentication. Keep it on a trusted home/office LAN; for access
outside the LAN, use an SSH tunnel (`ssh -L 9120:127.0.0.1:9120 host`) or a
VPN instead of exposing the port.

## 5. Metrics guide

- **Input / output / reasoning / cache read / cache write**: as reported by the
  harness. Not every harness provides every field; missing values are zero in
  aggregates and are not fabricated.
- **Total tokens**: sum of the five components.
- **Cost**: harness-provided cost if present, otherwise
  `input*in_price + output*out_price + reasoning*out_price +
  cache_read*cache_read_price + cache_write*cache_write_price` per MTok.
- **Cache hit %**: `cache_read / (input + cache_read)`. It is a prompt-cache
  indicator, not a model quality metric.
- **Tool calls**: counts of `tool_call` events (not results). Tool names are
  normalized; unknown tools become `other`.
- **Commands**: counts of tool calls whose normalized tool is a shell tool and
  which yield a command head (`git`, `npm`, `python3`, `ls`, etc.).
- **Active minutes**: sum of per-session spans; overlapping sessions are counted
  multiple times.
- **Throughput tok/s**: non-cache tokens (input+output+reasoning) divided by
  summed active seconds; shown only when active time is nonzero.

## 6. Data locations

| Harness | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Hermes | `~/.hermes/state.db`, `~/.hermes/profiles/*/state.db`, `$HERMES_HOME` | same with `~/`, `$HERMES_HOME` | `%LOCALAPPDATA%\hermes\state.db`, profiles |
| OpenCode | `$XDG_DATA_HOME/opencode/opencode.db` or `~/.local/share/opencode/opencode.db` | `~/Library/Application Support/opencode/opencode.db` (also XDG) | `%USERPROFILE%\.local\share\opencode\opencode.db` |
| Claude Code | `~/.claude/projects/**/*.jsonl` or `$CLAUDE_CONFIG_DIR/projects` | same | `%USERPROFILE%\.claude\projects\**\*.jsonl` |

App data: `~/.agent-context-insights/insights.db` and `pricing.json` (or the
paths configured above).

The app opens harness SQLite files with `mode=ro` + `query_only` and a 5-second
busy timeout. It never writes, checkpoints or repairs them. A sync that changes
a source is a bug; tests hash sources before/after.

## 7. Troubleshooting

**Dashboard says a harness is offline / path not found**

- Check the path in Harness status. For Hermes, the file is `state.db` (or a
  directory containing it, including `profiles/`). For OpenCode, it is
  `opencode.db`. For Claude, point `claude.path` at the projects directory
  containing the per-project folders of `.jsonl` files.
- Set the path in `config.json` or the matching `AGENT_CONTEXT_INSIGHTS_*_PATH`
  env var, then restart.
- Run `--once` and read the summary/logs. `not found` is expected when the
  harness is not installed; a parse error would show a different message.

**Dashboard is empty**

1. Run `./bin/agent-context-insights --once` and inspect the per-harness
   counts.
2. Check Harness status for last sync/errors.
3. Confirm the time range includes the sessions (try All).
4. Check that the app DB path is writable and not the same as a harness DB.
5. Look at the server log (`journalctl -u ...` or stdout/stderr).

**Database locked / WAL issues**

The app uses WAL and a 5-second busy timeout on its own DB, and reads sources
read-only. If another process holds a harness DB write lock, wait or stop that
writer; the app will retry. Do not run checkpoint/recovery commands on a live
harness DB. If the app DB is corrupt or you need a clean slate, stop the server
and move `insights.db` (plus `-wal`/`-shm`) aside, then restart; the app
recreates the schema.

**Stale or duplicated data**

- Incremental syncs are idempotent; running `--once` twice should not duplicate
  events/sessions.
- Claude truncation/rotation is detected by size/offset and resets that file's
  derived rows. If a file was replaced in a way the watcher missed, restart the
  server (or run `--once`) so the next full scan reconciles it.
- To force a full rescan of one source, stop the app, delete its ingest cursor
  rows in `insights.db` for that source (or move the app DB aside), and start.
  Prefer restarting/recovering the app DB over editing harness data.

**Costs look wrong / zero**

- Unknown models use `default`; add the model to `pricing.json` and restart.
- Harness costs win when present; if they are zero/missing, the app estimates.
- Reasoning is billed as output; cache write/read use their own rates.
- Very large cache-read totals can dominate token counts; check the composition
  chart before judging cost.

**Port already in use**

```bash
./bin/agent-context-insights --port 9130
# or: AGENT_CONTEXT_INSIGHTS_PORT=9130 ./bin/agent-context-insights
```

Then open the printed URL. For a remote machine, keep the default bind and use:

```bash
ssh -L 9120:127.0.0.1:9120 user@server
```

then open `http://127.0.0.1:9120/` locally. Do not bind `0.0.0.0` on an
untrusted network; if you must, use a firewall/reverse proxy with auth.

**Phone cannot open `http://<LAN_IP>:9120`**

- Check the machine's LAN IP with `hostname -I` (it should include the IP
  you use in the URL) and that the phone is on the same Wi-Fi/LAN,
  not mobile data or a guest/VLAN network.
- If the server was started without `--host`, it is loopback-only. Restart it
  with `--host <LAN_IP> --port 9120` and re-check `ss -ltnp 'sport = :9120'`
  (it should show `<LAN_IP>:9120`, not `127.0.0.1:9120`).
- If the router/access point has client/AP isolation or a guest-network policy,
  disable it for this network/device, or use the main network.
- Allow the phone's browser/local-network permission if the OS prompts (iOS
  "Local Network", Android privacy prompts).
- If a host firewall is active, allow TCP 9120 from the phone/subnet, e.g.
  `sudo ufw allow from <LAN_SUBNET> to any port 9120 proto tcp` (replace
  `<LAN_SUBNET>` with your LAN CIDR, e.g. `192.168.1.0/24`; enable the
  equivalent rule for your firewall if needed).
- Try a different browser/private tab, and disable any phone VPN that might
  route LAN traffic oddly. If the IP changed via DHCP, use the new IP or set a
  DHCP reservation.

**Frontend shows "Frontend not built" or stale assets**

Rebuild the frontend and binary:

```bash
make build
```

`make build` runs `npm install`/`npm run build` and embeds `web/dist` output
into `internal/api/static/dist`, then compiles the binary. Restart the server.
If using a prebuilt binary, rebuild it after frontend changes (the SPA is
embedded, not fetched at runtime).

**Build/test failures**

```bash
go test ./...
go test -race ./...
make cross
```

The module uses Go 1.26; if your `go` is older, let the toolchain auto-fetch
(`GOTOOLCHAIN=auto`) or install Go 1.26+. Frontend builds need Node 20+/npm.

**Source data changed unexpectedly**

The app is read-only. If a harness DB hash changes during a sync, stop the app
and report it; do not "fix" it by writing to the source. Check for backup/
sync processes that modify the harness, and verify the path/config.

## 8. Backup and uninstall

Back up the app DB (including `-wal`/`-shm` if present) while the server is
stopped:

```bash
systemctl stop agent-context-insights   # or stop your launchd/task
cp ~/.agent-context-insights/insights.db ~/insights-backup.db
```

Uninstall: stop the service, remove the binary/unit/plist/task, and optionally
remove `~/.agent-context-insights` and the app DB. Harness data is never modified.

## 9. API quick reference

```bash
curl -s localhost:9120/api/health | jq
curl -s 'localhost:9120/api/overview?range=7d' | jq '.kpis'
curl -s 'localhost:9120/api/sessions?range=7d&limit=10&offset=0&sort=total_tokens' | jq '.total, .items[0].title'
curl -s localhost:9120/api/adapters/status | jq '.adapters[] | {name, found, last_sync, last_error}'
curl -N -s localhost:9120/api/events
```

Query parameters: `range` (`today`, `7d`, `30d`, `all`, `custom`), `from`,
`to` (RFC3339 or epoch), `harness`, `project`, `q`, `sort`
(`updated_at`, `started_at`, `total_tokens`, `title`), `limit` (max 200),
`offset`. Timestamps in JSON are Unix seconds.
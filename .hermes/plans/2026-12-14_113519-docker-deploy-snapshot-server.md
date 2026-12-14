# Deploy Harness Insights via Docker (server, browser access)

## Goal
Buat agar project Harness Insights dapat dideploy ke server via Docker dan diakses
lewat browser tanpa harus clone-repo / menyiapkan lingkungan build di sisi user.

## Current context / assumptions
- App Go + React; backend Go satu binary (`cmd/auditd`), frontend React di `web/`,
  hasil build frontend di-embed ke binary via `go:embed` (`internal/api/static/dist`).
- SQLite memakai `modernc.org/sqlite` (pure-Go, tanpa CGO) — lihat `go.mod:7` dan
  `internal/db/db.go` import `_ "modernc.org/sqlite"`. Dengan `CGO_ENABLED=0` binary
  statis, cocok untuk image minimal (scratch/alpine).
- `vite.config.ts`: `base: './'` (relatif) dan `build.outDir='../internal/api/static/dist'`
  — build sudah benar untuk disajikan dari sub-path/root; tidak perlu diubah.
- CLI flags (`main.go`): `--host` (default `127.0.0.1`, perlu `0.0.0.0` dalam container),
  `--port` (default 9120), `--db-path`, `--pricing`, `--no-watch`, `--once`.
- App lokal-first: membaca data Hermes/OpenCode/Claude dari FILE lokal (state.db,
  opencode.db, *.jsonl), bukan DB jaringan. KEPUTUSAN USER: di server, container HANYA
  menyajikan **snapshot `insights.db`** (sudah di-ingest dari mesin asal) + `pricing.json`;
  harness di server tidak tersedia → panel "Harness & Paths" tampil "not found" (perilaku
  sehat, tidak menggagalkan dashboard).
- KEPUTUSAN USER: akses lewat browser memakai **HTTP polos tanpa auth** (internal /
  LAN-trusted saja), sesuai sifat asli aplikasi. Jangan menambah login/reverse-proxy auth
  dalam scope ini.
- AIGateway base sudah di-var `aigatewayBase = "http://10.30.103.19:4000"` (uf `internal/api/
  aigateway.go`). Dari container, jika IP itu tidak dapat dijangkau server, kartu Actual Cost
  & Models menampilkan jalur error (bukan blank) — penurunan wajar, TIDAK perlu ubah kode klaim.
- `docs/user-manual.md` dan `README.md` sudah bagus; perlu bagian deploy Docker.
- Tidak ada Dockerfile/.dockerignore/docker-compose sama sekali sekarang.
- Kebijakan DB: tidak ada DDL/DML oleh agent; seluruh pekerjaan ini hanya menambah file
  config/CI-tekstual + dokumentasi, tidak menyentuh schema.

## Architecture / proposed approach
1. Tambahkan Dockerfile multi-stage (Stage1: build frontend dengan `node:22-alpine`;
   Stage2: build Go `CGO_ENABLED=0` dengan `golang:1.26-alpine`; Stage3/run: `scratch`
   atau `alpine` minimal berisi binary + tzdata + root CA, user non-root).
2. Tambahkan `.dockerignore` (tidak ikut membawa `bin/`, `dist/`, `.git`, `node_modules`,
   `.hermes`, `*.db`, `PRD.md`).
3. Tambahkan `docker-compose.yml` (port 9120, volume host `./data:/data`, restart policy,
   healthcheck `/api/health`) + file `deploy/config.example.json` mengarah ke `/data/*`.
4. Jalankan binary dalam container dengan `--host 0.0.0.0 --port 9120 --db-path /data/insights.db
   --pricing /data/pricing.json --no-watch` (data statis snapshot).
5. Preserve perilaku waktu lokal: tambah `import _ "time/tzdata"` di `main.go` agar zona waktu
   bekerja tanpa `TZ` host, dan set `TZ` env di image. (Perubahan 1-baris, tanpa ubah fitur.)
6. Dokumentasi: tambah bagian "Deployment (Docker)" di `README.md` (dan rujukan di
   `docs/user-manual.md`).
7. Verifikasi end-to-end: build image, jalankan container dengan snapshot `insights.db`,
   `curl /api/health`, browser probe, bersihkan.

---

## Task 1 — main.go: embed tzdata (preserve local time in container)
File: `cmd/auditd/main.go`

Ubah import blok — tambah blank import `_ "time/tzdata"` (setelah `"syscall"`):
```go
import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // embed IANA tzdata so local-time output works without host TZ
	...
)
```

Verifikasi:
```
go build ./...
go test ./... > /tmp/tz.log 2>&1; RC=$?; echo "rc=$RC"; if [ $RC -ne 0 ]; then cat /tmp/tz.log; fi
# expected: rc=0 (test pass)
gofmt -l cmd/auditd/main.go   # harus kosong
```
Commit:
```
git add cmd/auditd/main.go
git commit -m "main: embed tzdata for container local-time"
```

## Task 2 — .dockerignore
File: `.dockerignore` (BARU, di root repo)
```
# Build/local outputs
/bin/
/dist/
/web/node_modules/
/web/dist/
PRD.md

# VCS / agent scratch
.git/
.gitignore
.hermes/

# Data & secrets (snapshot lives outside the image)
*.db
*.db-wal
*.db-shm
*.db-journal
*.sqlite*
*.log
.env*
*.key
*.pem
credentials/
secrets/

# OS junk
.DS_Store
Thumbs.db
.idea/
.vscode/
```
Verifikasi: `docker build` (Task 3) berhasil tanpa membawa artefak besar; cek `docker build
--progress=plain . 2>&1 | grep -i "COPY .\." | head` tidak menunjukkan `bin/`.

## Task 3 — Dockerfile (multi-stage)
File: `Dockerfile` (BARU, root)
```dockerfile
# syntax=docker/dockerfile:1

# ---- Stage 1: build frontend ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build   # writes to ../internal/api/static/dist (per vite.config.ts)

# ---- Stage 2: build Go binary (static, pure-Go sqlite) ----
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod
COPY go.mod go.sum ./
RUN go mod download
# Bring the built frontend so go:embed picks it up:
COPY --from=web /src/internal/api/static/dist ./internal/api/static/dist
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/agent-context-insights ./cmd/auditd

# ---- Stage 3: runtime (minimal) ----
FROM alpine:3.20
# tzdata for correct local-time output; ca-certificates for any HTTPS call.
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 app
COPY --from=build /out/agent-context-insights /app/agent-context-insights
ENV TZ=Asia/Jakarta \
    AGENT_CONTEXT_INSIGHTS_DB=/data/insights.db \
    AGENT_CONTEXT_INSIGHTS_PRICING=/data/pricing.json \
    AGENT_CONTEXT_INSIGHTS_PORT=9120
WORKDIR /data
USER app
EXPOSE 9120
# Snapshot server: sync once at startup (safe/idempotent), then serve; no watcher.
CMD ["/app/agent-context-insights", "--host", "0.0.0.0", "--port", "9120", "--db-path", "/data/insights.db", "--pricing", "/data/pricing.json", "--no-watch"]
```
Catatan kompatibilitas: `--port` juga ditetapkan env; flag CLI menang (precedence CLI > env >
config). `--no-watch` membuat `coord.SyncAll` sekali lalu menyajikan — tanpa file harness,
adapter memberi "not found", DB snapshot tidak diubah (read-only). `USER app` non-root,
`WORKDIR /data` agar default paths relatif tepat.

Verifikasi:
```
docker build -t harness-insights:dev .
# expected: build sukses, stage 3 image kecil; exit 0
```

## Task 4 — docker-compose + sample config
File: `docker-compose.yml` (BARU, root)
```yaml
services:
  harness-insights:
    build: .
    image: harness-insights:latest
    container_name: harness-insights
    user: "10001:10001"
    ports:
      - "9120:9120"
    volumes:
      - ./data:/data
    restart: unless-stopped
    environment:
      - TZ=Asia/Jakarta
    healthcheck:
      test: ["CMD", "wget", "-q", "-O-", "http://127.0.0.1:9120/api/health"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 10s
```
File: `deploy/config.example.json` (BARU) — kerangka konfigurasi opsional (db/pricing/dir
harness kosong = auto-detect; di server snapshot, harness sengaja tidak diset):
```json
{
  "port": 9120,
  "db_path": "/data/insights.db",
  "pricing_path": "/data/pricing.json",
  "debounce_ms": 500,
  "hermes": { "path": "", "enabled": true },
  "opencode": { "path": "", "enabled": true },
  "claude": { "path": "", "enabled": true }
}
```
Catatan: `config.example.json` identik dengan default; disertakan agar deployer tahu
bahwa path data diarahkan ke `/data/`. (Tidak wajib dipakai; CMD di Dockerfile sudah
men-set flag yang sama.)

Verifikasi:
```
docker compose config   # harus sukses, tanpa warning; tampilkan service harness-insights
```

## Task 5 — Makefile targets (opsional tapi direkomendasikan)
File: `Makefile` — tambahkan target di akhir file:
```make
.PHONY: docker docker-run docker-down

docker:            ## build the Docker image
	docker build -t harness-insights:latest .

docker-run:        ## run the container (mounts ./data, port 9120)
	docker compose up -d

docker-down:       ## stop & remove the container (volumes stay)
	docker compose down
```
Verifikasi:
```
make docker && make docker-run && docker compose ps
# expected: container "harness-insights" running/healthy (or Up/starting)
```

## Task 6 — Dokumentasi deploy Docker
File: `README.md` (tambah bagian; jangan hapus konten yang ada) dan rujukan di
`docs/user-manual.md`.

Di README setelah bagian "Accessing from a phone..." tambahkan:
```markdown
## Deployment (Docker)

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
```
Di `docs/user-manual.md`, tambahkan satu baris rujukan di bagian awal (setelah "## 1. Quick
start") atau akhir §2:
```
> Docker deployment (server, browser access only) is described in README →
> "Deployment (Docker)". It serves a snapshot of `insights.db` and pricing.
```
Verifikasi: `git diff -- README.md docs/user-manual.md` menampilkan hanya penambahan.

## Task 7 — Verifikasi end-to-end (build + run + browser)
1. `make test` → `ok` (tidak regresi).
2. `make docker` → image `harness-insights` terbentuk.
3. Siapkan snapshot: `mkdir -p /tmp/hi-data && cp ~/.agent-context-insights/insights.db /tmp/hi-data/`
   dan jalankan container ad-hoc (tanpa mengubah `./data` di repo):
   ```
   docker run -d --rm --name hi-probe -p 9132:9120 \
     -v /tmp/hi-data:/data \
     -e TZ=Asia/Jakarta \
     harness-insights:latest
   ```
   Tunggu sehat:
   ```
   for i in $(seq 1 15); do sleep 1; docker exec hi-probe wget -q -O- http://127.0.0.1:9120/api/health 2>/dev/null && break; done
   # expected: {"adapters":N,"events":..,"ok":true,...}
   ```
4. Browser probe (ego-browser): buka `http://127.0.0.1:9132/`; reload; pastikan Overview v2
   render (h1 "Harness Insights", KPI row, chart), tab Models & Pricing tidak blank, kolom
   No. + prefix `$` tampil, dan panel "Harness & Paths" menampilkan `not found`/`path not
   configured` (perilaku sehat snapshot).
5. API check: `curl -s http://127.0.0.1:9132/api/health` `{"ok":true}`; `curl -s
   "http://127.0.0.1:9132/api/overview-v2?range=7d" | python3 -m json.tool` sukses decode.
6. Cleanup: `docker stop hi-probe`, `rm -rf /tmp/hi-data`, hapus script/snapshot probe,
   finish task space browser.
7. Commit (jangan chaining commit di belakang piped test):
   ```
   git add Dockerfile .dockerignore docker-compose.yml deploy/config.example.json Makefile README.md docs/user-manual.md cmd/auditd/main.go
   git commit -m "docker: multi-stage image + compose + deploy docs (snapshot server)"
   ```
   (Jika Task 1 sudah commit terpisah, git add hanya file Docker/deploy/docs.)
8. Push atas persetujuan user: `git push origin main`; verifikasi `git log --oneline -1`
   dan `git status` clean.

---

## Tests / validation
- Task 1: `go test ./...` rc=0 + gofmt bersih (TDD-lite untuk perubahan Go).
- Task 3: `docker build` berhasil.
- Task 4: `docker compose config` valid.
- Task 7: `make test`, `docker run` sehat (`/api/health` `ok:true`), browser render benar,
  panel Harness & Paths tampil "not found" (diharapkan untuk mode snapshot), cleanup tuntas.

## Risks, tradeoffs, and open questions
- Risk: `go:embed` hanya menyemat dist saat build; pastikan stage web benar-benar menulis
  `internal/api/static/dist` SEBELUM `go build` (Task 3 sudah urut COPY --from=web sebelum
  COPY . dan build). Jika salah urut, binary menyemat dist lama/stale.
- Risk: base image minimal kehilangan zona waktu/CA → ditangani `time/tzdata` + apk
  tzdata/ca-certificates + `TZ=Asia/Jakarta` (ubah sesuai server).
- Risk: port 9120 bisa bentrok di host → compose & contoh memakai 9120; doc menyarankan
  ganti bila perlu.
- Tradeoff: mode "snapshot" berarti tidak ada ingest live di server; Harness & Paths hanya
  "not found". Ini sesuai keputusan user (server hanya menampilkan data yang sudah di-ingest).
- Tradeoff: HTTP tanpa auth — hanya untuk LAN/internal tepercaya; dokumentasikan batas ini.
- Open question (tidak mengubah kode dalam scope): jika di masa depan mau ingest live di
  server, perlu mount direktori data harness (Hermes/OpenCode/Claude) read-only → extension
  terpisah.
- Verifikasi CI: image dibangun di Task 3; tidak menambahkan workflow CI (out of scope).
- Docker tersedia? Asumsikan ya di server/dev machine; jika `docker` belum ada, installer
  dulu (di luar scope file project).

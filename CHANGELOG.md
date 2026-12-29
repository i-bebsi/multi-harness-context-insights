# Changelog

All notable changes to this project.

## [Unreleased]

### Added
- DeepSeek Harness (`dsh`) as the fourth source (read-only zstd `session.v4.jsonl`).
- Models tab: Models / Model Usage / Key info cards, Spend logs (paged, filterable), Pricing table with CSV download/upload for the pricing-manager alias.
- Info & Istilah modal generated at build time from `docs/info-istilah.md`; `/public/` download for the macOS `.dmg`.
- "Cara mengakses" split into 4 subsections + macOS quarantine (unsigned app) note.

### Changed
- API: `/api/overview` is now the single overview endpoint — the former `/api/overview-v2` payload (KPIs, token/timing stats, daily, heatmap, by-harness/by-project, top tools/commands + summaries, skills, recent sessions) was merged into it and the `/api/overview-v2` route was removed; the frontend fetches `/api/overview` only.
- Docs: clone URL `https://gitlab-cloud.uii.ac.id/core/harness-insights.git` in Info modal (Akses lokal, Deploy docker) and user manual; "Akses server" simplified (VPN + `http://10.30.101.69:9120/`); user manual API note for the merged endpoint.

### Fixed
- API Key KPI value stays on one line (font auto-shrinks to fit the alias).

## [1.0.0] - 2026-12-14

### Added
- Initial release: unified observability for Hermes, OpenCode and Claude Code.
- Overview dashboard (KPI, charts, panels), pricing and models views, info/terms modal.
- Docker deployment (snapshot mode) and Tauri desktop installer (macOS .dmg; Windows NSIS target configured).
- Canonical build (`scripts/build-app.sh`), single version source (`VERSION`), and `/api/version`.

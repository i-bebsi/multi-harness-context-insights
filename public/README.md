# public/

Folder untuk file yang dijangkau browser lewat `http://<host>:9120/public/<file>`
(terutama "Akses server"/LAN). Saat ini dipakai untuk artefak build macOS,
misalnya `HarnessInsights-macos.dmg`.

- Letakkan file di sini (mis. `HarnessInsights-macos.dmg`), lalu unduh lewat
  modal "Info & Istilah" → "Cara mengakses" → "Download macOS", atau langsung
  `http://<host>:9120/public/HarnessInsights-macos.dmg`.
- Folder ini dibaca dari disk (bukan di-embed), jadi file bisa diganti/rebuild
  tanpa rebuild binary — cukup restart server.
- Default lokasi: `./public` (relative cwd). Ganti via flag `--public-dir <path>`.

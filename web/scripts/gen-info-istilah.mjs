#!/usr/bin/env node
// Build-time converter: docs/info-istilah.md -> web/src/info-istilah.generated.ts
// The .md is the single source of truth for the "Info & Istilah" modal. This
// script turns it into a typed content model (headings, paragraphs, ordered/
// unordered lists, 2-column tables, and inline **bold**/`code`/*em* markup) so
// InfoModal.tsx can render data-driven content without a runtime markdown
// parser. Run via `npm run build` (prebuild) or directly with node.
import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const scriptDir = dirname(fileURLToPath(import.meta.url))
const repoRoot = resolve(scriptDir, '../..')
const SRC = resolve(repoRoot, 'docs/info-istilah.md')
const OUT = resolve(repoRoot, 'web/src/info-istilah.generated.ts')

// Inline markers: **bold** (priority), `code` (atomic), *em*.
export function parseInline(s) {
  const out = []
  let buf = ''
  let i = 0
  const flush = () => {
    if (buf) {
      out.push({ t: 'text', v: buf })
      buf = ''
    }
  }
  while (i < s.length) {
    if (s[i] === '`') {
      const end = s.indexOf('`', i + 1)
      if (end !== -1) {
        flush()
        out.push({ t: 'code', v: s.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }
    if (s.startsWith('**', i)) {
      const end = s.indexOf('**', i + 2)
      if (end !== -1) {
        flush()
        out.push({ t: 'b', v: s.slice(i + 2, end) })
        i = end + 2
        continue
      }
    }
    if (s[i] === '*') {
      const end = s.indexOf('*', i + 1)
      if (end !== -1) {
        flush()
        out.push({ t: 'em', v: s.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }
    if (s[i] === '[') {
      const close = s.indexOf('](', i)
      if (close !== -1) {
        const urlEnd = s.indexOf(')', close + 2)
        if (urlEnd !== -1) {
          flush()
          out.push({ t: 'link', v: s.slice(i + 1, close), href: s.slice(close + 2, urlEnd) })
          i = urlEnd + 1
          continue
        }
      }
    }
    buf += s[i]
    i++
  }
  flush()
  return out
}

const isTable = (l) => l.trim().startsWith('|')
const isBullet = (l) => /^\s*-\s+/.test(l)
const isOrdered = (l) => /^\s*\d+\.\s+/.test(l)

// Parse a line of a pipe table into cells (drops outer pipes).
function splitRow(line) {
  return line
    .trim()
    .replace(/^\|/, '')
    .replace(/\|$/, '')
    .split('|')
    .map((c) => c.trim())
}

export function parseMd(md) {
  const lines = md.split(/\r?\n/)
  let idx = 0
  const skipBlank = () => {
    while (idx < lines.length && lines[idx].trim() === '') idx++
  }

  skipBlank()
  if (!lines[idx].startsWith('# ')) throw new Error('missing top-level "# <title>" line')
  const title = lines[idx].slice(2).trim()
  idx++

  // Intro: paragraphs until the first "## " section or the footer marker.
  const introLines = []
  while (idx < lines.length && !lines[idx].startsWith('## ') && !lines[idx].startsWith('%%FOOTER%%')) {
    if (lines[idx].trim() !== '') introLines.push(lines[idx])
    idx++
  }
  const intro = parseInline(introLines.join(' ').trim())

  const sections = []
  let current = null
  let buf = []
  const flushBuf = () => {
    if (!current || buf.length === 0) return
    const first = buf[0]
    if (isTable(first)) {
      const rows = buf.filter((l) => isTable(l))
      // Drop header row + separator row; remaining rows are data.
      const data = rows.slice(2).map((r) => {
        const cells = splitRow(r)
        const term = cells[0] ?? ''
        const desc = cells[1] ?? ''
        return { term: parseInline(term), desc: parseInline(desc) }
      })
      current.blocks.push({ kind: 'table', rows: data })
    } else if (isBullet(first)) {
      current.blocks.push({ kind: 'ul', items: buf.map((l) => parseInline(l.replace(/^\s*-\s+/, ''))) })
    } else if (isOrdered(first)) {
      current.blocks.push({ kind: 'ol', items: buf.map((l) => parseInline(l.replace(/^\s*\d+\.\s+/, ''))) })
    } else {
      current.blocks.push({ kind: 'p', inlines: parseInline(buf.join(' ').trim()) })
    }
    buf = []
  }

  while (idx < lines.length) {
    const line = lines[idx]
    if (line.startsWith('%%FOOTER%%')) {
      flushBuf()
      idx++
      const footerLines = []
      while (idx < lines.length && lines[idx].trim() !== '') {
        footerLines.push(lines[idx])
        idx++
      }
      const footer = parseInline(footerLines.join(' ').trim())
      return { title, intro, sections, footer }
    }
    if (line.startsWith('### ')) {
      flushBuf()
      current.blocks.push({ kind: 'h3', text: parseInline(line.slice(4).trim()) })
      buf = []
      idx++
      continue
    }
    if (line.startsWith('## ')) {
      flushBuf()
      current = { heading: line.slice(3).trim(), blocks: [] }
      sections.push(current)
      idx++
      continue
    }
    if (line.trim() === '') {
      flushBuf()
      idx++
      continue
    }
    buf.push(line)
    idx++
  }
  flushBuf()
  throw new Error('missing %%FOOTER%% marker')
}

function main() {
  const md = readFileSync(SRC, 'utf8')
  const parsed = parseMd(md)
  const out = `// AUTO-GENERATED by web/scripts/gen-info-istilah.mjs from docs/info-istilah.md — do not edit by hand.
export type Inline = { t: 'text' | 'b' | 'code' | 'em' | 'link'; v: string; href?: string }
export type Rich = Inline[]
export type Block =
  | { kind: 'p'; inlines: Rich }
  | { kind: 'ul' | 'ol'; items: Rich[] }
  | { kind: 'table'; rows: { term: Rich; desc: Rich }[] }
  | { kind: 'h3'; text: Rich }
export type Section = { heading: string; blocks: Block[] }
export type InfoContent = { title: string; intro: Rich; sections: Section[]; footer: Rich }
export const infoContent = ${JSON.stringify(parsed, null, 2)} as unknown as InfoContent
`
  writeFileSync(OUT, out, 'utf8')
  const nTables = parsed.sections.reduce((n, s) => n + s.blocks.filter((b) => b.kind === 'table').length, 0)
  const nRows = parsed.sections.reduce(
    (n, s) => n + s.blocks.filter((b) => b.kind === 'table').reduce((m, b) => m + b.rows.length, 0),
    0,
  )
  console.log(`gen-info-istilah: ${parsed.sections.length} sections, ${nTables} tables (${nRows} rows), ${md.length} md chars -> ${OUT}`)
}

// Run the CLI when executed directly (not when imported by tests).
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main()
}

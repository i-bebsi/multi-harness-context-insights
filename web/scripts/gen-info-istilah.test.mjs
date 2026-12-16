import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseInline, parseMd } from './gen-info-istilah.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const realMd = readFileSync(resolve(here, '../../docs/info-istilah.md'), 'utf8')

test('parseInline: bold/code/em and code with triple asterisks stays atomic', () => {
  assert.deepEqual(parseInline('a **b** c'), [
    { t: 'text', v: 'a ' },
    { t: 'b', v: 'b' },
    { t: 'text', v: ' c' },
  ])
  assert.deepEqual(parseInline('use `code` here'), [
    { t: 'text', v: 'use ' },
    { t: 'code', v: 'code' },
    { t: 'text', v: ' here' },
  ])
  assert.deepEqual(parseInline('this *em* works'), [
    { t: 'text', v: 'this ' },
    { t: 'em', v: 'em' },
    { t: 'text', v: ' works' },
  ])
  // Triple asterisks inside a code span must not be read as bold/em delimiters.
  assert.deepEqual(parseInline('header `Authorization: ***` dan done'), [
    { t: 'text', v: 'header ' },
    { t: 'code', v: 'Authorization: ***' },
    { t: 'text', v: ' dan done' },
  ])
  assert.deepEqual(parseInline('see [docs](https://example.com/a) now'), [
    { t: 'text', v: 'see ' },
    { t: 'link', v: 'docs', href: 'https://example.com/a' },
    { t: 'text', v: ' now' },
  ])
})

test('parseMd: title/intro/sections/footer + prose, lists and tables', () => {
  const md = [
    '# My Doc',
    '',
    'Intro with {{version}} here.',
    '',
    '## Section A',
    '',
    'Prose paragraph.',
    '',
    '- one',
    '- two',
    '',
    '## Section B',
    '',
    '| A | B |',
    '| --- | --- |',
    '| r1c1 | r1c2 |',
    '| r2c1 | r2c2 |',
    '',
    '%%FOOTER%%',
    'Footer text.',
  ].join('\n')
  const c = parseMd(md)
  assert.equal(c.title, 'My Doc')
  assert.deepEqual(c.intro, [{ t: 'text', v: 'Intro with {{version}} here.' }])
  assert.equal(c.sections.length, 2)
  const a = c.sections[0]
  assert.equal(a.heading, 'Section A')
  assert.deepEqual(a.blocks[0], { kind: 'p', inlines: [{ t: 'text', v: 'Prose paragraph.' }] })
  assert.deepEqual(a.blocks[1], {
    kind: 'ul',
    items: [
      [{ t: 'text', v: 'one' }],
      [{ t: 'text', v: 'two' }],
    ],
  })
  const b = c.sections[1]
  assert.equal(b.heading, 'Section B')
  assert.equal(b.blocks.length, 1)
  assert.equal(b.blocks[0].kind, 'table')
  assert.equal(b.blocks[0].rows.length, 2)
  assert.deepEqual(b.blocks[0].rows[1], {
    term: [{ t: 'text', v: 'r2c1' }],
    desc: [{ t: 'text', v: 'r2c2' }],
  })
  assert.deepEqual(c.footer, [{ t: 'text', v: 'Footer text.' }])
})

test('parseMd: ### subsection becomes an h3 block inside the current section', () => {
  const md = [
    '# Doc',
    '',
    'Intro.',
    '',
    '## Section A',
    '',
    'Lead paragraph.',
    '',
    '### Subsection 1',
    'Body for subsection 1.',
    '',
    '### Subsection 2',
    'Body for subsection 2.',
    '',
    '## Section B',
    '',
    'Other section.',
    '',
    '%%FOOTER%%',
    'Footer.',
  ].join('\n')
  const c = parseMd(md)
  assert.equal(c.sections.length, 2)
  const a = c.sections[0]
  assert.equal(a.heading, 'Section A')
  assert.equal(a.blocks.length, 5) // lead p, h3 sub1, p body1, h3 sub2, p body2
  assert.equal(a.blocks[0].kind, 'p')
  assert.equal(a.blocks[1].kind, 'h3')
  assert.equal(a.blocks[1].text[0].v, 'Subsection 1')
  assert.equal(a.blocks[2].kind, 'p')
  assert.equal(a.blocks[2].inlines[0].v, 'Body for subsection 1.')
  assert.equal(a.blocks[3].kind, 'h3')
  assert.equal(a.blocks[3].text[0].v, 'Subsection 2')
  assert.equal(a.blocks[4].kind, 'p')
  assert.equal(a.blocks[4].inlines[0].v, 'Body for subsection 2.')
  assert.equal(c.sections[1].blocks[0].kind, 'p')
})

test('parseMd: real info-istilah.md yields 10 sections / 51 table rows / footer', () => {
  const c = parseMd(realMd)
  assert.equal(c.title, 'Harness Insights — Info & Istilah')
  assert.equal(c.sections.length, 10)
  // Intro carries the dynamic-version placeholder.
  const introText = c.intro.map((x) => x.v).join('')
  assert.ok(introText.includes('{{version}}'))
  const tables = c.sections.flatMap((s) => s.blocks.filter((b) => b.kind === 'table'))
  const rows = tables.reduce((n, t) => n + t.rows.length, 0)
  assert.equal(rows, 51, 'expected 51 table rows total')
  // Footer parsed.
  const footerText = c.footer.map((x) => x.v).join('')
  assert.ok(footerText.includes('docs/istilah-dan-definisi.md'))
  // Section headings sanity.
  const headings = c.sections.map((s) => s.heading)
  assert.ok(headings.includes('Konsep dasar'))
  assert.ok(headings.includes('FAQ singkat'))
  // "Cara mengakses" is divided into 4 ### subsections (h3 blocks).
  const cara = c.sections.find((s) => s.heading === 'Cara mengakses')
  assert.ok(cara, 'Cara mengakses section exists')
  const h3s = cara.blocks.filter((b) => b.kind === 'h3')
  assert.equal(h3s.length, 4)
  assert.deepEqual(
    h3s.map((h) => h.text[0].v),
    ['Akses server', 'Akses lokal', 'Deploy docker', 'Download macOS'],
  )
})

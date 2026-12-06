import assert from 'node:assert/strict'
import test from 'node:test'
import { joinFrontmatter, splitFrontmatter } from '../src/utils/frontmatter.ts'

test('leaves Markdown rules and Setext headings in the body', () => {
  for (const raw of [
    '# Title\n\n---\n\nText\n',
    '---\n\nText\n---\n\nMore\n',
    '\ufeff---\n\n# Title\n',
    '---\nThis is a heading\n---\n',
  ]) {
    const parsed = splitFrontmatter(raw)
    assert.equal(parsed.hasFrontmatter, false)
    assert.equal(joinFrontmatter(parsed, parsed.body), raw)
  }
})

test('reads YAML metadata and preserves all bytes on a body-only edit', () => {
  const header = '---\ntags: [wiki, "two, three"] # tags\nstatus: active\nupdated: 2026-12-06\ndate: 2026-12-05\nskills:\n  - editor\nsource: |\n  original source\ndistilled: false\n---\n'
  const parsed = splitFrontmatter(header + '\n# Title\n\n---\n')
  assert.equal(parsed.rawFrontmatter, header)
  assert.deepEqual(parsed.meta, {
    tags: ['wiki', 'two, three'], status: 'active', updated: '2026-12-06', date: '2026-12-05',
  })
  assert.equal(joinFrontmatter(parsed, '# Changed\n', { ...parsed.meta }), header + '# Changed\n')
})

test('patches only a flow value and inserts missing fields safely', () => {
  const raw = '---\ns: &reference [keep, these]\ntags: [old] # keep this comment\nsource: *reference\n---'
  const parsed = splitFrontmatter(raw)
  assert.equal(joinFrontmatter(parsed, '', { tags: ['new, tag'], status: 'yes: maybe' }),
    '---\ns: &reference [keep, these]\ntags: ["new, tag"] # keep this comment\nsource: *reference\nstatus: "yes: maybe"\n---')
  assert.equal(joinFrontmatter(parsed, 'Body'), raw + '\nBody')
})

test('preserves BOM, CRLF and comments around block tags', () => {
  const raw = '\ufeff---\r\ntags: # collections\r\n  - old\r\n# source metadata\r\nsource: \'abc\'\r\n---\r\nBody\r\n'
  const parsed = splitFrontmatter(raw)
  assert.equal(parsed.leadingBom, true)
  assert.equal(parsed.eol, '\r\n')
  assert.deepEqual(parsed.meta.tags, ['old'])
  assert.equal(joinFrontmatter(parsed, 'Changed\n', { tags: ['new', '中文'] }),
    '\ufeff---\r\ntags: # collections\r\n  - "new"\r\n  - "中文"\r\n# source metadata\r\nsource: \'abc\'\r\n---\r\nChanged\r\n')
  assert.deepEqual(splitFrontmatter(joinFrontmatter(parsed, parsed.body, { tags: [] })).meta.tags, [])
  assert.equal(joinFrontmatter(parsed, parsed.body), raw)
})

test('creates a header only when an editable property changes', () => {
  const parsed = splitFrontmatter('# Title\r\n')
  assert.equal(joinFrontmatter(parsed, parsed.body, { tags: [], status: '' }), '# Title\r\n')
  assert.equal(joinFrontmatter(parsed, parsed.body, { tags: ['new'] }), '---\r\ntags: ["new"]\r\n---\r\n# Title\r\n')
})

test('updates status while preserving an adjacent unknown top-level field', () => {
  const source = '---\nstatus: >-\n  needs review\nupdated: 2026-12-06\n---\n'
  const parsed = splitFrontmatter(source)
  assert.equal(parsed.meta.status, 'needs review')
  assert.equal(joinFrontmatter(parsed, '', { status: 'done' }), '---\nstatus: "done"\nupdated: 2026-12-06\n---\n')
})

test('preserves a frontmatter mapping with warning-only YAML tags', () => {
  const raw = '---\nskill: !custom editor\ntags:\n  - note\n---\n# Document\n'
  const parsed = splitFrontmatter(raw)
  assert.equal(parsed.hasFrontmatter, true)
  assert.equal(joinFrontmatter(parsed, parsed.body, { status: 'draft' }), raw.replace('\n---\n', '\nstatus: "draft"\n---\n'))
})

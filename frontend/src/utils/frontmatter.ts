import { isMap, isNode, isScalar, isSeq, parseDocument } from 'yaml'

export interface EditableMeta {
  tags: string[]
  status: string
}

export interface ParsedMarkdown {
  hasFrontmatter: boolean
  rawFrontmatter: string
  meta: EditableMeta & { updated: string; date: string }
  body: string
  eol: '\n' | '\r\n'
  leadingBom: boolean
}

const openingFence = /^---[ \t]*\r?\n/
const closingFence = /^---[ \t]*(?:\r?\n|$)/m

function headerParts(header: string) {
  const start = header.match(openingFence)?.[0].length ?? 0
  const rest = header.slice(start)
  const end = rest.match(closingFence)?.index ?? rest.length
  const yaml = rest.slice(0, end)
  return { opening: header.slice(0, start), yaml, closing: rest.slice(end) }
}

function scalarText(value: unknown): string {
  if (typeof value === 'string') return value
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return ''
}

export function splitFrontmatter(raw: string): ParsedMarkdown {
  const leadingBom = raw.startsWith('\ufeff')
  const text = leadingBom ? raw.slice(1) : raw
  const eol = text.match(/\r?\n/)?.[0] === '\r\n' ? '\r\n' : '\n'
  const empty = {
    hasFrontmatter: false, rawFrontmatter: '', body: text, eol, leadingBom,
    meta: { tags: [], status: '', updated: '', date: '' },
  } satisfies ParsedMarkdown
  if (!openingFence.test(text)) return empty
  const { opening, yaml, closing } = headerParts(text)
  if (!closing) return empty
  const document = parseDocument(yaml)
  if (document.errors.length || (document.contents !== null && !isMap(document.contents))) return empty
  // Two delimiter lines with blank Markdown between them are horizontal rules.
  if (!document.contents && !yaml.includes('#') && yaml.length) return empty

  const tags = document.get('tags')
  const tagText = isSeq(tags) ? tags.items.map((node) => isScalar(node) ? scalarText(node.value) : '') :
    scalarText(tags).split(/[,，]/)
  const closingLine = closing.match(closingFence)![0]
  const rawFrontmatter = opening + yaml + closingLine
  return {
    hasFrontmatter: true, rawFrontmatter, body: text.slice(rawFrontmatter.length), eol, leadingBom,
    meta: {
      tags: tagText.map((tag) => tag.trim()).filter(Boolean),
      status: scalarText(document.get('status')),
      updated: scalarText(document.get('updated')),
      date: scalarText(document.get('date')),
    },
  }
}

function patchHeader(header: string, changes: [keyof EditableMeta, string | string[]][], eol: string) {
  const { opening, yaml, closing } = headerParts(header)
  const document = parseDocument(yaml)
  const edits: { start: number; end: number; text: string }[] = []
  const additions: string[] = []
  for (const [key, next] of changes) {
    const value = document.get(key, true)
    const replacement = Array.isArray(next) ? '[' + next.map((tag) => JSON.stringify(tag)).join(', ') + ']' : JSON.stringify(next)
    if (!isNode(value) || !value.range) {
      additions.push(key + ': ' + replacement)
      continue
    }
    const [start, end] = value.range
    let text = replacement
    if (Array.isArray(next) && isSeq(value) && !value.flow) {
      const indent = start - (yaml.lastIndexOf('\n', start - 1) + 1)
      if (next.length) {
        text = next.map((tag) => '- ' + JSON.stringify(tag)).join(eol + ' '.repeat(indent))
      } else if (!indent) {
        text = '  ' + text
      }
    }
    // Block YAML values include the final line break in their range.
    if (yaml.slice(start, end).endsWith('\n')) text += eol
    if (start === end && yaml[start - 1] === ':') text = ' ' + text
    if (start === end && yaml[start] === '#') text += ' '
    edits.push({ start, end, text })
  }
  if (additions.length) {
    const root = document.contents
    if (isMap(root) && root.flow && root.range) {
      const start = root.range[0] + 1
      edits.push({ start, end: start, text: additions.join(', ') + (root.items.length ? ', ' : '') })
    } else {
      edits.push({ start: yaml.length, end: yaml.length, text: additions.join(eol) + eol })
    }
  }
  let patched = yaml
  for (const { start, end, text } of edits.sort((a, b) => b.start - a.start)) {
    patched = patched.slice(0, start) + text + patched.slice(end)
  }
  return opening + patched + closing
}

export function joinFrontmatter(parsed: ParsedMarkdown, nextBody: string, metaPatch?: Partial<EditableMeta>): string {
  const { eol, leadingBom, meta } = parsed
  const changes: [keyof EditableMeta, string | string[]][] = []
  const tags = metaPatch?.tags
  if (tags && (tags.length !== meta.tags.length || tags.some((tag, i) => tag !== meta.tags[i]))) changes.push(['tags', tags])
  if (metaPatch?.status !== undefined && metaPatch.status !== meta.status) changes.push(['status', metaPatch.status])

  let header = parsed.rawFrontmatter
  if (changes.length) header = patchHeader(header || `---${eol}---${eol}`, changes, eol)
  const body = nextBody === parsed.body ? nextBody : nextBody.replace(/\r?\n/g, eol)
  if (header && body && !header.endsWith('\n')) header += eol
  return (leadingBom ? '\ufeff' : '') + header + body
}

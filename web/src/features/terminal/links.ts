import type { IBufferLine, IDisposable, ILinkHandler, Terminal } from '@xterm/xterm'
import { api } from '../../api/client'
import { showToast } from '../../lib/toast'

export type LinkTarget = { kind: 'url'; url: string } | { kind: 'path'; path: string; line: number; col: number }

interface Found {
  start: number
  end: number
  target: LinkTarget
}

const urlRe = /https?:\/\/[^\s<>"'`]+/g
// A path starts with ~/ or ./, has a slash inside (a/b, /a/b), or is a file name with a line (a.go:12); any may end in :line[:col].
const pathRe =
  /(?:~|\.{1,2})\/(?:[\w.@+-]+\/)*[\w.@+-]+(?::\d+(?::\d+)?)?|\/?(?:[\w.@+-]+\/)+[\w.@+-]+(?::\d+(?::\d+)?)?|[\w@+-][\w.@+-]*\.\w+:\d+(?::\d+)?/g

function trimUrl(s: string): string {
  let out = s.replace(/[.,;:!?'"]+$/, '')
  // A closing bracket ends the URL unless the URL opened it.
  while (/[)\]}>]$/.test(out)) {
    const close = out.at(-1)
    const open = close === ')' ? '(' : close === ']' ? '[' : close === '}' ? '{' : '<'
    if (out.split(open).length >= out.split(close ?? '').length) break
    out = out.slice(0, -1).replace(/[.,;:!?'"]+$/, '')
  }
  return out
}

/** URLs and paths in one line of terminal text, by string index. */
export function findLinks(text: string): Found[] {
  const found: Found[] = []
  for (const m of text.matchAll(urlRe)) {
    const url = trimUrl(m[0])
    found.push({ start: m.index, end: m.index + url.length, target: { kind: 'url', url } })
  }
  for (const m of text.matchAll(pathRe)) {
    const pos = /^(.*?)(?::(\d+)(?::(\d+))?)?$/.exec(m[0])
    let path = pos?.[1] ?? m[0]
    let text = m[0]
    if (!pos?.[2]) {
      // A path that ends a sentence keeps its own dots only.
      path = path.replace(/\.+$/, '')
      text = path
    }
    const start = m.index
    const end = start + text.length
    if (found.some((f) => start < f.end && end > f.start)) continue
    if (path.endsWith('/') || /^[\d./~]+$/.test(path)) continue
    found.push({ start, end, target: { kind: 'path', path, line: Number(pos?.[2] ?? 0), col: Number(pos?.[3] ?? 0) } })
  }
  return found
}

/** A link from an OSC 8 hyperlink: web pages and file:// paths only. */
function fromUri(uri: string): LinkTarget | null {
  let u: URL
  try {
    u = new URL(uri)
  } catch {
    return null
  }
  if (u.protocol === 'http:' || u.protocol === 'https:') return { kind: 'url', url: u.href }
  if (u.protocol === 'file:') return { kind: 'path', path: decodeURIComponent(u.pathname), line: 0, col: 0 }
  return null
}

export function openLink(cardKey: string, t: LinkTarget) {
  if (t.kind === 'url') {
    window.open(t.url, '_blank', 'noopener,noreferrer')
    return
  }
  api(`/api/cards/${encodeURIComponent(cardKey)}/open-path`, {
    method: 'POST',
    body: JSON.stringify({ path: t.path, line: t.line, col: t.col }),
  }).catch((e: unknown) => showToast(e instanceof Error ? e.message : String(e), true))
}

/** The line's text with the cell column and width of every UTF-16 unit, so wide characters map to the right cells. */
function lineCells(line: IBufferLine, cols: number) {
  let text = ''
  const col: number[] = []
  const width: number[] = []
  for (let x = 0; x < cols; x++) {
    const cell = line.getCell(x)
    const w = cell?.getWidth() ?? 1
    if (w === 0) continue
    const chars = cell?.getChars() || ' '
    for (let k = 0; k < chars.length; k++) {
      col.push(x)
      width.push(w)
    }
    text += chars
  }
  return { text, col, width }
}

/** Cmd+click opens URLs and paths, both OSC 8 hyperlinks and plain text; a plain click still goes to the app. */
export function registerLinks(term: Terminal, open: (t: LinkTarget) => void): IDisposable {
  const handler: ILinkHandler = {
    allowNonHttpProtocols: true,
    activate: (e, uri) => {
      const t = e.metaKey ? fromUri(uri) : null
      if (t) open(t)
    },
  }
  term.options.linkHandler = handler
  return term.registerLinkProvider({
    provideLinks(y, callback) {
      const line = term.buffer.active.getLine(y - 1)
      if (!line) return callback(undefined)
      const { text, col, width } = lineCells(line, term.cols)
      const links = findLinks(text).map((f) => ({
        range: { start: { x: (col[f.start] ?? 0) + 1, y }, end: { x: (col[f.end - 1] ?? 0) + (width[f.end - 1] ?? 1), y } },
        text: text.slice(f.start, f.end),
        activate: (e: MouseEvent) => {
          if (e.metaKey) open(f.target)
        },
      }))
      callback(links.length > 0 ? links : undefined)
    },
  })
}

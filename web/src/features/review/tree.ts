import type { ReviewFile } from '../../api/types'

export type TreeRow =
  | { kind: 'dir'; path: string; name: string; depth: number; count: number }
  | { kind: 'file'; file: ReviewFile; name: string; depth: number; dir: string }

type Node = { dirs: Map<string, Node>; files: ReviewFile[] }

const newNode = (): Node => ({ dirs: new Map(), files: [] })
const countFiles = (n: Node): number => n.files.length + [...n.dirs.values()].reduce((s, d) => s + countFiles(d), 0)
const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1)

/** Rows of a folder tree over the changed files: folders before files, a folder holding only one folder merged into it. */
export function buildTree(files: ReviewFile[]): TreeRow[] {
  const root = newNode()
  for (const f of files) {
    let n = root
    for (const part of f.path.split('/').slice(0, -1)) {
      let next = n.dirs.get(part)
      if (!next) n.dirs.set(part, (next = newNode()))
      n = next
    }
    n.files.push(f)
  }
  const rows: TreeRow[] = []
  const walk = (n: Node, depth: number, prefix: string) => {
    for (const [name, child] of [...n.dirs].sort(([a], [b]) => a.localeCompare(b))) {
      let label = name
      let node = child
      while (node.files.length === 0 && node.dirs.size === 1) {
        const [k, c] = node.dirs.entries().next().value as [string, Node]
        label += '/' + k
        node = c
      }
      const path = prefix + label
      rows.push({ kind: 'dir', path, name: label, depth, count: countFiles(node) })
      walk(node, depth + 1, path + '/')
    }
    for (const f of [...n.files].sort((a, b) => baseName(a.path).localeCompare(baseName(b.path)))) {
      rows.push({ kind: 'file', file: f, name: baseName(f.path), depth, dir: prefix })
    }
  }
  walk(root, 0, '')
  return rows
}

/** Whether a row sits inside one of the collapsed folders. */
export function hiddenBy(row: TreeRow, collapsed: Set<string>): boolean {
  const own = row.kind === 'dir' ? row.path : row.dir.replace(/\/$/, '')
  for (const c of collapsed) {
    if (own.startsWith(c + '/') || (row.kind === 'file' && own === c)) return true
  }
  return false
}

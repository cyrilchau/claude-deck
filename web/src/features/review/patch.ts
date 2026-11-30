export type DiffLine =
  | { kind: 'hunk'; text: string }
  | { kind: 'meta'; text: string }
  | { kind: 'ctx' | 'add' | 'del'; text: string; old: number | null; new: number | null }

const hunkRE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/

/** Parses one file's unified diff; header lines before the first hunk are dropped. */
export function parsePatch(patch: string): DiffLine[] {
  const out: DiffLine[] = []
  let oldN = 0
  let newN = 0
  let inHunk = false
  const lines = patch.split('\n')
  if (lines[lines.length - 1] === '') lines.pop()
  for (const l of lines) {
    const m = hunkRE.exec(l)
    if (m) {
      inHunk = true
      oldN = Number(m[1])
      newN = Number(m[2])
      out.push({ kind: 'hunk', text: l })
      continue
    }
    if (!inHunk) continue
    switch (l[0]) {
      case '+':
        out.push({ kind: 'add', text: l.slice(1), old: null, new: newN++ })
        break
      case '-':
        out.push({ kind: 'del', text: l.slice(1), old: oldN++, new: null })
        break
      case '\\':
        out.push({ kind: 'meta', text: l })
        break
      default:
        out.push({ kind: 'ctx', text: l.slice(1), old: oldN++, new: newN++ })
    }
  }
  return out
}

/** Splits a path into its directory (with trailing slash) and base name. */
export function splitPath(p: string): [string, string] {
  const i = p.lastIndexOf('/')
  return i < 0 ? ['', p] : [p.slice(0, i + 1), p.slice(i + 1)]
}

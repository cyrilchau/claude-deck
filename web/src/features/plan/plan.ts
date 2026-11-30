export interface PlanComment {
  id: string
  /** 1-based line in the plan text. */
  line: number
  quote: string
  text: string
}

export type LineKind = 'h1' | 'h2' | 'h3' | 'li' | 'code' | 'fence' | 'table' | 'quote' | 'blank' | 'text'

export interface PlanLine {
  n: number
  text: string
  kind: LineKind
}

/** Splits the plan into lines with a light markdown kind; fenced blocks keep their raw text. */
export function planLines(plan: string): PlanLine[] {
  let inFence = false
  return plan.split('\n').map((text, i) => {
    const t = text.trim()
    let kind: LineKind
    if (t.startsWith('```')) {
      inFence = !inFence
      kind = 'fence'
    } else if (inFence) kind = 'code'
    else if (t === '') kind = 'blank'
    else if (/^#\s/.test(t)) kind = 'h1'
    else if (/^##\s/.test(t)) kind = 'h2'
    else if (/^#{3,6}\s/.test(t)) kind = 'h3'
    else if (/^([-*+]|\d+[.)])\s/.test(t)) kind = 'li'
    else if (t.startsWith('|')) kind = 'table'
    else if (t.startsWith('>')) kind = 'quote'
    else kind = 'text'
    return { n: i + 1, text, kind }
  })
}

/** A short stable hash so comments belong to one version of the plan. */
export function planHash(plan: string): string {
  let h = 5381
  for (let i = 0; i < plan.length; i++) h = ((h << 5) + h + plan.charCodeAt(i)) | 0
  return (h >>> 0).toString(36)
}

const quoteOf = (text: string) => {
  const t = text.trim()
  return t.length > 200 ? `${t.slice(0, 199)}…` : t
}

export function newComment(line: PlanLine, text: string): PlanComment {
  return { id: `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`, line: line.n, quote: quoteOf(line.text), text }
}

export function buildPlanMessage(comments: PlanComment[], general: string): string {
  const parts = ['Feedback on the plan:']
  for (const c of [...comments].sort((a, b) => a.line - b.line)) parts.push(`> ${c.quote}\n${c.text.trim()}`)
  if (general.trim()) parts.push(general.trim())
  return parts.join('\n\n')
}

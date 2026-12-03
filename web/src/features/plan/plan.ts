export interface PlanComment {
  id: string
  /** 1-based source line of the block the comment belongs to. */
  line: number
  /** `line:column` of that block's start; absent on comments saved before the plan was rendered as markdown. */
  at?: string
  quote: string
  text: string
}

/** A short stable hash so comments belong to one version of the plan. */
export function planHash(plan: string): string {
  let h = 5381
  for (let i = 0; i < plan.length; i++) h = ((h << 5) + h + plan.charCodeAt(i)) | 0
  return (h >>> 0).toString(36)
}

/** The quoted text on one line, cut to 200 characters. */
export const quoteOf = (text: string) => {
  const t = text.replace(/\s+/g, ' ').trim()
  return t.length > 200 ? `${t.slice(0, 199)}…` : t
}

export function newComment(line: number, at: string, quote: string, text: string): PlanComment {
  return { id: `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`, line, at, quote: quoteOf(quote), text }
}

export function buildPlanMessage(comments: PlanComment[], general: string): string {
  const parts = ['Feedback on the plan:']
  for (const c of [...comments].sort((a, b) => a.line - b.line)) parts.push(`> ${c.quote}\n${c.text.trim()}`)
  if (general.trim()) parts.push(general.trim())
  return parts.join('\n\n')
}

/** Shown under an account picker when the chosen account lacks the deck's hooks. */
export function NoHooksNote() {
  return (
    <span className="acct-warn">
      The deck can&apos;t follow sessions on this account until you run <span className="mono">claude-deck hooks install</span>.
    </span>
  )
}

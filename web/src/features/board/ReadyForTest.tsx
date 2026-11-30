import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, errorLines } from '../../api/client'
import { showToast } from '../../lib/toast'
import { moveOnBoard } from './moveCard'

const target = 'Ready for Test'

/** Moves a Developing ticket to Ready for Test in one click; the card jumps to Testing right away. */
export function ReadyForTest({ issueKey, className = 'btn sm' }: { issueKey: string; className?: string }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const run = async () => {
    setBusy(true)
    moveOnBoard(qc, issueKey, 'Testing', target)
    try {
      await api(`/api/cards/${encodeURIComponent(issueKey)}/status`, {
        method: 'POST',
        body: JSON.stringify({ status: target }),
      })
      showToast(`${issueKey} moved to ${target}`)
    } catch (e) {
      qc.invalidateQueries({ queryKey: ['board'] })
      showToast(`Couldn't move ${issueKey} to ${target}: ${errorLines(e).join(' · ')}`, true)
    } finally {
      setBusy(false)
      qc.invalidateQueries({ queryKey: ['card', issueKey] })
    }
  }
  return (
    <button className={className} disabled={busy} onClick={() => void run()} title={`Move ${issueKey} to ${target} in Jira`}>
      Ready for test
    </button>
  )
}

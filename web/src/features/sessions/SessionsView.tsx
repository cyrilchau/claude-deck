import { useState, type MouseEvent } from 'react'
import { api } from '../../api/client'
import { useSessions } from '../../api/queries'
import type { SessionRow } from '../../api/types'
import { useApplySession } from '../../api/useApplySession'
import { relAge } from '../../lib/time'
import { TerminalPane } from '../terminal/TerminalPane'

type Mode = 'tabs' | 'grid'

const activity = (s: SessionRow) => Date.parse(s.lastEventAt || s.startedAt) || 0

/** One row per card: the card's tmux session belongs to its most recently active session. */
function latestPerCard(list: SessionRow[]): SessionRow[] {
  const byCard = new Map<string, SessionRow>()
  for (const s of list) {
    const cur = byCard.get(s.cardKey)
    if (!cur || activity(s) > activity(cur)) byCard.set(s.cardKey, s)
  }
  return [...byCard.values()].sort((a, b) => b.startedAt.localeCompare(a.startedAt))
}

const dot = (s: SessionRow) => (s.status === 'waiting' ? 'var(--waiting-dot)' : 'var(--running)')

function stateLine(s: SessionRow): { cls: string; text: string } {
  switch (s.status) {
    case 'waiting':
      return { cls: 'waiting', text: `${s.detail || 'Waiting'} · ${relAge(s.lastEventAt || s.startedAt)}` }
    case 'done':
      return { cls: 'done', text: `Ended ${relAge(s.endedAt || s.lastEventAt)} ago` }
    default:
      return { cls: 'running', text: `${s.status === 'starting' ? 'Starting' : 'Running'} ${relAge(s.startedAt)}` }
  }
}

function Row({ s, on, onSelect }: { s: SessionRow; on: boolean; onSelect: () => void }) {
  const apply = useApplySession(s.cardKey)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const line = stateLine(s)
  const resume = async (e: MouseEvent) => {
    e.stopPropagation()
    onSelect()
    setBusy(true)
    setError(null)
    try {
      apply(await api<SessionRow>(`/api/sessions/${encodeURIComponent(s.id)}/resume`, { method: 'POST' }))
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div
      className={`sess-item${on ? ' on' : ''}`}
      role="button"
      tabIndex={0}
      onClick={onSelect}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          onSelect()
        }
      }}
    >
      <span className="key">{s.cardKey}</span>
      <div className="t">{s.summary || s.cardKey}</div>
      <div className={`s ${line.cls}`} title={s.detail || undefined}>
        <i />
        <span className="txt">{line.text}</span>
        {s.status === 'done' && (
          <>
            {' · '}
            <button className="link" onClick={resume} disabled={busy}>{busy ? 'Resuming…' : 'Resume'}</button>
          </>
        )}
      </div>
      {error && <div className="err">{error}</div>}
    </div>
  )
}

function Group({ title, rows, current, onSelect }: {
  title: string
  rows: SessionRow[]
  current: SessionRow | null
  onSelect: (key: string) => void
}) {
  if (rows.length === 0) return null
  return (
    <>
      <div className="sess-group">{title}</div>
      {rows.map((s) => (
        <Row key={s.cardKey} s={s} on={current?.cardKey === s.cardKey} onSelect={() => onSelect(s.cardKey)} />
      ))}
    </>
  )
}

export function SessionsView() {
  const sessions = useSessions()
  const [selected, setSelected] = useState<string | null>(null)
  const [mode, setMode] = useState<Mode>('tabs')

  const rows = latestPerCard(sessions.data ?? [])
  const waiting = rows.filter((s) => s.status === 'waiting')
  const running = rows.filter((s) => s.status === 'starting' || s.status === 'running')
  const ended = rows.filter((s) => s.status === 'done')
  const live = [...waiting, ...running]
  const current = rows.find((s) => s.cardKey === selected) ?? live[0] ?? ended[0] ?? null
  const single = mode === 'tabs' || current?.status === 'done'

  return (
    <div className="sess">
      <div className="sess-list">
        <div className="bar">
          <h1>Sessions<span>{rows.length}</span></h1>
        </div>
        {sessions.error && <div className="sess-group err">{sessions.error.message}</div>}
        <Group title="Needs you" rows={waiting} current={current} onSelect={setSelected} />
        <Group title="Running" rows={running} current={current} onSelect={setSelected} />
        <Group title="Ended" rows={ended} current={current} onSelect={setSelected} />
        {sessions.data && rows.length === 0 && <div className="sess-group">No sessions yet.</div>}
      </div>
      <div className="sess-main">
        <div className="stabs">
          {live.map((s) => (
            <button
              key={s.cardKey}
              className={`stab${single && current?.cardKey === s.cardKey ? ' on' : ''}`}
              onClick={() => {
                setSelected(s.cardKey)
                setMode('tabs')
              }}
            >
              <i style={{ background: dot(s) }} />
              {s.cardKey}
            </button>
          ))}
          <div className="seg">
            <button className={mode === 'tabs' ? 'on' : undefined} onClick={() => setMode('tabs')}>Tabs</button>
            <button className={mode === 'grid' ? 'on' : undefined} onClick={() => setMode('grid')}>Grid</button>
          </div>
        </div>
        {single ? (
          current ? (
            <div className="sess-one">
              <TerminalPane key={current.cardKey} cardKey={current.cardKey} session={current} />
            </div>
          ) : (
            <div className="sess-one">
              <div className="term-empty">
                <b>No sessions</b>
                <span>Execute a card from the board to start one.</span>
              </div>
            </div>
          )
        ) : (
          <div className="sgrid">
            {live.map((s) => (
              <div className="tile" key={s.cardKey}>
                <TerminalPane cardKey={s.cardKey} session={s} />
              </div>
            ))}
            {live.length === 0 && (
              <div className="tile">
                <div className="term-empty">
                  <b>No live sessions</b>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

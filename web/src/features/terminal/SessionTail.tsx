import { useEffect, useRef } from 'react'
import type { SessionTail as Tail } from '../../api/types'

/** The last messages of an ended session, scrolled to the end, so you can tell where it stopped. */
export function SessionTail({ tail, loading, error }: { tail: Tail | undefined; loading: boolean; error: string | null }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight
  }, [tail])

  if (error) return <div className="term-tail"><span className="err">{error}</span></div>
  if (loading || !tail) return <div className="term-tail"><span className="note">Loading the last messages…</span></div>
  if (!tail.started) {
    return (
      <div className="term-tail">
        <b>No conversation</b>
        <span className="note">This session never started a conversation, so there is nothing to resume.</span>
      </div>
    )
  }
  if (tail.messages.length === 0) return <div className="term-tail"><span className="note">No messages to show.</span></div>
  return (
    <div className="term-tail" ref={box}>
      {tail.messages.map((m, i) => (
        <div key={i} className={`msg ${m.role}`}>
          <div className="who">{m.role === 'user' ? 'You' : 'Claude'}</div>
          <div className="txt">{m.text}</div>
        </div>
      ))}
    </div>
  )
}

import { useState } from 'react'
import { AnimatePresence } from 'motion/react'
import * as m from 'motion/react-m'
import type { Session } from '../../api/types'
import { Icon } from '../../components/Icon'
import { RollingNumber } from '../../components/RollingNumber'
import { useConfig } from '../../api/queries'
import { Tag } from '../../components/Tag'
import { accountLabel } from '../../lib/workspace'
import { relAge } from '../../lib/time'
import { cardHref, planHref, sessionHref } from '../../lib/route'

/** A waiting session: a board ticket, or a chat that opens in the Sessions view. */
export interface Waiting {
  key: string
  summary: string
  session: Session
  chat: boolean
}

const ease = [0.2, 0.8, 0.2, 1] as const
// An inset shadow, not a background, so the flash never overrides the row's hover colour.
const flash = (a: number) => `inset 0 0 0 999px rgba(255, 246, 232, ${a})`

export function NeedsYou({ issues }: { issues: Waiting[] }) {
  const cfg = useConfig().data
  const n = issues.length
  const [seen, setSeen] = useState(n)
  const [rings, setRings] = useState(0)
  if (n !== seen) {
    setSeen(n)
    if (n > seen) setRings((r) => r + 1)
  }
  return (
    <AnimatePresence initial={false}>
      {n > 0 && (
        <m.div
          key="needs"
          className="needs"
          initial={{ opacity: 0, height: 0, marginBottom: 0 }}
          animate={{ opacity: 1, height: 'auto', marginBottom: 16 }}
          exit={{ opacity: 0, height: 0, marginBottom: 0 }}
          transition={{ duration: 0.3, ease }}
        >
          <header>
            <span key={rings} className={rings ? 'bell ring' : 'bell'}>
              <Icon name="bell" />
            </span>
            Needs you <RollingNumber className="n" value={n} />
          </header>
          <AnimatePresence initial={false}>
            {issues.map((is) => (
              <m.div
                className="need"
                key={is.key}
                layout="position"
                initial={{ opacity: 0, y: -8, boxShadow: flash(1) }}
                animate={{ opacity: 1, y: 0, boxShadow: flash(0) }}
                exit={{ opacity: 0, height: 0, paddingTop: 0, paddingBottom: 0 }}
                transition={{ duration: 0.35, ease, boxShadow: { duration: 1.4 } }}
              >
                {is.chat ? (
                  <span>
                    <Tag>
                      <Icon name="chat" size={12} />
                      Chat
                    </Tag>
                  </span>
                ) : (
                  <span className="key">{is.key}</span>
                )}
                <span className="title">{is.summary}</span>
                <span className="ask">{is.session.detail}</span>
                <span>
                  {is.session.workspaceId && <Tag>{is.session.workspaceId}</Tag>}{' '}
                  {is.session.accountId && accountLabel(cfg, is.session.accountId) && <Tag>{accountLabel(cfg, is.session.accountId)}</Tag>}
                </span>
                <span className="when">{relAge(is.session.startedAt)}</span>
                {is.session.planPending ? (
                  <a className="btn primary" href={planHref(is.key)}>
                    Review plan
                  </a>
                ) : (
                  <a className="btn" href={is.chat ? sessionHref(is.key) : cardHref(is.key)}>
                    Open
                  </a>
                )}
              </m.div>
            ))}
          </AnimatePresence>
        </m.div>
      )}
    </AnimatePresence>
  )
}

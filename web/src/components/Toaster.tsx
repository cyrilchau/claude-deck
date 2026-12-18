import { AnimatePresence } from 'motion/react'
import * as m from 'motion/react-m'
import { dismissToast, useToast } from '../lib/toast'
import { Icon } from './Icon'

export function Toaster() {
  const t = useToast()
  return (
    <AnimatePresence>
      {t && (
        <m.div
          key={t.id}
          className={t.error ? 'toast err' : 'toast'}
          role={t.error ? 'alert' : 'status'}
          initial={{ opacity: 0, y: 20, scale: 0.96 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          exit={{ opacity: 0, y: 8, transition: { duration: 0.15 } }}
          transition={{ type: 'spring', stiffness: 420, damping: 26 }}
        >
          {t.error ? <Icon name="x" size={14} color="var(--danger)" /> : <Icon name="done" size={14} color="var(--done)" />}
          <span>{t.text}</span>
          {t.error && (
            <button className="icon-btn sm" aria-label="Dismiss" onClick={dismissToast}>
              <Icon name="x" size={12} />
            </button>
          )}
        </m.div>
      )}
    </AnimatePresence>
  )
}

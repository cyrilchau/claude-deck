import { dismissToast, useToast } from '../lib/toast'
import { Icon } from './Icon'

export function Toaster() {
  const t = useToast()
  if (!t) return null
  return (
    <div key={t.id} className={t.error ? 'toast err' : 'toast'} role={t.error ? 'alert' : 'status'}>
      {t.error ? <Icon name="x" size={14} color="var(--danger)" /> : <Icon name="done" size={14} color="var(--done)" />}
      <span>{t.text}</span>
      {t.error && (
        <button className="icon-btn sm" aria-label="Dismiss" onClick={dismissToast}>
          <Icon name="x" size={12} />
        </button>
      )}
    </div>
  )
}

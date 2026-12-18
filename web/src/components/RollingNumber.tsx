import { AnimatePresence } from 'motion/react'
import * as m from 'motion/react-m'

export function RollingNumber({ value, className }: { value: number | string; className?: string }) {
  return (
    <span className={className ? `roll ${className}` : 'roll'}>
      <AnimatePresence initial={false} mode="popLayout">
        <m.span
          key={value}
          initial={{ y: '-80%', opacity: 0 }}
          animate={{ y: 0, opacity: 1 }}
          exit={{ y: '80%', opacity: 0 }}
          transition={{ duration: 0.28, ease: [0.2, 0.8, 0.2, 1] }}
        >
          {value}
        </m.span>
      </AnimatePresence>
    </span>
  )
}

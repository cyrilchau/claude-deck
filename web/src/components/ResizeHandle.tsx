import { useRef, type PointerEvent } from 'react'

/** A vertical drag handle: onDrag gets the pointer's x movement since pointerdown, done on release; double-click resets. */
export function ResizeHandle({ className, label, onDrag, onReset }: {
  className: string
  label: string
  onDrag: (dx: number, done: boolean) => void
  onReset: () => void
}) {
  const drag = useRef<{ x: number; moved: boolean } | null>(null)

  const end = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    drag.current = null
    document.body.classList.remove('resizing')
    if (d.moved) onDrag(e.clientX - d.x, true)
  }

  return (
    <div
      className={`rz ${className}`}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      title={`${label} (double-click to reset)`}
      onPointerDown={(e) => {
        if (e.button !== 0) return
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        drag.current = { x: e.clientX, moved: false }
        document.body.classList.add('resizing')
      }}
      onPointerMove={(e) => {
        const d = drag.current
        if (!d || e.clientX === d.x) return
        d.moved = true
        onDrag(e.clientX - d.x, false)
      }}
      onPointerUp={end}
      onPointerCancel={end}
      onDoubleClick={onReset}
    />
  )
}

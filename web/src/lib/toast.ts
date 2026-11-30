import { useSyncExternalStore } from 'react'

export interface Toast {
  id: number
  text: string
  error: boolean
}

let current: Toast | null = null
let timer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()

const emit = () => listeners.forEach((l) => l())

/** Shows one toast at a time; a new one replaces the old. */
export function showToast(text: string, error = false) {
  current = { id: Date.now(), text, error }
  clearTimeout(timer)
  timer = setTimeout(
    () => {
      current = null
      emit()
    },
    error ? 8000 : 4000,
  )
  emit()
}

export function dismissToast() {
  clearTimeout(timer)
  current = null
  emit()
}

function subscribe(cb: () => void) {
  listeners.add(cb)
  return () => listeners.delete(cb)
}

export const useToast = () => useSyncExternalStore(subscribe, () => current)

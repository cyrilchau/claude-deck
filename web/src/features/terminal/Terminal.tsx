import { useEffect, useRef } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import type { SessionStatus } from '../../api/types'
import { openLink, registerLinks } from './links'

export type TermState = 'connecting' | 'live' | 'nosession' | 'lost'

const noSessionCode = 4404
const backoff = [1000, 2000, 5000, 5000, 5000]
const font = '"Geist Mono", ui-monospace, monospace'

function wsURL(key: string) {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${window.location.host}/ws/term/${encodeURIComponent(key)}`
}

export function Terminal({ cardKey, status, onState }: {
  cardKey: string
  status: SessionStatus | null
  onState: (s: TermState) => void
}) {
  const host = useRef<HTMLDivElement>(null)
  const statusRef = useRef(status)
  const onStateRef = useRef(onState)
  useEffect(() => {
    statusRef.current = status
    onStateRef.current = onState
  })

  useEffect(() => {
    const el = host.current
    if (!el) return
    let disposed = false
    let ws: WebSocket | null = null
    let retry = 0
    let timer: number | undefined
    const enc = new TextEncoder()

    const term = new XTerm({
      fontFamily: font,
      fontSize: 12.5,
      lineHeight: 1.2,
      scrollback: 5000,
      cursorBlink: true,
      allowProposedApi: false,
      theme: {
        background: '#0E1015',
        foreground: '#D7DAE0',
        cursor: '#E8A15C',
        cursorAccent: '#0E1015',
        selectionBackground: '#2E3440',
      },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    const linkSub = registerLinks(term, (t) => openLink(cardKey, t))

    const sendSize = () => {
      if (ws?.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
      }
    }
    // The focused terminal sizes the shared tmux window; other viewers show filler.
    const sendFocus = () => {
      if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'focus' }))
    }
    // xterm follows every frame of a drag; tmux gets the size once it settles, so Claude redraws once.
    let sizeTimer = 0
    const refit = (now = false) => {
      if (disposed || el.clientWidth === 0 || el.clientHeight === 0) return
      try {
        fit.fit()
      } catch {
        return
      }
      window.clearTimeout(sizeTimer)
      if (now) sendSize()
      else sizeTimer = window.setTimeout(sendSize, 100)
    }

    const dataSub = term.onData((d) => {
      if (ws?.readyState === WebSocket.OPEN) ws.send(enc.encode(d))
    })
    // xterm sends a non-composing keyCode 229 insert from a setTimeout diff, after the IME's next backspaces, so send it here in order.
    let imeInsert = false
    const onInput = (ev: Event) => {
      if (!imeInsert || !(ev instanceof InputEvent)) return
      imeInsert = false
      if (ws?.readyState !== WebSocket.OPEN) return
      if (ev.inputType === 'insertText' && ev.data) ws.send(enc.encode(ev.data))
      else if (ev.inputType.startsWith('delete')) ws.send(enc.encode('\x7f'))
    }
    // xterm sends \r for Shift+Enter too; Claude Code reads \n (Ctrl+J) as a newline in any terminal, tmux included.
    term.attachCustomKeyEventHandler((ev) => {
      if (ev.type === 'keydown') {
        imeInsert = ev.keyCode === 229 && !ev.isComposing
        if (imeInsert) return false
      }
      if (ev.key !== 'Enter' || !ev.shiftKey || ev.ctrlKey || ev.altKey || ev.metaKey) return true
      if (ev.type === 'keydown' && ws?.readyState === WebSocket.OPEN) ws.send(enc.encode('\n'))
      ev.preventDefault()
      return false
    })
    const binSub = term.onBinary((d) => {
      if (ws?.readyState !== WebSocket.OPEN) return
      const b = new Uint8Array(d.length)
      for (let i = 0; i < d.length; i++) b[i] = d.charCodeAt(i) & 0xff
      ws.send(b)
    })

    const connect = () => {
      if (disposed) return
      onStateRef.current('connecting')
      const sock = new WebSocket(wsURL(cardKey))
      sock.binaryType = 'arraybuffer'
      ws = sock
      sock.onopen = () => {
        retry = 0
        onStateRef.current('live')
        refit(true)
        sendFocus()
      }
      sock.onmessage = (ev: MessageEvent<ArrayBuffer | string>) => {
        if (typeof ev.data === 'string') term.write(ev.data)
        else term.write(new Uint8Array(ev.data))
      }
      sock.onclose = (ev) => {
        if (disposed || ws !== sock) return
        ws = null
        if (ev.code === noSessionCode) {
          onStateRef.current('nosession')
          return
        }
        if (statusRef.current === 'done') {
          onStateRef.current('nosession')
          return
        }
        const delay = backoff[retry]
        if (delay === undefined) {
          onStateRef.current('lost')
          return
        }
        retry++
        onStateRef.current('connecting')
        timer = window.setTimeout(connect, delay)
      }
    }

    const ro = new ResizeObserver(() => refit())

    // Measure cells with Geist Mono loaded, or xterm keeps the fallback font's metrics.
    document.fonts
      .load(`400 12.5px ${font}`)
      .catch(() => undefined)
      .then(() => {
        if (disposed) return
        term.open(el)
        term.textarea?.addEventListener('focus', sendFocus)
        term.textarea?.addEventListener('input', onInput)
        refit()
        ro.observe(el)
        connect()
      })

    return () => {
      disposed = true
      window.clearTimeout(timer)
      window.clearTimeout(sizeTimer)
      ro.disconnect()
      term.textarea?.removeEventListener('focus', sendFocus)
      term.textarea?.removeEventListener('input', onInput)
      dataSub.dispose()
      binSub.dispose()
      linkSub.dispose()
      if (ws) {
        ws.onclose = null
        ws.close()
        ws = null
      }
      term.dispose()
    }
  }, [cardKey])

  return <div className="term-host" ref={host} />
}

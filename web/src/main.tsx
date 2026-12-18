import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LazyMotion, MotionConfig, domMax } from 'motion/react'
import App from './App'
import { DECK_STOPPED } from './lib/stopped'
import '@fontsource/geist/400.css'
import '@fontsource/geist/500.css'
import '@fontsource/geist/600.css'
import '@fontsource/geist-mono/400.css'
import '@fontsource/geist-mono/500.css'
import './styles/tokens.css'
import './styles/app.css'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
})

const container = document.getElementById('root')!
const root = createRoot(container)
root.render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <MotionConfig reducedMotion="user">
        <LazyMotion features={domMax} strict>
          <App />
        </LazyMotion>
      </MotionConfig>
    </QueryClientProvider>
  </StrictMode>,
)

// Unmounting closes the event stream and terminal sockets so nothing retries against the stopped server.
window.addEventListener(DECK_STOPPED, () => {
  root.unmount()
  queryClient.clear()
  document.title = 'claude-deck stopped'
  createRoot(container).render(
    <p className="stopped">
      claude-deck stopped. Open the app or run <code>claude-deck open</code> to start it again.
    </p>,
  )
}, { once: true })

import { lazy, Suspense, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError } from './api/client'
import { useAuth, useBoard, useDeckEvents } from './api/queries'
import type { BoardIssue } from './api/types'
import { Favicon } from './components/Favicon'
import { IconSprite } from './components/Icon'
import { Sidebar } from './components/Sidebar'
import { Toaster } from './components/Toaster'
import { SetupScreen } from './features/auth/SetupScreen'
import { BoardColumns, Toolbar } from './features/board/BoardView'
import { BoardSkeleton } from './features/board/BoardSkeleton'
import { ErrorBanner } from './features/board/ErrorBanner'
import { effectiveFilter, filterBoard, loadSprintFilter, saveSprintFilter } from './features/board/filter'
import { CardPanel } from './features/card/CardPanel'
import { ReviewView } from './features/review/ReviewView'
import { useStored } from './features/review/store'
import { SessionsView } from './features/sessions/SessionsView'
import * as m from 'motion/react-m'
import { useCardRoute, usePlanRoute, useReportRoute, useReviewRoute, useView } from './lib/route'

// The plan view carries the markdown renderer; load it only when a plan is opened.
const PlanView = lazy(() => import('./features/plan/PlanView').then((m) => ({ default: m.PlanView })))
const ReportView = lazy(() => import('./features/debug/DebugViews').then((m) => ({ default: m.ReportView })))
const PatternsView = lazy(() => import('./features/debug/DebugViews').then((m) => ({ default: m.PatternsView })))

const setupReasons = new Set(['no jira url', 'no token', 'token rejected'])

export default function App() {
  useDeckEvents()
  const qc = useQueryClient()
  const auth = useAuth()
  const board = useBoard(auth.data?.ok === true)
  const selected = useCardRoute()
  const view = useView()
  const reviewKey = useReviewRoute()
  const planKey = usePlanRoute()
  const reportKey = useReportRoute()
  const [sideHidden, setSideHidden] = useStored('deck.sidebar.hidden', false)
  const [query, setQuery] = useState('')
  const [savedSprint, setSavedSprint] = useState(loadSprintFilter)
  const sprint = board.data ? effectiveFilter(board.data, savedSprint) : 'all'

  const searched = useMemo(() => (board.data ? filterBoard(board.data, query) : null), [board.data, query])
  const filtered = useMemo(() => (board.data ? filterBoard(board.data, query, sprint) : null), [board.data, query, sprint])
  const total = board.data ? board.data.columns.reduce((n, c) => n + c.issues.length, 0) : null
  const shown = filtered ? filtered.columns.reduce((n, c) => n + c.issues.length, 0) : null

  let found: { issue: BoardIssue; category: string; column: string } | undefined
  for (const c of board.data?.columns ?? []) {
    const is = c.issues.find((i) => i.key === selected)
    if (is) found = { issue: is, category: c.category, column: c.name }
  }

  // A 401 on the board means the token went bad after /api/auth passed.
  const boardAuthReason =
    board.error instanceof ApiError && board.error.status === 401 ? board.error.message : null
  const setupReason =
    auth.data?.ok === false && setupReasons.has(auth.data.reason)
      ? auth.data.reason
      : boardAuthReason && setupReasons.has(boardAuthReason)
        ? boardAuthReason
        : null

  const checkAgain = () => {
    qc.invalidateQueries({ queryKey: ['auth'] })
    qc.invalidateQueries({ queryKey: ['board'] })
  }

  let content
  if (setupReason) {
    content = (
      <SetupScreen
        noURL={setupReason === 'no jira url'}
        rejected={setupReason === 'token rejected'}
        onCheck={checkAgain}
        checking={auth.isFetching || board.isFetching}
      />
    )
  } else if (auth.error) {
    content = <ErrorBanner message={auth.error.message} onRetry={() => auth.refetch()} />
  } else if (auth.data?.ok === false) {
    content = <ErrorBanner message={`Jira: ${auth.data.reason}`} onRetry={() => auth.refetch()} />
  } else if (board.error) {
    content = (
      <>
        <ErrorBanner message={board.error.message} onRetry={() => board.refetch()} />
        {filtered && searched && <BoardColumns board={filtered} needs={searched} selected={selected} />}
      </>
    )
  } else if (filtered && searched) {
    content = <BoardColumns board={filtered} needs={searched} selected={selected} />
  } else {
    content = <BoardSkeleton />
  }

  return (
    <div className={sideHidden ? 'app side-hidden' : 'app'}>
      <IconSprite />
      <Favicon />
      <Sidebar auth={auth.data} ticketCount={total} view={view} hidden={sideHidden} onToggle={() => setSideHidden(!sideHidden)} />
      <main className="main">
        {view === 'sessions' ? (
          <SessionsView />
        ) : view === 'report' ? (
          reportKey ? (
            <Suspense fallback={null}>
              <ReportView key={reportKey} cardKey={reportKey} />
            </Suspense>
          ) : (
            <p className="stopped">
              Invalid card key in the report link. <a href="#/">Back to the board</a>
            </p>
          )
        ) : view === 'patterns' ? (
          <Suspense fallback={null}>
            <PatternsView />
          </Suspense>
        ) : view === 'plan' ? (
          planKey ? (
            <Suspense fallback={null}>
              <PlanView key={planKey} cardKey={planKey} />
            </Suspense>
          ) : (
            <p className="stopped">
              Invalid card key in the plan link. <a href="#/">Back to the board</a>
            </p>
          )
        ) : view === 'review' ? (
          reviewKey ? (
            <ReviewView key={reviewKey} cardKey={reviewKey} />
          ) : (
            <p className="stopped">
              Invalid card key in the review link. <a href="#/">Back to the board</a>
            </p>
          )
        ) : (
          <>
            <Toolbar
              count={shown}
              sprint={
                board.data
                  ? {
                      sprints: board.data.sprints,
                      value: sprint,
                      onChange: (f) => {
                        saveSprintFilter(f)
                        setSavedSprint(f)
                      },
                    }
                  : null
              }
              query={query}
              onQuery={setQuery}
              onRefresh={board.data ? () => board.refetch() : null}
              refreshing={board.isFetching}
            />
            <m.div className="scroll" layoutScroll>
              {content}
            </m.div>
            {selected && (
              <CardPanel
                key={selected}
                issueKey={selected}
                boardIssue={found?.issue}
                category={found?.category}
                column={found?.column}
              />
            )}
          </>
        )}
        <Toaster />
      </main>
    </div>
  )
}

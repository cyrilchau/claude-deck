import { useAuth, useBoard } from './api/queries'

export default function App() {
  const auth = useAuth()
  const board = useBoard(auth.data?.ok === true)

  return (
    <main className="p-4 font-mono text-sm">
      <h1 className="font-bold">claude-deck</h1>
      <section className="mt-2">
        {auth.isPending && <p>Checking auth…</p>}
        {auth.error && <p>Auth error: {auth.error.message}</p>}
        {auth.data?.ok === true && (
          <p>
            Signed in as {auth.data.displayName} ({auth.data.email})
          </p>
        )}
        {auth.data?.ok === false && <p>Not signed in: {auth.data.reason}</p>}
      </section>
      <section className="mt-4">
        {board.isFetching && <p>Loading board…</p>}
        {board.error && <p>Board error: {board.error.message}</p>}
        {board.data?.columns.map((col) => (
          <div key={col.name} className="mt-3">
            <h2 className="font-bold">
              {col.name} ({col.issues.length})
            </h2>
            <ul>
              {col.issues.map((is) => (
                <li key={is.key}>
                  <a href={is.url} target="_blank" rel="noreferrer" className="underline">
                    {is.key}
                  </a>{' '}
                  {is.summary}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </section>
    </main>
  )
}

export function ErrorBanner({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="banner" role="alert">
      <span className="msg">{message}</span>
      <button className="btn" onClick={onRetry}>
        Retry
      </button>
    </div>
  )
}

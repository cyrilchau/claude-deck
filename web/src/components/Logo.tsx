/** The app icon (tools/icon): three board columns on a dark rounded square. */
export function Logo({ live }: { live: boolean }) {
  return (
    <span className={live ? 'logo live' : 'logo'} title={live ? 'A session is running' : undefined}>
      <svg viewBox="100 100 824 824" aria-hidden="true">
        <rect x="100" y="100" width="824" height="824" rx="185" fill="#18181B" />
        <rect x="227" y="300" width="150" height="420" rx="36" fill="#fff" />
        <rect x="437" y="300" width="150" height="300" rx="36" fill="#fff" />
        <rect x="647" y="300" width="150" height="200" rx="36" fill="#fff" />
        <circle cx="512" cy="525" r="42" fill="#F59E0B" />
      </svg>
    </span>
  )
}

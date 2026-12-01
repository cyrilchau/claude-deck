import { useState } from 'react'
import { Icon } from '../../components/Icon'

const addCmd = 'security add-generic-password -U -s claude-deck-jira -a <your Atlassian email> -w "$(pbpaste)"'
const deleteCmd = 'security delete-generic-password -s claude-deck-jira'
const restartCmd = 'claude-deck stop && claude-deck open'
const configPath = '~/Library/Application Support/claude-deck/config.json'

function Command({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  const copy = () => {
    navigator.clipboard.writeText(text).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    }, () => {})
  }
  return (
    <div className="cmd">
      <pre className="preview mono">{text}</pre>
      <button className="btn" onClick={copy}>
        <Icon name="copy" size={14} />
        {copied ? 'Copied' : 'Copy'}
      </button>
    </div>
  )
}

export function SetupScreen({ noURL, rejected, onCheck, checking }: {
  noURL: boolean
  rejected: boolean
  onCheck: () => void
  checking: boolean
}) {
  if (noURL) {
    return (
      <div className="setup">
        <h2>Connect Jira</h2>
        <p>claude-deck does not know your Jira site yet.</p>
        <ol>
          <li>
            In <span className="mono">{configPath}</span>, set the site in the <span className="mono">jira</span> block:
            <Command text={'"baseUrl": "https://<your-site>.atlassian.net"'} />
          </li>
          <li>
            Restart the deck:
            <Command text={restartCmd} />
          </li>
        </ol>
      </div>
    )
  }
  return (
    <div className="setup">
      <h2>Connect Jira</h2>
      {rejected ? (
        <p className="warn">
          Jira rejected the stored token. Remove it, then add a new one with the steps below.
        </p>
      ) : (
        <p>claude-deck reads your Jira API token from the macOS Keychain. No token is stored yet.</p>
      )}
      <ol>
        {rejected && (
          <li>
            Remove the old token:
            <Command text={deleteCmd} />
          </li>
        )}
        <li>
          Create an API token at{' '}
          <a href="https://id.atlassian.com/manage-profile/security/api-tokens" target="_blank" rel="noreferrer">
            id.atlassian.com
          </a>
          .
        </li>
        <li>
          Copy the token, then run:
          <Command text={addCmd} />
        </li>
      </ol>
      <button className="btn primary" onClick={onCheck} disabled={checking}>
        Check again
      </button>
    </div>
  )
}

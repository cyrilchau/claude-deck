import { useState } from 'react'
import { Icon } from '../../components/Icon'

const addCmd = 'security add-generic-password -s claude-deck-jira -a <your Atlassian email> -w'
const deleteCmd = 'security delete-generic-password -s claude-deck-jira'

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

export function SetupScreen({ rejected, onCheck, checking }: {
  rejected: boolean
  onCheck: () => void
  checking: boolean
}) {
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
          Store it in the Keychain (the command prompts for the token):
          <Command text={addCmd} />
        </li>
      </ol>
      <button className="btn primary" onClick={onCheck} disabled={checking}>
        Check again
      </button>
    </div>
  )
}

import { useEffect, useRef, useState } from 'react'

const jiraKey = /^[A-Z][A-Z0-9]+-[0-9]+$/

// Task is the one-off task dialog: requirements, and a ticket key when the work has a Jira issue.
// Without one the box gives it the next task number. It lands in the inbox like a CSV, so the Mac
// lists it and asks before an agent starts on it.
export default function Task({ repos, scope, onClose }: { repos: string[]; scope: string | null; onClose: (added?: string) => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [repo, setRepo] = useState(scope ?? '')
  const [text, setText] = useState('')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => { dialog.current?.showModal() }, [])

  const summary = text.trim().split('\n')[0].trim()
  const k = key.trim().toUpperCase()
  const keeps = jiraKey.test(k)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true); setError('')
    const res = await fetch(`/api/task/${repo}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ requirements: text, key: k }) })
    setBusy(false)
    if (!res.ok) { setError((await res.text()).trim()); return }
    const { key: given } = await res.json() as { key: string }
    onClose(`Added task ${given} to the ${repo} inbox. On the Mac, sand new --inbox assigns it.`)
  }

  return (
    <dialog ref={dialog} className="task" onClose={() => onClose()} aria-labelledby="task-title">
      <form onSubmit={submit}>
        <h2 id="task-title">One-off task</h2>
        <div className="row">
          <label htmlFor="task-repo">Repo</label>
          <select id="task-repo" value={repo} onChange={e => setRepo(e.target.value)} required>
            {!repo && <option value="">Pick a repo</option>}
            {repos.map(r => <option key={r}>{r}</option>)}
          </select>
        </div>
        <label htmlFor="task-text">Requirements</label>
        <textarea id="task-text" rows={10} value={text} onChange={e => setText(e.target.value)} required autoFocus
          placeholder={'Add a retry to the uploader\n\nBack off exponentially and honour Retry-After. The first line becomes the summary.'} />
        <p className="muted hint">{summary ? <>Summary: <span className="ticket">{summary}</span></> : 'The first line becomes the summary; all of it is what the agent reads.'}</p>
        <label htmlFor="task-key">Ticket <span className="muted">(optional)</span></label>
        <input id="task-key" className="field" value={key} onChange={e => setKey(e.target.value)} placeholder="APER-123" autoComplete="off" spellCheck={false} />
        <p className="muted hint">{keeps ? `Filed as ${k}.` : k ? `${key.trim()} is not a Jira key like APER-123, so it gets the next task number instead.` : 'Without a Jira key it gets the next task number, from 10000 up.'}</p>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="row end">
          <button type="button" className="quiet" onClick={() => dialog.current?.close()}>Cancel</button>
          <button type="submit" className="primary" disabled={busy || !repo || !text.trim()}>{busy ? 'Adding…' : 'Add task to the inbox'}</button>
        </div>
      </form>
    </dialog>
  )
}

import { useState } from 'react'
import { Arabic } from './App'
import type { InboxFile, Ticket } from './types'

// Upload puts a Jira CSV in a repo's inbox on the box. The Mac's sand new takes it from there;
// checking first shows the tickets exactly as sand will read them, before anything is written.
export default function Upload({ repos, inbox }: { repos: string[]; inbox: InboxFile[] }) {
  const [repo, setRepo] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [tickets, setTickets] = useState<Ticket[] | null>(null)
  const [message, setMessage] = useState<{ error: boolean; text: string } | null>(null)
  const target = repo || repos[0] || ''

  const send = async (check: boolean) => {
    if (!file || !target) return
    const q = new URLSearchParams({ name: file.name, ...(check ? { check: '1' } : {}) })
    const res = await fetch(`/api/inbox/${target}?${q}`, { method: 'POST', body: file })
    if (!res.ok) {
      setTickets(null)
      setMessage({ error: true, text: (await res.text()).trim() })
      return
    }
    const body: { tickets: Ticket[]; file?: string } = await res.json()
    setTickets(check ? body.tickets : null)
    setMessage(check
      ? { error: false, text: `${body.tickets.length} tickets for ${target}` }
      : { error: false, text: `${body.file} is in the ${target} inbox; sand on the Mac takes it from here` })
    if (!check) setFile(null)
  }

  const mine = inbox.filter(f => `${f.owner}/${f.repo}` === target)
  return (
    <section>
      <h2>Tickets <Arabic>المهام</Arabic></h2>
      <div className="upload">
      {repos.length === 0 ? <p className="muted">No repos under ~/.sand yet.</p> : (
        <div className="row">
          <label>Jira CSV for{' '}
            <select value={target} onChange={e => { setRepo(e.target.value); setTickets(null); setMessage(null) }}>
              {repos.map(r => <option key={r}>{r}</option>)}
            </select>
          </label>
          <input type="file" accept=".csv,text/csv" key={file ? 'f' : 'empty'}
            onChange={e => { setFile(e.target.files?.[0] ?? null); setTickets(null); setMessage(null) }} />
          <button disabled={!file} onClick={() => send(true)}>Check</button>
          <button disabled={!file || !tickets} onClick={() => send(false)}>Send to the Mac</button>
        </div>
      )}
      {message && <p className={message.error ? 'failed' : 'muted'} role="status">{message.text}</p>}
      {tickets && (
        <table>
          <thead><tr><th>Key</th><th>Summary</th><th>Description</th></tr></thead>
          <tbody>{tickets.map(t => (
            <tr key={t.key} className="static"><td className="key">{t.key}</td><td>{t.summary}</td>
              <td className="activity" title={t.description}>{t.description}</td></tr>
          ))}</tbody>
        </table>
      )}
      {mine.length > 0 && (
        <ul className="inbox">{mine.map(f => (
          <li key={f.state + f.name}><span className={`state ${f.state}`}>{f.state}</span>{' '}
            <span className="mono">{f.name}</span>{f.error && <span className="failed"> {f.error}</span>}</li>
        ))}</ul>
      )}
      </div>
    </section>
  )
}

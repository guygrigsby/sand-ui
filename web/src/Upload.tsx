import { useState } from 'react'
import type { InboxFile, Ticket } from './types'
import { Arabic } from './ui'

const meaning: Record<string, string> = {
  waiting: 'Waiting for the Mac. sand will show you its tickets there before any agent starts.',
  done: 'Taken by the Mac. Its tickets are assigned.',
  rejected: 'Rejected.',
}

// Upload puts a Jira CSV in a repo's inbox on the box. A file is checked the moment it is chosen,
// against the rules sand new applies, so what is shown is what the Mac will read.
export default function Upload({ repos, inbox }: { repos: string[]; inbox: InboxFile[] }) {
  const [repo, setRepo] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [tickets, setTickets] = useState<Ticket[] | null>(null)
  const [error, setError] = useState('')
  const [sent, setSent] = useState('')
  const [busy, setBusy] = useState(false)
  const [over, setOver] = useState(false)
  const target = repo || repos[0] || ''

  const post = async (f: File, to: string, check: boolean) => {
    const q = new URLSearchParams({ name: f.name, ...(check ? { check: '1' } : {}) })
    const res = await fetch(`/api/inbox/${to}?${q}`, { method: 'POST', body: f })
    if (!res.ok) throw new Error((await res.text()).trim())
    return res.json() as Promise<{ tickets: Ticket[]; file?: string }>
  }

  const choose = async (f: File | null, to = target) => {
    setFile(f); setTickets(null); setError(''); setSent('')
    if (!f || !to) return
    setBusy(true)
    try { setTickets((await post(f, to, true)).tickets) } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }

  const send = async () => {
    if (!file || !tickets) return
    setBusy(true)
    try {
      const res = await post(file, target, false)
      setSent(`Sent ${tickets.length} ${tickets.length === 1 ? 'ticket' : 'tickets'} to the ${target} inbox as ${res.file}.`)
      setFile(null); setTickets(null)
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }

  const mine = inbox.filter(f => `${f.owner}/${f.repo}` === target)
  const n = tickets?.length ?? 0
  return (
    <section aria-labelledby="tickets">
      <h2 id="tickets">Tickets <Arabic>المهام</Arabic></h2>
      <div className="upload">
        {repos.length === 0 ? <p className="muted">No repos yet. A repo appears here once sand has worked in it on this box.</p> : (
          <>
            <div className="row">
              <label htmlFor="repo">Repo</label>
              <select id="repo" value={target} onChange={e => { setRepo(e.target.value); if (file) choose(file, e.target.value) }}>
                {repos.map(r => <option key={r}>{r}</option>)}
              </select>
            </div>
            <label className={`drop ${over ? 'over' : ''}`}
              onDragOver={e => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
              onDrop={e => { e.preventDefault(); setOver(false); choose(e.dataTransfer.files[0] ?? null) }}>
              <input type="file" accept=".csv,text/csv" className="visually-hidden" key={file?.name ?? 'none'}
                onChange={e => choose(e.target.files?.[0] ?? null)} />
              <span className="drop-main">{file ? file.name : 'Drop a Jira CSV export here, or choose one'}</span>
              <span className="drop-sub">{file ? 'Choose a different file' : 'Needs the Issue key and Summary columns. Description is read when present.'}</span>
            </label>

            {busy && <p className="muted" role="status">Reading {file?.name}…</p>}
            {error && <p className="error" role="alert">{error}. Fix the file and drop it again.</p>}
            {sent && <p className="ok" role="status">{sent}</p>}

            {tickets && (
              <>
                <div className="table-wrap">
                  <table>
                    <caption className="visually-hidden">Tickets in {file?.name}</caption>
                    <thead><tr><th>Key</th><th>Summary</th><th>Description</th></tr></thead>
                    <tbody>{tickets.map(t => (
                      <tr key={t.key} className="static"><td className="key">{t.key}</td><td>{t.summary}</td>
                        <td className="activity" title={t.description}>{t.description || <span className="muted">none</span>}</td></tr>
                    ))}</tbody>
                  </table>
                </div>
                <div className="row end">
                  <button type="button" className="quiet" onClick={() => choose(null)}>Cancel</button>
                  <button type="button" className="primary" onClick={send} disabled={busy}>Send {n} {n === 1 ? 'ticket' : 'tickets'} to the Mac</button>
                </div>
              </>
            )}
          </>
        )}

        {mine.length > 0 && (
          <div className="inbox">
            <h3>Inbox for {target}</h3>
            <ul>{mine.slice(0, 6).map(f => (
              <li key={f.state + f.name}>
                <span className={`state ${f.state}`}>{f.state === 'waiting' ? 'Waiting' : f.state === 'done' ? 'Taken' : 'Rejected'}</span>
                <span className="mono">{f.name}</span>
                <span className="muted">{meaning[f.state]}{f.error && <span className="error"> {f.error}</span>}</span>
              </li>
            ))}</ul>
            {mine.length > 6 && <p className="muted">and {mine.length - 6} older</p>}
          </div>
        )}
      </div>
    </section>
  )
}

import { useState } from 'react'
import type { InboxFile, Ticket } from './types'
import Task from './Task'
import { Command, RemoveTicket } from './ui'

const meaning: Record<string, string> = {
  waiting: 'Waiting for the Mac.',
  taking: 'Being taken on the Mac, or claimed by a run that stopped; the next sand new --inbox takes it.',
  done: 'Taken by the Mac. Its tickets are assigned.',
  rejected: '',
}

// Upload puts a Jira CSV in a repo's inbox on the box. A file is checked the moment it is chosen,
// against the rules sand new applies, so what is shown is what the Mac will read. It sends
// nothing anywhere: the box cannot reach the Mac, so the Mac takes the inbox with sand new --inbox.
export default function Upload({ repos, inbox, repo: scope }: { repos: string[]; inbox: InboxFile[]; repo: string | null }) {
  const [repo, setRepo] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [tickets, setTickets] = useState<Ticket[] | null>(null)
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const [error, setError] = useState('')
  const [sent, setSent] = useState('')
  const [busy, setBusy] = useState(false)
  const [over, setOver] = useState(false)
  const [tasking, setTasking] = useState(false)
  // The upload goes to the repo picked here, else the one the sidebar is on. With every repo in
  // view nothing is picked for the operator: a CSV landing in a repo they never chose is worse
  // than one more click.
  const target = repo || scope || ''

  const post = async (f: File, to: string, check: boolean, keys?: string[]) => {
    const q = new URLSearchParams({ name: f.name, ...(check ? { check: '1' } : {}), ...(keys ? { keys: keys.join(',') } : {}) })
    const res = await fetch(`/api/inbox/${to}?${q}`, { method: 'POST', body: f })
    if (!res.ok) throw new Error((await res.text()).trim())
    return res.json() as Promise<{ tickets: Ticket[]; file?: string }>
  }

  const choose = async (f: File | null, to = target) => {
    setFile(f); setTickets(null); setError(''); setSent('')
    if (!f || !to) return
    setBusy(true)
    try {
      const t = (await post(f, to, true)).tickets
      setTickets(t); setPicked(new Set(t.map(x => x.key)))
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }

  const send = async () => {
    if (!file || !tickets || picked.size === 0) return
    setBusy(true)
    try {
      // Every ticket picked sends the file untouched; fewer sends only those rows.
      const keys = picked.size === tickets.length ? undefined : tickets.filter(t => picked.has(t.key)).map(t => t.key)
      const res = await post(file, target, false, keys)
      setSent(`Added ${picked.size} ${picked.size === 1 ? 'ticket' : 'tickets'} to the ${target} inbox as ${res.file}. Start ${picked.size === 1 ? "it" : "them"} from the Mac with sand new --inbox.`)
      setFile(null); setTickets(null)
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }

  // The inbox follows the sidebar: one repo's files, or every repo's, grouped.
  const mine = inbox.filter(f => !scope || `${f.owner}/${f.repo}` === scope)
  const groups = [...new Set(mine.map(f => `${f.owner}/${f.repo}`))].map(r => ({ repo: r, files: mine.filter(f => `${f.owner}/${f.repo}` === r) }))
  const n = picked.size
  const toggle = (key: string) => setPicked(p => { const q = new Set(p); if (q.has(key)) q.delete(key); else q.add(key); return q })
  const all = !!tickets && picked.size === tickets.length
  return (
    <div className="tickets">
      <section className="upload" aria-labelledby="send">
        <div className="panel-head">
          <h2 id="send">Add tickets to the inbox</h2>
          {repos.length > 0 && <button type="button" className="quiet" onClick={() => setTasking(true)}>One-off task…</button>}
        </div>
        {tasking && <Task repos={repos} scope={scope} onClose={added => { setTasking(false); if (added) { setSent(added); setError('') } }} />}
        {repos.length === 0 ? <p className="muted">No repos yet. A repo appears here once sand has worked in it on this box.</p> : (
          <>
            <div className="row">
              <label htmlFor="repo">Repo</label>
              <select id="repo" value={target} onChange={e => { setRepo(e.target.value); if (file) choose(file, e.target.value) }}>
                {!target && <option value="">Pick a repo</option>}
                {repos.map(r => <option key={r}>{r}</option>)}
              </select>
            </div>
            <label className={`drop ${over ? 'over' : ''} ${target ? '' : 'off'}`} aria-disabled={!target}
              onDragOver={e => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
              onDrop={e => { e.preventDefault(); setOver(false); if (target) choose(e.dataTransfer.files[0] ?? null) }}>
              <input type="file" accept=".csv,text/csv" className="visually-hidden" key={file?.name ?? 'none'} disabled={!target}
                onChange={e => choose(e.target.files?.[0] ?? null)} />
              <span className="drop-main">{!target ? 'Pick the repo the tickets are for first' : file ? file.name : 'Drop a Jira CSV export here, or choose one'}</span>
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
                    <thead><tr>
                      <th className="pick"><input type="checkbox" aria-label="Pick every ticket" checked={all}
                        ref={el => { if (el) el.indeterminate = picked.size > 0 && !all }}
                        onChange={() => setPicked(all ? new Set() : new Set(tickets.map(t => t.key)))} /></th>
                      <th>Key</th><th>Summary</th><th>Description</th></tr></thead>
                    <tbody>{tickets.map(t => (
                      <tr key={t.key} className={picked.has(t.key) ? 'picked' : 'unpicked'} onClick={() => toggle(t.key)}>
                        <td className="pick"><input type="checkbox" checked={picked.has(t.key)} aria-label={`Pick ${t.key} ${t.summary}`}
                          onClick={e => e.stopPropagation()} onChange={() => toggle(t.key)} /></td>
                        <td className="key">{t.key}</td><td>{t.summary}</td>
                        <td className="activity" title={t.description}>{t.description || <span className="muted">none</span>}</td></tr>
                    ))}</tbody>
                  </table>
                </div>
                <div className="row end">
                  <span className="muted picked-count">{n} of {tickets.length} picked</span>
                  <button type="button" className="quiet" onClick={() => choose(null)}>Cancel</button>
                  <button type="button" className="primary" onClick={send} disabled={busy || n === 0}>{n === 0 ? 'Pick a ticket to add' : `Add ${n} ${n === 1 ? 'ticket' : 'tickets'} to the inbox`}</button>
                </div>
              </>
            )}
          </>
        )}

      </section>
      <section className="upload inbox" aria-labelledby="inbox">
        <h2 id="inbox">{scope ? `Inbox for ${scope}` : 'Inbox, every repo'}</h2>
        {mine.some(f => f.state === 'waiting') && (
          <div className="take">
            <p>To start what is waiting, run this on the Mac, from any directory. It takes every repo's inbox, lists each file's tickets and asks before it assigns any.</p>
            <Command text="sand new --inbox" where="Mac" />
          </div>
        )}
        {mine.length === 0 ? <p className="muted">{scope ? 'Nothing added to this repo yet.' : 'Nothing added to any repo yet.'} A CSV you add waits here until the Mac takes it.</p> : (
          groups.map(g => (
            <div key={g.repo} className="inbox-group">
              {!scope && <h3>{g.repo}</h3>}
              <ul>{g.files.slice(0, 12).map(f => (
                <li key={f.state + f.name}>
                  <span className="inbox-line">
                    <span className={`state ${f.state}`}>{({ waiting: 'Waiting', taking: 'Being taken', done: 'Taken', rejected: 'Rejected' } as Record<string, string>)[f.state] ?? f.state}</span>
                    <span className="mono">{f.name}</span>
                  </span>
                  <span className={f.error ? 'error' : 'muted'}>{f.error || meaning[f.state]}</span>
                  {f.tickets && f.tickets.length > 0 && (
                    <ul className="held">{f.tickets.map(t => (
                      <li key={t.key}><span className="key">{t.key}</span> {t.summary}
                        {f.state === 'waiting' && <> <RemoveTicket owner={f.owner} repo={f.repo} file={f.name} ticket={t.key} /></>}</li>
                    ))}</ul>
                  )}
                </li>
              ))}</ul>
              {g.files.length > 12 && <p className="muted">and {g.files.length - 12} older</p>}
            </div>
          ))
        )}
      </section>
    </div>
  )
}

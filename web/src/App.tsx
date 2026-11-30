import { Fragment, useCallback, useEffect, useRef, useState } from 'react'
import Upload from './Upload'
import { runKey, type Assignment, type Board, type LogLine, type Run } from './types'

function age(from: string, to?: string) {
  const s = Math.max(0, ((to ? Date.parse(to) : Date.now()) - Date.parse(from)) / 1000)
  if (s < 60) return `${Math.floor(s)}s`
  if (s < 3600) return `${Math.floor(s / 60)}m`
  if (s < 86400) return `${Math.floor(s / 3600)}h${Math.floor((s % 3600) / 60)}m`
  return `${Math.floor(s / 86400)}d`
}

const live = (state: string) => state === 'running'
const logOf = (row: string) => row.startsWith('agent:') ? row.slice('agent:'.length) : row.startsWith('ticket:') ? null : row

export default function App() {
  const [board, setBoard] = useState<Board>({ runs: [], assignments: [], inbox: [], repos: [] })
  // The open row: a run's key, or an agent row's own key, whose log is its last run's.
  const [open, setOpen] = useState<string | null>(null)
  const [log, setLog] = useState<LogLine[]>([])
  const [connected, setConnected] = useState(true)
  const [, tick] = useState(0)
  const openRef = useRef(open)
  useEffect(() => { openRef.current = open }, [open])

  const fetchLog = useCallback(async (row: string) => {
    const run = logOf(row)
    if (!run) return
    const res = await fetch(`/api/runs/${run}/log`)
    if (res.ok && openRef.current === row) setLog(await res.json())
  }, [])

  const refresh = useCallback(async () => {
    const res = await fetch('/api/board')
    if (res.ok) setBoard(await res.json())
    if (openRef.current) fetchLog(openRef.current)
  }, [fetchLog])

  useEffect(() => {
    const es = new EventSource('/api/events')
    es.onmessage = () => refresh()
    // onopen fetches the first time too, and again after every reconnect, so nothing is missed.
    es.onopen = () => { setConnected(true); refresh() }
    es.onerror = () => setConnected(false)
    return () => es.close()
  }, [refresh])

  // Ages of running runs move with the clock even when no file does.
  useEffect(() => {
    const t = setInterval(() => tick(n => n + 1), 1000)
    return () => clearInterval(t)
  }, [])

  const toggle = (key: string) => {
    setLog([])
    openRef.current = open === key ? null : key
    setOpen(openRef.current)
    if (openRef.current) fetchLog(key)
  }
  const rowProps = (key: string) => ({
    className: open === key ? 'open' : '', tabIndex: 0, 'aria-expanded': open === key,
    onClick: () => toggle(key),
    onKeyDown: (e: React.KeyboardEvent) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggle(key) } },
  })

  const { runs, assignments } = board
  const byKey = new Map(runs.map(r => [runKey(r), r]))
  const agents = [...assignments].sort((a, b) => Number(live(b.state)) - Number(live(a.state)))
  const sorted = [...runs].sort((a, b) => Number(live(b.state)) - Number(live(a.state)))
  const counts = (xs: { state: string }[]) => Object.entries(
    xs.reduce<Record<string, number>>((m, x) => ({ ...m, [x.state]: (m[x.state] ?? 0) + 1 }), {}))

  return (
    <main>
      <header>
        <h1>sand</h1>
        {!connected && <span className="offline">disconnected, reconnecting</span>}
      </header>

      <section>
        <h2>Agents <Counts of={counts(assignments)} /></h2>
        {agents.length === 0 ? <div className="empty">No assignments yet. sand new on the Mac makes one per ticket.</div> : (
          <table>
            <thead><tr><th>State</th><th>Agent</th><th>Ticket</th><th>Repo</th><th>Branch</th><th>Doing</th><th>PR</th></tr></thead>
            <tbody>{agents.map(a => {
              const run = a.lastRun ? byKey.get(runKey({ ...a, id: a.lastRun })) : undefined
              const key = run ? `agent:${runKey(run)}` : `ticket:${a.owner}/${a.repo}/${a.key}`
              return (
                <Fragment key={`${a.owner}/${a.repo}/${a.key}`}>
                  <tr {...rowProps(key)}>
                    <td className={`state ${a.state}`}>{a.state}</td>
                    <td><strong>{a.agent}</strong></td>
                    <td><span className="mono">{a.key}</span> {a.summary}</td>
                    <td>{a.owner}/{a.repo}</td>
                    <td className="mono">{a.branch}</td>
                    <td className="activity" title={a.withdrawal?.reason ?? a.activity}>{a.withdrawal?.reason ?? a.activity}</td>
                    <td>{a.publication ? <a href={a.publication.url} onClick={e => e.stopPropagation()}>#{a.publication.pr}</a>
                      : a.prTitle ? <span title={a.prTitle}>described</span> : ''}</td>
                  </tr>
                  {open === key && <tr><td colSpan={7} className="flush"><AgentDetail a={a} run={run} log={log} /></td></tr>}
                </Fragment>
              )
            })}</tbody>
          </table>
        )}
      </section>

      <Upload repos={board.repos} inbox={board.inbox} />

      <section>
        <h2>Runs <Counts of={counts(runs)} /></h2>
        {runs.length === 0 ? <div className="empty">No runs under ~/.sand yet. sand writes one per agent it starts.</div> : (
          <table>
            <thead><tr><th>State</th><th>Repo</th><th>Kind</th><th>Branch</th><th>Doing</th><th>Started</th><th>Took</th></tr></thead>
            <tbody>{sorted.map(r => {
              const key = runKey(r)
              return (
                <Fragment key={key}>
                  <tr {...rowProps(key)}>
                    <td className={`state ${r.state}`}>{r.state}</td>
                    <td>{r.owner}/{r.repo}</td>
                    <td>{r.kind}{r.ticket && <span className="mono"> {r.ticket}</span>}</td>
                    <td className="mono">{r.branch ?? ''}</td>
                    <td className="activity" title={r.activity}>{r.activity}</td>
                    <td title={r.startedAt}>{age(r.startedAt)} ago</td>
                    <td>{age(r.startedAt, r.end?.endedAt)}</td>
                  </tr>
                  {open === key && <tr><td colSpan={7} className="flush"><RunDetail run={r} log={log} /></td></tr>}
                </Fragment>
              )
            })}</tbody>
          </table>
        )}
      </section>
    </main>
  )
}

function Counts({ of }: { of: [string, number][] }) {
  return <span className="counts">{of.map(([s, n]) => <span key={s} className={s}>{n} {s}</span>)}</span>
}

function AgentDetail({ a, run, log }: { a: Assignment; run?: Run; log: LogLine[] }) {
  return (
    <div className="detail">
      <dl>
        <dt>Worktree</dt><dd className="mono">{a.worktree}</dd>
        <dt>Base</dt><dd className="mono">{a.base} {a.baseCommit.slice(0, 12)}</dd>
        <dt>Assigned</dt><dd>{a.createdAt}, from {a.source}</dd>
        {a.prTitle && <><dt>PR title</dt><dd>{a.prTitle}</dd></>}
        {a.withdrawal && <><dt>Withdrawn</dt><dd>{a.withdrawal.withdrawnAt}: {a.withdrawal.reason}</dd></>}
      </dl>
      <pre className="prompt">{a.description || '(no description)'}</pre>
      {run ? <RunDetail run={run} log={log} /> : <p className="muted">No run yet.</p>}
    </div>
  )
}

function RunDetail({ run, log }: { run: Run; log: LogLine[] }) {
  const ref = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  useEffect(() => {
    const el = ref.current
    if (el && pinned.current) el.scrollTop = el.scrollHeight
  }, [log])
  return (
    <div className="detail">
      <dl>
        <dt>Run</dt><dd className="mono">{run.id} ({run.kind}, {run.state})</dd>
        <dt>Unit</dt><dd className="mono">{run.unit}</dd>
        <dt>Checkout</dt><dd className="mono">{run.checkout}</dd>
        <dt>Command</dt><dd className="mono">{run.command}</dd>
        {run.session && <><dt>Session</dt><dd className="mono">{run.session}</dd></>}
        {run.end && <><dt>Ended</dt><dd>{run.end.outcome}, exit {run.end.exitCode}, {run.end.endedAt} <span className="mono">{run.end.evidence}</span></dd></>}
      </dl>
      <pre className="prompt">{run.prompt}</pre>
      <div className="log mono" ref={ref}
        onScroll={e => { const el = e.currentTarget; pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24 }}>
        {log.length === 0 ? <div className="tool">no output yet</div> : log.map((l, i) => <div key={i} className={l.kind}>{l.text}</div>)}
      </div>
    </div>
  )
}

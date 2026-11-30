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
      <Sky />
      <header>
        <Star />
        <div>
          <h1>sand<span className="ar" lang="ar" aria-hidden="true">رمل</span></h1>
          <div className="tagline">every djinn in the city of brass, and the work it is bound to</div>
        </div>
        {!connected && <span className="offline" role="status">the wind has dropped, reconnecting</span>}
      </header>
      <div className="band" />

      <section>
        <h2>Agents <Arabic>الجن</Arabic> <Counts of={counts(assignments)} /></h2>
        {agents.length === 0 ? <div className="empty">No djinn bound yet. sand new on the Mac binds one to each ticket.</div> : (
          <table>
            <thead><tr><th>State</th><th>Agent</th><th>Ticket</th><th>Repo</th><th>Branch</th><th>Doing</th><th>PR</th></tr></thead>
            <tbody>{agents.map(a => {
              const run = a.lastRun ? byKey.get(runKey({ ...a, id: a.lastRun })) : undefined
              const key = run ? `agent:${runKey(run)}` : `ticket:${a.owner}/${a.repo}/${a.key}`
              return (
                <Fragment key={`${a.owner}/${a.repo}/${a.key}`}>
                  <tr {...rowProps(key)}>
                    <td className={`state ${a.state}`}>{a.state}</td>
                    <td className="agent">{a.agent}</td>
                    <td><span className="key">{a.key}</span> {a.summary}</td>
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

      <div className="band" />
      <Upload repos={board.repos} inbox={board.inbox} />

      <div className="band" />
      <section>
        <h2>Runs <Arabic>التشغيل</Arabic> <Counts of={counts(runs)} /></h2>
        {runs.length === 0 ? <div className="empty">The sands are still. No runs under ~/.sand yet.</div> : (
          <table>
            <thead><tr><th>State</th><th>Repo</th><th>Kind</th><th>Branch</th><th>Doing</th><th>Started</th><th>Took</th></tr></thead>
            <tbody>{sorted.map(r => {
              const key = runKey(r)
              return (
                <Fragment key={key}>
                  <tr {...rowProps(key)}>
                    <td className={`state ${r.state}`}>{r.state}</td>
                    <td>{r.owner}/{r.repo}</td>
                    <td>{r.kind}{r.ticket && <span className="key"> {r.ticket}</span>}</td>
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

export function Arabic({ children }: { children: string }) {
  return <span className="ar" lang="ar" dir="rtl" aria-hidden="true">{children}</span>
}

// Star is the eight-pointed khatam: two squares, one turned an eighth.
function Star() {
  return (
    <svg className="star" viewBox="0 0 40 40" aria-hidden="true">
      <g fill="none" stroke="currentColor" strokeWidth="2">
        <rect x="9" y="9" width="22" height="22" />
        <rect x="9" y="9" width="22" height="22" transform="rotate(45 20 20)" />
        <circle cx="20" cy="20" r="5" fill="currentColor" fillOpacity="0.25" />
      </g>
    </svg>
  )
}

// Sky is dusk over the dunes, behind the page.
function Sky() {
  return (
    <div className="sky" aria-hidden="true">
      <div className="sun" />
      <svg viewBox="0 0 1440 320" preserveAspectRatio="none">
        <path fill="#6b3a35" d="M0 170 C 180 110 320 120 480 160 S 820 120 980 140 S 1300 100 1440 130 V320 H0Z" />
        <path fill="#4a2730" d="M0 220 C 220 160 400 200 620 210 S 980 150 1160 190 S 1380 200 1440 185 V320 H0Z" />
        <path fill="#2a1726" d="M0 270 C 260 230 520 250 760 262 S 1180 230 1440 250 V320 H0Z" />
        <g fill="#1a0f1c">
          <path d="M1060 205 l14 -46 l14 46 Z" /><path d="M1098 205 l10 -32 l10 32 Z" />
          <rect x="1180" y="160" width="3" height="46" /><circle cx="1181.5" cy="156" r="5" />
          <path d="M1166 206 h31 v-30 a15.5 15.5 0 0 0 -31 0 Z" />
        </g>
      </svg>
    </div>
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

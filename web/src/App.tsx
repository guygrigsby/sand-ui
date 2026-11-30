import { Fragment, useCallback, useEffect, useRef, useState } from 'react'

type RunEnd = { outcome: string; exitCode: number; endedAt: string; evidence: string }
type Run = {
  id: string; owner: string; repo: string; kind: string; command: string; session: string
  unit: string; checkout: string; branch?: string; startedAt: string; prompt: string
  end: RunEnd | null; state: string; activity: string
}
type LogLine = { kind: string; text: string }

const live = (r: Run) => r.state === 'running'

function age(from: string, to?: string) {
  const s = Math.max(0, ((to ? Date.parse(to) : Date.now()) - Date.parse(from)) / 1000)
  if (s < 60) return `${Math.floor(s)}s`
  if (s < 3600) return `${Math.floor(s / 60)}m`
  if (s < 86400) return `${Math.floor(s / 3600)}h${Math.floor((s % 3600) / 60)}m`
  return `${Math.floor(s / 86400)}d`
}

const runKey = (r: Run) => `${r.owner}/${r.repo}/${r.id}`

export default function App() {
  const [runs, setRuns] = useState<Run[]>([])
  const [open, setOpen] = useState<string | null>(null)
  const [log, setLog] = useState<LogLine[]>([])
  const [connected, setConnected] = useState(true)
  const [, tick] = useState(0)
  const openRef = useRef(open)
  useEffect(() => { openRef.current = open }, [open])

  const fetchLog = useCallback(async (key: string) => {
    const res = await fetch(`/api/runs/${key}/log`)
    if (res.ok && openRef.current === key) setLog(await res.json())
  }, [])

  const refresh = useCallback(async () => {
    const res = await fetch('/api/runs')
    if (res.ok) setRuns(await res.json())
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
    setOpen(o => (o === key ? null : key))
    if (open !== key) fetchLog(key)
  }

  const sorted = [...runs].sort((a, b) => Number(live(b)) - Number(live(a)))
  const counts = runs.reduce<Record<string, number>>((m, r) => ({ ...m, [r.state]: (m[r.state] ?? 0) + 1 }), {})

  return (
    <main>
      <header>
        <h1>sand runs</h1>
        <div className="counts">
          {Object.entries(counts).map(([s, n]) => <span key={s} className={s}>{n} {s}</span>)}
          {!connected && <span className="offline">disconnected, reconnecting</span>}
        </div>
      </header>
      {runs.length === 0 ? (
        <div className="empty">No runs under ~/.sand yet. sand writes one per agent it starts.</div>
      ) : (
        <table>
          <thead>
            <tr><th>State</th><th>Repo</th><th>Kind</th><th>Branch</th><th>Doing</th><th>Started</th><th>Took</th></tr>
          </thead>
          <tbody>
            {sorted.map(r => {
              const key = runKey(r)
              return (
                <Fragment key={key}>
                  <tr className={open === key ? 'open' : ''} tabIndex={0} aria-expanded={open === key}
                    onClick={() => toggle(key)} onKeyDown={e => (e.key === 'Enter' || e.key === ' ') && toggle(key)}>
                    <td className={`state ${r.state}`}>{r.state}</td>
                    <td>{r.owner}/{r.repo}</td>
                    <td>{r.kind}</td>
                    <td className="mono">{r.branch ?? ''}</td>
                    <td className="activity" title={r.activity}>{r.activity}</td>
                    <td title={r.startedAt}>{age(r.startedAt)} ago</td>
                    <td>{age(r.startedAt, r.end?.endedAt)}</td>
                  </tr>
                  {open === key && (
                    <tr><td colSpan={7} style={{ padding: 0 }}><Detail run={r} log={log} /></td></tr>
                  )}
                </Fragment>
              )
            })}
          </tbody>
        </table>
      )}
    </main>
  )
}

function Detail({ run, log }: { run: Run; log: LogLine[] }) {
  const ref = useRef<HTMLDivElement>(null)
  const pinned = useRef(true)
  useEffect(() => {
    const el = ref.current
    if (el && pinned.current) el.scrollTop = el.scrollHeight
  }, [log])
  return (
    <div className="detail">
      <dl>
        <dt>Run</dt><dd className="mono">{run.id}</dd>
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

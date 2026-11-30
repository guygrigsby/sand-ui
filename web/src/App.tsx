import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import Drawer from './Drawer'
import Upload from './Upload'
import { age, assignmentStatus, cap, isQuiet, needs, type Need } from './status'
import { runKey, type Assignment, type Board, type LogLine, type Run } from './types'
import { Arabic, Command, Sky, Star } from './ui'

// A selection is what the drawer shows: "agent:<owner>/<repo>/<key>" or "run:<owner>/<repo>/<id>".
type Selection = string | null

const empty: Board = { runs: [], assignments: [], inbox: [], repos: [] }
const live = (state: string) => state === 'running'
const agentId = (a: Assignment) => `agent:${a.owner}/${a.repo}/${a.key}`

export default function App() {
  const [board, setBoard] = useState<Board>(empty)
  const [loaded, setLoaded] = useState(false)
  const [open, setOpen] = useState<Selection>(null)
  // The log is kept with the run it belongs to, so a different run's never shows for a moment.
  const [logged, setLogged] = useState<{ key: string | null; lines: LogLine[] }>({ key: null, lines: [] })
  const [connected, setConnected] = useState(true)
  const [, tick] = useState(0)

  const byKey = useMemo(() => new Map(board.runs.map(r => [runKey(r), r])), [board.runs])
  const lastRun = useCallback((a: Assignment) => a.lastRun ? byKey.get(runKey({ ...a, id: a.lastRun })) : undefined, [byKey])

  const selected = useMemo(() => {
    if (open?.startsWith('agent:')) {
      const a = board.assignments.find(x => agentId(x) === open)
      return { assignment: a, run: a && lastRun(a) }
    }
    if (open?.startsWith('run:')) {
      const run = byKey.get(open.slice(4))
      const assignment = run?.ticket ? board.assignments.find(a => a.key === run.ticket && a.owner === run.owner && a.repo === run.repo) : undefined
      return { assignment: assignment?.lastRun === run?.id ? assignment : undefined, run }
    }
    return {}
  }, [open, board, byKey, lastRun])
  const logKey = selected.run ? runKey(selected.run) : null
  const logKeyRef = useRef(logKey)
  useEffect(() => { logKeyRef.current = logKey }, [logKey])

  const fetchLog = useCallback(async (key: string | null) => {
    if (!key) return
    const res = await fetch(`/api/runs/${key}/log`)
    if (res.ok && logKeyRef.current === key) setLogged({ key, lines: await res.json() })
  }, [])

  const refresh = useCallback(async () => {
    const res = await fetch('/api/board')
    if (res.ok) { setBoard(await res.json()); setLoaded(true) }
    fetchLog(logKeyRef.current)
  }, [fetchLog])

  useEffect(() => {
    const es = new EventSource('/api/events')
    es.onmessage = () => refresh()
    // onopen fetches the first time too, and again after every reconnect, so nothing is missed.
    es.onopen = () => { setConnected(true); refresh() }
    es.onerror = () => setConnected(false)
    return () => es.close()
  }, [refresh])

  useEffect(() => { fetchLog(logKey) }, [logKey, fetchLog])
  const log = logged.key === logKey ? logged.lines : []

  // Ages move with the clock even when no file does.
  useEffect(() => {
    const t = setInterval(() => tick(n => n + 1), 1000)
    return () => clearInterval(t)
  }, [])

  const working = board.assignments.filter(a => live(a.state)).length
  const todo = needs(board)
  useEffect(() => {
    document.title = [working && `${working} working`, todo.length && `${todo.length} need you`].filter(Boolean).join(', ') + (working || todo.length ? ' · sand' : 'sand')
  }, [working, todo.length])

  const close = useCallback(() => setOpen(null), [])
  const agents = [...board.assignments].sort((a, b) => rank(a) - rank(b) || b.createdAt.localeCompare(a.createdAt))

  return (
    <>
      <Sky />
      <main>
        <header className="top">
          <Star />
          <div>
            <h1>sand<Arabic>رمل</Arabic></h1>
            <p className="tagline">Every djinn in the city of brass, and the work it is bound to</p>
          </div>
          <p className={`pulse ${connected ? 'on' : 'off'}`} role="status">
            {connected ? 'Live' : 'Reconnecting…'}
          </p>
        </header>

        {loaded && <Summary working={working} todo={todo.length} total={board.assignments.length} />}
        {todo.length > 0 && <Needs items={todo} onOpen={setOpen} />}

        <section aria-labelledby="djinn">
          <h2 id="djinn">Agents <Arabic>الجن</Arabic></h2>
          {!loaded ? <p className="empty">Reading the sands…</p> : agents.length === 0 ? (
            <div className="empty">
              <p>No agents yet. An agent appears here once the Mac assigns it a ticket.</p>
              <p>Send a Jira CSV below, or on the Mac run <Command text="sand new tickets.csv" /></p>
            </div>
          ) : (
            <ul className="lamps">
              {agents.map(a => <Lamp key={agentId(a)} a={a} run={lastRun(a)} onOpen={() => setOpen(agentId(a))} />)}
            </ul>
          )}
        </section>

        <Upload repos={board.repos} inbox={board.inbox} />

        <History runs={board.runs} loaded={loaded} onOpen={k => setOpen(`run:${k}`)} />
      </main>
      {open && (selected.assignment || selected.run) && <Drawer {...selected} log={log} onClose={close} />}
    </>
  )
}

// rank orders the agents: what needs the operator, then what is working, then the rest.
function rank(a: Assignment) {
  const s = assignmentStatus(a).tone
  return ({ failed: 0, ready: 1, stopped: 2, running: 3, queued: 4, finished: 5, withdrawn: 6 } as Record<string, number>)[s] ?? 5
}

function Summary({ working, todo, total }: { working: number; todo: number; total: number }) {
  if (total === 0 && todo === 0) return null
  const parts = [
    working ? `${working} ${working === 1 ? 'djinn is' : 'djinn are'} working` : 'No djinn are working',
    todo ? `${todo} ${todo === 1 ? 'thing needs' : 'things need'} you` : 'nothing needs you',
  ]
  return <p className="summary">{parts.join(', and ')}.</p>
}

function Needs({ items, onOpen }: { items: Need[]; onOpen: (s: Selection) => void }) {
  return (
    <section className="needs" aria-labelledby="needs">
      <h2 id="needs">Needs you</h2>
      <ul>
        {items.map(n => (
          <li key={n.id}>
            <strong>{n.title}.</strong> <span>{n.action}</span>
            {n.command && <> <Command text={n.command} where="Mac" /></>}
            {n.open && <button type="button" className="quiet" onClick={() => onOpen(n.open!)}>Open</button>}
          </li>
        ))}
      </ul>
    </section>
  )
}

// Lamp is one agent's card. A working djinn's lamp is lit.
function Lamp({ a, run, onOpen }: { a: Assignment; run?: Run; onOpen: () => void }) {
  const s = assignmentStatus(a, run)
  const hush = isQuiet(run)
  return (
    <li>
      <button type="button" className={`lamp ${s.tone}`} onClick={onOpen} aria-label={`${cap(a.agent)}, ${s.label}, ${a.key} ${a.summary}`}>
        <span className="lamp-top">
          <span className="agent">{cap(a.agent)}</span>
          <span className={`state ${s.tone}`}>{s.label}</span>
        </span>
        <span className="ticket"><span className="key">{a.key}</span> {a.summary}</span>
        <span className="doing">{s.detail}</span>
        <span className="lamp-foot">
          <span className="mono">{a.repo}</span>
          {run && live(run.state) && <span className={hush ? 'warn' : ''}>{age(run.startedAt)}{run.loggedAt && `, stirred ${age(run.loggedAt)} ago`}</span>}
          {run && !live(run.state) && run.end && <span>ended {age(run.end.endedAt)} ago</span>}
        </span>
      </button>
    </li>
  )
}

const filters = { all: 'All', running: 'Working', failed: 'Failed or lost' } as const
type Filter = keyof typeof filters
const page = 25

function History({ runs, loaded, onOpen }: { runs: Run[]; loaded: boolean; onOpen: (key: string) => void }) {
  const [filter, setFilter] = useState<Filter>('all')
  const [shown, setShown] = useState(page)
  const kept = runs.filter(r => filter === 'all' || (filter === 'running' ? live(r.state) : ['failed', 'lost'].includes(r.state)))
  const sorted = [...kept].sort((a, b) => Number(live(b.state)) - Number(live(a.state)))
  return (
    <section aria-labelledby="runs">
      <div className="section-head">
        <h2 id="runs">Runs <Arabic>التشغيل</Arabic></h2>
        <div className="chips" role="group" aria-label="Show runs">
          {(Object.keys(filters) as Filter[]).map(f => (
            <button key={f} type="button" className="chip" aria-pressed={filter === f} onClick={() => { setFilter(f); setShown(page) }}>
              {filters[f]} <span className="n">{f === 'all' ? runs.length : runs.filter(r => f === 'running' ? live(r.state) : ['failed', 'lost'].includes(r.state)).length}</span>
            </button>
          ))}
        </div>
      </div>
      {!loaded ? null : runs.length === 0 ? (
        <p className="empty">No runs yet. A run appears here when sand starts an agent on this box.</p>
      ) : sorted.length === 0 ? (
        <p className="empty">No runs match. <button type="button" className="quiet" onClick={() => setFilter('all')}>Show all runs</button></p>
      ) : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>State</th><th>What</th><th>Repo</th><th>Doing</th><th>Started</th><th>Took</th></tr></thead>
            <tbody>
              {sorted.slice(0, shown).map(r => (
                <tr key={runKey(r)} tabIndex={0} onClick={() => onOpen(runKey(r))}
                  onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen(runKey(r)) } }}>
                  <td><span className={`state ${r.state}`}>{cap(r.state)}</span></td>
                  <td>{cap(r.kind)}{r.ticket && <> <span className="key">{r.ticket}</span></>}</td>
                  <td>{r.owner}/{r.repo}</td>
                  <td className="activity" title={r.activity}>{r.activity}</td>
                  <td title={r.startedAt}>{age(r.startedAt)} ago</td>
                  <td>{age(r.startedAt, r.end?.endedAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {sorted.length > shown && (
            <button type="button" className="quiet more" onClick={() => setShown(n => n + page)}>Show {Math.min(page, sorted.length - shown)} older runs</button>
          )}
        </div>
      )}
    </section>
  )
}

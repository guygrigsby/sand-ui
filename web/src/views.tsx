import { useEffect, useState } from 'react'
import { agentId, type View } from './place'
import { age, assignmentStatus, cap, isQuiet, type Need } from './status'
import { runKey, type Assignment, type Board, type Run } from './types'
import { Command, RemoveTicket } from './ui'

const live = (state: string) => state === 'running'
const busy = (a: Assignment) => assignmentStatus(a).tone === 'running'
const lost = (state: string) => state === 'failed' || state === 'lost'

// matches reports whether every word of the search appears somewhere in the fields.
function matches(query: string, ...fields: (string | undefined)[]) {
  const hay = fields.join(' ').toLowerCase()
  return query.toLowerCase().split(/\s+/).filter(Boolean).every(w => hay.includes(w))
}
const agentMatches = (q: string, a: Assignment, r?: Run) => matches(q, a.agent, a.key, a.summary, a.repo, a.branch, r?.activity)
const runMatches = (q: string, r: Run) => matches(q, r.kind, r.ticket, r.repo, r.branch, r.activity, r.id)

// useOrder hands the app the ids of what the view shows, in order, for j and k.
function useOrder(ids: string[], onOrder: (ids: string[]) => void) {
  const joined = ids.join('\n')
  useEffect(() => { onOrder(joined ? joined.split('\n') : []) }, [joined, onOrder])
}

// rank orders agents: what needs the operator, then what is working, then the rest.
function rank(a: Assignment) {
  return ({ failed: 0, ready: 1, stopped: 2, running: 3, queued: 4, finished: 5, withdrawn: 6 } as Record<string, number>)[assignmentStatus(a).tone] ?? 5
}
const byRank = (a: Assignment, b: Assignment) => rank(a) - rank(b) || b.createdAt.localeCompare(a.createdAt)

type LastRun = (a: Assignment) => Run | undefined

export function OverviewView({ board, loaded, todo, query, selected, lastRun, onOpen, onGo, onOrder }: {
  board: Board; loaded: boolean; todo: Need[]; query: string; selected: string | null
  lastRun: LastRun; onOpen: (sel: string) => void; onGo: (v: View) => void; onOrder: (ids: string[]) => void
}) {
  const workingNow = board.assignments.filter(a => busy(a) && agentMatches(query, a, lastRun(a))).sort(byRank)
  const recent = board.runs.filter(r => !live(r.state) && runMatches(query, r)).slice(0, 8)
  const shownNeeds = todo.filter(n => matches(query, n.title, n.action))
  useOrder([...shownNeeds.flatMap(n => n.open ? [n.open] : []), ...workingNow.map(agentId), ...recent.map(r => `run:${runKey(r)}`)], onOrder)
  if (!loaded) return <p className="empty">Reading the sands…</p>

  const working = board.assignments.filter(busy).length
  return (
    <div className="overview">
      <p className="summary">
        {working ? `${working} ${working === 1 ? 'djinn is' : 'djinn are'} working` : 'No djinn are working'}
        {', and '}{todo.length ? `${todo.length} ${todo.length === 1 ? 'thing needs' : 'things need'} you` : 'nothing needs you'}.
      </p>

      {shownNeeds.length > 0 && (
        <section className="needs" aria-labelledby="needs">
          <h2 id="needs">Needs you</h2>
          <ul>{shownNeeds.map(n => (
            <li key={n.id} data-sel={n.open} className={n.open && n.open === selected ? 'selected' : ''}>
              <strong>{n.title}.</strong> <span>{n.action}</span>
              {n.command && <Command text={n.command} where="Mac" />}
              {n.open && <button type="button" className="quiet" onClick={() => onOpen(n.open!)}>Open</button>}
            </li>
          ))}</ul>
        </section>
      )}

      <div className="bento">
        <section aria-labelledby="working-now">
          <div className="panel-head"><h2 id="working-now">Working now</h2>
            <button type="button" className="link" onClick={() => onGo('agents')}>All agents →</button></div>
          {workingNow.length === 0 ? (
            <div className="empty">
              <p>No agent is working{query && ' that matches'}.</p>
              {!query && board.assignments.length === 0 && <p>Send a Jira CSV from Tickets, or on the Mac run <Command text="sand new tickets.csv" /></p>}
            </div>
          ) : <Lamps agents={workingNow} lastRun={lastRun} selected={selected} onOpen={onOpen} />}
        </section>

        <section aria-labelledby="recent">
          <div className="panel-head"><h2 id="recent">Recently ended</h2>
            <button type="button" className="link" onClick={() => onGo('runs')}>All runs →</button></div>
          {recent.length === 0 ? <p className="empty">No run has ended yet.</p> : (
            <ul className="feed">{recent.map(r => {
              const sel = `run:${runKey(r)}`
              return (
                <li key={sel}>
                  <button type="button" data-sel={sel} className={`feed-item ${sel === selected ? 'selected' : ''}`} onClick={() => onOpen(sel)}>
                    <span className={`state ${r.state}`}>{cap(r.state)}</span>
                    <span className="feed-what">{cap(r.kind)}{r.ticket && <> <span className="key">{r.ticket}</span></>} <span className="muted">in {r.repo}</span></span>
                    <span className="feed-doing">{r.activity}</span>
                    <span className="feed-when">{age(r.end?.endedAt ?? r.startedAt)} ago</span>
                  </button>
                </li>
              )
            })}</ul>
          )}
        </section>
      </div>
    </div>
  )
}

export type AgentFilter = 'all' | 'working' | 'needs' | 'waiting' | 'done'
const agentFilters: { id: AgentFilter; label: string; tones: string[] }[] = [
  { id: 'all', label: 'All', tones: [] },
  { id: 'working', label: 'Working', tones: ['running'] },
  { id: 'needs', label: 'Needs you', tones: ['failed', 'ready', 'stopped'] },
  { id: 'waiting', label: 'Waiting to start', tones: ['queued'] },
  { id: 'done', label: 'Done', tones: ['finished', 'withdrawn'] },
]

export function AgentsView({ board, loaded, query, filter, onFilter, selected, lastRun, onOpen, onOrder }: {
  board: Board; loaded: boolean; query: string; filter: AgentFilter; onFilter: (f: AgentFilter) => void
  selected: string | null; lastRun: LastRun; onOpen: (sel: string) => void; onOrder: (ids: string[]) => void
}) {
  const inFilter = (a: Assignment, f: AgentFilter) => f === 'all' || agentFilters.find(x => x.id === f)!.tones.includes(assignmentStatus(a).tone)
  const searched = board.assignments.filter(a => agentMatches(query, a, lastRun(a)))
  const shown = searched.filter(a => inFilter(a, filter)).sort(byRank)
  useOrder(shown.map(agentId), onOrder)
  if (!loaded) return <p className="empty">Reading the sands…</p>
  return (
    <>
      <Inbound inbox={board.inbox} query={query} />
      <div className="tabs" role="tablist" aria-label="Agents by state">
        {agentFilters.map(f => (
          <button key={f.id} type="button" role="tab" className="tab" aria-selected={filter === f.id} onClick={() => onFilter(f.id)}>
            {f.label} <span className="n">{searched.filter(a => inFilter(a, f.id)).length}</span>
          </button>
        ))}
      </div>
      {board.assignments.length === 0 ? (
        <div className="empty">
          <p>No agents yet. An agent appears here once the Mac assigns it a ticket.</p>
          {board.inbox.some(f => f.state === 'waiting' && f.tickets?.length)
            ? <p>The tickets waiting in the inbox above become agents once the Mac takes them.</p>
            : <p>Add a Jira CSV from Tickets, or on the Mac run <Command text="sand new tickets.csv" /></p>}
        </div>
      ) : shown.length === 0 ? (
        <p className="empty">No agents match. <button type="button" className="quiet" onClick={() => onFilter('all')}>Show all agents</button></p>
      ) : <Lamps agents={shown} lastRun={lastRun} selected={selected} onOpen={onOpen} />}
    </>
  )
}

// Inbound is every ticket in a waiting inbox CSV: added on this page, not yet assigned to an
// agent, and so in no other list until the Mac takes it.
function Inbound({ inbox, query }: { inbox: Board['inbox']; query: string }) {
  const waiting = inbox.filter(f => f.state === 'waiting' || f.state === 'taking')
    .flatMap(f => (f.tickets ?? []).map(t => ({ ...t, owner: f.owner, name: f.repo, repo: `${f.owner}/${f.repo}`, file: f.name, taking: f.state === 'taking' })))
  const shown = waiting.filter(t => matches(query, t.key, t.summary, t.repo))
  if (shown.length === 0) return null
  return (
    <section className="inbound" aria-labelledby="inbound">
      <div className="panel-head">
        <h2 id="inbound">Waiting in the inbox <span className="n">{shown.length}</span></h2>
      </div>
      <p className="muted">Added here, not yet given to an agent. On the Mac, from any directory, run <Command text="sand new --inbox" /> to assign them; it takes every repo's inbox at once.</p>
      <ul className="held">{shown.map(t => (
        <li key={`${t.repo}/${t.key}/${t.file}`}><span className="key">{t.key}</span> {t.summary} <span className="muted">· {t.repo}</span>
          {' '}{t.taking ? <span className="state taking">Being taken on the Mac</span> : <RemoveTicket owner={t.owner} repo={t.name} file={t.file} ticket={t.key} />}</li>
      ))}</ul>
    </section>
  )
}

function Lamps({ agents, lastRun, selected, onOpen }: { agents: Assignment[]; lastRun: LastRun; selected: string | null; onOpen: (sel: string) => void }) {
  return <ul className="lamps">{agents.map(a => <Lamp key={agentId(a)} a={a} run={lastRun(a)} selected={agentId(a) === selected} onOpen={() => onOpen(agentId(a))} />)}</ul>
}

// Lamp is one agent's card. A working djinn's lamp is lit.
function Lamp({ a, run, selected, onOpen }: { a: Assignment; run?: Run; selected: boolean; onOpen: () => void }) {
  const s = assignmentStatus(a, run)
  return (
    <li>
      <button type="button" data-sel={agentId(a)} className={`lamp ${s.tone} ${selected ? 'selected' : ''}`} onClick={onOpen}
        aria-label={`${cap(a.agent)}, ${s.label}, ${a.key} ${a.summary}`}>
        <span className="lamp-top">
          <span className="agent">{cap(a.agent)}</span>
          <span className={`state ${s.tone}`}>{s.label}</span>
        </span>
        <span className="ticket"><span className="key">{a.key}</span> {a.summary}</span>
        <span className="doing">{s.detail}</span>
        <span className="lamp-foot">
          <span><span className="mono">{a.repo}</span>{a.tier && <span className={`tier ${a.tier}`} title={a.tierReason}>{cap(a.tier)}</span>}</span>
          {run && live(run.state) && <span className={isQuiet(run) ? 'warn' : ''}>{age(run.startedAt)}{run.loggedAt && `, stirred ${age(run.loggedAt)} ago`}</span>}
          {run && !live(run.state) && run.end && <span>ended {age(run.end.endedAt)} ago</span>}
        </span>
      </button>
    </li>
  )
}

export type RunFilter = 'all' | 'running' | 'failed'
const runFilters: { id: RunFilter; label: string; keep: (r: Run) => boolean }[] = [
  { id: 'all', label: 'All', keep: () => true },
  { id: 'running', label: 'Working', keep: r => live(r.state) },
  { id: 'failed', label: 'Failed or lost', keep: r => lost(r.state) },
]
const page = 50

export function RunsView({ runs, loaded, query, filter, onFilter, selected, onOpen, onOrder }: {
  runs: Run[]; loaded: boolean; query: string; filter: RunFilter; onFilter: (f: RunFilter) => void
  selected: string | null; onOpen: (sel: string) => void; onOrder: (ids: string[]) => void
}) {
  const [shown, setShown] = useState(page)
  const searched = runs.filter(r => runMatches(query, r))
  const kept = searched.filter(runFilters.find(f => f.id === filter)!.keep).sort((a, b) => Number(live(b.state)) - Number(live(a.state)))
  const visible = kept.slice(0, shown)
  useOrder(visible.map(r => `run:${runKey(r)}`), onOrder)
  if (!loaded) return <p className="empty">Reading the sands…</p>
  return (
    <>
      <div className="tabs" role="tablist" aria-label="Runs by state">
        {runFilters.map(f => (
          <button key={f.id} type="button" role="tab" className="tab" aria-selected={filter === f.id} onClick={() => { onFilter(f.id); setShown(page) }}>
            {f.label} <span className="n">{searched.filter(f.keep).length}</span>
          </button>
        ))}
      </div>
      {runs.length === 0 ? (
        <p className="empty">No runs yet. A run appears here when sand starts an agent on this box.</p>
      ) : kept.length === 0 ? (
        <p className="empty">No runs match. <button type="button" className="quiet" onClick={() => onFilter('all')}>Show all runs</button></p>
      ) : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>State</th><th>What</th><th>Repo</th><th>Doing</th><th>Started</th><th>Took</th></tr></thead>
            <tbody>
              {visible.map(r => {
                const sel = `run:${runKey(r)}`
                return (
                  <tr key={sel} data-sel={sel} className={sel === selected ? 'selected' : ''} tabIndex={0} onClick={() => onOpen(sel)}
                    onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onOpen(sel) } }}>
                    <td><span className={`state ${r.state}`}>{cap(r.state)}</span></td>
                    <td>{cap(r.kind)}{r.ticket && <> <span className="key">{r.ticket}</span></>}</td>
                    <td>{r.owner}/{r.repo}</td>
                    <td className="activity" title={r.activity}>{r.activity}</td>
                    <td title={r.startedAt}>{age(r.startedAt)} ago</td>
                    <td>{age(r.startedAt, r.end?.endedAt)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
          {kept.length > shown && <button type="button" className="quiet more" onClick={() => setShown(n => n + page)}>Show {Math.min(page, kept.length - shown)} older runs</button>}
        </div>
      )}
    </>
  )
}

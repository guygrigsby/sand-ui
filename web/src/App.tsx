import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import Drawer from './Drawer'
import Sidebar from './Sidebar'
import Upload from './Upload'
import { AgentsView, OverviewView, RunsView, type AgentFilter, type RunFilter } from './views'
import { needs } from './status'
import { agentId, readPlace, views, writePlace, type Place } from './place'
import { runKey, type Assignment, type Board, type LogLine } from './types'
import { Sky } from './ui'

const empty: Board = { runs: [], assignments: [], inbox: [], repos: [] }

// wide reports whether the inspector docks beside the list rather than covering it.
function useWide() {
  const q = '(min-width: 1180px)'
  const [wide, setWide] = useState(() => matchMedia(q).matches)
  useEffect(() => {
    const m = matchMedia(q)
    const on = () => setWide(m.matches)
    m.addEventListener('change', on)
    return () => m.removeEventListener('change', on)
  }, [])
  return wide
}

export default function App() {
  const [board, setBoard] = useState<Board>(empty)
  const [loaded, setLoaded] = useState(false)
  const [place, setPlace] = useState<Place>(readPlace)
  const [query, setQuery] = useState('')
  const [agentFilter, setAgentFilter] = useState<AgentFilter>('all')
  const [runFilter, setRunFilter] = useState<RunFilter>('all')
  const [menu, setMenu] = useState(false)
  const [connected, setConnected] = useState(true)
  const [logged, setLogged] = useState<{ key: string | null; lines: LogLine[] }>({ key: null, lines: [] })
  const [, tick] = useState(0)
  const wide = useWide()
  const search = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const on = () => setPlace(readPlace())
    addEventListener('hashchange', on)
    return () => removeEventListener('hashchange', on)
  }, [])
  const go = useCallback((p: Partial<Place>) => writePlace({ ...readPlace(), ...p }), [])

  // Everything below is seen through the repo picked in the sidebar.
  const inRepo = useCallback((x: { owner: string; repo: string }) => !place.repo || `${x.owner}/${x.repo}` === place.repo, [place.repo])
  const scoped: Board = useMemo(() => ({
    runs: board.runs.filter(inRepo), assignments: board.assignments.filter(inRepo),
    inbox: board.inbox.filter(inRepo), repos: board.repos,
  }), [board, inRepo])

  const byKey = useMemo(() => new Map(board.runs.map(r => [runKey(r), r])), [board.runs])
  const lastRun = useCallback((a: Assignment) => a.lastRun ? byKey.get(runKey({ ...a, id: a.lastRun })) : undefined, [byKey])

  const selected = useMemo(() => {
    const sel = place.sel
    if (sel?.startsWith('agent:')) {
      const a = board.assignments.find(x => agentId(x) === sel)
      return { assignment: a, run: a && lastRun(a) }
    }
    if (sel?.startsWith('run:')) {
      const run = byKey.get(sel.slice(4))
      const a = run?.ticket ? board.assignments.find(x => x.key === run.ticket && x.owner === run.owner && x.repo === run.repo) : undefined
      return { assignment: a?.lastRun === run?.id ? a : undefined, run }
    }
    return {}
  }, [place.sel, board, byKey, lastRun])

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

  const todo = useMemo(() => needs(scoped), [scoped])
  const working = scoped.assignments.filter(a => a.state === 'running').length
  useEffect(() => {
    const bits = [working && `${working} working`, todo.length && `${todo.length} need you`].filter(Boolean)
    document.title = bits.length ? `${bits.join(', ')} · sand` : 'sand'
  }, [working, todo.length])

  // The items of the current view, in order, for j and k.
  const [order, setOrder] = useState<string[]>([])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.closest('input, select, textarea') || e.metaKey || e.ctrlKey || e.altKey) {
        if (e.key === 'Escape' && t === search.current) { setQuery(''); search.current?.blur() }
        return
      }
      const v = views.find(x => x.key === e.key)
      if (v) { go({ view: v.id, sel: null }); return }
      if (e.key === '/') { e.preventDefault(); search.current?.focus(); return }
      if (e.key === 'Escape' && place.sel) { go({ sel: null }); return }
      if ((e.key === 'j' || e.key === 'k') && order.length) {
        const i = place.sel ? order.indexOf(place.sel) : -1
        const next = order[Math.max(0, Math.min(order.length - 1, e.key === 'j' ? i + 1 : i < 0 ? 0 : i - 1))]
        go({ sel: next })
        document.querySelector(`[data-sel="${CSS.escape(next)}"]`)?.scrollIntoView({ block: 'nearest' })
      }
    }
    addEventListener('keydown', onKey)
    return () => removeEventListener('keydown', onKey)
  }, [go, order, place.sel])

  const open = useCallback((sel: string) => go({ sel }), [go])
  const close = useCallback(() => go({ sel: null }), [go])
  const title = views.find(v => v.id === place.view)!.label
  const hasDetail = !!(place.sel && (selected.assignment || selected.run))

  return (
    <div className={`shell ${hasDetail && wide ? 'with-inspector' : ''} ${menu ? 'menu-open' : ''}`}>
      <Sky />
      <Sidebar board={board} scoped={scoped} todo={todo.length} place={place} connected={connected}
        onGo={p => { go(p); setMenu(false) }} onClose={() => setMenu(false)} />

      <div className="workspace">
        <header className="topbar">
          <button type="button" className="quiet menu-button" onClick={() => setMenu(m => !m)} aria-label="Menu" aria-expanded={menu}>☰</button>
          <h1 className="view-title">{title}{place.repo && <span className="scope"> in {place.repo}</span>}</h1>
          {place.view !== 'tickets' && (
            <label className="search">
              <span className="visually-hidden">Search</span>
              <input ref={search} type="search" placeholder="Search agents, tickets, branches" value={query} onChange={e => setQuery(e.target.value)} />
              <kbd aria-hidden="true">/</kbd>
            </label>
          )}
        </header>

        <main className="content" id="content">
          {place.view === 'overview' && <OverviewView board={scoped} loaded={loaded} todo={todo} query={query} selected={place.sel}
            lastRun={lastRun} onOpen={open} onGo={v => go({ view: v, sel: null })} onOrder={setOrder} />}
          {place.view === 'agents' && <AgentsView board={scoped} loaded={loaded} query={query} filter={agentFilter} onFilter={setAgentFilter}
            selected={place.sel} lastRun={lastRun} onOpen={open} onOrder={setOrder} />}
          {place.view === 'runs' && <RunsView runs={scoped.runs} loaded={loaded} query={query} filter={runFilter} onFilter={setRunFilter}
            selected={place.sel} onOpen={open} onOrder={setOrder} />}
          {place.view === 'tickets' && <Upload key={place.repo ?? 'all'} repos={board.repos} inbox={board.inbox} repo={place.repo} />}
        </main>
      </div>

      {hasDetail && <Drawer {...selected} log={log} onClose={close} docked={wide} />}
    </div>
  )
}

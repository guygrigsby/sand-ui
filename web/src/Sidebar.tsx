import { views, type Place, type View } from './place'
import type { Board } from './types'
import { Arabic, Star } from './ui'

// Sidebar is the city's map: where to look, how much is in each place, and which repo the whole
// page is seen through.
export default function Sidebar({ board, scoped, todo, place, connected, onGo, onClose }: {
  board: Board; scoped: Board; todo: number; place: Place; connected: boolean
  onGo: (p: Partial<Place>) => void; onClose: () => void
}) {
  const working = scoped.assignments.filter(a => a.state === 'running').length
  const waiting = scoped.inbox.filter(f => f.state === 'waiting').length
  const badge: Record<View, { n: number; tone?: string; label: string } | null> = {
    overview: todo ? { n: todo, tone: 'alert', label: `${todo} need you` } : null,
    agents: working ? { n: working, tone: 'fire', label: `${working} working` } : scoped.assignments.length ? { n: scoped.assignments.length, label: `${scoped.assignments.length} agents` } : null,
    runs: scoped.runs.length ? { n: scoped.runs.length, label: `${scoped.runs.length} runs` } : null,
    tickets: waiting ? { n: waiting, label: `${waiting} waiting` } : null,
  }
  const repoCount = (r: string) => board.assignments.filter(a => `${a.owner}/${a.repo}` === r && a.state === 'running').length

  return (
    <>
      <div className="sidebar-scrim" onClick={onClose} />
      <nav className="sidebar" aria-label="Main">
        <a className="brand" href="#/overview" onClick={e => { e.preventDefault(); onGo({ view: 'overview', sel: null }) }}>
          <Star />
          <span className="brand-name">sand<Arabic>رمل</Arabic></span>
        </a>

        <ul className="nav">
          {views.map(v => {
            const b = badge[v.id]
            return (
              <li key={v.id}>
                <button type="button" className="nav-item" aria-current={place.view === v.id ? 'page' : undefined}
                  onClick={() => onGo({ view: v.id, sel: null })}>
                  <Icon view={v.id} />
                  <span className="nav-label">{v.label}</span>
                  {b && <span className={`badge ${b.tone ?? ''}`} aria-label={b.label}>{b.n}</span>}
                  <kbd aria-hidden="true">{v.key}</kbd>
                </button>
              </li>
            )
          })}
        </ul>

        <h2 className="nav-heading">Repos</h2>
        <ul className="nav repos">
          <li>
            <button type="button" className="nav-item" aria-current={!place.repo ? 'true' : undefined} onClick={() => onGo({ repo: null, sel: null })}>
              <span className="dot" aria-hidden="true" /><span className="nav-label">All repos</span>
            </button>
          </li>
          {board.repos.map(r => {
            const n = repoCount(r)
            return (
              <li key={r}>
                <button type="button" className="nav-item" aria-current={place.repo === r ? 'true' : undefined} onClick={() => onGo({ repo: r, sel: null })} title={r}>
                  <span className={`dot ${n ? 'lit' : ''}`} aria-hidden="true" />
                  <span className="nav-label"><span className="owner">{r.split('/')[0]}/</span>{r.split('/')[1]}</span>
                  {n > 0 && <span className="badge fire" aria-label={`${n} working`}>{n}</span>}
                </button>
              </li>
            )
          })}
        </ul>

        <div className="sidebar-foot">
          <p className={`pulse ${connected ? 'on' : 'off'}`} role="status">{connected ? 'Live from the box' : 'Reconnecting…'}</p>
          <dl className="keys">
            <dt><kbd>/</kbd></dt><dd>Search</dd>
            <dt><kbd>j</kbd> <kbd>k</kbd></dt><dd>Next, previous</dd>
            <dt><kbd>Esc</kbd></dt><dd>Close</dd>
            <dt><kbd>1</kbd>–<kbd>4</kbd></dt><dd>Views</dd>
          </dl>
        </div>
      </nav>
    </>
  )
}

// Icon is each view's mark, drawn in the same brass line as the star.
function Icon({ view }: { view: View }) {
  const d: Record<View, React.ReactNode> = {
    overview: <><rect x="4" y="4" width="16" height="16" /><rect x="4" y="4" width="16" height="16" transform="rotate(45 12 12)" /></>,
    agents: <path d="M12 3c2 3 5 5 5 9a5 5 0 0 1-10 0c0-2 1-3 2-4 0 2 1 3 2 3 0-3 0-5 1-8Z" />,
    runs: <><path d="M4 7h16M4 12h16M4 17h10" /></>,
    tickets: <><path d="M5 4h10l4 4v12H5Z" /><path d="M15 4v4h4M8 12h8M8 16h6" /></>,
  }
  return <svg className="icon" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round">{d[view]}</svg>
}

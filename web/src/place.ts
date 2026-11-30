import type { Assignment } from './types'

// View is one of the page's places, each with the key that goes there.
export type View = 'overview' | 'agents' | 'runs' | 'tickets'
export const views: { id: View; label: string; key: string }[] = [
  { id: 'overview', label: 'Overview', key: '1' },
  { id: 'agents', label: 'Agents', key: '2' },
  { id: 'runs', label: 'Runs', key: '3' },
  { id: 'tickets', label: 'Tickets', key: '4' },
]

// Place is where the page is, kept in the URL hash so a reload or a link lands in the same spot:
// #/<view>/<selection>?repo=<owner>/<repo>. A selection is agent:<owner>/<repo>/<key> or
// run:<owner>/<repo>/<id>.
export type Place = { view: View; sel: string | null; repo: string | null }

export function readPlace(): Place {
  const [path, query = ''] = location.hash.replace(/^#\/?/, '').split('?')
  const [v, ...rest] = path.split('/')
  const view = views.some(x => x.id === v) ? (v as View) : 'overview'
  return { view, sel: rest.length ? decodeURIComponent(rest.join('/')) : null, repo: new URLSearchParams(query).get('repo') }
}

export function writePlace(p: Place) {
  const q = p.repo ? `?repo=${encodeURIComponent(p.repo)}` : ''
  location.hash = `/${p.view}${p.sel ? `/${p.sel}` : ''}${q}`
}

export const agentId = (a: Assignment) => `agent:${a.owner}/${a.repo}/${a.key}`

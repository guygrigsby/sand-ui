import { useEffect, useRef, useState } from 'react'
import { age, assignmentStatus, cap, isQuiet } from './status'
import type { Assignment, LogLine, Run } from './types'
import { Command } from './ui'

// Drawer shows one agent or one run: its log first, then what to do, then the record behind it.
// On a wide screen it is docked beside the list, the way an inspector is, and leaves focus where
// it is so j and k keep walking the list. On a narrow one it covers the page as a dialog, takes
// focus, and gives it back to the card or row that opened it when it closes.
export default function Drawer({ assignment, run, log, onClose, docked }: {
  assignment?: Assignment; run?: Run; log: LogLine[]; onClose: () => void; docked: boolean
}) {
  const close = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (docked) return
    const opener = document.activeElement as HTMLElement | null
    close.current?.focus()
    return () => opener?.focus()
  }, [docked])

  const status = assignment ? assignmentStatus(assignment, run) : undefined
  const title = assignment ? cap(assignment.agent) : run ? `${cap(run.kind)} run` : ''
  const tone = status?.tone ?? run?.state ?? 'unknown'
  const label = status?.label ?? (run ? cap(run.state) : '')

  return (
    <div className={docked ? 'inspector-dock' : 'scrim'} onClick={docked ? undefined : onClose}>
      <aside className={`drawer ${docked ? 'docked' : ''}`} role={docked ? 'complementary' : 'dialog'} aria-modal={docked ? undefined : true}
        aria-labelledby="drawer-title" onClick={e => e.stopPropagation()}>
        <header className="drawer-head">
          <div>
            <h2 id="drawer-title">{title}</h2>
            <div className="drawer-sub">
              <span className={`state ${tone}`}>{label}</span>
              {assignment && <span><span className="key">{assignment.key}</span> {assignment.summary}</span>}
              {!assignment && run && <span>{run.owner}/{run.repo}{run.ticket && <> · <span className="key">{run.ticket}</span></>}</span>}
            </div>
          </div>
          <button ref={close} type="button" className="quiet close" onClick={onClose} aria-label="Close">✕</button>
        </header>

        {run && (
          <p className="times">
            Started {age(run.startedAt)} ago
            {run.end ? `, ran ${age(run.startedAt, run.end.endedAt)}` : run.state === 'running' ? `, working for ${age(run.startedAt)}` : ''}
            {run.loggedAt && run.state === 'running' && <span className={isQuiet(run) ? 'warn' : ''}>. Last stirred {age(run.loggedAt)} ago{isQuiet(run) && ', which is a long silence'}</span>}
          </p>
        )}

        <Actions assignment={assignment} run={run} />

        {run ? <Log lines={log} /> : <p className="muted">No run yet: the Mac has assigned it, and its agent has not started.</p>}

        {assignment && (
          <details>
            <summary>Ticket</summary>
            <dl>
              <dt>Branch</dt><dd className="mono">{assignment.branch}</dd>
              <dt>Worktree</dt><dd className="mono">{assignment.worktree}</dd>
              <dt>From</dt><dd className="mono">{assignment.base} at {assignment.baseCommit.slice(0, 12)}</dd>
              <dt>Assigned</dt><dd>{age(assignment.createdAt)} ago, from a {assignment.source}</dd>
              {assignment.prTitle && <><dt>PR title</dt><dd>{assignment.prTitle}</dd></>}
              {assignment.withdrawal && <><dt>Withdrawn</dt><dd>{assignment.withdrawal.reason}</dd></>}
            </dl>
            <pre className="prompt">{assignment.description || 'The ticket has no description.'}</pre>
          </details>
        )}
        {run && (
          <details>
            <summary>Run</summary>
            <dl>
              <dt>Run</dt><dd className="mono">{run.id}</dd>
              <dt>Checkout</dt><dd className="mono">{run.checkout}{run.branch && ` on ${run.branch}`}</dd>
              <dt>Command</dt><dd className="mono">{run.command}</dd>
              {run.session && <><dt>Session</dt><dd className="mono">{run.session}</dd></>}
              {run.end && <><dt>Ended</dt><dd>{run.end.outcome}, exit {run.end.exitCode} <span className="mono muted">{run.end.evidence}</span></dd></>}
            </dl>
            <pre className="prompt">{run.prompt}</pre>
          </details>
        )}
      </aside>
    </div>
  )
}

// Actions are the commands this state calls for, on whichever machine runs them.
function Actions({ assignment, run }: { assignment?: Assignment; run?: Run }) {
  const items: { text: string; where: string; why: string }[] = []
  if (assignment?.state === 'idle' && assignment.prTitle && !assignment.publication)
    items.push({ text: 'sand up', where: 'Mac', why: 'Signs, pushes and opens the draft PR.' })
  if (run?.state === 'running')
    items.push({ text: `systemctl --user stop ${run.unit}`, where: 'box', why: 'Stops this run. Its log stays.' })
  if (assignment?.publication)
    return <p className="actions"><a href={assignment.publication.url} target="_blank" rel="noreferrer">Open PR #{assignment.publication.pr} on GitHub</a></p>
  if (items.length === 0) return null
  return (
    <ul className="actions">
      {items.map(i => <li key={i.text}><Command text={i.text} where={i.where} /> <span className="muted">{i.why}</span></li>)}
    </ul>
  )
}

// Log follows the end while the reader is at the end, and offers the way back when they are not.
function Log({ lines }: { lines: LogLine[] }) {
  const ref = useRef<HTMLDivElement>(null)
  const [pinned, setPinned] = useState(true)
  useEffect(() => {
    const el = ref.current
    if (el && pinned) el.scrollTop = el.scrollHeight
  }, [lines, pinned])
  return (
    <div className="log-wrap">
      <div className="log mono" ref={ref} tabIndex={0} aria-label="Log"
        onScroll={e => { const el = e.currentTarget; setPinned(el.scrollHeight - el.scrollTop - el.clientHeight < 24) }}>
        {lines.length === 0 ? <div className="tool">Nothing written yet.</div> : lines.map((l, i) => <div key={i} className={l.kind}>{l.text}</div>)}
      </div>
      {!pinned && <button type="button" className="jump" onClick={() => setPinned(true)}>Jump to latest ↓</button>}
    </div>
  )
}

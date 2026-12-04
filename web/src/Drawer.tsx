import { Fragment, useEffect, useRef, useState } from 'react'
import { age, assignmentStatus, canRetry, cap, checkLabel, dispatchError, isQuiet, isReady, olderAnswer, question } from './status'
import type { Assignment, HelpRequest, LogLine, Run } from './types'
import { act } from './api'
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
              {assignment?.tier && <span className={`tier ${assignment.tier}`} title={assignment.tierReason}>{cap(assignment.tier)}</span>}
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
        {assignment && isReady(assignment) && <Up a={assignment} />}
        {assignment && canRetry(assignment) && <RetryButton a={assignment} />}
        {assignment && question(assignment) && <Answer key={question(assignment)!.id} a={assignment} h={question(assignment)!} />}
        {assignment?.state === 'stuck' && <pre className="prompt">{dispatchError(assignment)?.error}</pre>}

        {run ? <Log lines={log} /> : <p className="muted">No run yet: the Mac has assigned it, and its agent has not started.</p>}

        {assignment && (
          <details>
            <summary>Ticket</summary>
            <dl>
              <dt>Branch</dt><dd className="mono">{assignment.branch}</dd>
              <dt>Worktree</dt><dd className="mono">{assignment.worktree}</dd>
              <dt>From</dt><dd className="mono">{assignment.base} at {assignment.baseCommit.slice(0, 12)}</dd>
              <dt>Assigned</dt><dd>{age(assignment.createdAt)} ago, from a {assignment.source}</dd>
              {assignment.tier && <><dt>Model</dt><dd>{cap(assignment.tier)}{assignment.tierReason && <span className="muted">: {assignment.tierReason}</span>}</dd></>}
              {assignment.prTitle && <><dt>PR title</dt><dd>{assignment.prTitle}</dd></>}
              {assignment.withdrawal && <><dt>Withdrawn</dt><dd>{assignment.withdrawal.reason}</dd></>}
            </dl>
            <pre className="prompt">{assignment.description || 'The ticket has no description.'}</pre>
          </details>
        )}
        {assignment?.checks?.map(c => (
          <details key={c.name}>
            <summary>{cap(checkLabel(c.name))}</summary>
            <dl>
              <dt>Run</dt><dd className="mono">{c.run}</dd>
              {c.startedAt && <><dt>Started</dt><dd>{age(c.startedAt)} ago</dd></>}
              <dt>Outcome</dt><dd>{c.outcome ?? 'Still running'}</dd>
              {c.resumedRun && <><dt>Answered in</dt><dd className="mono">{c.resumedRun === 'none' ? 'No session to resume' : c.resumedRun}</dd></>}
            </dl>
            {c.report && <pre className="prompt">{c.report}</pre>}
            <CheckInput key={c.run} a={assignment} run={c.run} label={checkLabel(c.name)} />
          </details>
        ))}
        {assignment?.help?.map(h => (
          <details key={h.id}>
            <summary>Help: {h.id}</summary>
            <dl>
              <dt>Asked</dt><dd>{cap(h.to)}{h.from !== assignment.agent && <span className="muted">, by {cap(h.from)}</span>}</dd>
              {h.helper && <><dt>Helper</dt><dd>{h.helper === 'none' ? 'None' : cap(h.helper)}{h.helperRun && <span className="mono muted"> {h.helperRun}</span>}</dd></>}
              {h.outcome && <><dt>Outcome</dt><dd>{h.outcome}</dd></>}
              {h.resumedRun && <><dt>Resumed in</dt><dd className="mono">{h.resumedRun === 'none' ? 'No session to resume' : h.resumedRun}</dd></>}
            </dl>
            <pre className="prompt">{h.question}</pre>
            {h.answer && <pre className="prompt">{h.answer}</pre>}
          </details>
        ))}
        {assignment && [...(assignment.retries ?? []), ...(assignment.help ?? []).flatMap(h => h.retries ?? [])].length > 0 && (
          <details>
            <summary>Retries</summary>
            <dl>{[...(assignment.retries ?? []), ...(assignment.help ?? []).flatMap(h => h.retries ?? [])]
              .sort((x, y) => y.retriedAt.localeCompare(x.retriedAt))
              .map(r => <Fragment key={r.retriedAt}><dt>{age(r.retriedAt)} ago</dt><dd>{r.outcome}{r.run && <span className="mono muted"> {r.run}</span>}</dd></Fragment>)}</dl>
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
        {assignment && assignment.state !== 'withdrawn' && assignment.state !== 'merged' && <Withdraw a={assignment} running={run?.state === 'running'} />}
        {assignment?.state === 'withdrawn' && <Reinstate a={assignment} />}
      </aside>
    </div>
  )
}

// Withdraw ends the assignment from the page: its run stops if one is going, and the reason is
// recorded. Its worktree and branch stay, so nothing it did is lost.
function Withdraw({ a, running }: { a: Assignment; running: boolean }) {
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true); setError('')
    const why = await act(`/api/withdraw/${a.owner}/${a.repo}/${a.key}`, reason)
    setBusy(false)
    if (why) setError(why); else setOpen(false)
  }
  if (!open) return (
    <div className="withdraw">
      <button type="button" className="quiet danger" onClick={() => setOpen(true)}>Withdraw {cap(a.agent)}…</button>
    </div>
  )
  return (
    <form className="withdraw open" onSubmit={submit}>
      <label htmlFor="reason">Why withdraw {cap(a.agent)} from {a.key}?</label>
      <textarea id="reason" rows={3} value={reason} onChange={e => setReason(e.target.value)} autoFocus required
        placeholder="Needs a design call before anyone codes it" />
      <p className="muted">{running ? 'Stops its run now. ' : ''}Its worktree and branch stay as they are, and the ticket can be assigned again later.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="row end">
        <button type="button" className="quiet" onClick={() => setOpen(false)}>Cancel</button>
        <button type="submit" className="primary danger" disabled={busy || !reason.trim()}>{busy ? 'Withdrawing…' : `Withdraw ${cap(a.agent)}`}</button>
      </div>
    </form>
  )
}

// Answer is the operator's reply to an agent's question. The answer goes back as the agent's next
// prompt, and the first one sent is the one it gets.
function Answer({ a, h }: { a: Assignment; h: HelpRequest }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true); setError('')
    const why = await act(`/api/help/${a.owner}/${a.repo}/${h.id}/answer`, text)
    setBusy(false)
    if (why) setError(why)
  }
  return (
    <form className="withdraw open" onSubmit={submit}>
      <label htmlFor="answer">{cap(h.from)} asks you, on <span className="key">{h.ticket}</span>:</label>
      <pre className="prompt">{h.question}</pre>
      <textarea id="answer" rows={4} value={text} onChange={e => setText(e.target.value)} required />
      {h.notified && <p className="muted">The Mac was told of this question.</p>}
      <p className="muted">Your answer resumes {cap(h.from)}'s session as its next prompt. The question is the agent's words, so judge them as such.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="row end">
        <button type="submit" className="primary" disabled={busy || !text.trim()}>{busy ? 'Sending…' : `Answer ${cap(h.from)}`}</button>
      </div>
    </form>
  )
}

// RetryButton asks sand's dispatcher to redo the failed step. The dispatcher works out which
// step that is and keeps the failed attempt's files beside the new one.
function RetryButton({ a }: { a: Assignment }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const retry = async () => {
    setBusy(true); setError('')
    const why = await act(`/api/retry/${a.owner}/${a.repo}/${a.key}`)
    setBusy(false)
    if (why) setError(why)
  }
  return (
    <div className="withdraw">
      <button type="button" className="primary" disabled={busy} onClick={retry}>{busy ? 'Asking…' : 'Retry the failed step'}</button>
      <p className="muted">sand's dispatcher redoes the step that failed. The failed attempt's record stays beside it.</p>
      {error && <p className="error" role="alert">{error}</p>}
    </div>
  )
}

// Up asks the Mac to open the ticket's PR. The Mac checks the ticket again and asks in a dialog,
// so nothing opens until it is approved there.
function Up({ a }: { a: Assignment }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const rec = olderAnswer(a) ? undefined : a.publishRecord
  const ask = async () => {
    setBusy(true); setError('')
    const why = await act(`/api/publish/${a.owner}/${a.repo}/${a.key}`)
    setBusy(false)
    if (why) setError(why)
  }
  return (
    <div className="withdraw">
      {a.publishRequest?.pending
        ? <p className="muted">Asked the Mac {age(a.publishRequest.requestedAt)} ago. Approve it in the dialog there.</p>
        : <>
          {rec?.outcome === 'opened' && <p className="muted">The Mac opened <a href={https(rec.pr)} target="_blank" rel="noreferrer">its PR</a> {age(rec.at)} ago.</p>}
          {rec?.outcome === 'declined' && <p className="muted">You declined it on the Mac {age(rec.at)} ago.</p>}
          {rec?.outcome === 'failed' && <><p className="error">sand up failed on the Mac {age(rec.at)} ago:</p><pre className="prompt">{rec.why}</pre></>}
          {a.publishRequest && !rec && <p className="muted">The Mac did not answer the last request. Is sand watch running there?</p>}
          <button type="button" className="primary" disabled={busy} onClick={ask}>{busy ? 'Asking…' : 'Ask the Mac to open the PR'}</button>
          <p className="muted">The Mac checks the ticket again and asks you to approve before sand up runs.</p>
        </>}
      {error && <p className="error" role="alert">{error}</p>}
    </div>
  )
}

// CheckInput shows the commits and diff a branch check read, fetched only when asked: a diff can
// run to megabytes, and the board refetches on every change.
function CheckInput({ a, run, label }: { a: Assignment; run: string; label: string }) {
  const [input, setInput] = useState<{ commits: string; diff: string } | null>(null)
  const show = async () => {
    const [commits, diff] = await Promise.all(['commits.txt', 'diff.patch'].map(f =>
      fetch(`/api/runs/${a.owner}/${a.repo}/${run}/${f}`).then(r => r.ok ? r.text() : '').catch(() => '')))
    setInput({ commits, diff })
  }
  if (!input) return <button type="button" className="quiet" onClick={show}>Show what the {label} read</button>
  if (!input.commits && !input.diff) return <p className="muted">Its run kept no diff. Checks started before sand kept one have none.</p>
  return <>
    {input.commits && <pre className="prompt">{input.commits}</pre>}
    {input.diff && <pre className="prompt">{input.diff}</pre>}
  </>
}

// Reinstate undoes a withdrawal. The withdrawal stays on the box as a record, and the ticket's
// next step starts.
function Reinstate({ a }: { a: Assignment }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const reinstate = async () => {
    setBusy(true); setError('')
    const why = await act(`/api/reinstate/${a.owner}/${a.repo}/${a.key}`)
    setBusy(false)
    if (why) setError(why)
  }
  return (
    <div className="withdraw">
      <p className="muted">Reinstating puts {cap(a.agent)} back on {a.key} and starts its next step. The withdrawal stays on the box as a record.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <button type="button" className="quiet" disabled={busy} onClick={reinstate}>{busy ? 'Reinstating…' : `Reinstate ${cap(a.agent)}`}</button>
    </div>
  )
}

// https is url when it is an https link, else nothing: a PR link comes from a file an agent can
// write, so it must not be a script or another scheme.
const https = (url?: string) => url?.startsWith('https://') ? url : undefined

// Actions are the commands this state calls for, on whichever machine runs them.
function Actions({ assignment, run }: { assignment?: Assignment; run?: Run }) {
  const items: { text: string; where: string; why: string }[] = []
  if (assignment && isReady(assignment))
    items.push({ text: 'sand up', where: 'Mac', why: 'Signs, pushes and opens the draft PR.' })
  if (run?.state === 'running')
    items.push({ text: `systemctl --user stop ${run.unit}`, where: 'box', why: 'Stops this run. Its log stays.' })
  if (assignment?.merge && run?.state !== 'running')
    return <p className="actions"><a href={https(assignment.merge.pr)} target="_blank" rel="noreferrer">Open the merged PR on GitHub</a></p>
  if (assignment?.publication && run?.state !== 'running')
    return <p className="actions"><a href={https(assignment.publication.url)} target="_blank" rel="noreferrer">Open PR #{assignment.publication.pr} on GitHub</a></p>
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

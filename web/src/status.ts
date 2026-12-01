import { runKey, type Assignment, type Board, type Run } from './types'

// Status is how an assignment reads to the operator: a short label, the sentence behind it,
// and the colour class the state draws with.
export type Status = { label: string; detail: string; tone: string }

export function assignmentStatus(a: Assignment, run?: Run): Status {
  switch (a.state) {
    case 'running': return { label: 'Working', detail: run?.activity || 'Started, nothing said yet.', tone: 'running' }
    case 'queued': return { label: 'Waiting to start', detail: 'Assigned on the Mac, no run yet.', tone: 'queued' }
    case 'failed': return { label: 'Failed', detail: run?.end?.outcome === 'lost' || run?.state === 'lost'
      ? 'Its run vanished without an end: a reboot or a crash.' : 'Its last run failed. The log says why.', tone: 'failed' }
    case 'retrying': return { label: 'Retrying', detail: 'Waiting for the dispatcher to redo the failed step. A running agent holds it until its run ends.', tone: 'running' }
    case 'stuck': return { label: 'Stuck', detail: dispatchError(a)?.error.split('\n')[0] ?? '', tone: 'failed' }
    case 'asking-help': return askingHelp(a, run)
    case 'auditing': return { label: 'Being audited', detail: run?.activity || 'The audit is reading the branch.', tone: 'running' }
    case 'peer-reviewing': return { label: 'Being peer reviewed', detail: run?.activity || 'The peer reviewer is reading the branch.', tone: 'running' }
    case 'answering-audit': case 'answering-peer-review': {
      const l = checkLabel(a.state.replace(/^answering-/, ''))
      return { label: `Answering its ${l}`, detail: run?.activity || `Resumed with the ${l}'s findings.`, tone: 'running' }
    }
    case 'audit-failed': case 'peer-review-failed': {
      const l = checkLabel(a.state.replace(/-failed$/, ''))
      return { label: `${cap(l)} failed`, detail: `The ${l} never produced a report. Its record says why.`, tone: 'failed' }
    }
    case 'audit-forged': case 'peer-review-forged': {
      const l = checkLabel(a.state.replace(/-forged$/, ''))
      return { label: `${cap(l)} not on record`, detail: `Its ${l} files name no ${l} the box's dispatcher ran.`, tone: 'failed' }
    }
    case 'merged': return { label: 'Merged', detail: 'Its PR merged, and its agent is free.', tone: 'finished' }
    case 'withdrawn': return { label: 'Withdrawn', detail: a.withdrawal?.reason ?? '', tone: 'withdrawn' }
    case 'idle':
      if (a.publication) return { label: `PR #${a.publication.pr} open`, detail: a.prTitle ?? '', tone: 'finished' }
      if (isReady(a)) {
        if (a.publishRequest?.pending) return { label: 'Asked the Mac', detail: 'Approve it in the dialog on the Mac to open the PR.', tone: 'ready' }
        if (a.publishRecord?.outcome === 'failed' && !olderAnswer(a)) return { label: 'Up failed', detail: a.publishRecord.why?.split('\n').pop() ?? '', tone: 'failed' }
        return { label: 'Ready to publish', detail: a.prTitle ?? '', tone: 'ready' }
      }
      if (a.prTitle) return { label: `Waiting for its ${checkLabel(missingCheck(a) ?? '')}`, detail: `Its ${checkLabel(missingCheck(a) ?? '')} has not started.`, tone: 'stopped' }
      return { label: 'Stopped short', detail: 'Finished without a PR description. The log says why.', tone: 'stopped' }
  }
  return { label: a.state, detail: '', tone: 'unknown' }
}

// askingHelp says where the agent's open help request stands.
function askingHelp(a: Assignment, run?: Run): Status {
  const h = a.help?.find(h => !h.resumedRun)
  const tone = 'running'
  if (!h) return { label: 'Asking for help', detail: '', tone }
  if (h.to === 'operator' && !h.outcome) return { label: 'Asks you', detail: h.question.split('\n')[0], tone: 'stopped' }
  if (h.outcome === 'refused') return { label: 'Help refused', detail: h.answer ?? '', tone }
  if (h.answer) return { label: 'Help answered', detail: `${cap(h.helper ?? '')} answered. The agent resumes next.`, tone }
  if (h.helper) return { label: 'Asking for help', detail: `${cap(h.helper)} is answering: ${run?.activity || 'started, nothing said yet.'}`, tone }
  return { label: 'Asking for help', detail: `Asked ${h.to}. The helper starts next.`, tone }
}

// dispatchError is the step sand's dispatcher cannot take for the assignment: on its ticket, or on
// a help request of its still open.
export const dispatchError = (a: Assignment) => a.dispatchError ?? a.help?.find(h => !h.resumedRun && h.dispatchError)?.dispatchError

// question is the assignment's question to the operator still waiting for an answer.
export const question = (a: Assignment) => a.state === 'asking-help' ? a.help?.find(h => h.to === 'operator' && !h.outcome && !h.resumedRun) : undefined

// canRetry reports whether the assignment has a failed step the dispatcher can redo.
export const canRetry = (a: Assignment) => ['failed', 'stuck', 'audit-failed', 'peer-review-failed'].includes(a.state)

// isReady reports whether sand up would open the assignment's PR: its agent is done, and its
// branch checks' findings each went back to the agent, and those runs finished.
export const isReady = (a: Assignment) => a.state === 'idle' && !!a.prTitle && !a.publication && !missingCheck(a)

// olderAnswer reports whether the Mac's publish answer predates the last request, so it answers
// an earlier one.
export const olderAnswer = (a: Assignment) =>
  !!a.publishRequest && !!a.publishRecord && Date.parse(a.publishRecord.at) < Date.parse(a.publishRequest.requestedAt)

// checkLabels names sand's branch checks, in the order its dispatcher runs them.
const checkLabels: Record<string, string> = { audit: 'audit', 'peer-review': 'peer review' }
export const checkLabel = (name: string) => checkLabels[name] ?? name

// missingCheck is the first branch check the assignment has no report from.
export const missingCheck = (a: Assignment) =>
  Object.keys(checkLabels).find(n => !a.checks?.some(c => c.name === n && c.outcome === 'done'))

// Need is one thing on the page that waits on the operator, and what to do about it.
export type Need = { id: string; title: string; action: string; open?: string; command?: string }

export function needs(b: Board): Need[] {
  const out: Need[] = []
  const byKey = new Map(b.runs.map(r => [runKey(r), r]))
  for (const a of b.assignments) {
    const run = a.lastRun ? byKey.get(runKey({ ...a, id: a.lastRun })) : undefined
    const open = run ? `run:${runKey(run)}` : undefined
    const who = `${cap(a.agent)} on ${a.key}`
    if (a.state === 'failed') out.push({ id: `f-${a.key}`, title: `${who} failed`, action: 'Read the log, then Retry it from its inspector.', open })
    const q = question(a)
    if (q) out.push({ id: `q-${a.key}-${q.id}`, title: `${who} asks you`, action: q.question.split('\n')[0], open })
    if (a.state === 'stuck')
      out.push({ id: `d-${a.key}`, title: `${who} is stuck`, action: 'The box\'s dispatcher cannot take its next step. Fix what it says, then Retry it from its inspector.', open })
    for (const n of Object.keys(checkLabels)) {
      const l = checkLabel(n)
      if (a.state === `${n}-failed`)
        out.push({ id: `a-${n}-${a.key}`, title: `${cap(a.agent)}'s ${l} of ${a.key} failed`, action: 'Its record says why. Fix that, then Retry it from its inspector.', open })
      if (a.state === `${n}-forged`)
        out.push({ id: `g-${n}-${a.key}`, title: `${cap(a.agent)}'s ${l} of ${a.key} is not on record`, action: `sand up will not open its PR. Delete ${n}-run.md, ${n}.md and ${n}-resumed.md in tickets/${a.key}/, then run it again from the Mac:`, command: 'sand dispatch', open })
    }
    const missing = missingCheck(a)
    if (a.state === 'idle' && a.prTitle && !a.publication && missing && !a.checks?.some(c => c.name === missing))
      out.push({ id: `w-${a.key}`, title: `${who} is waiting for its ${checkLabel(missing)}`, action: `Its ${checkLabel(missing)} has not started. Start it from the Mac:`, command: 'sand dispatch', open })
    if (isReady(a) && !a.publishRequest?.pending)
      out.push({ id: `p-${a.key}`, title: a.publishRecord?.outcome === 'failed' && !olderAnswer(a) ? `sand up failed for ${who}` : `${who} is ready to publish`,
        action: 'Ask the Mac from its inspector, or run on the Mac:', command: 'sand up', open })
    if (a.state === 'idle' && !a.prTitle) out.push({ id: `s-${a.key}`, title: `${who} stopped without a PR description`, action: 'Its log says why the ticket could not be done.', open })
  }
  for (const r of b.runs) {
    if (r.ticket || !['failed', 'lost'].includes(r.state)) continue
    out.push({ id: `r-${runKey(r)}`, title: `A ${r.kind === 'ci' ? 'CI' : r.kind} run in ${r.repo} ${r.state === 'lost' ? 'vanished' : 'failed'}`, action: 'Read its log.', open: `run:${runKey(r)}` })
  }
  for (const f of b.inbox) {
    if (f.state === 'rejected') out.push({ id: `i-${f.name}`, title: `${f.name} was rejected`, action: f.error ?? 'sand could not read it.' })
  }
  return out
}

export const cap = (s: string) => s === 'ci' ? 'CI' : s.charAt(0).toUpperCase() + s.slice(1)

export function age(from?: string, to?: string) {
  if (!from) return ''
  const s = Math.max(0, ((to ? Date.parse(to) : Date.now()) - Date.parse(from)) / 1000)
  if (s < 60) return `${Math.floor(s)}s`
  if (s < 3600) return `${Math.floor(s / 60)}m`
  if (s < 86400) return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`
  return `${Math.floor(s / 86400)}d`
}

// quiet is how long a working run may say nothing before the page calls it quiet.
export const quiet = 10 * 60
export const isQuiet = (r?: Run) => !!r && r.state === 'running' && !!r.loggedAt && (Date.now() - Date.parse(r.loggedAt)) / 1000 > quiet

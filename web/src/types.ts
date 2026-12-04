export type RunEnd = { outcome: string; exitCode: number; endedAt: string; evidence: string }
export type Run = {
  id: string; owner: string; repo: string; kind: string; command: string; session: string
  unit: string; checkout: string; ticket?: string; branch?: string; startedAt: string; prompt: string
  end: RunEnd | null; state: string; activity: string; loggedAt?: string
}
export type Assignment = {
  key: string; owner: string; repo: string; summary: string; source: string; agent: string; tier?: string; tierReason?: string
  branch: string; worktree: string; base: string; baseCommit: string; createdAt: string
  description: string; prTitle?: string; publication?: { pr: number; url: string }
  withdrawal?: { reason: string; withdrawnAt: string }; merge?: { pr: string; head: string; mergedAt: string }; publishRequest?: { requestedAt: string; pending: boolean }; retryRequest?: RetryRequest; retries?: Retry[]
  publishRecord?: { outcome: string; pr?: string; at: string; why?: string }; checks?: BranchCheck[]; help?: HelpRequest[]; dispatchError?: DispatchError; state: string; lastRun?: string; activity: string
}
export type HelpRequest = {
  id: string; from: string; to: string; ticket: string; question: string
  helper?: string; helperRun?: string; outcome?: string; answer?: string; resumedRun?: string; dispatchError?: DispatchError; notified?: boolean
  retryRequest?: RetryRequest; retries?: Retry[]
}
export type RetryRequest = { requestedAt: string; by: string }
export type Retry = { outcome: string; run?: string; retriedAt: string }
export type DispatchError = { at: string; error: string }
export type BranchCheck = { name: string; run: string; startedAt: string; outcome?: string; report?: string; resumedRun?: string; forged?: boolean }
export type InboxFile = { owner: string; repo: string; name: string; state: string; error?: string; tickets: Ticket[] | null }
export type Ticket = { key: string; summary: string; description?: string }
export type Board = { runs: Run[]; assignments: Assignment[]; inbox: InboxFile[]; repos: string[] }
export type LogLine = { kind: string; text: string }

export const runKey = (r: { owner: string; repo: string; id: string }) => `${r.owner}/${r.repo}/${r.id}`

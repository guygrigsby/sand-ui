package main

// Assignments are read from tickets/<KEY>/ on the box, written by `sand new` on the Mac: ticket.md
// for the ticket and who works it, pr-title.txt and pr-description.md when the agent is done,
// published.md and withdrawn.md as later facts. sand's dispatcher on the box adds each branch
// check's markers there and help requests under help/. The state is derived from those and from the
// runs that name the ticket (sand docs/specs/tickets.md, States), never stored.

import (
	"bytes"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

// Assignment is one ticket that one named agent works, in its own worktree on its own branch.
type Assignment struct {
	Key            string          `json:"key" yaml:"key"`
	Owner          string          `json:"owner" yaml:"-"`
	Repo           string          `json:"repo" yaml:"-"`
	Summary        string          `json:"summary" yaml:"summary"`
	Source         string          `json:"source" yaml:"source"`
	Agent          string          `json:"agent" yaml:"agent"`
	Tier           string          `json:"tier,omitempty" yaml:"tier"`              // the model tier sand's triage gave it: opus, sonnet or haiku
	TierReason     string          `json:"tierReason,omitempty" yaml:"tier_reason"` // triage's words for why
	Branch         string          `json:"branch" yaml:"branch"`
	Worktree       string          `json:"worktree" yaml:"worktree"`
	Base           string          `json:"base" yaml:"base"`
	BaseCommit     string          `json:"baseCommit" yaml:"base_commit"`
	CreatedAt      string          `json:"createdAt" yaml:"created_at"`
	Description    string          `json:"description" yaml:"-"`
	PRTitle        string          `json:"prTitle,omitempty" yaml:"-"`
	Publication    *Publication    `json:"publication,omitempty" yaml:"-"`
	Withdrawal     *Withdrawal     `json:"withdrawal,omitempty" yaml:"-"`
	Merge          *Merge          `json:"merge,omitempty" yaml:"-"`
	PublishRequest *PublishRequest `json:"publishRequest,omitempty" yaml:"-"`
	RetryRequest   *RetryRequest   `json:"retryRequest,omitempty" yaml:"-"`
	Retries        []Retry         `json:"retries,omitempty" yaml:"-"`
	agentRun       string          // the id of the agent's own last run, set with State
	PublishRecord  *PublishRecord  `json:"publishRecord,omitempty" yaml:"-"`
	Checks         []BranchCheck   `json:"checks,omitempty" yaml:"-"`
	Help           []HelpRequest   `json:"help,omitempty" yaml:"-"`
	DispatchError  *DispatchError  `json:"dispatchError,omitempty" yaml:"-"`
	State          string          `json:"state" yaml:"-"`
	LastRun        string          `json:"lastRun,omitempty" yaml:"-"`
	Activity       string          `json:"activity" yaml:"-"`
}

// Publication is published.md: the Mac signed and pushed the branch and opened its draft PR.
type Publication struct {
	PR          int    `json:"pr" yaml:"pr"`
	URL         string `json:"url" yaml:"url"`
	Head        string `json:"head" yaml:"head"`
	PublishedAt string `json:"publishedAt" yaml:"published_at"`
}

// Merge is merged.md: the ticket's PR merged, and the Mac removed its worktree and branch. The
// assignment is over and its agent is free.
type Merge struct {
	PR       string `json:"pr" yaml:"pr"`
	Head     string `json:"head" yaml:"head"`
	MergedAt string `json:"mergedAt" yaml:"merged_at"`
}

// Withdrawal is withdrawn.md: the operator ended the assignment.
type Withdrawal struct {
	Reason      string `json:"reason" yaml:"reason"`
	WithdrawnAt string `json:"withdrawnAt" yaml:"withdrawn_at"`
}

// BranchCheck is one check sand's dispatcher runs over a finished branch: its run file when the
// check starts, its report, and its resumed file once the agent's session takes the findings.
type BranchCheck struct {
	Name        string `json:"name" yaml:"-"` // audit or peer-review
	Run         string `json:"run" yaml:"run"`
	StartedAt   string `json:"startedAt" yaml:"started_at"`
	Outcome     string `json:"outcome,omitempty" yaml:"-"`    // done or failed; empty while it runs
	Report      string `json:"report,omitempty" yaml:"-"`     // what the check found, or why it failed
	ResumedRun  string `json:"resumedRun,omitempty" yaml:"-"` // the agent's resume run, or none with no session
	ReportRun   string `json:"-" yaml:"-"`                    // the run the report says wrote it
	ResumeState string `json:"-" yaml:"-"`                    // the resume run's state
	Forged      bool   `json:"forged,omitempty" yaml:"-"`     // the files match no check and resume the dispatcher ran
}

// branchCheck is how sand names one check: <name>-run.md, <name>.md and <name>-resumed.md, run
// kind name, and a report that begins with head. They run in this order, each after the last is
// answered.
type branchCheck struct{ name, head, running string }

var branchChecks = []branchCheck{
	{"audit", "AUDIT REPORT", "auditing"},
	{"peer-review", "PEER REVIEW", "peer-reviewing"},
}

// HelpRequest is one agent's question to another, in help/<id>/: request.md from the asker, then
// helper.md, response.md and resumed.md as sand's dispatcher moves it on.
type HelpRequest struct {
	ID            string         `json:"id" yaml:"-"`
	From          string         `json:"from" yaml:"from"`
	To            string         `json:"to" yaml:"to"` // an agent's name or a tier
	Ticket        string         `json:"ticket" yaml:"ticket"`
	Question      string         `json:"question" yaml:"-"`
	Helper        string         `json:"helper,omitempty" yaml:"-"` // none when refused
	HelperRun     string         `json:"helperRun,omitempty" yaml:"-"`
	Outcome       string         `json:"outcome,omitempty" yaml:"-"` // the helper run's outcome, or refused
	Answer        string         `json:"answer,omitempty" yaml:"-"`
	ResumedRun    string         `json:"resumedRun,omitempty" yaml:"-"` // the asker's resume run, or none with no session
	DispatchError *DispatchError `json:"dispatchError,omitempty" yaml:"-"`
	Notified      bool           `json:"notified,omitempty" yaml:"-"` // asked.md: the Mac was told of a question to the operator
	RetryRequest  *RetryRequest  `json:"retryRequest,omitempty" yaml:"-"`
	Retries       []Retry        `json:"retries,omitempty" yaml:"-"`
}

// DispatchError is dispatch-error.md: a step sand's dispatcher cannot take, kept until it goes
// through.
type DispatchError struct {
	At    string `json:"at" yaml:"at"`
	Error string `json:"error" yaml:"-"`
}

// A ticket's key is a Jira key, or the number of a one-off task the page made up for work with no
// Jira issue. A directory under tickets/ not named like either is not an assignment.
var (
	jiraKey   = regexp.MustCompile(`\A[A-Z][A-Z0-9]+-[0-9]+\z`)
	taskKey   = regexp.MustCompile(`\A[0-9]+\z`)
	ticketKey = regexp.MustCompile(`\A(?:[A-Z][A-Z0-9]+-[0-9]+|[0-9]+)\z`)
)

// Assignments reads every assignment under root, newest first, its state derived from runs.
func Assignments(root string, runs []Run) []Assignment {
	out := []Assignment{}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return out
	}
	defer rt.Close()
	help := helpRequests(rt)
	byID := map[string]*Run{}
	for i, r := range runs {
		byID[path.Join(r.Owner, r.Repo, r.ID)] = &runs[i]
	}
	for _, p := range glob(rt, "tickets/*/ticket.md") {
		parts := strings.Split(p, "/") // owner/repo/tickets/KEY/ticket.md
		if !ticketKey.MatchString(parts[3]) {
			continue
		}
		b, ok := readTail(rt, p, recordLimit)
		if !ok {
			continue
		}
		var a Assignment
		body, ok := frontMatter(b, &a)
		if !ok {
			continue
		}
		dir := path.Dir(p)
		a.Key, a.Owner, a.Repo = parts[3], parts[0], parts[1]
		a.Description = strings.TrimSpace(string(body))
		if t, ok := readTail(rt, path.Join(dir, "pr-title.txt"), recordLimit); ok {
			a.PRTitle = strings.TrimSpace(string(t))
		}
		if f, ok := readTail(rt, path.Join(dir, "published.md"), recordLimit); ok {
			var pub Publication
			if _, ok := frontMatter(f, &pub); ok {
				a.Publication = &pub
			}
		}
		if f, ok := readTail(rt, path.Join(dir, "withdrawn.md"), recordLimit); ok {
			var w Withdrawal
			if _, ok := frontMatter(f, &w); ok {
				a.Withdrawal = &w
			}
		}
		a.PublishRequest, a.PublishRecord = readPublish(rt, dir)
		a.RetryRequest, a.Retries = readRetries(rt, dir)
		if f, ok := readTail(rt, path.Join(dir, "merged.md"), recordLimit); ok {
			var m Merge
			if _, ok := frontMatter(f, &m); ok {
				a.Merge = &m
			}
		}
		for _, bc := range branchChecks {
			c := readCheck(rt, dir, bc.name)
			if c == nil {
				break
			}
			if r := byID[path.Join(a.Owner, a.Repo, c.ResumedRun)]; r != nil {
				c.ResumeState = r.State
			}
			if c.Outcome == "done" {
				c.Forged = !checkOnRecord(rt, &a, c, bc.head, byID)
			}
			a.Checks = append(a.Checks, *c)
		}
		a.DispatchError = readDispatchError(rt, dir)
		a.Help = help[path.Join(a.Owner, a.Repo, a.Key)]
		a.State = assignmentState(&a, runs)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// readCheck reads one branch check's files in a ticket's directory, or nil before it starts.
func readCheck(rt *os.Root, dir, name string) *BranchCheck {
	f, ok := readTail(rt, path.Join(dir, name+"-run.md"), recordLimit)
	if !ok {
		return nil
	}
	c := BranchCheck{Name: name}
	if _, ok := frontMatter(f, &c); !ok {
		return nil
	}
	if f, ok := readTail(rt, path.Join(dir, name+".md"), recordLimit); ok {
		var rep struct {
			Outcome string `yaml:"outcome"`
			Run     string `yaml:"run"`
		}
		if body, ok := frontMatter(f, &rep); ok {
			c.Outcome, c.ReportRun, c.Report = rep.Outcome, rep.Run, strings.TrimSpace(string(body))
		}
	}
	if f, ok := readTail(rt, path.Join(dir, name+"-resumed.md"), recordLimit); ok {
		var res struct {
			Run string `yaml:"run"`
		}
		if _, ok := frontMatter(f, &res); ok {
			c.ResumedRun = res.Run
		}
	}
	return &c
}

// helpRequests reads every help request under root by owner/repo/ticket, in the order of their ids.
func helpRequests(rt *os.Root) map[string][]HelpRequest {
	out := map[string][]HelpRequest{}
	for _, p := range glob(rt, "help/*/request.md") {
		b, ok := readTail(rt, p, recordLimit)
		if !ok {
			continue
		}
		var h HelpRequest
		body, ok := frontMatter(b, &h)
		if !ok {
			continue
		}
		dir := path.Dir(p)
		parts := strings.Split(p, "/") // owner/repo/help/id/request.md
		h.ID, h.Question = parts[3], strings.TrimSpace(string(body))
		var helper struct {
			Helper string `yaml:"helper"`
			Run    string `yaml:"run"`
		}
		if f, ok := readTail(rt, path.Join(dir, "helper.md"), recordLimit); ok {
			if _, ok := frontMatter(f, &helper); ok {
				h.Helper, h.HelperRun = helper.Helper, helper.Run
			}
		}
		var resp struct {
			Helper  string `yaml:"helper"`
			Outcome string `yaml:"outcome"`
		}
		if f, ok := readTail(rt, path.Join(dir, "response.md"), recordLimit); ok {
			if body, ok := frontMatter(f, &resp); ok {
				h.Helper, h.Outcome, h.Answer = resp.Helper, resp.Outcome, strings.TrimSpace(string(body))
			}
		}
		var resumed struct {
			Run string `yaml:"run"`
		}
		if f, ok := readTail(rt, path.Join(dir, "resumed.md"), recordLimit); ok {
			if _, ok := frontMatter(f, &resumed); ok {
				h.ResumedRun = resumed.Run
			}
		}
		h.DispatchError = readDispatchError(rt, dir)
		h.RetryRequest, h.Retries = readRetries(rt, dir)
		if _, err := rt.Lstat(path.Join(dir, "asked.md")); err == nil {
			h.Notified = true
		}
		key := path.Join(parts[0], parts[1], h.Ticket)
		out[key] = append(out[key], h)
	}
	return out
}

// checkOnRecord reports whether a done check's files name runs the dispatcher would have made for
// this ticket, the check sand up makes before it opens the PR: the report's run is a run of the
// check's kind on the ticket whose log holds head, and the resumed file names none or a resume of
// it. Everything on the box runs as one user, so this stops a careless forgery, not a determined
// one.
func checkOnRecord(rt *os.Root, a *Assignment, c *BranchCheck, head string, byID map[string]*Run) bool {
	of := func(id, kind string) bool {
		r := byID[path.Join(a.Owner, a.Repo, id)]
		return runIDPattern.MatchString(id) && r != nil && r.Kind == kind && r.Ticket == a.Key
	}
	if !of(c.ReportRun, c.Name) || !logHas(rt, path.Join(a.Owner, a.Repo, "runs", c.ReportRun, "log"), head) {
		return false
	}
	return c.ResumedRun == "" || c.ResumedRun == "none" || of(c.ResumedRun, "resume")
}

// logChunk is how much of a log logHas reads at a time.
const logChunk = 64 << 10

// logHas reports whether the regular file name holds s anywhere. It reads in chunks, so a long
// log is never held whole. The checked agent can pad or keep appending to its check's log, which
// the board reads on every fetch, so a log over logLimit counts as not holding s, and no more is
// read than the file held when it was opened.
func logHas(rt *os.Root, name, s string) bool {
	f, err := rt.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > logLimit {
		return false
	}
	r := io.LimitReader(f, st.Size())
	want := []byte(s)
	keep := len(want) - 1 // the tail carried into the next chunk, in case s straddles two
	buf := make([]byte, keep+logChunk)
	have := 0
	for {
		n, err := r.Read(buf[have:])
		have += n
		if bytes.Contains(buf[:have], want) {
			return true
		}
		if err != nil {
			return false
		}
		if have > keep {
			copy(buf, buf[have-keep:have])
			have = keep
		}
	}
}

// readDispatchError reads dir's dispatch-error.md, or nil when the dispatcher has none there.
func readDispatchError(rt *os.Root, dir string) *DispatchError {
	f, ok := readTail(rt, path.Join(dir, "dispatch-error.md"), recordLimit)
	if !ok {
		return nil
	}
	var e DispatchError
	body, ok := frontMatter(f, &e)
	if !ok {
		return nil
	}
	e.Error = strings.TrimSpace(string(body))
	return &e
}

// assignmentState follows the state machine in sand's tickets spec: merged once merged, withdrawn
// once withdrawn,
// queued before its agent's first run, then from that agent's last run: running, idle after it
// finished or was stopped, failed after it failed or was lost. Help and branch check runs are
// other agents working in its worktree, so they set the last run shown but not the state. While
// the agent is not running, a retry no dispatch has taken says retrying, a step the dispatcher
// cannot take says stuck, and a help request not
// yet resumed says asking-help. Else each branch check in turn says it runs, failed, is forged,
// or is answering until its resume run finishes, the same gate sand up waits on. runs is newest
// first, so the first match is last.
func assignmentState(a *Assignment, runs []Run) string {
	var own *Run
	for i, r := range runs {
		if r.Ticket != a.Key || r.Owner != a.Owner || r.Repo != a.Repo {
			continue
		}
		if a.LastRun == "" {
			a.LastRun, a.Activity = r.ID, r.Activity
		}
		if !otherAgentKind(r.Kind) {
			own = &runs[i]
			a.agentRun = r.ID
			break
		}
	}
	// Running first: merged.md and withdrawn.md are the agent's to write, and a working agent shown
	// as finished would be hidden, with its stop command, from the operator.
	if own != nil && own.State == stateRunning {
		for _, c := range a.Checks {
			if own.ID == c.ResumedRun {
				return "answering-" + c.Name
			}
		}
		return stateRunning
	}
	switch {
	case a.Merge != nil:
		return "merged"
	case a.Withdrawal != nil:
		return "withdrawn"
	}
	if a.RetryRequest != nil {
		return "retrying"
	}
	for _, h := range a.Help {
		if h.RetryRequest != nil {
			return "retrying"
		}
	}
	if a.DispatchError != nil {
		return "stuck"
	}
	for _, h := range a.Help {
		if h.ResumedRun == "" && h.DispatchError != nil {
			return "stuck"
		}
	}
	for _, h := range a.Help {
		if h.ResumedRun == "" {
			return "asking-help"
		}
	}
	for i, c := range a.Checks {
		switch {
		case c.Outcome == "":
			return branchChecks[i].running
		case c.Outcome != "done":
			return c.Name + "-failed"
		case c.Forged:
			return c.Name + "-forged"
		case c.ResumedRun == "":
			return "answering-" + c.Name
		case c.ResumedRun != "none" && c.ResumeState == stateUnknown:
			return stateUnknown
		case c.ResumedRun != "none" && c.ResumeState != "finished":
			// sand up refuses a resume that ended any other way: the findings went unanswered.
			return "failed"
		}
	}
	if own == nil {
		return "queued"
	}
	switch own.State {
	case "finished", "stopped":
		return "idle"
	case "failed", stateLost:
		return "failed"
	}
	return own.State // unknown
}

// otherAgentKind reports whether a run of this kind is another agent's work on the ticket: a
// helper's, or a branch check's.
func otherAgentKind(kind string) bool {
	if kind == "help" {
		return true
	}
	for _, bc := range branchChecks {
		if kind == bc.name {
			return true
		}
	}
	return false
}

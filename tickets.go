package main

// Assignments are read from tickets/<KEY>/ on the box, written by `sand new` on the Mac: ticket.md
// for the ticket and who works it, pr-title.txt and pr-description.md when the agent is done,
// published.md and withdrawn.md as later facts. The state is derived from those and from the
// runs that name the ticket (sand docs/specs/tickets.md, States), never stored.

import (
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Assignment is one ticket that one named agent works, in its own worktree on its own branch.
type Assignment struct {
	Key         string       `json:"key" yaml:"key"`
	Owner       string       `json:"owner" yaml:"-"`
	Repo        string       `json:"repo" yaml:"-"`
	Summary     string       `json:"summary" yaml:"summary"`
	Source      string       `json:"source" yaml:"source"`
	Agent       string       `json:"agent" yaml:"agent"`
	Tier        string       `json:"tier,omitempty" yaml:"tier"`              // the model tier sand's triage gave it: opus, sonnet or haiku
	TierReason  string       `json:"tierReason,omitempty" yaml:"tier_reason"` // triage's words for why
	Branch      string       `json:"branch" yaml:"branch"`
	Worktree    string       `json:"worktree" yaml:"worktree"`
	Base        string       `json:"base" yaml:"base"`
	BaseCommit  string       `json:"baseCommit" yaml:"base_commit"`
	CreatedAt   string       `json:"createdAt" yaml:"created_at"`
	Description string       `json:"description" yaml:"-"`
	PRTitle     string       `json:"prTitle,omitempty" yaml:"-"`
	Publication *Publication `json:"publication,omitempty" yaml:"-"`
	Withdrawal  *Withdrawal  `json:"withdrawal,omitempty" yaml:"-"`
	State       string       `json:"state" yaml:"-"`
	LastRun     string       `json:"lastRun,omitempty" yaml:"-"`
	Activity    string       `json:"activity" yaml:"-"`
}

// Publication is published.md: the Mac signed and pushed the branch and opened its draft PR.
type Publication struct {
	PR          int    `json:"pr" yaml:"pr"`
	URL         string `json:"url" yaml:"url"`
	Head        string `json:"head" yaml:"head"`
	PublishedAt string `json:"publishedAt" yaml:"published_at"`
}

// Withdrawal is withdrawn.md: the operator ended the assignment.
type Withdrawal struct {
	Reason      string `json:"reason" yaml:"reason"`
	WithdrawnAt string `json:"withdrawnAt" yaml:"withdrawn_at"`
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
		a.State = assignmentState(&a, runs)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

// assignmentState follows the state machine in sand's tickets spec: withdrawn once withdrawn,
// queued before its agent's first run, then from that agent's last run: running, idle after it
// finished or was stopped, failed after it failed or was lost. Help and audit runs are other
// agents working in its worktree, so they set the last run shown but not the state. runs is
// newest first, so the first match is last.
func assignmentState(a *Assignment, runs []Run) string {
	if a.Withdrawal != nil {
		return "withdrawn"
	}
	for _, r := range runs {
		if r.Ticket != a.Key || r.Owner != a.Owner || r.Repo != a.Repo {
			continue
		}
		if a.LastRun == "" {
			a.LastRun, a.Activity = r.ID, r.Activity
		}
		if r.Kind == "help" || r.Kind == "audit" {
			continue
		}
		switch r.State {
		case "finished", "stopped":
			return "idle"
		case "failed", stateLost:
			return "failed"
		}
		return r.State // running or unknown
	}
	return "queued"
}

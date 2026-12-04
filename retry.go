package main

// Retrying is the operator asking for a failed step to run again: retry.md in the directory of
// the step, the ticket's or a help request's, then one dispatch. sand's dispatcher works out what
// to redo, sets the failed attempt's files aside and renames retry.md to retried-<time>.md
// (sand docs/specs/tickets.md, RetryRequest). The page renames and deletes none of sand's files.

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// RetryRequest is retry.md: a retry no dispatch has taken yet. One still there after a dispatch
// waits for the running agent's tree, and the end of that run takes it.
type RetryRequest struct {
	RequestedAt string `json:"requestedAt" yaml:"requested_at"`
	By          string `json:"by" yaml:"by"`
}

// Retry is retried-<time>.md: a retry the dispatcher took, and what it redid.
type Retry struct {
	Outcome   string `json:"outcome" yaml:"outcome"` // what was redone, or nothing to retry
	Run       string `json:"run,omitempty" yaml:"run"`
	RetriedAt string `json:"retriedAt" yaml:"retried_at"`
}

// readRetries reads dir's waiting retry.md, nil when there is none, and its retries newest first.
func readRetries(rt *os.Root, dir string) (*RetryRequest, []Retry) {
	var req *RetryRequest
	if f, ok := readTail(rt, path.Join(dir, "retry.md"), recordLimit); ok {
		var r RetryRequest
		if _, ok := frontMatter(f, &r); ok {
			req = &r
		}
	}
	entries, _ := fs.ReadDir(rt.FS(), dir)
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "retried-") && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names))) // retried-<yyyymmdd-hhmmss>.md sorts by time
	names = names[:min(len(names), maxRetries)]      // an agent can make any number
	var done []Retry
	for _, n := range names {
		if f, ok := readTail(rt, path.Join(dir, n), recordLimit); ok {
			var r Retry
			if _, ok := frontMatter(f, &r); ok {
				done = append(done, r)
			}
		}
	}
	return req, done
}

// retryable is the states with a failed step for the dispatcher to redo. A running, finished,
// merged or withdrawn ticket has none, and one already retrying waits on its request.
var retryable = map[string]bool{"failed": true, "stuck": true, "audit-failed": true, "peer-review-failed": true}

// RequestRetry asks the dispatcher to redo ticket key's failed step. retry.md goes where sand looks
// for that step: in a help request's directory when that request is stuck or its resume is the
// agent's run that failed, else in the ticket's.
func RequestRetry(root, owner, repo, key string, runs []Run) error {
	if !ticketKey.MatchString(key) {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	var a *Assignment
	all := Assignments(root, runs)
	for i := range all {
		if all[i].Owner == owner && all[i].Repo == repo && all[i].Key == key {
			a = &all[i]
		}
	}
	if a == nil {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	if !retryable[a.State] {
		return Refusal{http.StatusConflict, key + " has no failed step to retry"}
	}
	dir := path.Join(owner, repo, "tickets", key)
	if a.DispatchError == nil {
		for _, h := range a.Help {
			if (h.ResumedRun == "" && h.DispatchError != nil) || (h.ResumedRun != "" && h.ResumedRun == a.agentRun) {
				dir = path.Join(owner, repo, "help", h.ID)
				break
			}
		}
	}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rt.Close()
	if !realDir(rt, path.Join(owner, repo)) || !realDir(rt, path.Dir(dir)) || !realDir(rt, dir) {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	body := "---\nby: operator\nrequested_at: " + time.Now().UTC().Format(time.RFC3339) + "\n---\n"
	if err := writeNew(rt, path.Join(dir, "retry.md"), []byte(body)); err != nil {
		return err
	}
	if err := startDispatch(root); err != nil {
		return Refusal{http.StatusBadGateway, "the retry is asked, but the dispatcher did not start (" + err.Error() + "). The next run to end takes it, or sand dispatch on the Mac does now"}
	}
	return nil
}

// maxRetries is how many retried-* records a directory shows, newest first.
const maxRetries = 20

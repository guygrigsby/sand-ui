package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Retry asks sand's dispatcher to redo a failed step: retry.md goes in the directory of the step
// that failed, the ticket's or a help request's, and one dispatch starts.
func TestRetry(t *testing.T) {
	const (
		workID   = "20261201-100000-aaaaaa"
		resumeID = "20261201-110000-bbbbbb"
	)
	for _, c := range []struct {
		name  string
		files map[string]string // under o/r
		runs  []Run
		dir   string // where retry.md lands; empty when refused
		code  int
	}{
		{"failed work", nil, []Run{{ID: workID, Kind: "work", State: "failed"}}, "tickets/PLAT-1", 0},
		{"stuck ticket", map[string]string{"tickets/PLAT-1/dispatch-error.md": "---\nat: x\n---\n\nno tree\n"},
			[]Run{{ID: workID, Kind: "work", State: "finished"}}, "tickets/PLAT-1", 0},
		{"stuck help request", map[string]string{"help/h1/request.md": "---\nfrom: baal\nto: opus\nticket: PLAT-1\n---\n\nq\n", "help/h1/dispatch-error.md": "---\nat: x\n---\n\nlocked\n"},
			[]Run{{ID: workID, Kind: "work", State: "finished"}}, "help/h1", 0},
		{"help resume failed", map[string]string{"help/h1/request.md": "---\nfrom: baal\nto: opus\nticket: PLAT-1\n---\n\nq\n",
			"help/h1/response.md": "---\nhelper: grendel\noutcome: finished\n---\n\na\n", "help/h1/resumed.md": "---\nrun: " + resumeID + "\n---\n"},
			[]Run{{ID: resumeID, Kind: "resume", State: "failed"}, {ID: workID, Kind: "work", State: "finished"}}, "help/h1", 0},
		{"running", nil, []Run{{ID: workID, Kind: "work", State: "running"}}, "", http.StatusConflict},
		{"finished", nil, []Run{{ID: workID, Kind: "work", State: "finished"}}, "", http.StatusConflict},
		{"withdrawn", map[string]string{"tickets/PLAT-1/withdrawn.md": "---\nreason: x\n---\n"}, []Run{{ID: workID, Kind: "work", State: "failed"}}, "", http.StatusConflict},
		{"already asked", map[string]string{"tickets/PLAT-1/retry.md": "---\nby: operator\n---\n"}, []Run{{ID: workID, Kind: "work", State: "failed"}}, "", http.StatusConflict},
	} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
		for name, body := range c.files {
			writeFile(t, filepath.Join(root, "o", "r", name), body)
		}
		for i := range c.runs {
			c.runs[i].Owner, c.runs[i].Repo, c.runs[i].Ticket = "o", "r", "PLAT-1"
		}
		var dispatched int
		startDispatch = func(string) error { dispatched++; return nil }
		err := RequestRetry(root, "o", "r", "PLAT-1", c.runs)
		var no Refusal
		if c.code != 0 {
			if !errors.As(err, &no) || no.Code != c.code || dispatched != 0 {
				t.Errorf("%s: err %v, dispatched %d; want refusal %d", c.name, err, dispatched, c.code)
			}
			continue
		}
		if err != nil || dispatched != 1 {
			t.Fatalf("%s: err %v, dispatched %d", c.name, err, dispatched)
		}
		b, rerr := os.ReadFile(filepath.Join(root, "o", "r", c.dir, "retry.md"))
		if rerr != nil || !strings.HasPrefix(string(b), "---\nby: operator\nrequested_at: ") {
			t.Errorf("%s: retry.md = %q %v", c.name, b, rerr)
		}
		if got := Assignments(root, c.runs)[0]; got.State != "retrying" {
			t.Errorf("%s: state %q, want retrying", c.name, got.State)
		}
	}
}

// The dispatcher renames a retry.md it took to retried-<time>.md, saying what it redid.
func TestRetried(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	writeFile(t, filepath.Join(dir, "retried-20261201-180000.md"), "---\noutcome: the work resumes\nrun: 20261201-180000-cccccc\nretried_at: 2026-12-01T18:00:00Z\n---\n")
	writeFile(t, filepath.Join(dir, "retried-20261201-170000.md"), "---\noutcome: nothing to retry\nretried_at: 2026-12-01T17:00:00Z\n---\n")
	got := Assignments(root, nil)[0]
	if len(got.Retries) != 2 || got.Retries[0].Outcome != "the work resumes" || got.Retries[0].Run != "20261201-180000-cccccc" || got.Retries[1].Outcome != "nothing to retry" {
		t.Errorf("retries %+v, want newest first", got.Retries)
	}
}

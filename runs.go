package main

// Runs are read from the files sand leaves on the box, the same files the Mac and the
// orchestrator read (sand docs/specs/tickets.md): runs/<id>/run.md when it starts, log while it
// goes, end.md when it stops. Nothing here writes to them. A run's state is derived, never
// stored, so a run with no end.md asks systemd whether its unit is still there.

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Run is one harness process sand started on the box, as its run directory records it.
type Run struct {
	ID        string  `json:"id"`
	Owner     string  `json:"owner"`
	Repo      string  `json:"repo"`
	Kind      string  `json:"kind"`
	Command   string  `json:"command"`
	Session   string  `json:"session"`
	Unit      string  `json:"unit"`
	Checkout  string  `json:"checkout"`
	Ticket    string  `json:"ticket,omitempty"`
	Branch    string  `json:"branch,omitempty"`
	StartedAt string  `json:"startedAt"`
	Prompt    string  `json:"prompt"`
	End       *RunEnd `json:"end"`
	State     string  `json:"state"`
	Activity  string  `json:"activity"`
	LoggedAt  string  `json:"loggedAt,omitempty"` // when the log last grew: a running run gone quiet is stuck
}

// RunEnd is end.md: the fact that a run stopped, and how.
type RunEnd struct {
	Outcome  string `json:"outcome" yaml:"outcome"`
	ExitCode int    `json:"exitCode" yaml:"exit_code"`
	EndedAt  string `json:"endedAt" yaml:"ended_at"`
	Evidence string `json:"evidence" yaml:"evidence"`
}

// runRecord is run.md's front matter as sand's agent.go writes it.
type runRecord struct {
	Kind      string `yaml:"kind"`
	Command   string `yaml:"command"`
	Session   string `yaml:"session"`
	Unit      string `yaml:"unit"`
	Checkout  string `yaml:"checkout"`
	Ticket    string `yaml:"ticket"`
	StartedAt string `yaml:"started_at"`
}

// Run states beyond the run end outcomes (finished, failed, stopped, lost).
const (
	stateRunning = "running"
	stateLost    = "lost"
	stateUnknown = "unknown" // no end.md, and systemd could not be asked
)

// How much of each file is read. A run's activity needs only the end of its log, and the
// log view the last few MB: a log is unbounded, and an agent can make one as big as it likes.
const (
	activityTail = 64 << 10
	logLimit     = 4 << 20
	recordLimit  = 1 << 20
)

// Runs reads every run under root, newest first. units is the active state of each sand unit
// by name; nil means systemd could not be asked.
func Runs(root string, units map[string]string) []Run {
	runs := []Run{}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return runs
	}
	defer rt.Close()
	for _, p := range glob(rt, "runs/*/run.md") {
		if r, ok := readRun(rt, path.Dir(p), units); ok {
			runs = append(runs, r)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID > runs[j].ID })
	return runs
}

// readRun reads one run directory. A run.md that does not parse is skipped rather than shown
// half read: sand writes it whole before the unit starts.
func readRun(rt *os.Root, dir string, units map[string]string) (Run, bool) {
	b, ok := readTail(rt, path.Join(dir, "run.md"), recordLimit)
	if !ok {
		return Run{}, false
	}
	var rec runRecord
	body, ok := frontMatter(b, &rec)
	if !ok {
		return Run{}, false
	}
	parts := strings.Split(dir, "/") // owner/repo/runs/id, from the glob
	r := Run{
		ID: parts[3], Owner: parts[0], Repo: parts[1],
		Kind: rec.Kind, Command: rec.Command, Session: rec.Session, Unit: rec.Unit,
		Checkout: rec.Checkout, Ticket: rec.Ticket, StartedAt: rec.StartedAt, Prompt: strings.TrimSpace(string(body)),
	}
	if e, ok := readTail(rt, path.Join(dir, "end.md"), recordLimit); ok {
		var end RunEnd
		if _, ok := frontMatter(e, &end); ok {
			r.End = &end
		}
	}
	r.State = runState(r.End, r.Unit, units)
	if r.State == stateRunning {
		r.Branch = branch(r.Checkout)
	}
	if st, err := rt.Lstat(path.Join(dir, "log")); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		r.LoggedAt = st.ModTime().UTC().Format(time.RFC3339)
	}
	tail, _ := readTail(rt, path.Join(dir, "log"), activityTail)
	if lines := RenderLog(tail); len(lines) > 0 {
		r.Activity = lines[len(lines)-1].Text
	}
	return r, true
}

// runState derives a run's state: its end's outcome when it has one, running while its unit is
// up, and lost when the unit is gone with nothing recorded, the same call run.sh follow makes.
func runState(end *RunEnd, unit string, units map[string]string) string {
	if end != nil {
		return end.Outcome
	}
	if units == nil {
		return stateUnknown
	}
	if unitActive(units[unit]) {
		return stateRunning
	}
	return stateLost
}

// unitActive reports whether a unit in systemd's active state is still running.
func unitActive(state string) bool {
	switch state {
	case "active", "activating", "deactivating", "reloading":
		return true
	}
	return false
}

// frontMatter decodes the YAML between the leading --- lines into v and returns what follows.
func frontMatter(b []byte, v any) ([]byte, bool) {
	rest, ok := bytes.CutPrefix(b, []byte("---\n"))
	if !ok {
		return nil, false
	}
	fm, body, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return nil, false
	}
	return body, yaml.Unmarshal(fm, v) == nil
}

// readTail reads the end of a regular file under root: all of it up to limit bytes, else from
// the first whole line in its last limit bytes. Everything under root is written by agents, so
// the root keeps a symlink from reading outside it, O_NONBLOCK keeps a FIFO from hanging the
// open, and anything not a regular file is refused before it is read.
func readTail(rt *os.Root, name string, limit int64) ([]byte, bool) {
	f, err := rt.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	off := max(st.Size()-limit, 0)
	b := make([]byte, st.Size()-off)
	n, err := f.ReadAt(b, off)
	if err != nil && n == 0 && len(b) > 0 {
		return nil, false
	}
	b = b[:n]
	if off > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b, true
}

// Units is the active state of every sand unit on this box, by unit name without .service.
// nil when systemd cannot be asked, so a box without a user manager shows runs as unknown
// rather than lost.
func Units() map[string]string {
	out, err := exec.Command("systemctl", "--user", "list-units", "--all", "--plain", "--no-legend", "sand-*").Output()
	if err != nil {
		return nil
	}
	units := map[string]string{}
	s := bufio.NewScanner(bytes.NewReader(out))
	for s.Scan() {
		// unit load active sub description...
		f := strings.Fields(s.Text())
		if len(f) >= 3 {
			units[strings.TrimSuffix(f[0], ".service")] = f[2]
		}
	}
	return units
}

// branch is the branch checked out in a run's checkout now. Asked only of running runs: a
// finished run's checkout has moved on, and its branch now would be the wrong answer.
func branch(checkout string) string {
	if rest, ok := strings.CutPrefix(checkout, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		checkout = filepath.Join(home, rest)
	}
	out, err := exec.Command("git", "-C", checkout, "branch", "--show-current").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

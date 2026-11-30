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
	"path/filepath"
	"sort"
	"strings"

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
	Branch    string  `json:"branch,omitempty"`
	StartedAt string  `json:"startedAt"`
	Prompt    string  `json:"prompt"`
	End       *RunEnd `json:"end"`
	State     string  `json:"state"`
	Activity  string  `json:"activity"`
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
	StartedAt string `yaml:"started_at"`
}

// Run states beyond the run end outcomes (finished, failed, stopped, lost).
const (
	stateRunning = "running"
	stateLost    = "lost"
	stateUnknown = "unknown" // no end.md, and systemd could not be asked
)

// activityTail is how much of the end of a log is read for a run's current activity.
const activityTail = 64 << 10

// Runs reads every run under root, newest first. units is the active state of each sand unit
// by name; nil means systemd could not be asked.
func Runs(root string, units map[string]string) []Run {
	dirs, _ := filepath.Glob(filepath.Join(root, "*", "*", "runs", "*", "run.md"))
	runs := make([]Run, 0, len(dirs))
	for _, p := range dirs {
		if r, ok := readRun(filepath.Dir(p), units); ok {
			runs = append(runs, r)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID > runs[j].ID })
	return runs
}

// readRun reads one run directory. A run.md that does not parse is skipped rather than shown
// half read: sand writes it whole before the unit starts.
func readRun(dir string, units map[string]string) (Run, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "run.md"))
	if err != nil {
		return Run{}, false
	}
	var rec runRecord
	body, ok := frontMatter(b, &rec)
	if !ok {
		return Run{}, false
	}
	repoDir := filepath.Dir(filepath.Dir(dir))
	r := Run{
		ID: filepath.Base(dir), Owner: filepath.Base(filepath.Dir(repoDir)), Repo: filepath.Base(repoDir),
		Kind: rec.Kind, Command: rec.Command, Session: rec.Session, Unit: rec.Unit,
		Checkout: rec.Checkout, StartedAt: rec.StartedAt, Prompt: strings.TrimSpace(string(body)),
	}
	if e, err := os.ReadFile(filepath.Join(dir, "end.md")); err == nil {
		var end RunEnd
		if _, ok := frontMatter(e, &end); ok {
			r.End = &end
		}
	}
	r.State = runState(r.End, r.Unit, units)
	if r.State == stateRunning {
		r.Branch = branch(r.Checkout)
	}
	if lines := RenderLog(logTail(filepath.Join(dir, "log"))); len(lines) > 0 {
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
	switch units[unit] {
	case "active", "activating", "deactivating", "reloading":
		return stateRunning
	}
	return stateLost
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

// logTail is the end of a log, from the first whole line inside its last activityTail bytes.
func logTail(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := max(st.Size()-activityTail, 0)
	b := make([]byte, st.Size()-off)
	n, _ := f.ReadAt(b, off)
	b = b[:n]
	if off > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b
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

package main

// Withdrawing ends an assignment from the page, the way sand's tickets spec has it: any run of
// its that is still going is stopped first, and only then is the withdrawal recorded, so a
// withdrawn assignment never has an agent still working in its worktree. Both are facts on the
// box, so the box can do it without the Mac. The worktree and branch are left as they are.

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Refusal is an action the page will not take, with the status that says why.
type Refusal struct {
	Code int
	Why  string
}

func (r Refusal) Error() string { return r.Why }

// stopUnit and units are systemd, replaced in tests.
var (
	stopUnit = systemctlStop
	units    = Units
)

func systemctlStop(unit string) error {
	if out, err := exec.Command("systemctl", "--user", "stop", "--", unit).CombinedOutput(); err != nil {
		return fmt.Errorf("stopping %s: %v (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// runIDPattern is the id sand gives a run: its start time in UTC, then random hex.
var runIDPattern = regexp.MustCompile(`\A[0-9]{8}-[0-9]{6}-[0-9a-f]{6}\z`)

// sandUnit reports whether unit is the name sand gives run id's unit, sand-<repo>-<id>. run.md is
// written where agents can write, so a unit named any other way is never one the page stops:
// otherwise an agent could have it stop any of the user's services, this one included.
func sandUnit(unit, id string) bool {
	return runIDPattern.MatchString(id) && strings.HasPrefix(unit, "sand-") && strings.HasSuffix(unit, "-"+id) &&
		len(unit) > len("sand--"+id) && !strings.ContainsAny(unit, "/ \t\n")
}

// Withdraw stops the assignment's running units and records its withdrawal with reason.
func Withdraw(root, owner, repo, key, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Refusal{http.StatusUnprocessableEntity, "say why it is withdrawn"}
	}
	if !ticketKey.MatchString(key) {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rt.Close()
	dir := path.Join(owner, repo, "tickets", key)
	if !realDir(rt, path.Join(owner, repo)) || !realDir(rt, path.Join(owner, repo, "tickets")) || !realDir(rt, dir) {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	if _, ok := readTail(rt, path.Join(dir, "ticket.md"), recordLimit); !ok {
		return Refusal{http.StatusNotFound, "no such assignment"}
	}
	if _, err := rt.Lstat(path.Join(dir, "withdrawn.md")); err == nil {
		return Refusal{http.StatusConflict, key + " is already withdrawn"}
	}

	var running []Run
	for _, r := range Runs(root, units()) {
		if r.Owner == owner && r.Repo == repo && r.Ticket == key && r.State == stateRunning {
			if !sandUnit(r.Unit, r.ID) {
				return Refusal{http.StatusConflict, fmt.Sprintf("run %s names its unit %q, which is not a name sand gives, so it was not stopped", r.ID, r.Unit)}
			}
			running = append(running, r)
		}
	}
	for _, r := range running {
		if err := stopUnit(r.Unit); err != nil {
			return err
		}
	}

	fm, err := yaml.Marshal(Withdrawal{Reason: reason, WithdrawnAt: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return writeNew(rt, path.Join(dir, "withdrawn.md"), []byte("---\n"+string(fm)+"---\n"))
}

// RemoveFromInbox takes the ticket keyed key out of a waiting inbox file, keeping every other row
// byte for byte, and removes the file when no ticket is left. Only a waiting file is the page's to
// change: one in done/ or rejected/ is the Mac's record of what it did.
func RemoveFromInbox(root, owner, repo, file, key string) error {
	if !inboxFile.MatchString(file) {
		return Refusal{http.StatusNotFound, "no such inbox file"}
	}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rt.Close()
	dir := path.Join(owner, repo, "inbox")
	if !realDir(rt, path.Join(owner, repo)) || !realDir(rt, dir) {
		return Refusal{http.StatusNotFound, "no such inbox file"}
	}
	name := path.Join(dir, file)
	if st, err := rt.Lstat(name); err != nil || !st.Mode().IsRegular() || st.Size() > uploadLimit {
		return Refusal{http.StatusNotFound, "no such inbox file"}
	}
	b, ok := readTail(rt, name, uploadLimit)
	if !ok {
		return Refusal{http.StatusNotFound, "no such inbox file"}
	}
	_, rows, err := parseRows(b)
	if err != nil {
		return Refusal{http.StatusUnprocessableEntity, err.Error()}
	}
	var keep []string
	found := false
	for _, r := range rows {
		if r.ticket.Key == key {
			found = true
		} else {
			keep = append(keep, r.ticket.Key)
		}
	}
	if !found {
		return Refusal{http.StatusUnprocessableEntity, key + " is not in " + file}
	}
	if len(keep) == 0 {
		return rt.Remove(name)
	}
	cut, _, err := PickTickets(b, keep)
	if err != nil {
		return err
	}
	return replace(rt, name, cut)
}

// inboxFile is the name of a CSV sand new --inbox takes, the same pattern sand holds it to.
var inboxFile = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9._-]*\.csv\z`)

// realDir reports whether name under rt is a directory and not a link to one.
func realDir(rt *os.Root, name string) bool {
	st, err := rt.Lstat(name)
	return err == nil && st.IsDir()
}

// writeNew writes a file that must not exist yet, through a .tmp and a rename so no reader sees
// half of it.
func writeNew(rt *os.Root, name string, b []byte) error {
	if _, err := rt.Lstat(name); err == nil {
		return Refusal{http.StatusConflict, path.Base(name) + " already exists"}
	}
	return replace(rt, name, b)
}

// replace puts b at name in one rename, through a .tmp only this call created.
func replace(rt *os.Root, name string, b []byte) error {
	f, err := rt.OpenFile(name+".tmp", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return Refusal{http.StatusConflict, "another change to " + path.Base(name) + " is under way; try again"}
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = rt.Rename(name+".tmp", name)
	}
	if werr != nil {
		rt.Remove(name + ".tmp")
	}
	return werr
}

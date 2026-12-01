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

// stopUnit, units and unitTicket are systemd, replaced in tests.
var (
	stopUnit   = systemctlStop
	units      = Units
	unitTicket = systemdTicket
)

// systemdTicket is the ticket key sand gave a unit when it started it, SAND_TICKET in the unit's
// environment, or "" for a unit with none: a review, CI, description or issue run.
func systemdTicket(unit string) string {
	out, err := exec.Command("systemctl", "--user", "show", "-p", "Environment", "--value", "--", unit).Output()
	if err != nil {
		return ""
	}
	return environmentTicket(string(out))
}

// environmentTicket finds SAND_TICKET in systemd's Environment value, entries separated by spaces
// and quoted when they hold one.
func environmentTicket(env string) string {
	for f := range strings.FieldsSeq(env) {
		if k, ok := strings.CutPrefix(strings.Trim(f, `"`), "SAND_TICKET="); ok && ticketKey.MatchString(k) {
			return k
		}
	}
	return ""
}

func systemctlStop(unit string) error {
	if out, err := exec.Command("systemctl", "--user", "stop", "--", unit).CombinedOutput(); err != nil {
		return fmt.Errorf("stopping %s: %v (%s)", unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// runIDPattern is the id sand gives a run: its start time in UTC, then random hex.
var runIDPattern = regexp.MustCompile(`\A[0-9]{8}-[0-9]{6}-[0-9a-f]{6}\z`)

// sandUnit reports whether unit is the one sand gives run id in repo: sand-<repo>-<id>, built from
// the same segment that names the repo's directory. run.md is written where agents can write, so a
// unit named any other way is never stopped: not another repo's, not a template instance, not one
// of the user's own services.
func sandUnit(unit, repo, id string) bool {
	return runIDPattern.MatchString(id) && unit == "sand-"+repo+"-"+id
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

	// Which runs are this assignment's is systemd's to say, not the agent's files: run.md's ticket
	// and end.md can both be rewritten by the agent working the ticket. A run of it is a unit named
	// the way sand names this repo's runs, still active, carrying the key sand gave it at start.
	// With no answer from systemd nothing can be known stopped, so nothing is recorded.
	up := units()
	if up == nil {
		return Refusal{http.StatusServiceUnavailable, "systemd could not be asked whether its runs are still going, so nothing was withdrawn"}
	}
	var running []string
	for unit, state := range up {
		id, ok := strings.CutPrefix(unit, "sand-"+repo+"-")
		if ok && sandUnit(unit, repo, id) && unitActive(state) && unitTicket(unit) == key {
			running = append(running, unit)
		}
	}
	for _, unit := range running {
		if err := stopUnit(unit); err != nil {
			return err
		}
	}

	fm, err := yaml.Marshal(Withdrawal{Reason: reason, WithdrawnAt: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return writeNew(rt, path.Join(dir, "withdrawn.md"), []byte("---\n"+string(fm)+"---\n"))
}

// Reinstate undoes a withdrawal: withdrawn.md is set aside as withdrawn.reinstated-<time>.md,
// keeping the record, and one dispatch starts so the ticket's next step runs. A withdrawal used to
// be the only way to end a ticket whose step had failed, so it also stood for "start it over".
func Reinstate(root, owner, repo, key string) error {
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
	name := path.Join(dir, "withdrawn.md")
	if st, err := rt.Lstat(name); err != nil || !st.Mode().IsRegular() {
		return Refusal{http.StatusConflict, key + " is not withdrawn"}
	}
	// Linked to its new name, then removed, so a record already set aside is never written over.
	aside := path.Join(dir, "withdrawn.reinstated-"+time.Now().UTC().Format("20060102-150405")+".md")
	if err := rt.Link(name, aside); errors.Is(err, fs.ErrExist) {
		return Refusal{http.StatusConflict, "another change to " + key + " is under way; try again"}
	} else if err != nil {
		return err
	}
	if err := rt.Remove(name); err != nil {
		rt.Remove(aside)
		return err
	}
	if err := startDispatch(root); err != nil {
		return Refusal{http.StatusBadGateway, fmt.Sprintf("%s is reinstated, but the dispatcher did not start (%v). The next run to end takes its next step, or sand dispatch on the Mac does now", key, err)}
	}
	return nil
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
	// Claimed first, by renaming it out of the inbox, so the Mac cannot take it while it is being
	// changed and a file it took is never written back. The .tmp is created exclusively before the
	// rename, so the claim fails rather than lands on a file someone else made.
	claim := name + ".tmp"
	f, err := rt.OpenFile(claim, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return Refusal{http.StatusConflict, "another change to " + file + " is under way; try again"}
	}
	f.Close()
	if err := rt.Rename(name, claim); err != nil {
		rt.Remove(claim)
		return Refusal{http.StatusNotFound, file + " is no longer in the inbox; the Mac may have taken it"}
	}
	putBack := func() error { return rt.Rename(claim, name) }
	b, ok := readTail(rt, claim, uploadLimit)
	afterRead()
	if !ok {
		putBack()
		return Refusal{http.StatusNotFound, "no such inbox file"}
	}
	_, rows, err := parseRows(b)
	if err != nil {
		putBack()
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
		putBack()
		return Refusal{http.StatusUnprocessableEntity, key + " is not in " + file}
	}
	if len(keep) == 0 {
		return rt.Remove(claim)
	}
	cut, _, err := PickTickets(b, keep)
	if err == nil {
		err = rewrite(rt, claim, cut)
	}
	if err != nil {
		putBack()
		return err
	}
	return putBack()
}

// afterRead runs between reading a claimed inbox file and writing it back; tests race the Mac there.
var afterRead = func() {}

// rewrite replaces what a file this call holds says.
func rewrite(rt *os.Root, name string, b []byte) error {
	f, err := rt.OpenFile(name, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// inboxFile is the name of a CSV sand new --inbox takes, the same pattern sand holds it to.
var inboxFile = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9._-]*\.csv\z`)

// realDir reports whether name under rt is a directory and not a link to one.
func realDir(rt *os.Root, name string) bool {
	st, err := rt.Lstat(name)
	return err == nil && st.IsDir()
}

// writeNew writes a file that must not exist yet, through a .tmp and a hard link so no reader
// sees half of it. A link fails where a file is already there, so two writers cannot both win,
// which a check before a rename would let them.
func writeNew(rt *os.Root, name string, b []byte) error {
	if err := writeTemp(rt, name, b); err != nil {
		return err
	}
	defer rt.Remove(name + ".tmp")
	err := rt.Link(name+".tmp", name)
	if errors.Is(err, fs.ErrExist) {
		return Refusal{http.StatusConflict, path.Base(name) + " already exists"}
	}
	return err
}

// replace puts b at name in one rename, through a .tmp only this call created.
func replace(rt *os.Root, name string, b []byte) error {
	if err := writeTemp(rt, name, b); err != nil {
		return err
	}
	err := rt.Rename(name+".tmp", name)
	if err != nil {
		rt.Remove(name + ".tmp")
	}
	return err
}

// writeTemp writes b to name's .tmp, which it creates, so a .tmp of another write is never
// written over.
func writeTemp(rt *os.Root, name string, b []byte) error {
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
	if werr != nil {
		rt.Remove(name + ".tmp")
	}
	return werr
}

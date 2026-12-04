package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func board(t *testing.T, root string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.NewCrossOriginProtection().Handler(routes(root, &Changes{subs: map[chan struct{}]struct{}{}}, os.DirFS(t.TempDir()))))
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	res, err := http.Post(url, "text/plain", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, strings.TrimSpace(string(b))
}

// Withdrawing stops the assignment's running unit first, then records the withdrawal; a unit
// named any other way than sand names its own is never stopped, since run.md is the agent's.
func TestWithdraw(t *testing.T) {
	root := t.TempDir()
	tickets := filepath.Join(root, "guygrigsby", "sand", "tickets")
	writeFile(t, filepath.Join(tickets, "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nsummary: s\nagent: baal\n---\n\nbody\n")
	writeFile(t, filepath.Join(tickets, "PLAT-2", "ticket.md"), "---\nkey: PLAT-2\nsummary: s\nagent: hydra\n---\n\nbody\n")
	run := func(id, unit, ticket string) {
		writeFile(t, filepath.Join(root, "guygrigsby", "sand", "runs", id, "run.md"),
			"---\nkind: work\nunit: "+unit+"\nticket: "+ticket+"\nstarted_at: 2026-12-01T00:00:00Z\n---\n\nwork\n")
	}
	run("20261201-000000-aaaaaa", "sand-sand-20261201-000000-aaaaaa", "PLAT-1")
	run("20261201-000001-bbbbbb", "sand-ui", "PLAT-2") // an agent pointing the page at the page

	var stopped []string
	stopUnit = func(unit string) error { stopped = append(stopped, unit); return nil }
	units = func() map[string]string {
		return map[string]string{"sand-sand-20261201-000000-aaaaaa": "active", "sand-ui": "active"}
	}
	unitTicket = func(unit string) string {
		return map[string]string{"sand-sand-20261201-000000-aaaaaa": "PLAT-1", "sand-ui": "PLAT-2"}[unit]
	}
	t.Cleanup(func() { stopUnit, units, unitTicket = systemctlStop, Units, systemdTicket })
	srv := board(t, root)

	if c, _ := post(t, srv.URL+"/api/withdraw/guygrigsby/sand/PLAT-1", "  "); c != 422 {
		t.Errorf("empty reason: %d, want 422", c)
	}
	if c, body := post(t, srv.URL+"/api/withdraw/guygrigsby/sand/PLAT-1", "needs a design call first"); c != 200 {
		t.Fatalf("withdraw: %d %s", c, body)
	}
	if len(stopped) != 1 || stopped[0] != "sand-sand-20261201-000000-aaaaaa" {
		t.Errorf("stopped %v", stopped)
	}
	b, err := os.ReadFile(filepath.Join(tickets, "PLAT-1", "withdrawn.md"))
	var w Withdrawal
	if _, ok := frontMatter(b, &w); err != nil || !ok || w.Reason != "needs a design call first" || w.WithdrawnAt == "" {
		t.Errorf("withdrawn.md = %q (%v)", b, err)
	}
	if c, _ := post(t, srv.URL+"/api/withdraw/guygrigsby/sand/PLAT-1", "again"); c != 409 {
		t.Errorf("withdrawn twice: %d, want 409", c)
	}

	// sand-ui carries PLAT-2's ticket in this fake, but it is not a name sand gives a run, so it
	// is no run of PLAT-2's and is never stopped.
	stopped = nil
	if c, _ := post(t, srv.URL+"/api/withdraw/guygrigsby/sand/PLAT-2", "x"); c != 200 {
		t.Errorf("PLAT-2: %d, want 200", c)
	}
	if len(stopped) != 0 {
		t.Errorf("stopped a unit sand did not name: %v", stopped)
	}
	for _, path := range []string{"/api/withdraw/guygrigsby/sand/PLAT-9", "/api/withdraw/guygrigsby/sand/plat-1", "/api/withdraw/guygrigsby/nope/PLAT-1"} {
		if c, _ := post(t, srv.URL+path, "x"); c == 200 {
			t.Errorf("%s: 200", path)
		}
	}
}

// Removing a ticket from a waiting inbox file keeps the rest byte for byte; the last one removed
// takes the file with it; a file the Mac already took is not the page's to change.
func TestRemoveFromInbox(t *testing.T) {
	root := t.TempDir()
	inbox := filepath.Join(root, "guygrigsby", "sand", "inbox")
	csv := "Issue key,Summary\r\nPLAT-1,One\r\nPLAT-2,\"Two, quoted\"\r\n"
	writeFile(t, filepath.Join(inbox, "20261201-000000-t.csv"), csv)
	writeFile(t, filepath.Join(inbox, "done", "20261201-000000-d.csv"), csv)
	srv := board(t, root)
	u := srv.URL + "/api/inbox/guygrigsby/sand/"

	if c, _ := post(t, u+"20261201-000000-t.csv/remove?key=PLAT-9", ""); c != 422 {
		t.Errorf("unknown key: %d, want 422", c)
	}
	if c, body := post(t, u+"20261201-000000-t.csv/remove?key=PLAT-1", ""); c != 200 {
		t.Fatalf("remove: %d %s", c, body)
	}
	if b, _ := os.ReadFile(filepath.Join(inbox, "20261201-000000-t.csv")); string(b) != "Issue key,Summary\r\nPLAT-2,\"Two, quoted\"\r\n" {
		t.Errorf("left %q", b)
	}
	if c, _ := post(t, u+"20261201-000000-t.csv/remove?key=PLAT-2", ""); c != 200 {
		t.Fatalf("remove last: %d", c)
	}
	if _, err := os.Stat(filepath.Join(inbox, "20261201-000000-t.csv")); !os.IsNotExist(err) {
		t.Errorf("file with no tickets left is still there: %v", err)
	}
	for _, f := range []string{"20261201-000000-d.csv", "done%2F20261201-000000-d.csv", "..%2Fx.csv", "nope.csv"} {
		if c, _ := post(t, u+f+"/remove?key=PLAT-1", ""); c == 200 {
			t.Errorf("%s: 200", f)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(inbox, "done", "20261201-000000-d.csv")); string(b) != csv {
		t.Error("changed a file the Mac took")
	}
}

// Which runs to stop is systemd's answer, never the agent's files: the unit has to be named the way
// sand names this repo's runs, and carry the ticket in the environment sand gave it. A run.md
// naming a ticket, or another repo's unit, or an end.md saying it is done, changes nothing.
func TestWithdrawAsksSystemd(t *testing.T) {
	root := t.TempDir()
	for _, k := range []string{"PLAT-1", "PLAT-2", "PLAT-3"} {
		writeFile(t, filepath.Join(root, "o", "a", "tickets", k, "ticket.md"), "---\nkey: "+k+"\nsummary: s\nagent: baal\n---\n")
	}
	// run.md says PLAT-1, but systemd says the unit works PLAT-3; it has written its own end.md too.
	writeFile(t, filepath.Join(root, "o", "a", "runs", "20261201-000002-cccccc", "run.md"),
		"---\nkind: work\nunit: sand-a-20261201-000002-cccccc\nticket: PLAT-1\n---\n\nwork\n")
	writeFile(t, filepath.Join(root, "o", "a", "runs", "20261201-000002-cccccc", "end.md"), "---\noutcome: finished\n---\n")
	active := map[string]string{
		"sand-a-20261201-000002-cccccc":   "active", // works PLAT-3
		"sand-b-20261201-000000-aaaaaa":   "active", // repo b's, carrying PLAT-1
		"sand-a@x-20261201-000001-bbbbbb": "active", // a template instance carrying PLAT-2
		"sand-a-20261201-000003-dddddd":   "inactive",
		"sand-a-review":                   "active",
	}
	carries := map[string]string{"sand-a-20261201-000002-cccccc": "PLAT-3", "sand-b-20261201-000000-aaaaaa": "PLAT-1",
		"sand-a@x-20261201-000001-bbbbbb": "PLAT-2", "sand-a-20261201-000003-dddddd": "PLAT-2", "sand-a-review": "PLAT-2"}
	var stopped []string
	stopUnit = func(unit string) error { stopped = append(stopped, unit); return nil }
	units = func() map[string]string { return active }
	unitTicket = func(unit string) string { return carries[unit] }
	t.Cleanup(func() { stopUnit, units, unitTicket = systemctlStop, Units, systemdTicket })
	srv := board(t, root)

	for _, key := range []string{"PLAT-1", "PLAT-2"} {
		if c, body := post(t, srv.URL+"/api/withdraw/o/a/"+key, "x"); c != 200 {
			t.Errorf("%s: %d %s", key, c, body)
		}
	}
	if len(stopped) != 0 {
		t.Errorf("stopped %v for tickets with no run of this repo's going", stopped)
	}
	if c, body := post(t, srv.URL+"/api/withdraw/o/a/PLAT-3", "x"); c != 200 || len(stopped) != 1 || stopped[0] != "sand-a-20261201-000002-cccccc" {
		t.Errorf("PLAT-3: %d %s, stopped %v", c, body, stopped)
	}

	units = func() map[string]string { return nil }
	os.Remove(filepath.Join(root, "o", "a", "tickets", "PLAT-3", "withdrawn.md"))
	if c, _ := post(t, srv.URL+"/api/withdraw/o/a/PLAT-3", "x"); c != 503 {
		t.Errorf("no systemd: %d, want 503", c)
	}
	if _, err := os.Stat(filepath.Join(root, "o", "a", "tickets", "PLAT-3", "withdrawn.md")); err == nil {
		t.Error("recorded a withdrawal without asking systemd what runs")
	}
}

// The ticket comes out of systemd's Environment value, among whatever else is in it.
func TestEnvironmentTicket(t *testing.T) {
	for env, want := range map[string]string{
		"PATH=/usr/bin SAND_TICKET=PLAT-12": "PLAT-12",
		`"X=a b" SAND_TICKET=OPS-3 HOME=/h`: "OPS-3",
		"PATH=/usr/bin":                     "",
		"SAND_TICKET=plat-1":                "",
		"NOT_SAND_TICKET=PLAT-1":            "",
		"":                                  "",
	} {
		if got := environmentTicket(env); got != want {
			t.Errorf("%q: %q, want %q", env, got, want)
		}
	}
}

// A file the Mac took while the page was removing a ticket from it is not brought back.
func TestRemoveDoesNotResurrect(t *testing.T) {
	root := t.TempDir()
	inbox := filepath.Join(root, "o", "a", "inbox")
	writeFile(t, filepath.Join(inbox, "20261201-000000-t.csv"), "Issue key,Summary\nPLAT-1,One\nPLAT-2,Two\n")
	afterRead = func() { // the Mac moves it to done/ between the page's read and its write
		os.MkdirAll(filepath.Join(inbox, "done"), 0o755)
		os.Rename(filepath.Join(inbox, "20261201-000000-t.csv"), filepath.Join(inbox, "done", "20261201-000000-t.csv"))
	}
	t.Cleanup(func() { afterRead = func() {} })
	err := RemoveFromInbox(root, "o", "a", "20261201-000000-t.csv", "PLAT-1")
	_, inInbox := os.Stat(filepath.Join(inbox, "20261201-000000-t.csv"))
	_, inDone := os.Stat(filepath.Join(inbox, "done", "20261201-000000-t.csv"))
	if inInbox == nil && inDone == nil {
		t.Errorf("the CSV is both taken and waiting, so the Mac could assign it twice (err %v)", err)
	}

	// The Mac took it before the page got to it: the page reports it gone and brings nothing back.
	afterRead = func() {}
	writeFile(t, filepath.Join(inbox, "done", "20261201-000001-u.csv"), "Issue key,Summary\nPLAT-1,One\nPLAT-2,Two\n")
	if err := RemoveFromInbox(root, "o", "a", "20261201-000001-u.csv", "PLAT-1"); err == nil {
		t.Error("removed from a file no longer in the inbox")
	}
	if _, err := os.Stat(filepath.Join(inbox, "20261201-000001-u.csv")); err == nil {
		t.Error("brought a taken file back")
	}
}

// A CSV sand new --inbox has claimed shows as being taken, under its own name, with its tickets,
// and is not the page's to change.
func TestInboxTaking(t *testing.T) {
	root := t.TempDir()
	inbox := filepath.Join(root, "o", "a", "inbox")
	writeFile(t, filepath.Join(inbox, "20261201-000000-t.csv.taking"), "Issue key,Summary\nPLAT-1,One\n")
	got := Inbox(root)
	if len(got) != 1 || got[0].State != "taking" || got[0].Name != "20261201-000000-t.csv" || len(got[0].Tickets) != 1 {
		t.Fatalf("inbox = %+v", got)
	}
	if err := RemoveFromInbox(root, "o", "a", "20261201-000000-t.csv", "PLAT-1"); err == nil {
		t.Error("removed a ticket from a file the Mac has claimed")
	}
}

// Reinstating sets withdrawn.md aside, kept as the record of the withdrawal, and starts a dispatch
// so the ticket's next step runs.
func TestReinstate(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	withdrawn := "---\nreason: failed\nwithdrawn_at: x\n---\n"
	writeFile(t, filepath.Join(dir, "withdrawn.md"), withdrawn)
	var dispatched []string
	startDispatch = func(base string) error { dispatched = append(dispatched, base); return nil }

	if err := Reinstate(root, "o", "r", "PLAT-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "withdrawn.md")); err == nil {
		t.Error("withdrawn.md is still there")
	}
	kept, _ := filepath.Glob(filepath.Join(dir, "withdrawn.reinstated-*.md"))
	if len(kept) != 1 {
		t.Fatalf("set aside %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != withdrawn {
		t.Errorf("record = %q", b)
	}
	if len(dispatched) != 1 || dispatched[0] != root {
		t.Errorf("dispatched %v", dispatched)
	}
	if got := Assignments(root, nil); got[0].State == "withdrawn" {
		t.Error("still withdrawn")
	}

	var no Refusal
	for _, c := range []struct {
		name, key string
		code      int
	}{
		{"not withdrawn", "PLAT-1", http.StatusConflict},
		{"no such ticket", "PLAT-9", http.StatusNotFound},
		{"bad key", "../x", http.StatusNotFound},
	} {
		if err := Reinstate(root, "o", "r", c.key); !errors.As(err, &no) || no.Code != c.code {
			t.Errorf("%s: %v, want %d", c.name, err, c.code)
		}
	}
	if len(dispatched) != 1 {
		t.Errorf("a refused reinstate dispatched: %v", dispatched)
	}
}

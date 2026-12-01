package main

import (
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
	t.Cleanup(func() { stopUnit, units = systemctlStop, Units })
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

	stopped = nil
	if c, _ := post(t, srv.URL+"/api/withdraw/guygrigsby/sand/PLAT-2", "x"); c != 409 {
		t.Errorf("foreign unit: %d, want 409", c)
	}
	if len(stopped) != 0 {
		t.Errorf("stopped a unit sand did not name: %v", stopped)
	}
	if _, err := os.Stat(filepath.Join(tickets, "PLAT-2", "withdrawn.md")); err == nil {
		t.Error("recorded a withdrawal whose run was never stopped")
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

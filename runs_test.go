package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeRun(t *testing.T, root, id, unit, end, log string) {
	t.Helper()
	dir := filepath.Join(root, "guygrigsby", "sand", "runs", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := "---\nkind: review\ncommand: claude -p\nsession: s1\nunit: " + unit +
		"\ncheckout: /nonexistent\nstarted_at: 2026-11-30T20:00:00Z\n---\n\nwork the threads\n"
	files := map[string]string{"run.md": rec, "log": log}
	if end != "" {
		files["end.md"] = "---\noutcome: " + end + "\nexit_code: 0\nended_at: 2026-11-30T21:00:00Z\nevidence: \"result=success\"\n---\n"
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRuns(t *testing.T) {
	root := t.TempDir()
	tool := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/a/b.go"}}]}}`
	writeRun(t, root, "20261130-200000-aaaaaa", "sand-sand-a", "finished", "plain line\n")
	writeRun(t, root, "20261130-210000-bbbbbb", "sand-sand-b", "", tool+"\n")
	writeRun(t, root, "20261130-220000-cccccc", "sand-sand-c", "", "")
	// A directory with no parseable run.md is not a run.
	os.MkdirAll(filepath.Join(root, "guygrigsby", "sand", "runs", "junk"), 0o755)
	os.WriteFile(filepath.Join(root, "guygrigsby", "sand", "runs", "junk", "run.md"), []byte("no front matter"), 0o644)

	runs := Runs(root, map[string]string{"sand-sand-b": "active", "sand-sand-c": "inactive"})
	want := []struct{ id, state, activity string }{
		{"20261130-220000-cccccc", "lost", ""},
		{"20261130-210000-bbbbbb", "running", "Edit /a/b.go"},
		{"20261130-200000-aaaaaa", "finished", "plain line"},
	}
	if len(runs) != len(want) {
		t.Fatalf("got %d runs, want %d: %+v", len(runs), len(want), runs)
	}
	for i, w := range want {
		r := runs[i]
		if r.ID != w.id || r.State != w.state || r.Activity != w.activity {
			t.Errorf("run %d = %s %s %q, want %s %s %q", i, r.ID, r.State, r.Activity, w.id, w.state, w.activity)
		}
		if r.Owner != "guygrigsby" || r.Repo != "sand" || r.Prompt != "work the threads" || r.Kind != "review" {
			t.Errorf("run %d fields = %+v", i, r)
		}
	}
	if runs[1].LoggedAt == "" || runs[0].LoggedAt != "" {
		t.Errorf("loggedAt: running run %q, empty log %q", runs[1].LoggedAt, runs[0].LoggedAt)
	}
	if runs[2].End == nil || runs[2].End.EndedAt != "2026-11-30T21:00:00Z" {
		t.Errorf("end = %+v", runs[2].End)
	}
	if got := Runs(root, nil)[1].State; got != "unknown" {
		t.Errorf("no systemd: state %s, want unknown", got)
	}
}

func TestRenderLog(t *testing.T) {
	log := `{"type":"system","subtype":"init"}
{"type":"assistant","message":{"content":[{"type":"text","text":" looking "},{"type":"tool_use","name":"Bash","input":{"command":"go test ./...\nmore"}}]}}
not json
{"type":"result","result":"done"}
`
	got := RenderLog([]byte(log))
	want := []LogLine{{"text", "looking"}, {"tool", "Bash go test ./..."}, {"raw", "not json"}, {"result", "done"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAllowedHosts(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, c := range []struct {
		_, host string
		code    int
	}{
		{"127.0.0.1:7345", "127.0.0.1:7345", 200},
		{"127.0.0.1:7345", "localhost:7345", 200},
		{"127.0.0.1:7345", "[::1]:7345", 200},
		{"127.0.0.1:7345", "evil.example:7345", 403},
		{"127.0.0.1:7345", "evil.example", 403},
		{"localhost:7345", "evil.example:7345", 403},
		{"0.0.0.0:7345", "rebind.evil.example:7345", 403},
		{"0.0.0.0:7345", "100.64.0.1:7345", 200},
		{"100.64.0.1:7345", "box.tailnet.ts.net:7345", 200},
		{"100.64.0.1:7345", "other.tailnet.ts.net:7345", 403},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/board", nil)
		req.Host = c.host
		allowedHosts(ok, "box.tailnet.ts.net").ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("Host %s: %d, want %d", c.host, rec.Code, c.code)
		}
	}
}

// An agent can write anything into a run directory, so a log that is a symlink out of root, a
// FIFO or a device is not read: it must neither leak the file nor hang the board.
func TestHostileLogs(t *testing.T) {
	root := t.TempDir()
	secret := filepath.Join(t.TempDir(), "key")
	os.WriteFile(secret, []byte("TOPSECRET\n"), 0o600)
	writeRun(t, root, "1", "u1", "finished", "")
	writeRun(t, root, "2", "u2", "finished", "")
	writeRun(t, root, "3", "u3", "finished", "")
	runs := filepath.Join(root, "guygrigsby", "sand", "runs")
	for id, target := range map[string]string{"1": secret, "3": "/dev/zero"} {
		os.Remove(filepath.Join(runs, id, "log"))
		os.Symlink(target, filepath.Join(runs, id, "log"))
	}
	os.Remove(filepath.Join(runs, "2", "log"))
	if err := syscall.Mkfifo(filepath.Join(runs, "2", "log"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(routes(root, &Changes{subs: map[chan struct{}]struct{}{}}, os.DirFS(t.TempDir())))
	defer srv.Close()
	c := &http.Client{Timeout: 3 * time.Second}
	for _, p := range []string{"/api/board", "/api/runs/guygrigsby/sand/1/log", "/api/runs/guygrigsby/sand/2/log", "/api/runs/guygrigsby/sand/3/log"} {
		res, err := c.Get(srv.URL + p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		var b strings.Builder
		if _, err := io.Copy(&b, io.LimitReader(res.Body, 1<<20)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		res.Body.Close()
		if strings.Contains(b.String(), "TOPSECRET") || strings.Contains(b.String(), "\\u0000") {
			t.Errorf("%s served a file outside the run: %.200s", p, b.String())
		}
	}
}

// A line too long to scan is marked, not the silent end of everything after it.
func TestRenderLogLongLine(t *testing.T) {
	got := RenderLog([]byte("first\n" + strings.Repeat("x", 9<<20) + "\nafter\n"))
	if len(got) != 3 || got[0].Text != "first" || got[2].Text != "after" || !strings.Contains(got[1].Text, "too long") {
		t.Fatalf("got %d lines, first %q, last %q", len(got), got[0].Text, got[len(got)-1].Text)
	}
}

func TestEmptyHostRefused(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/board", nil)
	req.Host = ""
	allowedHosts(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), list("")...).ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("empty Host with no -host: %d, want 403", rec.Code)
	}
}

func TestAllowedLogins(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, c := range []struct {
		login string
		code  int
	}{
		{"guy@tailscale.com", 200},
		{"someone@tailscale.com", 403},
		{"", 403}, // no header: not through tailscale serve, or a tagged node
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/board", nil)
		if c.login != "" {
			req.Header.Set("Tailscale-User-Login", c.login)
		}
		allowedLogins(ok, "guy@tailscale.com").ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("login %q: %d, want %d", c.login, rec.Code, c.code)
		}
	}
	rec := httptest.NewRecorder()
	allowedLogins(ok).ServeHTTP(rec, httptest.NewRequest("GET", "/api/board", nil))
	if rec.Code != 200 {
		t.Errorf("no -login: %d, want 200", rec.Code)
	}
}

// With no -login nothing checks who is calling, so a request a proxy forwarded, which is how
// tailscale serve delivers one, is refused rather than served to whoever the proxy let in.
func TestNoLoginRefusesProxied(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for fwd, want := range map[string]int{"": 200, "100.64.0.9": 403} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/board", nil)
		if fwd != "" {
			req.Header.Set("X-Forwarded-For", fwd)
		}
		allowedLogins(ok).ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("X-Forwarded-For %q: %d, want %d", fwd, rec.Code, want)
		}
	}
}

// A unix: address listens on a socket only its owner can open, replacing a stale one.
func TestListenUnix(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s.sock")
	os.WriteFile(sock, nil, 0o644) // what a crash leaves behind
	ln, err := listen("unix:" + sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	st, err := os.Stat(sock)
	if err != nil || st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0o600 {
		t.Fatalf("socket %v, err %v; want a 0600 socket", st.Mode(), err)
	}
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hi") }))
	c := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	res, err := c.Get("http://localhost/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

// An audit run's directory holds the diff and commits the auditor read. The page serves those two
// as plain text and nothing else from the directory.
func TestAuditInput(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "runs", "20261201-110000-bbbbbb")
	writeFile(t, filepath.Join(dir, "diff.patch"), "<script>diff</script>\n")
	writeFile(t, filepath.Join(dir, "commits.txt"), "abc Fix it\n")
	writeFile(t, filepath.Join(dir, "end.md"), "---\noutcome: finished\n---\n")
	srv := httptest.NewServer(routes(root, &Changes{subs: map[chan struct{}]struct{}{}}, os.DirFS(t.TempDir())))
	defer srv.Close()
	get := func(file string) (int, string, http.Header) {
		res, err := http.Get(srv.URL + "/api/runs/o/r/20261201-110000-bbbbbb/" + file)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	if c, b, h := get("diff.patch"); c != 200 || b != "<script>diff</script>\n" || h.Get("Content-Type") != "text/plain; charset=utf-8" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("diff = %d %q %v", c, b, h)
	}
	if c, b, _ := get("commits.txt"); c != 200 || b != "abc Fix it\n" {
		t.Errorf("commits = %d %q", c, b)
	}
	if c, _, _ := get("end.md"); c != 404 {
		t.Errorf("end.md = %d, want 404", c)
	}
	if c, _, _ := get("missing.patch"); c != 404 {
		t.Errorf("missing = %d, want 404", c)
	}
}

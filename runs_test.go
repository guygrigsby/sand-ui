package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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

func TestLocalOnly(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, c := range []struct {
		addr, host string
		code       int
	}{
		{"127.0.0.1:7345", "127.0.0.1:7345", 200},
		{"127.0.0.1:7345", "localhost:7345", 200},
		{"127.0.0.1:7345", "[::1]:7345", 200},
		{"127.0.0.1:7345", "evil.example:7345", 403},
		{"127.0.0.1:7345", "evil.example", 403},
		{"100.64.0.1:7345", "box.tailnet.ts.net:7345", 200},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/runs", nil)
		req.Host = c.host
		localOnly(c.addr, ok).ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("listen %s, Host %s: %d, want %d", c.addr, c.host, rec.Code, c.code)
		}
	}
}

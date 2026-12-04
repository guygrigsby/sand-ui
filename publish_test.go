package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Up asks the Mac to open a ticket's PR: the page spools publish.requested and records when it
// asked, and the Mac answers with publish.md after its dialog.
func TestRequestPublish(t *testing.T) {
	ticket := "---\nkey: PLAT-1\nagent: baal\n---\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		code  int // 0 when it is asked
	}{
		{"finished", map[string]string{"pr-description.md": "d"}, 0},
		{"no PR description", map[string]string{}, http.StatusConflict},
		{"withdrawn", map[string]string{"pr-description.md": "d", "withdrawn.md": "---\nreason: x\n---\n"}, http.StatusConflict},
		{"merged", map[string]string{"pr-description.md": "d", "merged.md": "---\npr: x\n---\n"}, http.StatusConflict},
		{"asked while the Mac's dialog may still be up", map[string]string{"pr-description.md": "d",
			"publish-request.md": "---\nrequested_at: " + time.Now().Add(-15*time.Minute).UTC().Format(time.RFC3339) + "\n---\n"}, http.StatusConflict},
		{"asked in the future", map[string]string{"pr-description.md": "d",
			"publish-request.md": "---\nrequested_at: 2038-01-01T00:00:00Z\n---\n"}, 0},
		{"asked a minute ago", map[string]string{"pr-description.md": "d",
			"publish-request.md": "---\nrequested_at: " + time.Now().Add(-time.Minute).UTC().Format(time.RFC3339) + "\n---\n"}, http.StatusConflict},
		{"asked, then answered", map[string]string{"pr-description.md": "d",
			"publish-request.md": "---\nrequested_at: " + time.Now().Add(-2*time.Minute).UTC().Format(time.RFC3339) + "\n---\n",
			"publish.md":         "---\noutcome: declined\nat: " + time.Now().Add(-time.Minute).UTC().Format(time.RFC3339) + "\n---\n"}, 0},
		{"asked long ago, never answered", map[string]string{"pr-description.md": "d",
			"publish-request.md": "---\nrequested_at: " + time.Now().Add(-21*time.Minute).UTC().Format(time.RFC3339) + "\n---\n"}, 0},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
		writeFile(t, filepath.Join(dir, "ticket.md"), ticket)
		for name, body := range c.files {
			writeFile(t, filepath.Join(dir, name), body)
		}
		err := RequestPublish(root, "o", "r", "PLAT-1")
		var no Refusal
		events, _ := filepath.Glob(filepath.Join(root, "events", "*.json"))
		if c.code != 0 {
			if !errors.As(err, &no) || no.Code != c.code || len(events) != 0 {
				t.Errorf("%s: err %v, events %v; want refusal %d and none", c.name, err, events, c.code)
			}
			continue
		}
		if err != nil || len(events) != 1 {
			t.Fatalf("%s: err %v, events %v", c.name, err, events)
		}
		b, _ := os.ReadFile(events[0])
		if !strings.Contains(string(b), `"type":"publish.requested","repo":"o/r","ticket":"PLAT-1"`) {
			t.Errorf("%s: event %s", c.name, b)
		}
		got := Assignments(root, nil)[0]
		if got.PublishRequest == nil || !got.PublishRequest.Pending {
			t.Errorf("%s: request %+v, want pending", c.name, got.PublishRequest)
		}
	}
}

// publish.md is the Mac's answer, newer than the request it answers.
func TestPublishRecord(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	writeFile(t, filepath.Join(dir, "publish-request.md"), "---\nrequested_at: 2026-12-01T10:00:00Z\n---\n")
	writeFile(t, filepath.Join(dir, "publish.md"), "---\noutcome: failed\nat: 2026-12-01T10:05:00Z\n---\n\nup: the audit is not answered\n")
	got := Assignments(root, nil)[0]
	if r := got.PublishRecord; r == nil || r.Outcome != "failed" || r.Why != "up: the audit is not answered" {
		t.Errorf("record %+v", r)
	}
	if got.PublishRequest == nil || got.PublishRequest.Pending {
		t.Errorf("request %+v: answered, so not pending", got.PublishRequest)
	}
}

// The request is recorded before its event is spooled, so a record that cannot be written sends
// the Mac nothing.
func TestRequestPublishRecordsFirst(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r", "tickets", "PLAT-1")
	writeFile(t, filepath.Join(dir, "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	writeFile(t, filepath.Join(dir, "pr-description.md"), "d")
	writeFile(t, filepath.Join(dir, "publish-request.md.tmp"), "planted")
	if err := RequestPublish(root, "o", "r", "PLAT-1"); err == nil {
		t.Fatal("asked with the record blocked")
	}
	if events, _ := filepath.Glob(filepath.Join(root, "events", "*.json")); len(events) != 0 {
		t.Errorf("spooled %v with no record", events)
	}
}

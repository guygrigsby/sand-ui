package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func postJSON(t *testing.T, url string, v any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(v)
	res, err := http.Post(url, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// A one-off task goes to the inbox as a one-row CSV sand new --inbox reads like any other. A key
// shaped like Jira's is kept; anything else gets the next task number, from 10000 up, never one
// already in use.
func TestTask(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "o", "a"), 0o755)
	srv := board(t, root)
	u := srv.URL + "/api/task/o/a"
	req := "Add a retry to the uploader\n\nIt should back off, and honour Retry-After."

	c, got := postJSON(t, u, map[string]string{"requirements": req, "key": "APER-77"})
	if c != 200 || got["key"] != "APER-77" {
		t.Fatalf("jira key: %d %v", c, got)
	}
	c, got = postJSON(t, u, map[string]string{"requirements": req, "key": ""})
	if c != 200 || got["key"] != "10000" {
		t.Fatalf("no key: %d %v", c, got)
	}
	c, got = postJSON(t, u, map[string]string{"requirements": req, "key": "77"})
	if c != 200 || got["key"] != "10001" {
		t.Fatalf("a bare number is not a Jira key, so it gets the next: %d %v", c, got)
	}

	// Stored as a CSV sand reads: the first line is the summary, all of it the description.
	files := must(filepath.Glob(filepath.Join(root, "o", "a", "inbox", "*-task-10000.csv")))
	if len(files) != 1 {
		t.Fatalf("inbox files %v", files)
	}
	b, _ := os.ReadFile(files[0])
	tickets, err := ParseTickets(strings.NewReader(string(b)))
	if err != nil || len(tickets) != 1 || tickets[0].Key != "10000" || tickets[0].Summary != "Add a retry to the uploader" || tickets[0].Description != req {
		t.Errorf("stored %q -> %+v %v", b, tickets, err)
	}

	// Numbers already in use are skipped, wherever they are.
	os.MkdirAll(filepath.Join(root, "o", "a", "tickets", "10500"), 0o755)
	writeFile(t, filepath.Join(root, "o", "a", "tickets", "10500", "ticket.md"), "---\nkey: \"10500\"\nsummary: s\n---\n")
	if c, got = postJSON(t, u, map[string]string{"requirements": req}); c != 200 || got["key"] != "10501" {
		t.Errorf("after 10500 in use: %d %v", c, got)
	}

	for _, bad := range []map[string]string{{"requirements": "  \n "}, {"requirements": strings.Repeat("x", 70<<10)}} {
		if c, _ := postJSON(t, u, bad); c < 400 {
			t.Errorf("%.20q: %d", bad["requirements"], c)
		}
	}
	if c, _ := postJSON(t, srv.URL+"/api/task/o/nope", map[string]string{"requirements": req}); c != 409 {
		t.Errorf("unknown repo: %d", c)
	}
}

// Two tasks at once never get the same number.
func TestTaskNumbersAreUnique(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "o", "a"), 0o755)
	var wg sync.WaitGroup
	keys := make([]string, 20)
	for i := range 20 {
		wg.Go(func() {
			k, _, err := AddTask(root, "o", "a", "Task\nbody", "")
			if err != nil {
				t.Error(err)
			}
			keys[i] = k
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Errorf("%s handed out twice", k)
		}
		seen[k] = true
	}
}

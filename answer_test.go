package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestAnswerHelp(t *testing.T) {
	type setup struct {
		request, ticket string
		withdrawn       bool
	}
	ask := "---\nfrom: baal\nto: operator\nticket: PLAT-1\n---\n\nShould this be opt-in?\n"
	agent := "---\nkey: PLAT-1\nagent: baal\n---\n"
	for _, c := range []struct {
		name   string
		s      setup
		id     string
		answer string
		code   int // 0 when it is answered
	}{
		{"answered", setup{ask, agent, false}, "h1", "Opt-in, behind a flag.", 0},
		{"empty answer", setup{ask, agent, false}, "h1", " \n ", http.StatusUnprocessableEntity},
		{"asked an agent", setup{"---\nfrom: baal\nto: opus\nticket: PLAT-1\n---\n\nq\n", agent, false}, "h1", "a", http.StatusUnprocessableEntity},
		{"asker is not the ticket's agent", setup{"---\nfrom: hydra\nto: operator\nticket: PLAT-1\n---\n\nq\n", agent, false}, "h1", "a", http.StatusUnprocessableEntity},
		{"no such ticket", setup{"---\nfrom: baal\nto: operator\nticket: PLAT-9\n---\n\nq\n", agent, false}, "h1", "a", http.StatusUnprocessableEntity},
		{"ticket withdrawn", setup{ask, agent, true}, "h1", "a", http.StatusUnprocessableEntity},
		{"no such request", setup{ask, agent, false}, "h2", "a", http.StatusNotFound},
		{"bad id", setup{ask, agent, false}, "..", "a", http.StatusNotFound},
	} {
		root := t.TempDir()
		dir := filepath.Join(root, "o", "r", "help", "h1")
		writeFile(t, filepath.Join(dir, "request.md"), c.s.request)
		writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), c.s.ticket)
		if c.s.withdrawn {
			writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "withdrawn.md"), "---\nreason: x\n---\n")
		}
		var dispatched []string
		startDispatch = func(base string) error { dispatched = append(dispatched, base); return nil }
		err := AnswerHelp(root, "o", "r", c.id, c.answer)
		var no Refusal
		switch {
		case c.code == 0 && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.code != 0 && (!errors.As(err, &no) || no.Code != c.code):
			t.Errorf("%s: err %v, want refusal %d", c.name, err, c.code)
		}
		b, rerr := os.ReadFile(filepath.Join(dir, "response.md"))
		if c.code != 0 {
			if rerr == nil || len(dispatched) != 0 {
				t.Errorf("%s: refused, yet wrote %q and dispatched %v", c.name, b, dispatched)
			}
			continue
		}
		if want := "---\nhelper: operator\noutcome: answered\n---\n\nOpt-in, behind a flag.\n"; string(b) != want {
			t.Errorf("%s: response.md = %q, want %q", c.name, b, want)
		}
		if len(dispatched) != 1 || dispatched[0] != root {
			t.Errorf("%s: dispatched %v", c.name, dispatched)
		}
		// The first answer wins.
		if err := AnswerHelp(root, "o", "r", "h1", "No, on by default."); !errors.As(err, &no) || no.Code != http.StatusConflict {
			t.Errorf("%s: second answer: %v", c.name, err)
		}
		if b2, _ := os.ReadFile(filepath.Join(dir, "response.md")); string(b2) != string(b) {
			t.Errorf("%s: second answer replaced the first: %q", c.name, b2)
		}
	}
}

// An answer is saved even when the dispatcher cannot be started, and the refusal says so: the
// next run to end dispatches, or sand dispatch on the Mac does.
func TestAnswerHelpDispatchFails(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "o", "r", "help", "h1", "request.md"), "---\nfrom: baal\nto: operator\nticket: PLAT-1\n---\n\nq\n")
	writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	startDispatch = func(string) error { return errors.New("no systemd") }
	if err := AnswerHelp(root, "o", "r", "h1", "yes"); err == nil {
		t.Fatal("no error when dispatch failed")
	}
	if _, err := os.Stat(filepath.Join(root, "o", "r", "help", "h1", "response.md")); err != nil {
		t.Errorf("answer not saved: %v", err)
	}
}

// A help directory that is a link out of the repo is not answered.
func TestAnswerHelpLinkedDir(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(elsewhere, "request.md"), "---\nfrom: baal\nto: operator\nticket: PLAT-1\n---\n\nq\n")
	writeFile(t, filepath.Join(root, "o", "r", "tickets", "PLAT-1", "ticket.md"), "---\nkey: PLAT-1\nagent: baal\n---\n")
	os.MkdirAll(filepath.Join(root, "o", "r", "help"), 0o755)
	if err := os.Symlink(elsewhere, filepath.Join(root, "o", "r", "help", "h1")); err != nil {
		t.Fatal(err)
	}
	startDispatch = func(string) error { return nil }
	var no Refusal
	if err := AnswerHelp(root, "o", "r", "h1", "yes"); !errors.As(err, &no) || no.Code != http.StatusNotFound {
		t.Errorf("err %v, want 404", err)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "response.md")); err == nil {
		t.Error("wrote through the link")
	}
}

package main

// Answering is how the operator replies to an agent that asked them, with a help request to:
// operator. The answer becomes the request's response.md, the file an agent helper's answer
// becomes, and the box's dispatcher is started once so it resumes the asker with it.

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// operator is the to of a help request meant for the person driving the box.
const operator = "operator"

// startDispatch runs sand's dispatcher on the box once, in its own unit the way a run's end does.
// Replaced in tests.
var startDispatch = func(base string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	unit := "sand-dispatch-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	out, err := exec.Command("systemd-run", "--user", "--quiet", "--collect", "--unit="+unit,
		"--", filepath.Join(home, ".sand", "bin", "sand"), "box", "dispatch", "--remote-dir", base).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// AnswerHelp records the operator's answer to help request id and starts the dispatcher. The
// request is the asking agent's to write, so it is answered only if it asks the operator, comes
// from the agent on a ticket still assigned, and has no answer yet. The dispatcher resumes that
// ticket's agent once response.md exists, whoever the request says asked.
func AnswerHelp(root, owner, repo, id, answer string) error {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return Refusal{http.StatusUnprocessableEntity, "write an answer"}
	}
	if !segment.MatchString(id) {
		return Refusal{http.StatusNotFound, "no such question"}
	}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rt.Close()
	dir := path.Join(owner, repo, "help", id)
	if !realDir(rt, path.Join(owner, repo)) || !realDir(rt, path.Join(owner, repo, "help")) || !realDir(rt, dir) {
		return Refusal{http.StatusNotFound, "no such question"}
	}
	b, ok := readTail(rt, path.Join(dir, "request.md"), recordLimit)
	var h HelpRequest
	if ok {
		_, ok = frontMatter(b, &h)
	}
	if !ok {
		return Refusal{http.StatusNotFound, "no such question"}
	}
	if h.To != operator {
		return Refusal{http.StatusUnprocessableEntity, "this question is for " + h.To + ", not you"}
	}
	if !ticketKey.MatchString(h.Ticket) {
		return Refusal{http.StatusUnprocessableEntity, "the question names no ticket"}
	}
	ticketDir := path.Join(owner, repo, "tickets", h.Ticket)
	var a Assignment
	if t, ok := readTail(rt, path.Join(ticketDir, "ticket.md"), recordLimit); !ok || !realDir(rt, path.Join(owner, repo, "tickets")) || !realDir(rt, ticketDir) {
		return Refusal{http.StatusUnprocessableEntity, h.Ticket + " is not assigned here"}
	} else if _, ok := frontMatter(t, &a); !ok || h.From == "" || a.Agent != h.From {
		return Refusal{http.StatusUnprocessableEntity, fmt.Sprintf("%s is not the agent on %s, so nothing would take the answer", h.From, h.Ticket)}
	}
	if _, err := rt.Lstat(path.Join(ticketDir, "withdrawn.md")); err == nil {
		return Refusal{http.StatusUnprocessableEntity, h.Ticket + " is withdrawn"}
	}
	if err := writeNew(rt, path.Join(dir, "response.md"), []byte("---\nhelper: "+operator+"\noutcome: answered\n---\n\n"+answer+"\n")); err != nil {
		return err
	}
	if err := startDispatch(root); err != nil {
		return Refusal{http.StatusBadGateway, fmt.Sprintf("the answer is saved, but the dispatcher did not start (%v). The next run to end resumes %s, or sand dispatch on the Mac does now", err, h.From)}
	}
	return nil
}

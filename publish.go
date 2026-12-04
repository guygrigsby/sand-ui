package main

// Publishing from the page is a request, not an action: Up spools publish.requested for the Mac,
// which re-checks the ticket, asks the operator in a dialog, and runs sand up only on Approve. Its
// answer comes back as tickets/<KEY>/publish.md. The page keeps publish-request.md beside it to
// know a request is still waiting, since the event's file goes once the Mac acks it.

import (
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// PublishRequest is publish-request.md: when the operator last asked the Mac to open the PR.
type PublishRequest struct {
	RequestedAt string `json:"requestedAt" yaml:"requested_at"`
	Pending     bool   `json:"pending" yaml:"-"` // the Mac has not answered, and may still
}

// PublishRecord is publish.md: the Mac's answer to the last request, after its dialog.
type PublishRecord struct {
	Outcome string `json:"outcome" yaml:"outcome"` // opened, declined or failed
	PR      string `json:"pr,omitempty" yaml:"pr"`
	At      string `json:"at" yaml:"at"`
	Why     string `json:"why,omitempty" yaml:"-"` // the end of sand up's output when it failed
}

// publishWait is how long a request can wait for the Mac's answer: the event reaching the Mac,
// then its dialog, which waits up to ten minutes before it counts as declined. The Mac drops a
// second request for a ticket within ten minutes of a dialog, so asking again before then would
// leave the first answer looking older than the new request, and the new one unanswered.
const publishWait = 20 * time.Minute

// readPublish reads a ticket directory's request and the Mac's answer, either nil when absent.
func readPublish(rt *os.Root, dir string) (*PublishRequest, *PublishRecord) {
	var req *PublishRequest
	if f, ok := readTail(rt, path.Join(dir, "publish-request.md"), recordLimit); ok {
		var r PublishRequest
		if _, ok := frontMatter(f, &r); ok {
			req = &r
		}
	}
	var rec *PublishRecord
	if f, ok := readTail(rt, path.Join(dir, "publish.md"), recordLimit); ok {
		var r PublishRecord
		if body, ok := frontMatter(f, &r); ok {
			r.Why = strings.TrimSpace(string(body))
			rec = &r
		}
	}
	if req != nil {
		asked, err := time.Parse(time.RFC3339, req.RequestedAt)
		answered := false
		if rec != nil {
			at, aerr := time.Parse(time.RFC3339, rec.At)
			answered = aerr == nil && !at.Before(asked)
		}
		// A time in the future is no request: the file is the agent's to write, and it would wait forever.
		req.Pending = err == nil && !asked.After(time.Now()) && !answered && time.Since(asked) < publishWait
	}
	return req, rec
}

// RequestPublish asks the Mac to open the PR of ticket key: a live ticket whose agent wrote its
// PR description, the checks the Mac makes before its dialog, with no request still waiting.
func RequestPublish(root, owner, repo, key string) error {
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
	for name, why := range map[string]string{"withdrawn.md": " is withdrawn", "merged.md": " is merged"} {
		if _, err := rt.Lstat(path.Join(dir, name)); err == nil {
			return Refusal{http.StatusConflict, key + why}
		}
	}
	if st, err := rt.Lstat(path.Join(dir, "pr-description.md")); err != nil || !st.Mode().IsRegular() {
		return Refusal{http.StatusConflict, key + " has no PR description yet"}
	}
	if req, _ := readPublish(rt, dir); req != nil && req.Pending {
		return Refusal{http.StatusConflict, "already asked; answer the dialog on the Mac"}
	}
	// Recorded before the event goes, so the Mac never hears of a request the page cannot show.
	record := path.Join(dir, "publish-request.md")
	if err := replace(rt, record, []byte("---\nrequested_at: "+time.Now().UTC().Format(time.RFC3339)+"\n---\n")); err != nil {
		return err
	}
	if err := WriteEvent(root, Event{Type: "publish.requested", Repo: owner + "/" + repo, Ticket: key}); err != nil {
		rt.Remove(record)
		return err
	}
	return nil
}

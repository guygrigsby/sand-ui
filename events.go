package main

// Events are how the box tells the Mac what happened: one JSON line per file in ~/.sand/events,
// which sand box events sends over the Mac's ssh (sand docs/adr/0003-box-to-mac-events-over-ssh.md).
// The page writes two: a CSV waiting in the inbox, and a request to open a ticket's PR. Agents
// can write the directory too, so the Mac trusts no event and re-checks everything it names.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// Event is one fact for the Mac, in sand's protocol version 1.
type Event struct {
	V      int    `json:"v"`
	ID     string `json:"id"`
	Type   string `json:"type"`
	Repo   string `json:"repo"`
	Ticket string `json:"ticket,omitempty"`
	File   string `json:"file,omitempty"`
}

// maxEventLine is the longest line sand reads as an event.
const maxEventLine = 1024

// WriteEvent spools e for the Mac. Its id is the time it is written, which is also its file name,
// as sand requires. It is checked against sand's protocol first: the Mac drops an event off it.
func WriteEvent(root string, e Event) error {
	owner, repo, _ := strings.Cut(e.Repo, "/")
	switch {
	case !segment.MatchString(owner) || !segment.MatchString(repo):
		return fmt.Errorf("event repo %q is not owner/repo", e.Repo)
	case e.Type == "publish.requested" && ticketKey.MatchString(e.Ticket) && e.File == "":
	case e.Type == "inbox.waiting" && inboxFile.MatchString(e.File) && e.Ticket == "":
	default:
		return fmt.Errorf("not an event the page writes: %+v", e)
	}
	rt, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rt.Close()
	if err := rt.Mkdir("events", 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if !realDir(rt, "events") {
		return fmt.Errorf("%s/events is not a directory", root)
	}
	e.V, e.ID = 1, strconv.FormatInt(time.Now().UnixNano(), 10)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if len(b)+1 > maxEventLine {
		return fmt.Errorf("event of %d bytes, over %d", len(b)+1, maxEventLine)
	}
	// A rename, not writeNew's link: sand box events wakes on inotify's moved-to and close-write,
	// and a link fires neither, so the event would wait for something else to wake it. The .tmp is
	// <id>.json.tmp, which sand's *.json glob never reads.
	return replace(rt, path.Join("events", e.ID+".json"), append(b, '\n'))
}

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// The page's events land in ~/.sand/events as <id>.json, one line under 1 KB, carrying only the
// fields sand's protocol gives their type, with the file name equal to the id inside.
func TestWriteEvent(t *testing.T) {
	root := t.TempDir()
	if err := WriteEvent(root, Event{Type: "publish.requested", Repo: "o/r", Ticket: "PLAT-1"}); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(root, "events", "*"))
	if len(files) != 1 {
		t.Fatalf("events dir holds %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if len(b) > 1024 || strings.Count(string(b), "\n") != 1 || !strings.HasSuffix(string(b), "\n") {
		t.Errorf("not one line under 1 KB: %q", b)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	id, _ := got["id"].(string)
	if filepath.Base(files[0]) != id+".json" || got["v"] != float64(1) || got["type"] != "publish.requested" || got["repo"] != "o/r" || got["ticket"] != "PLAT-1" || len(got) != 5 {
		t.Errorf("event %s = %v", filepath.Base(files[0]), got)
	}
	if st, _ := os.Stat(filepath.Join(root, "events")); st.Mode().Perm() != 0o700 {
		t.Errorf("events dir mode %v", st.Mode().Perm())
	}

	for _, bad := range []Event{
		{Type: "run.ended", Repo: "o/r"},
		{Type: "publish.requested", Repo: "o/r", Ticket: "../x"},
		{Type: "publish.requested", Repo: "o", Ticket: "PLAT-1"},
		{Type: "inbox.waiting", Repo: "o/r", File: "x.txt"},
		{Type: "inbox.waiting", Repo: "o/r", File: "a.csv", Ticket: "PLAT-1"},
	} {
		if err := WriteEvent(root, bad); err == nil {
			t.Errorf("wrote %+v", bad)
		}
	}
}

// A CSV that lands in the inbox, uploaded or typed as a task, tells the Mac it is waiting.
func TestUploadAnnouncesInbox(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "o", "r"), 0o755)
	name, err := CommitUpload(root, "o", "r", "x.csv", []byte("Issue key,Summary\r\nPLAT-1,Do it\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(root, "events", "*.json"))
	if len(files) != 1 {
		t.Fatalf("events %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), `"type":"inbox.waiting"`) || !strings.Contains(string(b), `"file":"`+name+`"`) {
		t.Errorf("event %s", b)
	}
}

// sand box events wakes only on inotify's moved-to and close-write, so the event's own file name
// must arrive under that mask, not only its .tmp.
func TestWriteEventWakesSand(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "events"), 0o700)
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		t.Skip("no inotify:", err)
	}
	defer syscall.Close(fd)
	if _, err := syscall.InotifyAddWatch(fd, filepath.Join(root, "events"), syscall.IN_MOVED_TO|syscall.IN_CLOSE_WRITE); err != nil {
		t.Fatal(err)
	}
	if err := WriteEvent(root, Event{Type: "publish.requested", Repo: "o/r", Ticket: "PLAT-1"}); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4096)
	n, _ := syscall.Read(fd, buf)
	var names []string
	for off := 0; off+syscall.SizeofInotifyEvent <= n; {
		ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[off]))
		name := buf[off+syscall.SizeofInotifyEvent : off+syscall.SizeofInotifyEvent+int(ev.Len)]
		names = append(names, strings.TrimRight(string(name), "\x00"))
		off += syscall.SizeofInotifyEvent + int(ev.Len)
	}
	for _, name := range names {
		if strings.HasSuffix(name, ".json") {
			return
		}
	}
	t.Errorf("sand would wake only for %v", names)
}

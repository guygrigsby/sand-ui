package main

// The page updates on file events, not a timer: a run starting writes run.md, an agent working
// appends to log, a run stopping writes end.md, the Mac assigning a ticket writes ticket.md and
// taking a CSV moves it out of the inbox, an agent asking for help writes help/<id>/. Every directory down to each of those is watched,
// and a burst of appends is folded into one change so a busy agent does not flood the browser.

import (
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const settle = 250 * time.Millisecond

// Changes fans one debounced "something under root changed" signal out to every subscriber.
type Changes struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

// Subscribe returns a channel that receives after each change, and the func that ends it.
func (c *Changes) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

func (c *Changes) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- struct{}{}:
		default: // one pending signal already says "refetch"
		}
	}
}

// Watch starts watching root and returns its changes.
func Watch(root string) (*Changes, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	c := &Changes{subs: map[chan struct{}]struct{}{}}
	addDirs(w, root)
	go func() {
		var t *time.Timer
		for {
			select {
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if ev.Has(fsnotify.Create) {
					addDirs(w, root) // a new owner, repo, runs or run directory
				}
				if t == nil {
					t = time.AfterFunc(settle, c.notify)
				} else {
					t.Reset(settle)
				}
			case err, ok := <-w.Errors:
				if !ok {
					return
				}
				log.Printf("watch: %v", err)
			}
		}
	}()
	return c, nil
}

// addDirs watches root and every directory on the way to each run. Adding a watched directory
// again is a no-op, so this runs whole on every create rather than tracking what is new.
func addDirs(w *fsnotify.Watcher, root string) {
	for _, pat := range []string{"", "*", "*/*", "*/*/runs", "*/*/runs/*", "*/*/tickets", "*/*/tickets/*", "*/*/help", "*/*/help/*",
		"*/*/inbox", "*/*/inbox/done", "*/*/inbox/rejected"} {
		dirs, _ := filepath.Glob(filepath.Join(root, pat))
		for _, d := range dirs {
			if err := w.Add(d); err != nil && pat != "*" && pat != "*/*" {
				log.Printf("watch %s: %v", d, err)
			}
		}
	}
}

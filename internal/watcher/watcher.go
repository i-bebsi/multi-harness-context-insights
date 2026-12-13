// Package watcher provides fsnotify-based change detection plus a low-cost
// fingerprint fallback, debounced syncs and an SSE hub.
package watcher

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/adapters/common"
	"agent-context-insights/internal/db"
)

// Hub fans out "data changed" notifications to SSE subscribers.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

func (h *Hub) Subscribe() chan []byte {
	ch := make(chan []byte, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// Unsubscribe removes a subscriber channel.
func (h *Hub) Unsubscribe(ch chan []byte) { h.unsubscribe(ch) }

// Broadcast sends a non-blocking notification; slow subscribers drop messages.
func (h *Hub) Broadcast(payload []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- payload:
		default:
		}
	}
}

type Coordinator struct {
	reg      *adapters.Registry
	debounce time.Duration

	mu           sync.Mutex
	dirty        map[string]bool
	timers       map[string]*time.Timer
	syncing      map[string]bool
	fingerprints map[string]string

	watcher        *fsnotify.Watcher
	hasWatch       bool
	initialSyncing bool
	hub            *Hub
	ctx            context.Context
}

// New creates a coordinator. The initial sync is performed by Start.
func New(d *db.DB, reg *adapters.Registry, debounceMS int) *Coordinator {
	if debounceMS <= 0 {
		debounceMS = 500
	}
	return &Coordinator{
		reg:          reg,
		debounce:     time.Duration(debounceMS) * time.Millisecond,
		dirty:        map[string]bool{},
		timers:       map[string]*time.Timer{},
		syncing:      map[string]bool{},
		fingerprints: map[string]string{},
		hub:          NewHub(),
	}
}

// Hub returns the SSE hub.
func (c *Coordinator) Hub() *Hub { return c.hub }

// Start performs an initial sync and launches watchers/fingerprints. It blocks
// until the initial sync completes so the dashboard never serves stale empty
// data for long.
func (c *Coordinator) Start(ctx context.Context) {
	c.ctx = ctx
	c.mu.Lock()
	c.initialSyncing = true
	c.mu.Unlock()
	// Initial sync first: the single-connection app DB and the ticker must not
	// sync concurrently (that caused writer starvation at one connection).
	c.SyncAll(ctx)
	c.mu.Lock()
	c.initialSyncing = false
	c.mu.Unlock()
	c.setupWatches()
	go c.loop(ctx)
}

// SyncAll syncs every enabled adapter in order and broadcasts a change.
func (c *Coordinator) SyncAll(ctx context.Context) map[string]adapters.Result {
	out := make(map[string]adapters.Result)
	for _, name := range c.reg.Order() {
		if !c.reg.Enabled(name) {
			continue
		}
		res, err := c.reg.SyncOne(ctx, name)
		if err != nil && !errors.Is(err, common.ErrNotFound) && !errors.Is(err, adapters.ErrDisabled) {
			log.Printf("sync %s: %v", name, err)
			continue
		}
		out[name] = res
	}
	c.hub.Broadcast([]byte(fmt.Sprintf(`{"type":"change","at":%d}`, time.Now().Unix())))
	return out
}

func (c *Coordinator) loop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkFingerprints()
		}
	}
}

func (c *Coordinator) checkFingerprints() {
	for _, name := range c.reg.Order() {
		if !c.reg.Enabled(name) {
			continue
		}
		sig := c.fingerprint(name)
		c.mu.Lock()
		prev, ok := c.fingerprints[name]
		if ok && prev == sig {
			c.mu.Unlock()
			continue
		}
		c.fingerprints[name] = sig
		c.mu.Unlock()
		c.sync(name)
	}
}

func (c *Coordinator) fingerprint(name string) string {
	cands := c.reg.Candidates(name)
	var parts []string
	for _, cand := range cands {
		if cand.IsDir {
			parts = append(parts, cand.Path+":dir")
			_ = filepath.WalkDir(cand.Path, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if strings.EqualFold(filepath.Ext(path), ".jsonl") {
					if info, err := d.Info(); err == nil {
						parts = append(parts, fmt.Sprintf("%s:%d:%d", path, info.Size(), info.ModTime().UnixNano()))
					}
				}
				if len(parts) > 4000 {
					return filepath.SkipDir
				}
				return nil
			})
			continue
		}
		for _, p := range []string{cand.Path, cand.Path + "-wal", cand.Path + "-shm", cand.Path + "-journal"} {
			if info, err := os.Stat(p); err == nil {
				parts = append(parts, fmt.Sprintf("%s:%d:%d", p, info.Size(), info.ModTime().UnixNano()))
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

// isBenignWatchError reports whether a fsnotify error can be safely ignored.
// Files next to a watched source (e.g. another app's SQLite -wal in the same
// directory) can vanish between the change event and fsnotify's own lstat,
// yielding ENOENT; that is harmless noise, not a watcher failure.
func isBenignWatchError(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

func (c *Coordinator) setupWatches() {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("file watcher disabled: %v", err)
		return
	}
	c.watcher = w
	c.hasWatch = true
	for _, name := range c.reg.Order() {
		if !c.reg.Enabled(name) {
			continue
		}
		for _, cand := range c.reg.Candidates(name) {
			if cand.IsDir {
				_ = w.Add(cand.Path)
				_ = filepath.WalkDir(cand.Path, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return nil
					}
					if d.IsDir() {
						_ = w.Add(path)
					}
					return nil
				})
			} else {
				_ = w.Add(cand.Path)
				_ = w.Add(filepath.Dir(cand.Path))
			}
		}
	}
	go func() {
		for {
			select {
			case event, ok := <-w.Events:
				if !ok {
					return
				}
				if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) != 0 {
					for _, name := range c.reg.Order() {
						if c.pathMatches(name, event.Name) {
							c.schedule(name)
						}
					}
				}
			case err := <-w.Errors:
				if isBenignWatchError(err) {
					// A file next to a watched source (e.g. another app's
					// SQLite -wal) vanished before fsnotify could inspect it;
					// harmless noise, not a watcher failure.
					continue
				}
				log.Printf("watcher error: %v", err)
			case <-c.ctx.Done():
				return
			}
		}
	}()
}

func (c *Coordinator) pathMatches(name, path string) bool {
	for _, cand := range c.reg.Candidates(name) {
		if path == cand.Path || strings.HasPrefix(path, strings.TrimSuffix(cand.Path, "/")+"/") {
			return true
		}
	}
	return false
}

func (c *Coordinator) schedule(name string) {
	c.mu.Lock()
	if t, ok := c.timers[name]; ok {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}
	t := time.AfterFunc(c.debounce, func() { c.sync(name) })
	c.timers[name] = t
	c.mu.Unlock()
}

func (c *Coordinator) sync(name string) {
	c.mu.Lock()
	if c.initialSyncing {
		c.dirty[name] = true
		c.mu.Unlock()
		return
	}
	if c.syncing[name] {
		c.dirty[name] = true
		c.mu.Unlock()
		return
	}
	c.syncing[name] = true
	c.mu.Unlock()

	if c.ctx != nil {
		select {
		case <-c.ctx.Done():
			c.mu.Lock()
			delete(c.syncing, name)
			c.mu.Unlock()
			return
		default:
		}
	}
	_, err := c.reg.SyncOne(c.ctx, name)
	if err != nil && !errors.Is(err, common.ErrNotFound) && !errors.Is(err, adapters.ErrDisabled) {
		log.Printf("sync %s: %v", name, err)
	}
	c.hub.Broadcast([]byte(fmt.Sprintf(`{"type":"change","at":%d}`, time.Now().Unix())))

	c.mu.Lock()
	delete(c.syncing, name)
	if c.dirty[name] {
		delete(c.dirty, name)
		go c.sync(name)
	}
	c.mu.Unlock()
}

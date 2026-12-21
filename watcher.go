package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ReplayExt = ".rpl"

type Options struct {
	Source       string
	Dest         string
	Station      string
	CopyExisting bool

	PollInterval time.Duration
	SettleTime   time.Duration
}

func (o Options) DestDir() string {
	return filepath.Join(o.Dest, o.Station)
}

type fileState struct {
	size        int64
	mod         time.Time
	stableSince time.Time

	copied     bool
	copiedSize int64
	copiedMod  time.Time

	lastErr string
}

func (f *fileState) upToDate() bool {
	return f.copied && f.copiedSize == f.size && f.copiedMod.Equal(f.mod)
}

type Watcher struct {
	opts  Options
	logf  func(format string, args ...any)
	files map[string]*fileState
	now   func() time.Time

	sourceMissing bool

	OnCopied func(dst string)
}

// Defaults for how often the replay folder is checked, and how long a replay
// must stop changing before it is copied. config.ini can override both.
const (
	DefaultPollInterval = 60 * time.Second
	DefaultSettleTime   = 120 * time.Second
)

func NewWatcher(opts Options, logf func(format string, args ...any)) *Watcher {
	if opts.PollInterval <= 0 {
		opts.PollInterval = DefaultPollInterval
	}
	if opts.SettleTime <= 0 {
		opts.SettleTime = DefaultSettleTime
	}
	return &Watcher{opts: opts, logf: logf, files: map[string]*fileState{}, now: time.Now}
}

func (w *Watcher) Run(ctx context.Context) {
	w.start()
	t := time.NewTicker(w.opts.PollInterval)
	defer t.Stop()
	for {
		w.scan()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (w *Watcher) start() {
	if err := os.MkdirAll(w.opts.DestDir(), 0o755); err != nil {
		w.logf("Could not create destination folder %s: %v (will keep retrying)", w.opts.DestDir(), err)
	}
	entries, err := w.listReplays()
	if err != nil {
		return
	}
	if w.opts.CopyExisting {
		w.logf("Found %d replays already in the folder; copying any not yet in the destination", len(entries))
		return
	}
	now := w.now()
	for name, info := range entries {
		w.files[name] = &fileState{
			size: info.Size(), mod: info.ModTime(), stableSince: now,
			copied: true, copiedSize: info.Size(), copiedMod: info.ModTime(),
		}
	}
	w.logf("Ignoring %d replays already in the folder; waiting for new games", len(entries))
}

func (w *Watcher) listReplays() (map[string]fs.FileInfo, error) {
	dirEntries, err := os.ReadDir(w.opts.Source)
	if err != nil {
		if !w.sourceMissing {
			w.logf("Cannot read replay folder %s: %v (will keep retrying)", w.opts.Source, err)
			w.sourceMissing = true
		}
		return nil, err
	}
	if w.sourceMissing {
		w.logf("Replay folder is readable again")
		w.sourceMissing = false
	}
	out := make(map[string]fs.FileInfo, len(dirEntries))
	for _, e := range dirEntries {
		if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ReplayExt) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out[e.Name()] = info
	}
	return out, nil
}

func (w *Watcher) scan() {
	entries, err := w.listReplays()
	if err != nil {
		return
	}
	now := w.now()
	for name := range w.files {
		if _, ok := entries[name]; !ok {
			delete(w.files, name)
		}
	}
	for name, info := range entries {
		st, ok := w.files[name]
		if !ok {
			st = &fileState{size: info.Size(), mod: info.ModTime(), stableSince: now}
			w.files[name] = st
		} else if st.size != info.Size() || !st.mod.Equal(info.ModTime()) {
			st.size, st.mod, st.stableSince = info.Size(), info.ModTime(), now
		}
		// The game can keep writing a replay for a while after creating it,
		// so wait until it has stopped changing.
		if st.upToDate() || st.size == 0 || now.Sub(st.stableSince) < w.opts.SettleTime {
			continue
		}
		w.handle(name, st)
	}
}

func (w *Watcher) handle(name string, st *fileState) {
	src := filepath.Join(w.opts.Source, name)
	dst := filepath.Join(w.opts.DestDir(), name)
	recopy := st.copied

	if !recopy {
		if info, err := os.Stat(dst); err == nil && info.Size() == st.size {
			st.copied, st.copiedSize, st.copiedMod = true, st.size, st.mod
			return
		}
	}

	if err := copyFile(src, dst, st.mod); err != nil {
		if msg := err.Error(); msg != st.lastErr {
			w.logf("FAILED %s: %v (will retry)", name, err)
			st.lastErr = msg
		}
		return
	}
	if st.lastErr != "" {
		st.lastErr = ""
	}
	st.copied, st.copiedSize, st.copiedMod = true, st.size, st.mod
	verb := "Copied"
	if recopy {
		verb = "Updated"
	}
	w.logf("%s %s -> %s (%s)", verb, name, dst, humanSize(st.size))
	if w.OnCopied != nil {
		w.OnCopied(dst)
	}
}

func copyFile(src, dst string, mod time.Time) (err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".partial"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(tmp)
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(tmp, mod, mod)
	if err = os.Rename(tmp, dst); err != nil {
		// Some network shares refuse to rename over an existing file.
		if errors.Is(err, fs.ErrExist) || fileExists(dst) {
			if rmErr := os.Remove(dst); rmErr == nil {
				err = os.Rename(tmp, dst)
			}
		}
	}
	return err
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

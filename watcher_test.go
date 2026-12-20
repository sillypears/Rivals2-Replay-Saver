package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type harness struct {
	t     *testing.T
	src   string
	dest  string
	clock time.Time
	w     *Watcher
	logs  []string
}

func newHarness(t *testing.T, mutate func(*Options)) *harness {
	h := &harness{t: t, src: t.TempDir(), clock: time.Unix(1_700_000_000, 0)}
	h.dest = filepath.Join(t.TempDir(), "share", "replays") // does not exist yet
	opts := Options{
		Source: h.src, Dest: h.dest, Station: "station1",
		SettleTime: 5 * time.Second,
	}
	if mutate != nil {
		mutate(&opts)
	}
	h.w = NewWatcher(opts, func(f string, a ...any) { h.logs = append(h.logs, fmt.Sprintf(f, a...)) })
	h.w.now = func() time.Time { return h.clock }
	return h
}

func (h *harness) write(name, body string) {
	h.t.Helper()
	p := filepath.Join(h.src, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		h.t.Fatal(err)
	}
	// Give each write a distinct mtime, as a real write would have.
	h.clock = h.clock.Add(time.Second)
	os.Chtimes(p, h.clock, h.clock)
}

// advance moves the clock forward, scanning once a second like the real poller.
func (h *harness) advance(d time.Duration) {
	for step := time.Duration(0); step < d; step += time.Second {
		h.clock = h.clock.Add(time.Second)
		h.w.scan()
	}
}

func (h *harness) destFile(name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(h.dest, "station1", name))
	return string(b), err == nil
}

func TestCopiesNewReplayAfterItSettles(t *testing.T) {
	h := newHarness(t, nil)
	h.w.start()
	if _, err := os.Stat(filepath.Join(h.dest, "station1")); err != nil {
		t.Fatalf("destination folder not created: %v", err)
	}

	name := "2026-12-08_11-14-10-375-Player1(Lox)-Player2(Oly)-Game1.rpl"
	h.write(name, "part")
	h.write("replay.tmp", "in progress")
	h.advance(time.Second)
	if _, ok := h.destFile(name); ok {
		t.Fatal("copied before the file settled")
	}

	h.write(name, "partial-then-more") // game still writing
	h.advance(4 * time.Second)
	if _, ok := h.destFile(name); ok {
		t.Fatal("copied while the file was still changing")
	}

	h.advance(6 * time.Second)
	got, ok := h.destFile(name)
	if !ok || got != "partial-then-more" {
		t.Fatalf("dest = %q, %v; want final contents", got, ok)
	}
	if _, err := os.Stat(filepath.Join(h.dest, "station1", "replay.tmp")); err == nil {
		t.Fatal(".tmp file should be ignored")
	}
	if _, err := os.Stat(filepath.Join(h.src, name)); err != nil {
		t.Fatal("source must be left in place (copy, not move)")
	}
}

func TestRecopiesWhenSourceChangesAfterCopy(t *testing.T) {
	h := newHarness(t, nil)
	h.w.start()
	h.write("a.rpl", "v1")
	h.advance(10 * time.Second)
	h.write("a.rpl", "version2")
	h.advance(10 * time.Second)
	if got, _ := h.destFile("a.rpl"); got != "version2" {
		t.Fatalf("dest = %q, want updated copy", got)
	}
}

func TestExistingReplaysIgnoredByDefault(t *testing.T) {
	h := newHarness(t, nil)
	h.write("old.rpl", "old")
	h.w.start()
	h.advance(10 * time.Second)
	if _, ok := h.destFile("old.rpl"); ok {
		t.Fatal("existing replay copied although CopyExisting is off")
	}
}

func TestCopyExistingSkipsOnesAlreadyAtDestination(t *testing.T) {
	h := newHarness(t, func(o *Options) { o.CopyExisting = true })
	h.write("old.rpl", "old")
	h.write("done.rpl", "done")
	os.MkdirAll(filepath.Join(h.dest, "station1"), 0o755)
	os.WriteFile(filepath.Join(h.dest, "station1", "done.rpl"), []byte("DONE"), 0o644)

	h.w.start()
	h.advance(10 * time.Second)
	if got, _ := h.destFile("old.rpl"); got != "old" {
		t.Fatalf("old.rpl not copied: %q", got)
	}
	if got, _ := h.destFile("done.rpl"); got != "DONE" {
		t.Fatalf("done.rpl was overwritten: %q", got)
	}
}

func TestDestDirIsPerStation(t *testing.T) {
	o := Options{Dest: "/share", Station: "station2"}
	if got := o.DestDir(); got != filepath.FromSlash("/share/station2") {
		t.Errorf("DestDir = %s", got)
	}
}

func TestCopyKeepsNameAndTimestamp(t *testing.T) {
	h := newHarness(t, nil)
	h.w.start()
	name := "2026-12-08_11-14-10-375-pears(Lox)-Ethren(Oly)-Game1.rpl"
	h.write(name, "replay")
	played := time.Date(2026, 12, 8, 11, 20, 6, 0, time.Local)
	os.Chtimes(filepath.Join(h.src, name), played, played)
	h.advance(10 * time.Second)

	info, err := os.Stat(filepath.Join(h.dest, "station1", name))
	if err != nil {
		t.Fatalf("not copied under its original name: %v", err)
	}
	if !info.ModTime().Equal(played) {
		t.Errorf("modified time = %v, want %v", info.ModTime(), played)
	}
}

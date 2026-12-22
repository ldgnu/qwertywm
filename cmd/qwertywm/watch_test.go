package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"qwertywm/bridge"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// reloadCounter consumes reload-config commands on cmds and counts them.
// It answers every command with an ok result so the watcher never blocks.
func reloadCounter(cmds chan bridge.Command) *int {
	count := new(int)
	go func() {
		for c := range cmds {
			if len(c.Args) == 1 && c.Args[0] == "reload-config" {
				*count++
			}
			c.Reply <- bridge.CommandResult{}
		}
	}()
	return count
}

// waitFor polls cond until it is true or the timeout expires.
func waitFor(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

func TestInotifyMentions(t *testing.T) {
	// One event: wd=1 mask=IN_MODIFY cookie=0 len=12 name="config\0\0\0\0\0\0"
	ev := make([]byte, 16+12)
	ev[0] = 1
	ev[4] = byte(inotifyModify)
	ev[12] = 12
	copy(ev[16:], "config")
	if !inotifyMentions(ev, "config") {
		t.Error("event naming the config was not recognised")
	}
	if inotifyMentions(ev, "other") {
		t.Error("event for another file was treated as a config change")
	}

	// Queue overflow must trigger a reload.
	overflow := make([]byte, 16)
	overflow[0] = 1
	overflow[4] = byte(inotifyQOverflow & 0xff)
	overflow[5] = byte(inotifyQOverflow >> 8)
	if !inotifyMentions(overflow, "config") {
		t.Error("inotify queue overflow was not recognised")
	}
}

func TestWatchConfigInotifyAtomicRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("qwertywmctl set gaps 1 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds := make(chan bridge.Command, 4)
	count := reloadCounter(cmds)
	log := testLogger()

	errc := make(chan error, 1)
	go func() { errc <- watchConfigInotify(path, cmds, log, 50*time.Millisecond) }()
	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-errc:
		t.Skipf("inotify unavailable in this environment: %v", err)
	default:
	}

	// Editor-style atomic save: write a temp file and rename it over the
	// config. A watch on the old inode would miss this.
	tmp := filepath.Join(dir, "config.tmp")
	if err := os.WriteFile(tmp, []byte("qwertywmctl set gaps 2 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return *count >= 1 }, 2*time.Second) {
		t.Fatal("atomic rename did not trigger a config reload")
	}

	// A burst of direct writes within the debounce window must coalesce
	// into a single reload.
	before := *count
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(path, []byte("qwertywmctl set gaps 3 3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waitFor(func() bool { return *count > before }, 2*time.Second) {
		t.Fatal("direct write did not trigger a config reload")
	}
	time.Sleep(200 * time.Millisecond)
	if got := *count - before; got != 1 {
		t.Errorf("burst of writes produced %d reloads, want 1 (debounce)", got)
	}
}

func TestWatchConfigPollingFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds := make(chan bridge.Command, 4)
	count := reloadCounter(cmds)

	go watchConfigPolling(path, cmds, testLogger(), 20*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	if got := *count; got != 0 {
		t.Fatalf("polling watcher reloaded %d times before any change", got)
	}

	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { return *count >= 1 }, 2*time.Second) {
		t.Fatal("polling watcher did not detect the change")
	}
}

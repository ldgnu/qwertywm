package main

import (
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"qwertywm/bridge"
)

// Watcher tuning. Debounce coalesces the burst of events an editor produces
// while saving (truncate, write, chmod, rename...).
const (
	watchDebounce     = 200 * time.Millisecond
	watchPollInterval = 2 * time.Second
)

// watchConfigFile watches path and sends a reload-config command whenever it
// changes. It prefers inotify on the containing directory (so atomic saves via
// rename are seen as well), debounces bursts of events, and falls back to
// mtime polling if inotify is unavailable or fails.
func watchConfigFile(path string, cmds chan<- bridge.Command, log *slog.Logger) {
	if err := watchConfigInotify(path, cmds, log, watchDebounce); err == nil {
		return
	} else {
		log.Warn("inotify config watch failed; falling back to polling", "path", path, "err", err)
	}
	watchConfigPolling(path, cmds, log, watchPollInterval)
}

// sendReload asks the bridge to reload the config and logs the outcome.
func sendReload(path string, cmds chan<- bridge.Command, log *slog.Logger) {
	reply := make(chan bridge.CommandResult, 1)
	cmds <- bridge.Command{Args: []string{"reload-config"}, Reply: reply}
	res := <-reply
	if res.Err != nil {
		log.Warn("config reload failed", "path", path, "err", res.Err)
		return
	}
	log.Debug("config reloaded", "path", path)
}

// inotifyEvent masks we care about.
const (
	inotifyModify    = 0x00000002
	inotifyAttrib    = 0x00000004
	inotifyCloseW    = 0x00000008
	inotifyMovedFrom = 0x00000040
	inotifyMovedTo   = 0x00000080
	inotifyCreate    = 0x00000100
	inotifyDelete    = 0x00000200
	inotifyDeleteS   = 0x00000400
	inotifyMoveS     = 0x00000800
	inotifyQOverflow = 0x00004000
)

// watchConfigInotify watches the directory containing path with inotify and
// reloads on any change to the file. Watching the directory (rather than the
// file) survives editors that save by writing a temporary file and renaming it
// over the config: the old inode disappears but the watch stays valid.
//
// It returns an error only if inotify cannot be set up or its read fails; on
// success it blocks forever.
func watchConfigInotify(path string, cmds chan<- bridge.Command, log *slog.Logger, debounce time.Duration) error {
	dir := filepath.Dir(path)
	base := filepath.Base(path)

	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	mask := uint32(inotifyModify | inotifyAttrib | inotifyCloseW |
		inotifyMovedFrom | inotifyMovedTo | inotifyCreate | inotifyDelete |
		inotifyDeleteS | inotifyMoveS)
	if _, err := syscall.InotifyAddWatch(fd, dir, mask); err != nil {
		return err
	}

	// Read events in a separate goroutine so the main loop can run debounce
	// timers; a blocking Read returns EBADF once the fd is closed on return.
	events := make(chan struct{}, 1)
	errc := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := syscall.Read(fd, buf)
			if err == syscall.EINTR {
				continue
			}
			if err != nil {
				errc <- err
				return
			}
			if n <= 0 {
				continue
			}
			if inotifyMentions(buf[:n], base) {
				select {
				case events <- struct{}{}:
				default: // a reload is already pending
				}
			}
		}
	}()

	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-events:
			if timer == nil {
				timer = time.NewTimer(debounce)
				timerC = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(debounce)
			}
		case <-timerC:
			timer = nil
			timerC = nil
			sendReload(path, cmds, log)
		case err := <-errc:
			return err
		}
	}
}

// inotifyMentions reports whether an inotify event buffer contains a change
// relevant to base: an event naming the file, a directory-level event (empty
// name: the directory itself was deleted/moved), or a queue overflow (we may
// have missed events, so reload to be safe).
func inotifyMentions(buf []byte, base string) bool {
	for len(buf) >= 16 {
		mask := binary.LittleEndian.Uint32(buf[4:8])
		nameLen := int(binary.LittleEndian.Uint32(buf[12:16]))
		if 16+nameLen > len(buf) {
			break
		}
		name := buf[16 : 16+nameLen]
		// Name is NUL-terminated and padded to the next 16 bytes.
		for i, c := range name {
			if c == 0 {
				name = name[:i]
				break
			}
		}
		if mask&inotifyQOverflow != 0 {
			return true
		}
		if len(name) == 0 {
			// Directory itself changed (delete/self-move): reload so a
			// re-created config directory/file gets picked up.
			if mask&(inotifyDeleteS|inotifyMoveS) != 0 {
				return true
			}
		} else if string(name) == base {
			return true
		}
		buf = buf[16+nameLen:]
	}
	return false
}

// watchConfigPolling is the fallback watcher: it stats the file every
// interval and reloads when its mtime or size changes. It blocks forever.
func watchConfigPolling(path string, cmds chan<- bridge.Command, log *slog.Logger, interval time.Duration) {
	var lastMod time.Time
	var lastSize int64
	primed := false
	for {
		fi, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) && primed {
				// Config deleted; forget the baseline so re-creation
				// triggers a reload.
				primed = false
			}
			time.Sleep(interval)
			continue
		}
		if !primed {
			lastMod = fi.ModTime()
			lastSize = fi.Size()
			primed = true
		} else if fi.ModTime() != lastMod || fi.Size() != lastSize {
			lastMod = fi.ModTime()
			lastSize = fi.Size()
			sendReload(path, cmds, log)
		}
		time.Sleep(interval)
	}
}

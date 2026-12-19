package helper

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// ProcReader abstracts /proc access so session capture and matching can be
// tested with fakes.
type ProcReader interface {
	Cmdline(pid int) ([]string, error)
	Cwd(pid int) (string, error)
	Exe(pid int) (string, error)
	StartTime(pid int) (uint64, error)
	PPid(pid int) (int, error)
}

// ProcFSReader reads process metadata from Linux /proc.
type ProcFSReader struct{}

func procPath(pid int, name string) string {
	return filepath.Join("/proc", strconv.Itoa(pid), name)
}

func (ProcFSReader) Cmdline(pid int) ([]string, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("invalid pid %d", pid)
	}
	b, err := os.ReadFile(procPath(pid, "cmdline"))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errors.New("empty cmdline")
	}
	parts := strings.Split(string(b), "\x00")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 || parts[0] == "" {
		return nil, errors.New("empty cmdline")
	}
	return parts, nil
}

func (ProcFSReader) Cwd(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	return os.Readlink(procPath(pid, "cwd"))
}

func (ProcFSReader) Exe(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	return os.Readlink(procPath(pid, "exe"))
}

func (ProcFSReader) StartTime(pid int) (uint64, error) {
	_, _, st, err := readProcStat(pid)
	return st, err
}

func (ProcFSReader) PPid(pid int) (int, error) {
	_, ppid, _, err := readProcStat(pid)
	return ppid, err
}

// readProcStat parses /proc/<pid>/stat robustly against parenthesized comm
// names containing spaces or parentheses. Returns state, ppid, starttime.
func readProcStat(pid int) (state byte, ppid int, start uint64, err error) {
	if pid <= 0 {
		return 0, 0, 0, fmt.Errorf("invalid pid %d", pid)
	}
	b, err := os.ReadFile(procPath(pid, "stat"))
	if err != nil {
		return 0, 0, 0, err
	}
	s := string(b)
	closeIdx := strings.LastIndexByte(s, ')')
	if closeIdx < 0 || closeIdx+2 > len(s) {
		return 0, 0, 0, errors.New("malformed stat")
	}
	fields := strings.Fields(s[closeIdx+1:])
	// fields[0]=state (field 3), fields[1]=ppid (field 4),
	// fields[19]=starttime (field 22).
	if len(fields) < 20 {
		return 0, 0, 0, errors.New("short stat")
	}
	state = 0
	if len(fields[0]) > 0 {
		state = fields[0][0]
	}
	p, perr := strconv.Atoi(fields[1])
	if perr != nil {
		return 0, 0, 0, perr
	}
	st, serr := strconv.ParseUint(fields[19], 10, 64)
	if serr != nil {
		return 0, 0, 0, serr
	}
	return state, p, st, nil
}

// ProcCache caches /proc metadata by PID+starttime so repeated session saves
// do not re-read cmdline/cwd/exe for every window on every state change.
type ProcCache struct {
	mu      sync.Mutex
	proc    ProcReader
	entries map[int]procCacheEntry
}

type procCacheEntry struct {
	start  uint64
	argv   []string
	cwd    string
	exe    string
	argvOK bool
}

// NewProcCache wraps proc with a PID+starttime cache.
func NewProcCache(proc ProcReader) *ProcCache {
	if proc == nil {
		proc = ProcFSReader{}
	}
	return &ProcCache{proc: proc, entries: make(map[int]procCacheEntry)}
}

func (c *ProcCache) load(pid int) (procCacheEntry, error) {
	if pid <= 0 {
		return procCacheEntry{}, fmt.Errorf("invalid pid %d", pid)
	}
	st, sterr := c.proc.StartTime(pid)
	c.mu.Lock()
	if e, ok := c.entries[pid]; ok && sterr == nil && e.start == st && e.argvOK {
		c.mu.Unlock()
		return e, nil
	}
	c.mu.Unlock()

	e := procCacheEntry{start: st}
	if argv, err := c.proc.Cmdline(pid); err == nil {
		argv = cleanArgv(argv)
		if len(argv) > 0 {
			e.argv = argv
			e.argvOK = true
		}
	}
	if cwd, err := c.proc.Cwd(pid); err == nil {
		e.cwd = cwd
	}
	if exe, err := c.proc.Exe(pid); err == nil {
		e.exe = exe
	}
	if sterr != nil && len(e.argv) == 0 && e.cwd == "" && e.exe == "" {
		return e, sterr
	}
	c.mu.Lock()
	if len(e.argv) > 0 || len(e.cwd) > 0 || len(e.exe) > 0 {
		c.entries[pid] = e
	} else {
		delete(c.entries, pid)
	}
	c.mu.Unlock()
	return e, nil
}

func (c *ProcCache) Cmdline(pid int) ([]string, error) {
	e, err := c.load(pid)
	if err != nil {
		return nil, err
	}
	if !e.argvOK {
		return nil, errors.New("no cmdline")
	}
	return append([]string(nil), e.argv...), nil
}

func (c *ProcCache) Cwd(pid int) (string, error) {
	e, err := c.load(pid)
	if err != nil {
		return "", err
	}
	if e.cwd == "" {
		return "", errors.New("no cwd")
	}
	return e.cwd, nil
}

func (c *ProcCache) Exe(pid int) (string, error) {
	e, err := c.load(pid)
	if err != nil {
		return "", err
	}
	if e.exe == "" {
		return "", errors.New("no exe")
	}
	return e.exe, nil
}

func (c *ProcCache) StartTime(pid int) (uint64, error) {
	return c.proc.StartTime(pid)
}

func (c *ProcCache) PPid(pid int) (int, error) {
	return c.proc.PPid(pid)
}

// ProcessDescends reports whether pid is target or a descendant of target
// up to maxDepth parent hops. Used to correlate spawned launches with the
// windows they open (wrappers fork children).
func ProcessDescends(proc ProcReader, pid, target int, maxDepth int) bool {
	if pid <= 0 || target <= 0 || proc == nil {
		return false
	}
	if pid == target {
		return true
	}
	cur := pid
	for i := 0; i < maxDepth; i++ {
		ppid, err := proc.PPid(cur)
		if err != nil || ppid <= 1 || ppid == cur {
			return false
		}
		if ppid == target {
			return true
		}
		cur = ppid
	}
	return false
}

// realSpawn starts argv detached without a shell, with cwd (falling back to
// home if it does not exist) and stdio redirected to /dev/null. It returns
// the child PID. A goroutine reaps the child while this process lives.
func realSpawn(argv []string, cwd, home string) (int, error) {
	if len(argv) == 0 || argv[0] == "" {
		return 0, errors.New("empty argv")
	}
	dir := cwd
	if dir == "" || !filepath.IsAbs(dir) {
		dir = home
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		dir = home
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		dir = ""
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = os.Environ()
	devnull, err := os.OpenFile("/dev/null", os.O_RDWR, 0)
	if err == nil {
		cmd.Stdin = devnull
		cmd.Stdout = devnull
		cmd.Stderr = devnull
	}
	cmd.SysProcAttr = detachedSysProcAttr()
	if err := cmd.Start(); err != nil {
		if devnull != nil {
			devnull.Close()
		}
		return 0, err
	}
	pid := cmd.Process.Pid
	go func() {
		_ = cmd.Wait()
		if devnull != nil {
			devnull.Close()
		}
	}()
	return pid, nil
}

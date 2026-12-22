package helper

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

// restartSessionEnvFilter returns the environment keys used to distinguish
// this Wayland/qwertywm session from other sessions of the same user (nested
// compositors, headless test runs). Only non-empty variables are included.
func restartSessionEnvFilter() map[string]string {
	filter := make(map[string]string)
	for _, k := range []string{"XDG_RUNTIME_DIR", "WAYLAND_DISPLAY", "WEIRSOCK"} {
		if v := os.Getenv(k); v != "" {
			filter[k] = v
		}
	}
	return filter
}

// ScanQwertywmPIDs finds processes named "qwertywm" owned by uid under
// procRoot (normally /proc). When matchEnv is non-empty, the process
// environment must match every key/value in it (when readable), which keeps
// a restart from killing a qwertywm belonging to a different session.
func ScanQwertywmPIDs(procRoot string, uid int, matchEnv map[string]string) ([]int, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(procRoot, e.Name(), "comm"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(comm)) != "qwertywm" {
			continue
		}
		pu, err := procUID(procRoot, e.Name())
		if err != nil || pu != uid {
			continue
		}
		if !procEnvMatches(procRoot, e.Name(), matchEnv) {
			continue
		}
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	return pids, nil
}

func procUID(procRoot, name string) (int, error) {
	if data, err := os.ReadFile(filepath.Join(procRoot, name, "status")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "Uid:") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if v, perr := strconv.Atoi(fields[1]); perr == nil {
					return v, nil
				}
			}
		}
	}
	// Fallback to the owner of the proc directory entry.
	fi, err := os.Stat(filepath.Join(procRoot, name))
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("no stat_t")
	}
	return int(st.Uid), nil
}

func procEnvMatches(procRoot, name string, matchEnv map[string]string) bool {
	if len(matchEnv) == 0 {
		return true
	}
	data, err := os.ReadFile(filepath.Join(procRoot, name, "environ"))
	if err != nil {
		// Cannot verify the session of this process: skip it rather than
		// risking terminating another session's WM.
		return false
	}
	env := make(map[string]string)
	for _, kv := range strings.Split(string(data), "\x00") {
		if kv == "" {
			continue
		}
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		env[kv[:eq]] = kv[eq+1:]
	}
	for k, want := range matchEnv {
		if want == "" {
			continue
		}
		got, ok := env[k]
		if !ok || got != want {
			return false
		}
	}
	return true
}

// procAlive reports whether pid exists and is not a zombie.
func procAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); err == nil {
		s := string(b)
		if ci := strings.LastIndexByte(s, ')'); ci >= 0 && ci+2 < len(s) {
			fields := strings.Fields(s[ci+1:])
			if len(fields) > 0 && fields[0] == "Z" {
				return false
			}
		}
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// cleanProcExe strips the " (deleted)" marker the kernel appends to
// /proc/<pid>/exe after the binary was replaced on disk.
func cleanProcExe(exe string) string {
	return strings.TrimSuffix(exe, " (deleted)")
}

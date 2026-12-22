package main

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"qwertywm/bridge"
	"qwertywm/core"
	"qwertywm/ipc"
)

// e2eHandler emulates the bridge's command handler without Wayland: it
// serializes commands on a core.Model, and implements reload-config as a
// reset followed by sourcing the config file with /bin/sh (the real
// qwertywmctl binary talks back to this IPC server).
type e2eHandler struct {
	mu         sync.Mutex
	model      *core.Model
	configPath string
	socket     string
	binDir     string
	lastReload chan error
}

func (h *e2eHandler) Command(args []string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(args) == 1 && args[0] == "reload-config" {
		h.model.ResetConfigState()
		done := make(chan error, 1)
		h.lastReload = done
		go func() {
			cmd := exec.Command("/bin/sh", h.configPath)
			cmd.Env = append(os.Environ(),
				"WEIRSOCK="+h.socket,
				"PATH="+h.binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
			)
			done <- cmd.Run()
		}()
		return "reloaded", nil
	}
	return h.model.Dispatch(args)
}

// TestConfigHotReloadEndToEnd edits a real config file on disk and checks,
// through the real watcher, IPC server and qwertywmctl binary, that saving
// applies new bindings/rules and removes ones deleted from the config.
func TestConfigHotReloadEndToEnd(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctl := filepath.Join(binDir, "qwertywmctl")
	if out, err := exec.Command("go", "build", "-o", ctl, "../qwertywmctl").CombinedOutput(); err != nil {
		t.Fatalf("building qwertywmctl: %v\n%s", err, out)
	}

	configPath := filepath.Join(dir, "config")
	writeConfig := func(body string) {
		t.Helper()
		tmp := configPath + ".tmp"
		if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, configPath); err != nil { // atomic editor-style save
			t.Fatal(err)
		}
	}
	writeConfig("qwertywmctl bind Super+Return spawn kitty\n" +
		"qwertywmctl rule add -app-id pulsemixer float\n" +
		"qwertywmctl set gaps 1 1\n")

	model := core.NewModel()
	socket := filepath.Join(dir, "sock")
	h := &e2eHandler{model: model, configPath: configPath, socket: socket, binDir: binDir}
	srv, err := ipc.Listen(socket, h, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// The watcher only delivers commands; this pump runs them on the handler
	// like the bridge's Run loop does.
	cmds := make(chan bridge.Command, 8)
	go func() {
		for c := range cmds {
			out, err := h.Command(c.Args)
			c.Reply <- bridge.CommandResult{Output: out, Err: err}
		}
	}()
	go watchConfigFile(configPath, cmds, testLogger())
	time.Sleep(100 * time.Millisecond)

	// Initial load, as main.go does on startup.
	initial := make(chan bridge.CommandResult, 1)
	cmds <- bridge.Command{Args: []string{"reload-config"}, Reply: initial}
	if res := <-initial; res.Err != nil {
		t.Fatal(res.Err)
	}
	if err := <-h.lastReload; err != nil {
		t.Fatalf("initial config source: %v", err)
	}
	snapshot := func() (int, int, int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(model.Bindings), len(model.Rules), int(model.DefaultParams.InnerGap)
	}
	if b, r, g := snapshot(); b != 1 || r != 1 || g != 1 {
		t.Fatalf("after initial load: bindings=%d rules=%d gaps=%d, want 1/1/1", b, r, g)
	}

	// Edit the config: drop the rule, change the gap, add a binding.
	writeConfig("qwertywmctl bind Super+Return spawn foot\n" +
		"qwertywmctl bind Super+q close\n" +
		"qwertywmctl set gaps 3 3\n")

	deadline := time.Now().Add(3 * time.Second)
	for {
		b, r, g := snapshot()
		if b == 2 && r == 0 && g == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after edit: bindings=%d rules=%d gaps=%d, want 2/0/3", b, r, g)
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	lookup := func(chord string) (core.Binding, bool) {
		mods, sym, err := core.ParseChord(chord)
		if err != nil {
			t.Fatal(err)
		}
		return model.LookupBinding(sym, mods)
	}
	if kb, ok := lookup("Super+Return"); !ok || kb.Command[len(kb.Command)-1] != "foot" {
		t.Errorf("Super+Return binding = %+v, want spawn foot", kb)
	}
	if _, ok := lookup("Super+q"); !ok {
		t.Error("new binding Super+q missing after reload")
	}
}

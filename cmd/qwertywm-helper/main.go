// Command qwertywm-helper consolidates qwertywm's Python helpers into one
// Go binary. Mode is chosen either from argv[1] (daemon, layout, ws,
// monitors) or from the basename of argv[0] for compatibility symlinks
// (qwertywm-ws, qwerty-monitors, qwertywm-swayipc, qwerty-hotplug).
package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"qwertywm/internal/helper"
)

func main() {
	args := os.Args[1:]
	base := filepath.Base(os.Args[0])
	mode := ""
	switch base {
	case "qwertywm-ws":
		mode = "ws"
	case "qwerty-monitors":
		mode = "monitors"
	case "qwertywm-swayipc", "qwerty-hotplug":
		mode = "daemon"
	case "qwertywm-layout":
		mode = "layout"
	default:
		if len(args) > 0 {
			mode = args[0]
			args = args[1:]
		}
	}

	switch mode {
	case "daemon":
		os.Exit(runDaemon())
	case "layout":
		os.Exit(runLayout(args))
	case "ws":
		os.Exit(runWS(args))
	case "monitors":
		os.Exit(runMonitors(args))
	case "session":
		os.Exit(runSession(args))
	case "restart":
		os.Exit(helper.RunRestart(args))
	default:
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `usage: qwertywm-helper <mode> [args...]
  daemon                          single helper daemon (subscribe, i3-ipc, hotplug)
  layout [--stream|--watch|--cycle]  waybar layout indicator / cycler
  ws view|send|move <1-20> | ws cycle next|prev
  monitors apply|list
  session save|show|clear|restore [--timeout 3s] [--dry-run] [--force]
  restart [--timeout 5s]          hot-restart qwertywm preserving windows`)
}

func runDaemon() int {
	d := helper.NewDaemon(helper.DaemonConfig{
		WallpaperRestore: helper.DefaultWallpaperRestore,
	})
	if err := d.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "qwertywm-helper:", err)
		return 1
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	<-sigs
	signal.Stop(sigs)
	_ = d.Close()
	return 0
}

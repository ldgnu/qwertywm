package main

import (
	"fmt"
	"os"

	"qwertywm/internal/helper"
)

func sessionUsage() int {
	fmt.Fprintln(os.Stderr, `usage: qwertywm-helper session save|show|clear|restore [args]
  save                               force the daemon to persist the session now
  show                               print the saved session JSON
  clear                              delete the saved session file
  restore [--timeout 3s] [--dry-run] [--force]  restore the saved session`)
	return 2
}

func runSession(args []string) int {
	if len(args) == 0 {
		return sessionUsage()
	}
	switch args[0] {
	case "save":
		if len(args) != 1 {
			return sessionUsage()
		}
		resp, err := helper.SendSessionControl("save")
		if err != nil {
			fmt.Fprintln(os.Stderr, "qwertywm-helper session save:", err)
			return 1
		}
		if resp.Saved {
			if resp.Path != "" {
				fmt.Println(resp.Path)
			}
		}
		return 0
	case "show":
		if len(args) != 1 {
			return sessionUsage()
		}
		path := helper.DefaultSessionPath()
		s, err := helper.LoadSession(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "qwertywm-helper session show:", err)
			return 1
		}
		data, err := helper.MarshalSession(s)
		if err != nil {
			fmt.Fprintln(os.Stderr, "qwertywm-helper session show:", err)
			return 1
		}
		os.Stdout.Write(data)
		return 0
	case "clear":
		if len(args) != 1 {
			return sessionUsage()
		}
		if err := helper.RemoveSessionFile(helper.DefaultSessionPath()); err != nil {
			fmt.Fprintln(os.Stderr, "qwertywm-helper session clear:", err)
			return 1
		}
		return 0
	case "restore":
		return runSessionRestore(args[1:])
	default:
		return sessionUsage()
	}
}

// runSessionRestore is completed in phase 4; kept separate so the CLI
// parsing lives here.
func runSessionRestore(args []string) int {
	return helper.RunSessionRestoreCLI(args)
}

package main

import (
	"fmt"
	"os"

	"qwertywm/internal/helper"
)

func runMonitors(args []string) int {
	if len(args) != 1 || (args[0] != "apply" && args[0] != "list") {
		fmt.Fprintln(os.Stderr, "usage: qwertywm-helper monitors apply|list")
		return 2
	}
	eng := helper.DefaultMonitorsEngine()
	if args[0] == "apply" {
		return eng.Apply()
	}
	return eng.List(os.Stdout)
}

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"qwertywm/internal/helper"
)

type ipcWSBackend struct {
	client *helper.IPCClient
}

func (b *ipcWSBackend) Outputs() ([]helper.Output, error) {
	out, err := b.client.Command("get", "outputs")
	if err != nil {
		return nil, err
	}
	return helper.ParseOutputs([]byte(out))
}

func (b *ipcWSBackend) Run(args ...string) error {
	_, err := b.client.Command(args...)
	return err
}

func wsUsage() int {
	fmt.Fprintln(os.Stderr, "usage: qwertywm-ws view|send|move <1-20> | cycle next|prev")
	return 2
}

func reportWSError(err error) int {
	if errors.Is(err, helper.ErrUsage) {
		return wsUsage()
	}
	fmt.Fprintln(os.Stderr, "qwertywm-ws:", err)
	return 1
}

func runSway(cmd string) int {
	c := exec.Command("swaymsg", cmd)
	var out, errBuf bytes.Buffer
	c.Stdout = &out
	c.Stderr = &errBuf
	err := c.Run()
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		fmt.Fprintf(os.Stderr, "qwertywm-ws: falló swaymsg \"%s\"\n", cmd)
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg != "" {
			fmt.Fprintln(os.Stderr, msg)
		}
		code := ee.ExitCode()
		if code == 0 {
			code = 1
		}
		return code
	}
	fmt.Fprintf(os.Stderr, "qwertywm-ws: no pude ejecutar swaymsg: %v\n", err)
	return 1
}

func wsSwayFallback(action, arg string) int {
	n, _ := strconv.Atoi(arg)
	viewCmd := fmt.Sprintf("workspace number %d", n)
	sendCmd := fmt.Sprintf("move container to workspace number %d", n)
	switch action {
	case "view":
		return runSway(viewCmd)
	case "send":
		return runSway(sendCmd)
	case "cycle":
		if arg == "next" {
			return runSway("workspace next")
		}
		return runSway("workspace prev")
	case "move":
		if rc := runSway(sendCmd); rc != 0 {
			return rc
		}
		return runSway(viewCmd)
	}
	return 2
}

func runWS(args []string) int {
	if len(args) != 2 {
		return wsUsage()
	}
	action, arg := args[0], args[1]
	n := 0
	if action == "cycle" {
		if arg != "next" && arg != "prev" {
			return wsUsage()
		}
	} else if action == "view" || action == "send" || action == "move" {
		v, err := strconv.Atoi(arg)
		if err != nil || v < 1 || v > 20 {
			return wsUsage()
		}
		n = v
	} else {
		return wsUsage()
	}

	ipcPath, err := helper.DefaultIPCPath()
	if err != nil {
		return wsSwayFallback(action, arg)
	}
	client := helper.NewIPCClient(ipcPath)
	defer client.Close()
	backend := &ipcWSBackend{client: client}
	outs, oerr := backend.Outputs()
	if oerr != nil {
		return wsSwayFallback(action, arg)
	}

	switch action {
	case "cycle":
		if err := helper.WSCycle(backend, arg, outs); err != nil {
			return reportWSError(err)
		}
	case "send":
		if err := helper.WSSend(backend, n); err != nil {
			return reportWSError(err)
		}
	case "view":
		if err := helper.WSView(backend, n, outs); err != nil {
			return reportWSError(err)
		}
	case "move":
		if err := helper.WSSend(backend, n); err != nil {
			return reportWSError(err)
		}
		fresh, ferr := backend.Outputs()
		if ferr != nil {
			return wsSwayFallback("view", arg)
		}
		if err := helper.WSView(backend, n, fresh); err != nil {
			return reportWSError(err)
		}
	}
	return 0
}

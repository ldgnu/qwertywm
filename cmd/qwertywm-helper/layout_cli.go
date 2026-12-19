package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"time"

	"qwertywm/internal/helper"
)

type helperReply struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	State json.RawMessage `json:"state,omitempty"`
	Next  string          `json:"next,omitempty"`
}

func decodeStateRaw(raw []byte) (helper.State, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return helper.State{}, false
	}
	var st helper.State
	if err := json.Unmarshal(trimmed, &st); err != nil {
		return helper.State{}, false
	}
	return st, true
}

func runLayout(args []string) int {
	for _, a := range args {
		if a == "--cycle" {
			return layoutCycle()
		}
	}
	stream := false
	for _, a := range args {
		if a == "--stream" || a == "--watch" {
			stream = true
			break
		}
	}
	fg := helper.LoadColorsFG(helper.DefaultWaybarColorsPath())
	if stream {
		return layoutStream(fg)
	}
	return layoutOnce(fg)
}

func layoutStream(fg string) int {
	conn, err := net.DialTimeout("unix", helper.HelperSocketPath(), 2*time.Second)
	if err != nil {
		return 1
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("{\"op\":\"subscribe\"}\n")); err != nil {
		return 1
	}
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(os.Stdout)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var rep helperReply
			if json.Unmarshal(line, &rep) == nil && rep.OK {
				if st, ok := decodeStateRaw(rep.State); ok {
					w.WriteString(helper.RenderLayout(&st, fg))
					w.WriteByte('\n')
					_ = w.Flush()
				}
			}
		}
		if err != nil {
			return 1
		}
	}
}

func layoutCycle() int {
	conn, err := net.DialTimeout("unix", helper.HelperSocketPath(), 2*time.Second)
	if err != nil {
		return 1
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("{\"op\":\"cycle-layout\"}\n")); err != nil {
		return 1
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return 1
	}
	var rep helperReply
	if json.Unmarshal(line, &rep) != nil || !rep.OK {
		if rep.Error != "" {
			fmt.Fprintln(os.Stderr, "qwertywm-helper: layout cycle:", rep.Error)
		}
		return 1
	}
	return 0
}

func layoutOnce(fg string) int {
	conn, err := net.DialTimeout("unix", helper.HelperSocketPath(), 2*time.Second)
	if err == nil {
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, werr := conn.Write([]byte("{\"op\":\"state\"}\n")); werr == nil {
			r := bufio.NewReader(conn)
			line, rerr := r.ReadBytes('\n')
			conn.Close()
			if rerr == nil {
				var rep helperReply
				if json.Unmarshal(line, &rep) == nil && rep.OK {
					if st, ok := decodeStateRaw(rep.State); ok {
						fmt.Println(helper.RenderLayout(&st, fg))
					} else {
						fmt.Println(helper.RenderLayout(nil, fg))
					}
					return 0
				}
			}
		} else {
			conn.Close()
		}
	}

	// Fallback to direct qwertywm IPC when the daemon is not running.
	out, err := helper.SendCommand("get", "state")
	if err != nil {
		fmt.Println(helper.RenderLayout(nil, fg))
		return 0
	}
	if st, ok := decodeStateRaw([]byte(out)); ok {
		fmt.Println(helper.RenderLayout(&st, fg))
	} else {
		fmt.Println(helper.RenderLayout(nil, fg))
	}
	return 0
}

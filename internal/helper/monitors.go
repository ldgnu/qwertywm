package helper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MonitorOutput is one entry of `wlr-randr --json`.
type MonitorOutput map[string]any

// ExecResult is the outcome of running an external command.
type ExecResult struct {
	Stdout string
	Stderr string
	Code   int
	Err    error
}

// ExecFunc runs argv and returns captured stdout/stderr, an exit code, and
// an error only when the process could not be started.
type ExecFunc func(argv []string) (stdout, stderr string, code int, err error)

// RunExec is the default ExecFunc backed by os/exec.
func RunExec(argv []string) (string, string, int, error) {
	if len(argv) == 0 {
		return "", "", -1, fmt.Errorf("empty command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return out.String(), errBuf.String(), 0, nil
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return out.String(), errBuf.String(), ee.ExitCode(), nil
	}
	return out.String(), errBuf.String(), -1, err
}

func homePath(rel string) string {
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, rel)
}

// DefaultMonitorsConfPath returns ~/.config/qwertywm/monitors.json.
func DefaultMonitorsConfPath() string {
	return homePath(".config/qwertywm/monitors.json")
}

// MonitorsEngine applies monitors.json via wlr-randr.
type MonitorsEngine struct {
	ConfPath string
	Exec     ExecFunc
	Stderr   io.Writer
	Sleep    func(time.Duration)
	Now      func() time.Time
}

// DefaultMonitorsEngine returns an engine bound to the user's config and
// real processes.
func DefaultMonitorsEngine() *MonitorsEngine {
	return &MonitorsEngine{
		ConfPath: DefaultMonitorsConfPath(),
		Exec:     RunExec,
		Stderr:   os.Stderr,
		Sleep:    time.Sleep,
		Now:      time.Now,
	}
}

func (e *MonitorsEngine) exec(argv ...string) (string, string, int, error) {
	if e.Exec != nil {
		return e.Exec(argv)
	}
	return RunExec(argv)
}

func (e *MonitorsEngine) stderr() io.Writer {
	if e.Stderr != nil {
		return e.Stderr
	}
	return io.Discard
}

func (e *MonitorsEngine) sleep(d time.Duration) {
	if e.Sleep != nil {
		e.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (e *MonitorsEngine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// pyStr formats a decoded JSON value the way Python's str() would for the
// values found in wlr-randr/monitors.json.
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return strconv.FormatFloat(x, 'g', -1, 64)
		}
		if math.Trunc(x) == x {
			return strconv.FormatFloat(x, 'f', 0, 64)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	default:
		return true
	}
}

// StableKey builds "make model serial" from the non-empty fields.
func StableKey(out MonitorOutput) string {
	var parts []string
	for _, field := range []string{"make", "model", "serial"} {
		v, ok := out[field]
		if !ok || v == nil {
			continue
		}
		s := strings.TrimSpace(pyStr(v))
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// ReadMonitorsConf loads monitors.json; errors or non-object JSON yield an
// empty map.
func ReadMonitorsConf(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var conf map[string]any
	if err := json.Unmarshal(data, &conf); err != nil || conf == nil {
		return map[string]any{}
	}
	return conf
}

// ConfigFor looks up an output's config by stable key first, then by name.
func ConfigFor(out MonitorOutput, conf map[string]any) map[string]any {
	if key := StableKey(out); key != "" {
		if v, ok := conf[key]; ok {
			if m, ok := v.(map[string]any); ok {
				return m
			}
		}
	}
	if name, ok := out["name"].(string); ok && name != "" {
		if v, ok := conf[name]; ok {
			if m, ok := v.(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}

// OutputEnabled reports the "enabled" flag of an output (default true).
func OutputEnabled(out MonitorOutput) bool {
	if v, ok := out["enabled"]; ok {
		return pyTruthy(v)
	}
	return true
}

// OutputPosition renders position as "x,y", matching the Python helper.
func OutputPosition(out MonitorOutput) string {
	pos, ok := out["position"]
	if !ok || pos == nil {
		return "?"
	}
	if m, ok := pos.(map[string]any); ok {
		x, hasX := m["x"]
		y, hasY := m["y"]
		if !hasX {
			x = float64(0)
		}
		if !hasY {
			y = float64(0)
		}
		return pyStr(x) + "," + pyStr(y)
	}
	if arr, ok := pos.([]any); ok && len(arr) >= 2 {
		return pyStr(arr[0]) + "," + pyStr(arr[1])
	}
	return pyStr(pos)
}

func (e *MonitorsEngine) readOutputs() []MonitorOutput {
	stdout, _, code, err := e.exec("wlr-randr", "--json")
	if err != nil || code != 0 {
		return nil
	}
	var data any
	if err := json.Unmarshal([]byte(stdout), &data); err != nil {
		return nil
	}
	items, ok := data.([]any)
	if !ok {
		return nil
	}
	outs := make([]MonitorOutput, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		outs = append(outs, MonitorOutput(m))
	}
	return outs
}

// ReadOutputs exposes the current wlr-randr outputs.
func (e *MonitorsEngine) ReadOutputs() []MonitorOutput { return e.readOutputs() }

func (e *MonitorsEngine) waitOutputs(timeout, interval time.Duration) []MonitorOutput {
	deadline := e.now().Add(timeout)
	for {
		outs := e.readOutputs()
		if len(outs) > 0 {
			return outs
		}
		if !e.now().Before(deadline) {
			return nil
		}
		e.sleep(interval)
	}
}

func failureText(stderr, stdout string) string {
	if stderr != "" {
		return strings.TrimSpace(stderr)
	}
	return strings.TrimSpace(stdout)
}

// ApplyOutput applies one output's config via wlr-randr.
func (e *MonitorsEngine) ApplyOutput(out MonitorOutput, cfg map[string]any) bool {
	name := pyStr(out["name"])
	if enabled, ok := cfg["enabled"]; ok {
		if b, isBool := enabled.(bool); isBool && !b {
			stdout, stderr, code, err := e.exec("wlr-randr", "--output", name, "--off")
			if err != nil || code != 0 {
				msg := failureText(stderr, stdout)
				if err != nil {
					msg = err.Error()
				}
				fmt.Fprintf(e.stderr(), "qwerty-monitors: falló %s: %s\n", name, msg)
				return false
			}
			return true
		}
	}

	cmd := []string{"wlr-randr", "--output", name, "--on"}
	modeIndex := -1
	modeValue := ""
	if v, ok := cfg["mode"]; ok && pyTruthy(v) {
		modeValue = pyStr(v)
		modeIndex = len(cmd) + 1
		cmd = append(cmd, "--mode", modeValue)
	}
	if v, ok := cfg["position"]; ok && pyTruthy(v) {
		cmd = append(cmd, "--pos", pyStr(v))
	}
	if v, ok := cfg["transform"]; ok && pyTruthy(v) {
		cmd = append(cmd, "--transform", pyStr(v))
	}
	if v, ok := cfg["scale"]; ok && pyTruthy(v) {
		cmd = append(cmd, "--scale", pyStr(v))
	}

	stdout, stderr, code, err := e.exec(cmd...)
	if err == nil && code == 0 {
		return true
	}
	if modeValue != "" && strings.Contains(modeValue, "@") {
		base := strings.SplitN(modeValue, "@", 2)[0]
		retry := append([]string(nil), cmd...)
		if modeIndex >= 0 && modeIndex < len(retry) {
			retry[modeIndex] = base
		}
		stdout2, stderr2, code2, err2 := e.exec(retry...)
		if err2 == nil && code2 == 0 {
			return true
		}
		stdout, stderr, code, err = stdout2, stderr2, code2, err2
	}
	msg := failureText(stderr, stdout)
	if err != nil {
		msg = err.Error()
	}
	fmt.Fprintf(e.stderr(), "qwerty-monitors: falló %s: %s\n", name, msg)
	return false
}

// Apply waits for outputs and applies monitors.json.
func (e *MonitorsEngine) Apply() int {
	outs := e.waitOutputs(4*time.Second, 200*time.Millisecond)
	if len(outs) == 0 {
		return 0
	}
	confPath := e.ConfPath
	if confPath == "" {
		confPath = DefaultMonitorsConfPath()
	}
	conf := ReadMonitorsConf(confPath)
	ok := true
	for _, out := range outs {
		cfg := ConfigFor(out, conf)
		if cfg == nil {
			continue
		}
		if !e.ApplyOutput(out, cfg) {
			ok = false
		}
	}
	if ok {
		return 0
	}
	return 1
}

func outputFieldOrQuestion(out MonitorOutput, field string) string {
	v, ok := out[field]
	if !ok {
		return "?"
	}
	return pyStr(v)
}

// List writes the current output summary to w.
func (e *MonitorsEngine) List(w io.Writer) int {
	if w == nil {
		w = io.Discard
	}
	outs := e.readOutputs()
	if len(outs) == 0 {
		return 0
	}
	for _, out := range outs {
		name := pyStr(out["name"])
		key := StableKey(out)
		if key == "" {
			key = name
		}
		enabled := "no"
		if OutputEnabled(out) {
			enabled = "yes"
		}
		fmt.Fprintf(w, "%-10s clave=%s enabled=%s position=%s transform=%s scale=%s\n",
			name, key, enabled, OutputPosition(out),
			outputFieldOrQuestion(out, "transform"),
			outputFieldOrQuestion(out, "scale"))
	}
	return 0
}

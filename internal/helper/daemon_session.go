package helper

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// noteSessionState schedules a debounced session save after every state
// update. When the session-restore setting is off it cancels any pending
// save and does nothing.
func (d *Daemon) noteSessionState(st State) {
	d.sessionMu.Lock()
	if d.sessionClosed {
		d.sessionMu.Unlock()
		return
	}
	if !st.Settings.SessionRestore {
		if d.sessionTimer != nil {
			d.sessionTimer.Stop()
			d.sessionTimer = nil
		}
		d.sessionDirty = false
		d.sessionFirstDirty = time.Time{}
		d.sessionMu.Unlock()
		return
	}
	now := time.Now()
	if !d.sessionDirty {
		d.sessionDirty = true
		d.sessionFirstDirty = now
	}
	debounce := d.cfg.SessionDebounce
	if debounce <= 0 {
		debounce = time.Millisecond
	}
	deadline := now.Add(debounce)
	if maxDeadline := d.sessionFirstDirty.Add(d.cfg.SessionMaxWait); maxDeadline.Before(deadline) {
		deadline = maxDeadline
	}
	delay := time.Until(deadline)
	if delay < 0 {
		delay = 0
	}
	if d.sessionTimer != nil {
		d.sessionTimer.Stop()
	}
	d.sessionTimer = time.AfterFunc(delay, d.onSessionTimer)
	d.sessionMu.Unlock()
}

func (d *Daemon) onSessionTimer() {
	d.sessionMu.Lock()
	if d.sessionClosed || !d.sessionDirty {
		d.sessionMu.Unlock()
		return
	}
	d.sessionDirty = false
	d.sessionFirstDirty = time.Time{}
	d.sessionTimer = nil
	d.sessionMu.Unlock()

	st, ok := d.currentState()
	if !ok || !st.Settings.SessionRestore {
		return
	}
	if _, err := d.persistSession(st, false); err != nil {
		d.logHotplug("session save: " + err.Error())
	}
}

func (d *Daemon) closeSession() {
	d.sessionMu.Lock()
	d.sessionClosed = true
	if d.sessionTimer != nil {
		d.sessionTimer.Stop()
		d.sessionTimer = nil
	}
	pending := d.sessionDirty
	d.sessionDirty = false
	d.sessionFirstDirty = time.Time{}
	d.sessionMu.Unlock()

	// Wait for any in-flight timer save to finish before the process exits.
	d.sessionSaveMu.Lock()
	defer d.sessionSaveMu.Unlock()
	if !pending {
		return
	}
	st, ok := d.currentState()
	if !ok || !st.Settings.SessionRestore {
		return
	}
	if _, err := d.persistSessionLocked(st, false); err != nil {
		d.logHotplug("session flush: " + err.Error())
	}
}

// persistSession saves the session unless the daemon is closing. It
// serializes concurrent saves.
func (d *Daemon) persistSession(st State, force bool) (bool, error) {
	d.sessionSaveMu.Lock()
	defer d.sessionSaveMu.Unlock()
	d.sessionMu.Lock()
	closed := d.sessionClosed
	d.sessionMu.Unlock()
	if closed {
		return false, nil
	}
	return d.persistSessionLocked(st, force)
}

func (d *Daemon) persistSessionLocked(st State, force bool) (bool, error) {
	if !st.Settings.SessionRestore {
		return false, fmt.Errorf("session-restore is off")
	}
	session := BuildSession(st, d.sessionProc, SessionOptions{
		LaunchMap: d.sessionLaunchMap,
		Log:       func(msg string) { d.logHotplug("session: " + msg) },
	})
	fp := SessionFingerprint(session)
	d.sessionMu.Lock()
	if !force && fp == d.sessionLastFingerprint {
		d.sessionMu.Unlock()
		return false, nil
	}
	d.sessionMu.Unlock()

	if err := WriteSession(d.cfg.SessionFile, session); err != nil {
		return false, err
	}
	d.sessionMu.Lock()
	d.sessionLastFingerprint = fp
	d.sessionMu.Unlock()
	return true, nil
}

// SaveSessionNow forces an immediate save of the cached state (used by the
// "session save" CLI via the helper socket).
func (d *Daemon) SaveSessionNow() (bool, error) {
	st, ok := d.currentState()
	if !ok {
		return false, fmt.Errorf("no state available")
	}
	if !st.Settings.SessionRestore {
		return false, fmt.Errorf("session-restore is off")
	}
	return d.persistSession(st, true)
}

type helperSessionResp struct {
	OK    bool   `json:"ok"`
	Saved bool   `json:"saved"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

func (d *Daemon) handleSession(req HelperRequest) any {
	switch req.Action {
	case "save":
		wrote, err := d.SaveSessionNow()
		if err != nil {
			return helperSessionResp{OK: false, Error: err.Error()}
		}
		return helperSessionResp{OK: true, Saved: wrote, Path: d.cfg.SessionFile}
	case "status":
		st, ok := d.currentState()
		enabled := ok && st.Settings.SessionRestore
		d.sessionMu.Lock()
		dirty := d.sessionDirty
		d.sessionMu.Unlock()
		return map[string]any{
			"ok":      true,
			"enabled": enabled,
			"dirty":   dirty,
			"path":    d.cfg.SessionFile,
		}
	default:
		return helperErrorResp{OK: false, Error: "usage: session action save|status"}
	}
}

// SendSessionControl asks the running helper daemon to perform a session
// control action over its local socket. Used by the CLI.
func SendSessionControl(action string) (helperSessionResp, error) {
	var resp helperSessionResp
	conn, err := dialHelperControl()
	if err != nil {
		return resp, err
	}
	defer conn.Close()
	req := HelperRequest{Op: "session", Action: action}
	b, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return resp, err
	}
	// Read one JSON line.
	buf := make([]byte, 0, 512)
	tmp := make([]byte, 512)
	for {
		n, rerr := conn.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for i, c := range buf {
				if c == '\n' {
					buf = buf[:i]
					if err := json.Unmarshal(buf, &resp); err != nil {
						return resp, err
					}
					if resp.Error != "" {
						return resp, fmt.Errorf("%s", resp.Error)
					}
					return resp, nil
				}
			}
		}
		if rerr != nil {
			return resp, rerr
		}
	}
}

// dialHelperControl is split out so tests can point at a temp socket via the
// QWERTYWM_HELPER_SOCK environment variable.
func dialHelperControl() (helperConn, error) {
	return dialUnixHelper(HelperSocketPath())
}

type helperConn interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
}

// RemoveSessionFile deletes the persisted session file (session clear).
func RemoveSessionFile(path string) error {
	if path == "" {
		path = DefaultSessionPath()
	}
	err := os.Remove(path)
	if err != nil && os.IsNotExist(err) {
		return nil
	}
	return err
}

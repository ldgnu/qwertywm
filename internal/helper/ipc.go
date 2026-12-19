package helper

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"qwertywm/ipc"
)

// DefaultIPCCommandTimeout bounds a normal qwertywm IPC command so a wedged
// compositor cannot hang the helper forever. Restore uses shorter deadlines
// derived from its global budget via CommandTimeout.
const DefaultIPCCommandTimeout = 5 * time.Second

// CommandError is returned when qwertywm replies with success=false.
type CommandError struct{ Msg string }

func (e *CommandError) Error() string { return e.Msg }

// DefaultIPCPath returns qwertywm's control socket path.
func DefaultIPCPath() (string, error) { return ipc.SocketPath() }

func encodeRequest(args []string) ([]byte, error) {
	b, err := json.Marshal(ipc.Request{Command: args})
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func decodeResponse(line []byte) (string, error) {
	var resp ipc.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return "", fmt.Errorf("decoding response: %w", err)
	}
	if !resp.Success {
		msg := resp.Error
		if msg == "" {
			msg = "command failed"
		}
		return resp.Output, &CommandError{Msg: msg}
	}
	return resp.Output, nil
}

// SendCommandTo runs one qwertywm command over a short-lived unix
// connection to path.
func SendCommandTo(path string, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	req, err := encodeRequest(args)
	if err != nil {
		return "", err
	}
	if _, err := conn.Write(req); err != nil {
		return "", err
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return "", err
	}
	return decodeResponse(line)
}

// SendCommand runs one qwertywm command using the default IPC socket.
func SendCommand(args ...string) (string, error) {
	path, err := DefaultIPCPath()
	if err != nil {
		return "", err
	}
	return SendCommandTo(path, args...)
}

// IPCClient is a persistent, mutex-serialized command client for qwertywm's
// control socket. It reconnects once if a cached connection goes stale.
type IPCClient struct {
	mu   sync.Mutex
	path string
	conn net.Conn
	r    *bufio.Reader
}

// NewIPCClient returns a client for the control socket at path.
func NewIPCClient(path string) *IPCClient {
	return &IPCClient{path: path}
}

func (c *IPCClient) dialLocked(deadline time.Time) error {
	var (
		conn net.Conn
		err  error
	)
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			return errors.New("ipc: deadline exceeded")
		}
		conn, err = net.DialTimeout("unix", c.path, d)
	} else {
		conn, err = net.Dial("unix", c.path)
	}
	if err != nil {
		return err
	}
	if !deadline.IsZero() {
		_ = conn.SetDeadline(deadline)
	}
	c.conn = conn
	c.r = bufio.NewReader(conn)
	return nil
}

func (c *IPCClient) dropLocked() {
	if c.conn != nil {
		c.conn.Close()
	}
	c.conn = nil
	c.r = nil
}

// Close closes the cached connection, if any.
func (c *IPCClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		c.r = nil
		return err
	}
	return nil
}

// Command runs one qwertywm command and returns its output, bounded by
// DefaultIPCCommandTimeout.
func (c *IPCClient) Command(args ...string) (string, error) {
	return c.CommandTimeout(DefaultIPCCommandTimeout, args...)
}

// CommandTimeout runs one qwertywm command with a total timeout covering
// dialing, writing and reading the reply. A non-positive timeout means no
// deadline.
func (c *IPCClient) CommandTimeout(timeout time.Duration, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("empty command")
	}
	req, err := encodeRequest(args)
	if err != nil {
		return "", err
	}
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	retried := false
	for {
		if c.conn == nil {
			if err := c.dialLocked(deadline); err != nil {
				return "", err
			}
		} else if !deadline.IsZero() {
			if !time.Now().Before(deadline) {
				c.dropLocked()
				return "", errors.New("ipc: deadline exceeded")
			}
			_ = c.conn.SetDeadline(deadline)
		}
		if _, err := c.conn.Write(req); err != nil {
			c.dropLocked()
			if !retried && (deadline.IsZero() || time.Now().Before(deadline)) {
				retried = true
				continue
			}
			return "", err
		}
		line, err := c.r.ReadBytes('\n')
		if err != nil {
			c.dropLocked()
			if !retried && (deadline.IsZero() || time.Now().Before(deadline)) {
				retried = true
				continue
			}
			return "", err
		}
		if !deadline.IsZero() && c.conn != nil {
			_ = c.conn.SetDeadline(time.Time{})
		}
		return decodeResponse(line)
	}
}

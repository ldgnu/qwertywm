package helper

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// i3-ipc message types and framing constants.
const (
	I3Magic = "i3-ipc"

	I3TypeRunCommand = 0
	I3TypeSubscribe  = 2
	I3TypeGetTree    = 4
	I3TypeGetVersion = 7
	I3TypeGetInputs  = 100
	I3EventType      = 0x80000003

	maxI3Payload = 16 * 1024 * 1024
)

// EncodeI3Message frames a payload as an i3-ipc message.
func EncodeI3Message(mtype uint32, payload []byte) []byte {
	out := make([]byte, 14+len(payload))
	copy(out[:6], I3Magic)
	binary.LittleEndian.PutUint32(out[6:10], uint32(len(payload)))
	binary.LittleEndian.PutUint32(out[10:14], mtype)
	copy(out[14:], payload)
	return out
}

// ReadI3Message reads one framed message from r.
func ReadI3Message(r io.Reader) (mtype uint32, payload []byte, err error) {
	header := make([]byte, 14)
	if _, err := io.ReadFull(r, header); err != nil {
		return 0, nil, err
	}
	if string(header[:6]) != I3Magic {
		return 0, nil, errors.New("invalid i3-ipc magic")
	}
	plen := binary.LittleEndian.Uint32(header[6:10])
	mtype = binary.LittleEndian.Uint32(header[10:14])
	if plen > maxI3Payload {
		return 0, nil, fmt.Errorf("i3-ipc payload too large: %d", plen)
	}
	payload = make([]byte, plen)
	if plen > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
	}
	return mtype, payload, nil
}

// i3 tree node shapes. Fields are declared in the exact lexicographic
// order encoding/json produces for the map[string]any built by BuildTree,
// so MarshalTreeJSON is byte-for-byte identical to marshalling that map.
type i3Rect struct {
	Height int `json:"height"`
	Width  int `json:"width"`
	X      int `json:"x"`
	Y      int `json:"y"`
}

type i3Con struct {
	AppID         string `json:"app_id"`
	FloatingNodes []any  `json:"floating_nodes"`
	Focused       bool   `json:"focused"`
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Nodes         []any  `json:"nodes"`
	Type          string `json:"type"`
	Urgent        bool   `json:"urgent"`
	Visible       bool   `json:"visible"`
	Window        any    `json:"window"`
}

type i3Workspace struct {
	FloatingNodes  []any   `json:"floating_nodes"`
	Focused        bool    `json:"focused"`
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	Nodes          []i3Con `json:"nodes"`
	Num            int     `json:"num"`
	Output         string  `json:"output"`
	Rect           i3Rect  `json:"rect"`
	Representation string  `json:"representation"`
	Type           string  `json:"type"`
	Urgent         bool    `json:"urgent"`
	Visible        bool    `json:"visible"`
	Window         any     `json:"window"`
}

type i3Output struct {
	Active        bool          `json:"active"`
	FloatingNodes []any         `json:"floating_nodes"`
	Focused       bool          `json:"focused"`
	ID            int           `json:"id"`
	Layout        string        `json:"layout"`
	Name          string        `json:"name"`
	Nodes         []i3Workspace `json:"nodes"`
	Rect          i3Rect        `json:"rect"`
	Type          string        `json:"type"`
	Urgent        bool          `json:"urgent"`
	Visible       bool          `json:"visible"`
}

type i3Root struct {
	FloatingNodes []any      `json:"floating_nodes"`
	Focused       bool       `json:"focused"`
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	Nodes         []i3Output `json:"nodes"`
	Rect          i3Rect     `json:"rect"`
	Type          string     `json:"type"`
	Urgent        bool       `json:"urgent"`
	Visible       bool       `json:"visible"`
}

var (
	emptyAny   = []any{}
	emptyI3Con = []i3Con{}
)

func buildTree(st *State) i3Root {
	var outputs []Output
	var workspaces []Workspace
	if st != nil {
		outputs = st.Outputs
		workspaces = st.Workspaces
	}
	wsByName := make(map[string]Workspace, len(workspaces))
	for _, ws := range workspaces {
		wsByName[ws.Name] = ws
	}
	primary, secondary := PickOutputs(outputs)
	outputNodes := make([]i3Output, 0, len(outputs))
	maxX, maxY := 0, 0

	for i, o := range outputs {
		if o.Name == "" {
			continue
		}
		ox, oy, ow, oh := o.X, o.Y, o.Width, o.Height
		if ox+ow > maxX {
			maxX = ox + ow
		}
		if oy+oh > maxY {
			maxY = oy + oh
		}
		lo, hi := RangeFor(o.Name, primary, secondary)
		cur := o.Workspace
		wsNodes := make([]i3Workspace, 0, hi-lo+1)
		for n := lo; n <= hi; n++ {
			ns := strconv.Itoa(n)
			ws, exists := wsByName[ns]
			isVisible := cur != "" && cur == ns
			winCount := 0
			if exists {
				winCount = len(ws.Windows)
			}
			if !exists {
				if !isVisible {
					continue
				}
				ws = Workspace{Name: ns}
				winCount = 0
			} else if !(winCount > 0 || isVisible) {
				continue
			}

			dummy := emptyI3Con
			if winCount > 0 {
				dummy = make([]i3Con, winCount)
				for j := 0; j < winCount; j++ {
					dummy[j] = i3Con{
						ID:            10000 + n*100 + j,
						Type:          "con",
						Name:          "",
						AppID:         "",
						Focused:       false,
						Visible:       false,
						Urgent:        false,
						Nodes:         emptyAny,
						FloatingNodes: emptyAny,
						Window:        nil,
					}
				}
			}
			isFocused := o.Focused && isVisible
			wsNodes = append(wsNodes, i3Workspace{
				ID:             1000 + n,
				Type:           "workspace",
				Name:           ns,
				Num:            n,
				Output:         o.Name,
				Visible:        isVisible,
				Focused:        isFocused,
				Urgent:         false,
				Representation: "",
				Nodes:          dummy,
				FloatingNodes:  emptyAny,
				Window:         nil,
				Rect:           i3Rect{X: ox, Y: oy, Width: ow, Height: oh},
			})
		}
		outputNodes = append(outputNodes, i3Output{
			ID:            500 + i,
			Type:          "output",
			Name:          o.Name,
			Focused:       o.Focused,
			Nodes:         wsNodes,
			FloatingNodes: emptyAny,
			Rect:          i3Rect{X: ox, Y: oy, Width: ow, Height: oh},
			Visible:       true,
			Active:        true,
			Urgent:        false,
			Layout:        "output",
		})
	}

	return i3Root{
		ID:            1,
		Type:          "root",
		Name:          "root",
		Nodes:         outputNodes,
		FloatingNodes: emptyAny,
		Focused:       false,
		Visible:       true,
		Urgent:        false,
		Rect:          i3Rect{X: 0, Y: 0, Width: maxX, Height: maxY},
	}
}

// MarshalTreeJSON renders the i3 GET_TREE JSON directly from typed nodes.
func MarshalTreeJSON(st *State) string {
	t := buildTree(st)
	return marshalNoEscape(t)
}

// BuildTree builds the i3 GET_TREE JSON object from a qwertywm state,
// reproducing the Python swayipc bridge: primary range 1-10, secondary
// 11-20, a dummy con per window, and only workspaces with windows or visible
// on that output.
func BuildTree(st *State) map[string]any {
	var outputs []Output
	var workspaces []Workspace
	if st != nil {
		outputs = st.Outputs
		workspaces = st.Workspaces
	}
	wsByName := make(map[string]Workspace, len(workspaces))
	for _, ws := range workspaces {
		wsByName[ws.Name] = ws
	}
	primary, secondary := PickOutputs(outputs)
	outputNodes := make([]any, 0, len(outputs))
	maxX, maxY := 0, 0

	for i, o := range outputs {
		if o.Name == "" {
			continue
		}
		ox, oy, ow, oh := o.X, o.Y, o.Width, o.Height
		if ox+ow > maxX {
			maxX = ox + ow
		}
		if oy+oh > maxY {
			maxY = oy + oh
		}
		lo, hi := RangeFor(o.Name, primary, secondary)
		cur := o.Workspace
		wsNodes := make([]any, 0, hi-lo+1)
		for n := lo; n <= hi; n++ {
			ns := strconv.Itoa(n)
			ws, exists := wsByName[ns]
			isVisible := cur != "" && cur == ns
			winCount := 0
			if exists {
				winCount = len(ws.Windows)
			}
			if !exists {
				if !isVisible {
					continue
				}
				ws = Workspace{Name: ns}
				winCount = 0
			} else if !(winCount > 0 || isVisible) {
				continue
			}

			var dummy []any
			if winCount == 0 {
				dummy = emptyAny
			} else {
				dummy = make([]any, winCount)
				for j := 0; j < winCount; j++ {
					dummy[j] = map[string]any{
						"id":             10000 + n*100 + j,
						"type":           "con",
						"name":           "",
						"app_id":         "",
						"focused":        false,
						"visible":        false,
						"urgent":         false,
						"nodes":          emptyAny,
						"floating_nodes": emptyAny,
						"window":         nil,
					}
				}
			}
			isFocused := o.Focused && isVisible
			wsNodes = append(wsNodes, map[string]any{
				"id":             1000 + n,
				"type":           "workspace",
				"name":           ns,
				"num":            n,
				"output":         o.Name,
				"visible":        isVisible,
				"focused":        isFocused,
				"urgent":         false,
				"representation": "",
				"nodes":          dummy,
				"floating_nodes": emptyAny,
				"window":         nil,
				"rect": map[string]any{
					"x": ox, "y": oy, "width": ow, "height": oh,
				},
			})
		}
		outputNodes = append(outputNodes, map[string]any{
			"id":             500 + i,
			"type":           "output",
			"name":           o.Name,
			"focused":        o.Focused,
			"nodes":          wsNodes,
			"floating_nodes": emptyAny,
			"rect": map[string]any{
				"x": ox, "y": oy, "width": ow, "height": oh,
			},
			"visible": true,
			"active":  true,
			"urgent":  false,
			"layout":  "output",
		})
	}

	return map[string]any{
		"id":             1,
		"type":           "root",
		"name":           "root",
		"nodes":          outputNodes,
		"floating_nodes": emptyAny,
		"focused":        false,
		"visible":        true,
		"urgent":         false,
		"rect": map[string]any{
			"x": 0, "y": 0, "width": maxX, "height": maxY,
		},
	}
}

var workspaceCmdRe = regexp.MustCompile(`workspace\s+(?:--no-auto-back-and-forth\s+)?(?:number\s+)?["']?([^"'\s]+)["']?`)

// NormalizeI3Command unwraps a JSON-encoded command string when present.
func NormalizeI3Command(payload []byte) string {
	raw := string(payload)
	stripped := strings.TrimSpace(raw)
	if strings.HasPrefix(stripped, `"`) {
		var value string
		if err := json.Unmarshal([]byte(stripped), &value); err == nil {
			raw = value
		}
	}
	return raw
}

// ParseI3Command extracts a workspace command from an i3 RUN_COMMAND
// payload, distinguishing "workspace ..." (view) from "move container to
// workspace ..." (send).
func ParseI3Command(payload []byte) (action, target string, ok bool) {
	raw := NormalizeI3Command(payload)
	m := workspaceCmdRe.FindStringSubmatch(raw)
	if len(m) < 2 {
		return "", "", false
	}
	target = strings.TrimSpace(m[1])
	if target == "" || strings.HasPrefix(target, "-") {
		return "", "", false
	}
	if strings.Contains(raw, "move container to workspace") {
		return "send", target, true
	}
	return "view", target, true
}

type i3Conn struct {
	conn   net.Conn
	sendMu sync.Mutex
}

func (c *i3Conn) send(mtype uint32, payload []byte) error {
	msg := EncodeI3Message(mtype, payload)
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	_, err := c.conn.Write(msg)
	return err
}

func (c *i3Conn) close() {
	_ = c.conn.Close()
}

// I3Server is the minimal i3-ipc server consumed by waybar's
// sway/workspaces module.
type I3Server struct {
	path     string
	listener net.Listener
	stateFn  func() *State
	runCmdFn func(action, target string) bool

	mu          sync.Mutex
	conns       map[*i3Conn]struct{}
	subscribers map[*i3Conn]struct{}
	closed      bool
}

// NewI3Server creates a server; stateFn supplies the current state and
// runCmdFn executes view/send workspace actions.
func NewI3Server(path string, stateFn func() *State, runCmdFn func(action, target string) bool) *I3Server {
	return &I3Server{
		path:        path,
		stateFn:     stateFn,
		runCmdFn:    runCmdFn,
		conns:       make(map[*i3Conn]struct{}),
		subscribers: make(map[*i3Conn]struct{}),
	}
}

func listenUnixFresh(path string) (net.Listener, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(path); err == nil {
		if c, dialErr := net.Dial("unix", path); dialErr == nil {
			c.Close()
			return nil, fmt.Errorf("socket %s is already in use", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		os.Remove(path)
		return nil, err
	}
	return l, nil
}

// Start binds the i3-ipc socket and starts accepting clients.
func (s *I3Server) Start() error {
	l, err := listenUnixFresh(s.path)
	if err != nil {
		return fmt.Errorf("i3-ipc socket %s: %w", s.path, err)
	}
	s.mu.Lock()
	s.listener = l
	s.mu.Unlock()
	go s.acceptLoop(l)
	return nil
}

// Path returns the bound socket path.
func (s *I3Server) Path() string { return s.path }

// Close closes the listener, active connections, and removes the socket.
func (s *I3Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	l := s.listener
	conns := make([]*i3Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.conns = make(map[*i3Conn]struct{})
	s.subscribers = make(map[*i3Conn]struct{})
	s.mu.Unlock()
	var err error
	if l != nil {
		err = l.Close()
	}
	for _, c := range conns {
		c.close()
	}
	_ = os.Remove(s.path)
	return err
}

func (s *I3Server) acceptLoop(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		c := &i3Conn{conn: conn}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			c.close()
			return
		}
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		go s.serveConn(c)
	}
}

func (s *I3Server) serveConn(c *i3Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		delete(s.subscribers, c)
		s.mu.Unlock()
		c.close()
	}()
	for {
		mtype, payload, err := ReadI3Message(c.conn)
		if err != nil {
			return
		}
		switch mtype {
		case I3TypeSubscribe:
			if err := c.send(I3TypeSubscribe, []byte(`{"success": true}`)); err == nil {
				s.mu.Lock()
				if !s.closed {
					s.subscribers[c] = struct{}{}
				}
				s.mu.Unlock()
			}
		case I3TypeGetTree:
			var st *State
			if s.stateFn != nil {
				st = s.stateFn()
			}
			_ = c.send(I3TypeGetTree, []byte(MarshalTreeJSON(st)))
		case I3TypeRunCommand:
			action, target, ok := ParseI3Command(payload)
			success := false
			if ok && s.runCmdFn != nil {
				success = s.runCmdFn(action, target)
			}
			_ = c.send(I3TypeRunCommand, []byte(fmt.Sprintf(`[{"success": %t}]`, success)))
		case I3TypeGetInputs:
			_ = c.send(I3TypeGetInputs, []byte("[]"))
		case I3TypeGetVersion:
			_ = c.send(I3TypeGetVersion, []byte(`{"major":1,"minor":0,"patch":0,"human_readable":"1.0","loaded_config_file_name":""}`))
		default:
			_ = c.send(mtype, []byte("{}"))
		}
	}
}

// BroadcastStateChange pushes the i3 event waybar listens to.
func (s *I3Server) BroadcastStateChange() {
	s.mu.Lock()
	subs := make([]*i3Conn, 0, len(s.subscribers))
	for c := range s.subscribers {
		subs = append(subs, c)
	}
	s.mu.Unlock()
	payload := []byte(`{"change":"focus","current":{},"old":{}}`)
	var dead []*i3Conn
	for _, c := range subs {
		if err := c.send(I3EventType, payload); err != nil {
			dead = append(dead, c)
		}
	}
	if len(dead) > 0 {
		s.mu.Lock()
		for _, c := range dead {
			delete(s.subscribers, c)
		}
		s.mu.Unlock()
		for _, c := range dead {
			c.close()
		}
	}
}

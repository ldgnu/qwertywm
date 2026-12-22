package core

// Config-derived state vs. runtime state
//
// qwertywm is configured by sourcing a shell file whose qwertywmctl commands
// set bindings, pointer bindings, window rules, input settings and
// visual/behavior options. On a hot-reload the config is re-sourced from
// scratch: everything that came from the config file is first reset to its
// default value, then the file is sourced again so deleted lines actually
// disappear (an incremental apply would leave removed bindings/rules/settings
// alive).
//
// What a reload does NOT touch:
//   - windows, outputs and their arrangement;
//   - workspaces (their existence, order, focus and current layout);
//   - DefaultLayout: it is preserved across the reset so that re-sourcing
//     `set default-layout X` does not retarget existing workspaces that
//     still use the previous default. Only an explicit change to the value
//     in the config retargets them, exactly as on the first load.
//
// What a reload DOES reset (ConfigState below):
//   - key bindings and pointer bindings;
//   - window rules;
//   - keyboard layouts and libinput input settings;
//   - layout parameters (gaps, main-*, smart-gaps) for new and existing
//     workspaces (layouts/names are preserved);
//   - workspace mode, borders, focus-follows-cursor and the
//     xcursor theme/size.

// ConfigState is a snapshot of everything in the model that is derived from
// the config file. It is used to reset before re-sourcing the config and to
// roll back if the reload cannot start.
type ConfigState struct {
	Borders            BorderConfig
	FocusFollowsCursor bool
	XcursorTheme       string
	XcursorSize        uint32
	Mode               WorkspaceMode
	DefaultParams      LayoutParams
	WorkspaceParams    map[string]LayoutParams

	Bindings        map[bindingKey]Binding
	PointerBindings map[pointerBindingKey]PointerBinding
	Rules           []Rule
	KeyboardLayouts []KeyboardLayout
	InputSettings   []InputSetting
}

// SnapshotConfigState returns a deep copy of the config-derived state so it
// can be restored with RestoreConfigState.
func (m *Model) SnapshotConfigState() ConfigState {
	s := ConfigState{
		Borders:            m.Borders,
		FocusFollowsCursor: m.FocusFollowsCursor,
		XcursorTheme:       m.XcursorTheme,
		XcursorSize:        m.XcursorSize,
		Mode:               m.Mode,
		DefaultParams:      m.DefaultParams,
		WorkspaceParams:    make(map[string]LayoutParams, len(m.Workspaces)),
		Bindings:           make(map[bindingKey]Binding, len(m.Bindings)),
		PointerBindings:    make(map[pointerBindingKey]PointerBinding, len(m.PointerBindings)),
		Rules:              append([]Rule(nil), m.Rules...),
		KeyboardLayouts:    append([]KeyboardLayout(nil), m.KeyboardLayouts...),
		InputSettings:      append([]InputSetting(nil), m.InputSettings...),
	}
	for name, ws := range m.Workspaces {
		s.WorkspaceParams[name] = ws.Params
	}
	for k, v := range m.Bindings {
		s.Bindings[k] = v
	}
	for k, v := range m.PointerBindings {
		s.PointerBindings[k] = v
	}
	return s
}

// RestoreConfigState puts back a state captured by SnapshotConfigState.
// Windows and workspace layouts are never part of the snapshot and stay as
// they are.
func (m *Model) RestoreConfigState(s ConfigState) {
	m.Borders = s.Borders
	m.FocusFollowsCursor = s.FocusFollowsCursor
	m.XcursorTheme = s.XcursorTheme
	m.XcursorSize = s.XcursorSize
	m.Mode = s.Mode
	m.DefaultParams = s.DefaultParams
	for name, params := range s.WorkspaceParams {
		if ws, ok := m.Workspaces[name]; ok {
			ws.Params = params
		}
	}
	m.Bindings = make(map[bindingKey]Binding, len(s.Bindings))
	for k, v := range s.Bindings {
		m.Bindings[k] = v
	}
	m.PointerBindings = make(map[pointerBindingKey]PointerBinding, len(s.PointerBindings))
	for k, v := range s.PointerBindings {
		m.PointerBindings[k] = v
	}
	m.invalidateBindingsCache()
	m.Rules = append([]Rule(nil), s.Rules...)
	m.KeyboardLayouts = append([]KeyboardLayout(nil), s.KeyboardLayouts...)
	m.InputSettings = append([]InputSetting(nil), s.InputSettings...)
	m.markChanged()
}

// ResetConfigState resets every config-derived field to the values of a fresh
// model, leaving windows, outputs, workspaces (and their layouts) and
// DefaultLayout untouched. The config file is then sourced to re-apply the
// user's settings on top of this clean slate.
func (m *Model) ResetConfigState() {
	m.Borders = DefaultBorders()
	m.FocusFollowsCursor = false
	m.XcursorTheme = ""
	m.XcursorSize = 0
	m.Mode = ModeIndependent
	m.DefaultParams = DefaultLayoutParams()
	for _, ws := range m.Workspaces {
		ws.Params = DefaultLayoutParams()
	}
	m.Bindings = make(map[bindingKey]Binding)
	m.PointerBindings = make(map[pointerBindingKey]PointerBinding)
	m.invalidateBindingsCache()
	m.Rules = nil
	m.KeyboardLayouts = nil
	m.InputSettings = nil
	m.markChanged()
}

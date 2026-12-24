package core

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// RuleAction is what a window rule does to a matching window.
type RuleAction string

const (
	RuleFloat                RuleAction = "float"
	RuleNoFloat              RuleAction = "no-float"
	RuleSSD                  RuleAction = "ssd"
	RuleCSD                  RuleAction = "csd"
	RuleWorkspace            RuleAction = "workspace"
	RuleOutput               RuleAction = "output"
	RuleOutputFocused        RuleAction = "output-focused"
	RuleLayout               RuleAction = "layout"
	RuleFullscreen           RuleAction = "fullscreen"
	RuleNoFullscreen         RuleAction = "no-fullscreen"
	RuleCenter               RuleAction = "center"
	RuleSize                 RuleAction = "size"
	RulePos                  RuleAction = "pos"
	RuleScratchpad           RuleAction = "scratchpad"
	RuleSticky               RuleAction = "sticky"
	RuleNoSticky             RuleAction = "no-sticky"
	RuleBorderWidth          RuleAction = "border-width"
	RuleBorderColorFocused   RuleAction = "border-color-focused"
	RuleBorderColorUnfocused RuleAction = "border-color-unfocused"
	RuleBorderColorUrgent    RuleAction = "border-color-urgent"
)

// Rule matches windows by app-id and/or title and applies an action.
//
// Patterns are globs (path.Match syntax) by default; a "re:" prefix (or the
// "-regex" flag) selects RE2 regular expressions instead. A leading "!" (or
// the "-not-app-id"/"-not-title" options) negates the pattern. "-i" makes
// matching case-insensitive. An empty pattern matches anything.
//
// Rules are evaluated in order; when several rules set the same property the
// last matching rule wins (for example `float` then `no-float` leaves the
// window tiled).
type Rule struct {
	AppID      string
	Title      string
	AppIDRegex bool
	TitleRegex bool
	AppIDNot   bool
	TitleNot   bool
	// CaseInsensitive applies to both glob and regex patterns.
	CaseInsensitive bool
	// Regex makes patterns regex unless they carry an explicit "re:"/"glob:"
	// prefix.
	Regex  bool
	Action RuleAction
	// Arg is the action argument (workspace/output/layout/scratchpad/size/pos/
	// border value), normalized.
	Arg string
	// HasParams/Params hold the optional layout parameters for the layout
	// action.
	HasParams bool
	Params    LayoutParams
}

// filtersString renders only the matching part of a rule.
func (r Rule) filtersString() string {
	var b strings.Builder
	writePat := func(opt string, pat string, isRegex, not bool) {
		if pat == "" {
			return
		}
		name := opt
		if not {
			name = "-not-" + strings.TrimPrefix(opt, "-")
		}
		if isRegex {
			pat = "re:" + pat
		}
		fmt.Fprintf(&b, "%s %q ", name, pat)
	}
	writePat("-app-id", r.AppID, r.AppIDRegex, r.AppIDNot)
	writePat("-title", r.Title, r.TitleRegex, r.TitleNot)
	if r.CaseInsensitive {
		b.WriteString("-i ")
	}
	if r.Regex {
		b.WriteString("-regex ")
	}
	return strings.TrimSpace(b.String())
}

// actionString renders the action and its argument.
func (r Rule) actionString() string {
	s := string(r.Action)
	if r.Arg != "" {
		s += " " + r.Arg
	}
	if r.HasParams {
		p := r.Params
		s += fmt.Sprintf(" main-ratio=%g main-count=%d main-location=%s inner-gap=%d outer-gap=%d smart-gaps=%s",
			p.MainRatio, p.MainCount, p.MainLocation, p.InnerGap, p.OuterGap, onOff(p.SmartGaps))
	}
	return s
}

func (r Rule) String() string {
	filters := r.filtersString()
	action := r.actionString()
	if filters == "" {
		return action
	}
	return filters + " " + action
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// matchesPattern evaluates one pattern. An empty pattern matches anything
// (unless negated). Invalid patterns (validated at add time) fail closed.
func matchesPattern(pattern string, isRegex, not, caseInsensitive bool, s string) bool {
	if pattern == "" {
		return !not
	}
	var ok bool
	if isRegex {
		p := pattern
		if caseInsensitive && !strings.HasPrefix(p, "(?i)") {
			p = "(?i)" + p
		}
		re, err := regexp.Compile(p)
		ok = err == nil && re.MatchString(s)
	} else if caseInsensitive {
		ok = globMatch(strings.ToLower(pattern), strings.ToLower(s))
	} else {
		ok = globMatch(pattern, s)
	}
	if not {
		return !ok
	}
	return ok
}

// Matches reports whether the rule matches a window's app-id and title.
func (r Rule) Matches(appID, title string) bool {
	if !matchesPattern(r.AppID, r.AppIDRegex, r.AppIDNot, r.CaseInsensitive, appID) {
		return false
	}
	return matchesPattern(r.Title, r.TitleRegex, r.TitleNot, r.CaseInsensitive, title)
}

// globMatch matches s against a path.Match pattern. An empty pattern
// matches anything; an invalid pattern matches nothing (validated at rule
// add time, so this is defensive).
func globMatch(pattern, s string) bool {
	if pattern == "" {
		return true
	}
	ok, err := path.Match(pattern, s)
	return err == nil && ok
}

// validateGlob returns an error if the pattern is not a valid path.Match
// pattern.
func validateGlob(pattern string) error {
	_, err := path.Match(pattern, "")
	return err
}

// validateRulePattern checks a normalized pattern for its matching mode.
func validateRulePattern(pattern string, isRegex, ci bool) error {
	if pattern == "" {
		return cmdErrf("rule pattern must not be empty")
	}
	if isRegex {
		p := pattern
		if ci && !strings.HasPrefix(p, "(?i)") {
			p = "(?i)" + p
		}
		if _, err := regexp.Compile(p); err != nil {
			return cmdErrf("invalid regex %q: %v", pattern, err)
		}
		return nil
	}
	if err := validateGlob(pattern); err != nil {
		return cmdErrf("invalid glob %q: %v", pattern, err)
	}
	return nil
}

// ruleEffects is the resolved set of rule-controlled properties for one
// window identity. It is comparable so re-evaluating an unchanged identity
// is a no-op (no ping-pong on repeated title/app-id events).
type ruleEffects struct {
	hasFloat     bool
	float        bool
	hasDecor     bool
	decoration   string
	hasSticky    bool
	sticky       bool
	hasScratch   bool
	scratchpad   string
	hasWorkspace bool
	workspace    string
	hasOutput    bool
	output       string
	hasLayout    bool
	layout       LayoutName
	hasParams    bool
	params       LayoutParams
	hasFullscr   bool
	fullscreen   bool
	hasCenter    bool
	center       bool
	hasSize      bool
	sizeW        int32
	sizeH        int32
	hasPos       bool
	posX         int32
	posY         int32
	hasBorderW   bool
	borderW      int32
	hasColorFoc  bool
	colorFoc     uint32
	hasColorUnf  bool
	colorUnf     uint32
	hasColorUrg  bool
	colorUrg     uint32
}

func (e ruleEffects) empty() bool {
	return e == ruleEffects{}
}

// ruleEffectsFor computes the effective rule properties for the given window
// identity. Rules are applied in order, last match wins per property.
func (m *Model) ruleEffectsFor(appID, title string) ruleEffects {
	var eff ruleEffects
	for _, r := range m.Rules {
		if !r.Matches(appID, title) {
			continue
		}
		switch r.Action {
		case RuleFloat:
			eff.hasFloat, eff.float = true, true
		case RuleNoFloat:
			eff.hasFloat, eff.float = true, false
		case RuleSSD:
			eff.hasDecor, eff.decoration = true, "ssd"
		case RuleCSD:
			eff.hasDecor, eff.decoration = true, "csd"
		case RuleWorkspace:
			eff.hasWorkspace, eff.workspace = true, r.Arg
		case RuleOutput:
			eff.hasOutput, eff.output = true, r.Arg
		case RuleOutputFocused:
			eff.hasOutput, eff.output = true, "focused"
		case RuleLayout:
			eff.hasLayout, eff.layout = true, LayoutName(r.Arg)
			if r.HasParams {
				eff.hasParams, eff.params = true, r.Params
			}
		case RuleFullscreen:
			eff.hasFullscr, eff.fullscreen = true, true
		case RuleNoFullscreen:
			eff.hasFullscr, eff.fullscreen = true, false
		case RuleCenter:
			eff.hasCenter, eff.center = true, true
		case RuleSize:
			if w, h, ok := parseSizeArg(r.Arg); ok {
				eff.hasSize, eff.sizeW, eff.sizeH = true, w, h
			}
		case RulePos:
			if x, y, ok := parsePosArg(r.Arg); ok {
				eff.hasPos, eff.posX, eff.posY = true, x, y
			}
		case RuleScratchpad:
			eff.hasScratch, eff.scratchpad = true, r.Arg
		case RuleSticky:
			eff.hasSticky, eff.sticky = true, true
		case RuleNoSticky:
			eff.hasSticky, eff.sticky = true, false
		case RuleBorderWidth:
			if n, err := strconv.ParseInt(r.Arg, 10, 32); err == nil {
				eff.hasBorderW, eff.borderW = true, int32(n)
			}
		case RuleBorderColorFocused:
			if c, err := parseColor(r.Arg); err == nil {
				eff.hasColorFoc, eff.colorFoc = true, c
			}
		case RuleBorderColorUnfocused:
			if c, err := parseColor(r.Arg); err == nil {
				eff.hasColorUnf, eff.colorUnf = true, c
			}
		case RuleBorderColorUrgent:
			if c, err := parseColor(r.Arg); err == nil {
				eff.hasColorUrg, eff.colorUrg = true, c
			}
		}
	}
	return eff
}

// ruleState records what the rules last applied to a window. It lets
// re-evaluation on app-id/title changes be idempotent and lets manual user
// changes win: a rule only rewrites a property while the window still holds
// the value the rule last set (or the rule's desired value changed).
type ruleState struct {
	applied ruleEffects
}

// applyRules evaluates the window rules against a window's current identity
// and applies the result. It runs on window creation (as app-id/title/parent/
// size hints arrive), whenever app-id or title changes, and when the rule
// list changes. Re-evaluating an unchanged identity does nothing.
func (m *Model) applyRules(w *Window) {
	if w == nil {
		return
	}
	eff := m.ruleEffectsFor(w.AppID, w.Title)
	st := w.ruleState
	if st == nil {
		if eff.empty() {
			return
		}
		st = &ruleState{}
		w.ruleState = st
	}
	if st.applied == eff && (w.ActualW != 0 || w.ActualH != 0) {
		// Already-displayed window whose identity maps to the same
		// effects: skip low-level title noise without ping-pong.
		return
	}
	prev := st.applied
	m.applyRuleEffects(w, prev, eff)
	st.applied = eff
	if eff.empty() && prev.empty() {
		w.ruleState = nil
	}
}

// applyRuleEffects applies the delta between prev and the new effects eff.
func (m *Model) applyRuleEffects(w *Window, prev, eff ruleEffects) {
	changed := false
	// Before a window is first displayed the rules always get the final
	// say: dialog auto-floats and fixed-size hints can set properties after
	// the first rule pass, and an explicit no-float rule must still win.
	preDisplay := w.ActualW == 0 && w.ActualH == 0

	// Floating.
	if eff.hasFloat {
		owned := preDisplay || !prev.hasFloat || w.Floating == prev.float
		if owned || prev.float != eff.float {
			if w.Floating != eff.float {
				m.setFloating(w, eff.float)
			}
		}
	} else if prev.hasFloat {
		if w.Floating == prev.float && w.Floating {
			m.setFloating(w, false)
		}
	}

	// Decoration (ssd/csd).
	if eff.hasDecor {
		owned := preDisplay || !prev.hasDecor || w.DecorationOverride == prev.decoration
		if owned || prev.decoration != eff.decoration {
			if w.DecorationOverride != eff.decoration {
				w.DecorationOverride = eff.decoration
				changed = true
			}
		}
	} else if prev.hasDecor && w.DecorationOverride == prev.decoration {
		w.DecorationOverride = ""
		changed = true
	}

	// Sticky.
	if eff.hasSticky {
		owned := preDisplay || !prev.hasSticky || w.Sticky == prev.sticky
		if owned || prev.sticky != eff.sticky {
			if w.Sticky != eff.sticky {
				w.Sticky = eff.sticky
				changed = true
			}
		}
	} else if prev.hasSticky && w.Sticky == prev.sticky && w.Sticky {
		w.Sticky = false
		changed = true
	}

	// Scratchpad: a matching window is parked on its hidden scratchpad
	// workspace; `scratchpad <name>` toggles it onto the focused workspace.
	if eff.hasScratch {
		owned := preDisplay || !prev.hasScratch || w.Scratchpad == prev.scratchpad
		if owned || prev.scratchpad != eff.scratchpad {
			if w.Scratchpad != eff.scratchpad {
				w.Scratchpad = eff.scratchpad
				park := scratchpadWorkspace(eff.scratchpad)
				if w.Workspace != park {
					m.MoveWindowToWorkspace(w, park)
				}
				changed = true
			}
		}
	} else if prev.hasScratch && w.Scratchpad == prev.scratchpad {
		w.Scratchpad = ""
		if w.Workspace == scratchpadWorkspace(prev.scratchpad) {
			m.MoveWindowToWorkspace(w, m.currentWorkspaceName())
		}
		changed = true
	}

	// Border overrides.
	if eff.hasBorderW {
		owned := preDisplay || !prev.hasBorderW || (w.HasBorderWidthOverride && w.BorderWidthOverride == prev.borderW)
		if owned || prev.borderW != eff.borderW {
			if !w.HasBorderWidthOverride || w.BorderWidthOverride != eff.borderW {
				w.HasBorderWidthOverride = true
				w.BorderWidthOverride = eff.borderW
				changed = true
			}
		}
	} else if prev.hasBorderW && w.HasBorderWidthOverride && w.BorderWidthOverride == prev.borderW {
		w.HasBorderWidthOverride = false
		w.BorderWidthOverride = 0
		changed = true
	}
	borderColor := func(effHas, prevHas bool, effV, prevV uint32, has *bool, val *uint32) {
		if effHas {
			owned := preDisplay || !prevHas || (*has && *val == prevV)
			if owned || prevV != effV {
				if !*has || *val != effV {
					*has, *val = true, effV
					changed = true
				}
			}
		} else if prevHas && *has && *val == prevV {
			*has, *val = false, 0
			changed = true
		}
	}
	borderColor(eff.hasColorFoc, prev.hasColorFoc, eff.colorFoc, prev.colorFoc,
		&w.HasBorderColorFocusedOverride, &w.BorderColorFocusedOverride)
	borderColor(eff.hasColorUnf, prev.hasColorUnf, eff.colorUnf, prev.colorUnf,
		&w.HasBorderColorUnfocusedOverride, &w.BorderColorUnfocusedOverride)
	borderColor(eff.hasColorUrg, prev.hasColorUrg, eff.colorUrg, prev.colorUrg,
		&w.HasBorderColorUrgentOverride, &w.BorderColorUrgentOverride)

	// Fullscreen.
	if eff.hasFullscr {
		owned := !prev.hasFullscr || (w.FullscreenOn != 0) == prev.fullscreen
		if owned || prev.fullscreen != eff.fullscreen {
			if eff.fullscreen {
				if w.FullscreenOn == 0 {
					out := m.workspaceVisibleOn(w.Workspace)
					if out == 0 {
						out = m.FocusedOutput
					}
					if out != 0 {
						w.FullscreenOn = out
						changed = true
					}
				}
			} else if w.FullscreenOn != 0 {
				w.FullscreenOn = 0
				changed = true
			}
		}
	} else if prev.hasFullscr && prev.fullscreen && w.FullscreenOn != 0 {
		w.FullscreenOn = 0
		changed = true
	}

	// Workspace assignment: applied when a matching rule first sets or changes
	// the target. A later manual move is respected; the rule does not yank the
	// window back while its target is unchanged.
	if eff.hasWorkspace && (!prev.hasWorkspace || prev.workspace != eff.workspace) {
		if w.Workspace != eff.workspace {
			m.MoveWindowToWorkspace(w, eff.workspace)
		}
	}

	// Output assignment: resolve the output name (or "focused") to the
	// workspace it currently shows.
	if eff.hasOutput && (!prev.hasOutput || prev.output != eff.output) {
		var outID OutputID
		if eff.output == "focused" || eff.output == "output-focused" {
			outID = m.FocusedOutput
		} else {
			outID = m.resolveOutput(eff.output)
		}
		if outID != 0 {
			if out, ok := m.Outputs[outID]; ok && w.Workspace != out.Workspace {
				m.MoveWindowToWorkspace(w, out.Workspace)
			}
		}
	}

	// Layout: only on a workspace that is still empty apart from this window
	// (its initial layout), and only when the rule's desired layout changes.
	if eff.hasLayout && (!prev.hasLayout || prev.layout != eff.layout || prev.hasParams != eff.hasParams || prev.params != eff.params) {
		if ws := m.Workspaces[w.Workspace]; ws != nil && ws.WindowCount() <= 1 {
			if ValidLayout(eff.layout) {
				if ws.Layout != eff.layout {
					ws.Layout = eff.layout
					changed = true
				}
				if eff.hasParams && ws.Params != eff.params {
					ws.Params = eff.params
					changed = true
				}
			}
		}
	}

	// Floating geometry: center / size WxH / pos X,Y. Applied to floating
	// windows when the geometry effect is new or changed.
	geomChanged := prev.hasSize != eff.hasSize || prev.sizeW != eff.sizeW || prev.sizeH != eff.sizeH ||
		prev.hasPos != eff.hasPos || prev.posX != eff.posX || prev.posY != eff.posY ||
		prev.hasCenter != eff.hasCenter || prev.center != eff.center
	if geomChanged && (eff.hasCenter || eff.hasSize || eff.hasPos) && w.Floating {
		m.applyRuleGeometry(w, eff)
		changed = true
	}

	if changed {
		m.markChanged()
	}
}

// applyRuleGeometry applies center/size/pos to a floating window.
func (m *Model) applyRuleGeometry(w *Window, eff ruleEffects) {
	area := m.outputAreaForWorkspace(w.Workspace)
	rect := w.FloatRect
	if rect.Empty() {
		if w.ActualW > 0 && w.ActualH > 0 {
			rect = Rect{W: w.ActualW, H: w.ActualH}
		} else {
			rect = Rect{W: area.W / 2, H: area.H / 2}
		}
	}
	if eff.hasSize {
		rect.W, rect.H = eff.sizeW, eff.sizeH
	}
	if eff.hasPos {
		rect.X, rect.Y = eff.posX, eff.posY
	} else if eff.hasCenter || eff.hasSize {
		rect.X = area.X + (area.W-rect.W)/2
		rect.Y = area.Y + (area.H-rect.H)/2
	}
	w.FloatRect = clampRectToArea(rect, area)
	w.pendingFloatCenter = false
}

// reapplyRules re-evaluates rules for every live window in deterministic ID
// order. Called after the rule list changes (rule add/del, config reload).
func (m *Model) reapplyRules() {
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if w := m.Windows[id]; w != nil {
			m.applyRules(w)
		}
	}
}

// resetWindowRules reverts every rule-owned property and forgets the rule
// state of every window. Used when config reload resets the rule list; the
// config is then re-sourced and rules re-applied from a clean slate.
func (m *Model) resetWindowRules() {
	ids := make([]WindowID, 0, len(m.Windows))
	for id := range m.Windows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		w := m.Windows[id]
		if w == nil || w.ruleState == nil {
			continue
		}
		prev := w.ruleState.applied
		m.applyRuleEffects(w, prev, ruleEffects{})
		if w.Workspace == scratchpadWorkspace(w.Scratchpad) && w.Scratchpad == "" {
			// nothing
		}
		w.ruleState = nil
	}
}

// cmdRule implements: rule add|del|list|test ...
func cmdRule(m *Model, args []string) (string, error) {
	if len(args) == 0 {
		return "", cmdErrf("usage: rule add|del|list|test ...")
	}
	switch args[0] {
	case "list":
		var b strings.Builder
		for i, r := range m.Rules {
			fmt.Fprintf(&b, "%d: %s\n", i, r.String())
		}
		return strings.TrimRight(b.String(), "\n"), nil
	case "test":
		if len(args) != 3 {
			return "", cmdErrf("usage: rule test <app_id> <title>")
		}
		appID, title := args[1], args[2]
		var b strings.Builder
		fmt.Fprintf(&b, "input app_id=%q title=%q\n", appID, title)
		for i, r := range m.Rules {
			verdict := "no match"
			if r.Matches(appID, title) {
				verdict = "match"
			}
			fmt.Fprintf(&b, "rule %d: %s -> %s\n", i, r.String(), verdict)
		}
		eff := m.ruleEffectsFor(appID, title)
		fmt.Fprintf(&b, "result: %s", eff.summary())
		return b.String(), nil
	case "add", "del":
		return cmdRuleAddDel(m, args)
	}
	return "", cmdErrf("usage: rule add|del|list|test ...")
}

// summary renders the non-default effects of a ruleEffects value.
func (e ruleEffects) summary() string {
	var parts []string
	if e.hasFloat {
		parts = append(parts, fmt.Sprintf("float=%s", onOff(e.float)))
	}
	if e.hasDecor {
		parts = append(parts, "decoration="+e.decoration)
	}
	if e.hasSticky {
		parts = append(parts, fmt.Sprintf("sticky=%s", onOff(e.sticky)))
	}
	if e.hasScratch {
		parts = append(parts, "scratchpad="+e.scratchpad)
	}
	if e.hasWorkspace {
		parts = append(parts, "workspace="+e.workspace)
	}
	if e.hasOutput {
		parts = append(parts, "output="+e.output)
	}
	if e.hasLayout {
		s := "layout=" + string(e.layout)
		if e.hasParams {
			p := e.params
			s += fmt.Sprintf(" main-ratio=%g main-count=%d main-location=%s inner-gap=%d outer-gap=%d smart-gaps=%s",
				p.MainRatio, p.MainCount, p.MainLocation, p.InnerGap, p.OuterGap, onOff(p.SmartGaps))
		}
		parts = append(parts, s)
	}
	if e.hasFullscr {
		parts = append(parts, fmt.Sprintf("fullscreen=%s", onOff(e.fullscreen)))
	}
	if e.hasCenter {
		parts = append(parts, "center=true")
	}
	if e.hasSize {
		parts = append(parts, fmt.Sprintf("size=%dx%d", e.sizeW, e.sizeH))
	}
	if e.hasPos {
		parts = append(parts, fmt.Sprintf("pos=%d,%d", e.posX, e.posY))
	}
	if e.hasBorderW {
		parts = append(parts, fmt.Sprintf("border-width=%d", e.borderW))
	}
	if e.hasColorFoc {
		parts = append(parts, fmt.Sprintf("border-color-focused=0x%08x", e.colorFoc))
	}
	if e.hasColorUnf {
		parts = append(parts, fmt.Sprintf("border-color-unfocused=0x%08x", e.colorUnf))
	}
	if e.hasColorUrg {
		parts = append(parts, fmt.Sprintf("border-color-urgent=0x%08x", e.colorUrg))
	}
	if len(parts) == 0 {
		return "(none)"
	}
	return strings.Join(parts, " ")
}

func cmdRuleAddDel(m *Model, args []string) (string, error) {
	r, err := parseRule(args[1:])
	if err != nil {
		return "", err
	}
	if args[0] == "add" {
		for _, existing := range m.Rules {
			if existing == r {
				return "", nil
			}
		}
		m.Rules = append(m.Rules, r)
		m.reapplyRules()
		m.markChanged()
		return "", nil
	}
	for i, existing := range m.Rules {
		if existing == r {
			m.Rules = append(m.Rules[:i], m.Rules[i+1:]...)
			m.reapplyRules()
			m.markChanged()
			return "", nil
		}
	}
	return "", cmdErrf("no such rule: %s", r)
}

// parseRule parses the options + action of "rule add|del".
func parseRule(args []string) (Rule, error) {
	var r Rule
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		opt := args[i]
		switch opt {
		case "-i", "-ignore-case":
			r.CaseInsensitive = true
			i++
			continue
		case "-regex":
			r.Regex = true
			i++
			continue
		}
		if i+1 >= len(args) {
			return r, cmdErrf("%s requires a value", opt)
		}
		val := args[i+1]
		i += 2
		switch opt {
		case "-app-id", "-title", "-not-app-id", "-not-title":
			negOpt := opt == "-not-app-id" || opt == "-not-title"
			pat, isRegex, not := parsePatternValue(val, r.Regex, negOpt)
			switch opt {
			case "-app-id", "-not-app-id":
				r.AppID, r.AppIDRegex, r.AppIDNot = pat, isRegex, not
			default:
				r.Title, r.TitleRegex, r.TitleNot = pat, isRegex, not
			}
		default:
			return r, cmdErrf("unknown rule option %q (want -app-id|-title|-not-app-id|-not-title|-i|-regex)", opt)
		}
	}
	if r.AppID == "" && r.Title == "" {
		return r, cmdErrf("a rule needs at least one of -app-id or -title")
	}
	if err := validateRulePattern(r.AppID, r.AppIDRegex, r.CaseInsensitive); r.AppID != "" && err != nil {
		return r, err
	}
	if err := validateRulePattern(r.Title, r.TitleRegex, r.CaseInsensitive); r.Title != "" && err != nil {
		return r, err
	}
	if i >= len(args) {
		return r, cmdErrf("missing rule action (want float|no-float|ssd|csd|workspace <name>|output <name>|output-focused|layout <layout>|fullscreen|no-fullscreen|center|size <W>x<H>|pos <X>,<Y>|scratchpad <name>|sticky|no-sticky|border-width <px>|border-color-focused <color>|border-color-unfocused <color>|border-color-urgent <color>)")
	}
	r.Action = RuleAction(args[i])
	rest := args[i+1:]
	arg, err := parseRuleActionArgs(r.Action, rest, &r)
	if err != nil {
		return r, err
	}
	r.Arg = arg
	return r, nil
}

// parsePatternValue strips the negation ("!") and mode ("re:"/"glob:")
// prefixes from a pattern value.
func parsePatternValue(val string, forceRegex, negOpt bool) (pat string, isRegex, not bool) {
	not = negOpt
	if strings.HasPrefix(val, "!") {
		not = !not
		val = val[1:]
	}
	switch {
	case strings.HasPrefix(val, "re:"):
		isRegex = true
		val = val[3:]
	case strings.HasPrefix(val, "glob:"):
		isRegex = false
		val = val[5:]
	default:
		isRegex = forceRegex
	}
	return val, isRegex, not
}

// parseRuleActionArgs validates action arguments and normalizes the rule's
// parameter fields. It returns the normalized Arg value.
func parseRuleActionArgs(action RuleAction, rest []string, r *Rule) (string, error) {
	noArg := func() error {
		if len(rest) != 0 {
			return cmdErrf("action %q takes no argument", action)
		}
		return nil
	}
	oneArg := func(what string) (string, error) {
		if len(rest) != 1 || rest[0] == "" {
			return "", cmdErrf("usage: ... %s <%s>", action, what)
		}
		return rest[0], nil
	}
	switch action {
	case RuleFloat, RuleNoFloat, RuleSSD, RuleCSD, RuleFullscreen, RuleNoFullscreen,
		RuleCenter, RuleSticky, RuleNoSticky, RuleOutputFocused:
		if err := noArg(); err != nil {
			return "", err
		}
		return "", nil
	case RuleWorkspace:
		return oneArg("name")
	case RuleOutput:
		return oneArg("name")
	case RuleScratchpad:
		name, err := oneArg("name")
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(name, "\x00\n") {
			return "", cmdErrf("invalid scratchpad name %q", name)
		}
		return name, nil
	case RuleLayout:
		if len(rest) < 1 || rest[0] == "" {
			return "", cmdErrf("usage: ... layout <layout> [main-ratio=<f>] [main-count=<n>] [main-location=<loc>] [inner-gap=<px>] [outer-gap=<px>] [smart-gaps=on|off]")
		}
		if !ValidLayout(LayoutName(rest[0])) {
			return "", cmdErrf(invalidLayoutSpecError, rest[0])
		}
		if len(rest) > 1 {
			p, err := parseRuleLayoutParams(rest[1:])
			if err != nil {
				return "", err
			}
			r.HasParams = true
			r.Params = p
		}
		return rest[0], nil
	case RuleSize:
		val, err := oneArg("WxH")
		if err != nil {
			return "", err
		}
		w, h, ok := parseSizeArg(val)
		if !ok {
			return "", cmdErrf("invalid rule size %q (want <W>x<H> with 1..16384)", val)
		}
		return fmt.Sprintf("%dx%d", w, h), nil
	case RulePos:
		val, err := oneArg("X,Y")
		if err != nil {
			return "", err
		}
		x, y, ok := parsePosArg(val)
		if !ok {
			return "", cmdErrf("invalid rule position %q (want <X>,<Y> within -32768..32768)", val)
		}
		return fmt.Sprintf("%d,%d", x, y), nil
	case RuleBorderWidth:
		val, err := oneArg("px")
		if err != nil {
			return "", err
		}
		n, perr := strconv.ParseInt(val, 10, 32)
		if perr != nil || n < 0 {
			return "", cmdErrf("border width must be a non-negative integer")
		}
		return strconv.FormatInt(n, 10), nil
	case RuleBorderColorFocused, RuleBorderColorUnfocused, RuleBorderColorUrgent:
		val, err := oneArg("0xRRGGBBAA")
		if err != nil {
			return "", err
		}
		c, cerr := parseColor(val)
		if cerr != nil {
			return "", cerr
		}
		return fmt.Sprintf("0x%08x", c), nil
	}
	return "", cmdErrf("unknown rule action %q (want float|no-float|ssd|csd|workspace|output|output-focused|layout|fullscreen|no-fullscreen|center|size|pos|scratchpad|sticky|no-sticky|border-width|border-color-focused|border-color-unfocused|border-color-urgent)", action)
}

// parseRuleLayoutParams parses key=value layout parameters for the layout
// action. Unspecified fields keep their defaults.
func parseRuleLayoutParams(tokens []string) (LayoutParams, error) {
	p := DefaultLayoutParams()
	for _, tok := range tokens {
		eq := strings.IndexByte(tok, '=')
		if eq <= 0 || eq == len(tok)-1 {
			return p, cmdErrf("invalid layout parameter %q (want key=value)", tok)
		}
		key, val := tok[:eq], tok[eq+1:]
		switch key {
		case "main-ratio":
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || v != v { // NaN check
				return p, cmdErrf("invalid main-ratio %q", val)
			}
			p.MainRatio = v
		case "main-count":
			v, err := strconv.Atoi(val)
			if err != nil {
				return p, cmdErrf("invalid main-count %q", val)
			}
			p.MainCount = v
		case "main-location":
			v, err := ParseMainLocation(val)
			if err != nil {
				return p, cmdErrf("%v", err)
			}
			p.MainLocation = v
		case "inner-gap":
			v, err := strconv.ParseInt(val, 10, 32)
			if err != nil || v < 0 {
				return p, cmdErrf("invalid inner-gap %q", val)
			}
			p.InnerGap = int32(v)
		case "outer-gap":
			v, err := strconv.ParseInt(val, 10, 32)
			if err != nil || v < 0 {
				return p, cmdErrf("invalid outer-gap %q", val)
			}
			p.OuterGap = int32(v)
		case "smart-gaps":
			switch val {
			case "on":
				p.SmartGaps = true
			case "off":
				p.SmartGaps = false
			default:
				return p, cmdErrf("invalid smart-gaps %q (want on|off)", val)
			}
		default:
			return p, cmdErrf("unknown layout parameter %q", key)
		}
	}
	return p.Clamp(), nil
}

// parseSizeArg parses WxH.
func parseSizeArg(s string) (int32, int32, bool) {
	parts := strings.Split(strings.ToLower(s), "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, err1 := strconv.ParseInt(parts[0], 10, 32)
	h, err2 := strconv.ParseInt(parts[1], 10, 32)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return 0, 0, false
	}
	return int32(w), int32(h), true
}

// parsePosArg parses X,Y.
func parsePosArg(s string) (int32, int32, bool) {
	parts := strings.Split(s, ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	x, err1 := strconv.ParseInt(parts[0], 10, 32)
	y, err2 := strconv.ParseInt(parts[1], 10, 32)
	if err1 != nil || err2 != nil || x < -32768 || x > 32768 || y < -32768 || y > 32768 {
		return 0, 0, false
	}
	return int32(x), int32(y), true
}

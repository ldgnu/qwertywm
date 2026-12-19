#!/usr/bin/env python3
"""qwertywm-layout.py — indicador y ciclo de layout para waybar."""

import json
import os
import subprocess
import sys

SYMBOLS = {
    "splith": "[]=",
    "splitv": "[V]",
    "stacking": "><>",
    "tabbed": "[T]",
    "monocle": "[M]",
    "fibonacci": "[F]",
    "columns": "[C]",
    "floating": "[~]",
    "tile": "[]=",
}
ORDER = (
    "fibonacci",
    "splith",
    "splitv",
    "floating",
    "columns",
    "stacking",
    "tabbed",
    "monocle",
)
DEFAULT_FG = "#ffffff"


def load_colors():
    colors = {"fg": DEFAULT_FG}
    path = os.path.expanduser("~/.config/waybar/colors.json")
    try:
        with open(path, encoding="utf-8") as fh:
            data = json.load(fh)
        if isinstance(data, dict) and isinstance(data.get("fg"), str) and data["fg"]:
            colors["fg"] = data["fg"]
    except (OSError, ValueError):
        pass
    return colors


def get_state():
    try:
        proc = subprocess.run(
            ["qwertywmctl", "get", "state"],
            capture_output=True, text=True, timeout=2,
        )
    except (OSError, subprocess.SubprocessError):
        return None
    if proc.returncode != 0:
        return None
    try:
        data = json.loads(proc.stdout)
    except ValueError:
        return None
    return data if isinstance(data, dict) else None


def current_layout(state):
    if not isinstance(state, dict):
        return None
    outputs = state.get("outputs") or []
    focused = state.get("focused_output")
    out = None
    if isinstance(outputs, list):
        for o in outputs:
            if isinstance(o, dict) and o.get("name") == focused:
                out = o
                break
        if out is None:
            for o in outputs:
                if isinstance(o, dict) and o.get("focused"):
                    out = o
                    break
    if out is None:
        return None
    ws_name = out.get("workspace")
    if ws_name is None:
        return None
    ws_name = str(ws_name)
    for ws in state.get("workspaces") or []:
        if isinstance(ws, dict) and str(ws.get("name")) == ws_name:
            layout = ws.get("layout")
            if not layout:
                return None
            layout = str(layout)
            if layout == "tile":
                layout = "splith"
            return layout
    return None


def render(state, colors):
    layout = current_layout(state)
    if not layout:
        return json.dumps({
            "text": "",
            "tooltip": "",
            "class": "layout",
        }, ensure_ascii=False)
    symbol = SYMBOLS.get(layout, "[]=")
    text = f'<span foreground="{colors["fg"]}">{symbol}</span>'
    tooltip = f"<b>Layout</b> {layout}\nclick: ciclar layout"
    return json.dumps({
        "text": text,
        "tooltip": tooltip,
        "class": "layout",
    }, ensure_ascii=False)


def run_stream(colors):
    try:
        proc = subprocess.Popen(
            ["qwertywmctl", "subscribe"],
            stdout=subprocess.PIPE, text=True, bufsize=1,
        )
    except (OSError, subprocess.SubprocessError):
        return 1
    if proc.stdout is None:
        return 1
    try:
        for line in proc.stdout:
            try:
                ev = json.loads(line)
            except ValueError:
                continue
            if not isinstance(ev, dict):
                continue
            state = ev.get("state")
            if isinstance(state, dict):
                print(render(state, colors), flush=True)
    except (OSError, subprocess.SubprocessError):
        return 1
    finally:
        try:
            proc.wait(timeout=1)
        except Exception:
            pass
    return 1


def cycle_layout():
    state = get_state()
    if state is None:
        return 1
    layout = current_layout(state)
    if layout in ORDER:
        nxt = ORDER[(ORDER.index(layout) + 1) % len(ORDER)]
    else:
        nxt = "fibonacci"
    try:
        proc = subprocess.run(["qwertywmctl", "layout", nxt])
    except OSError:
        return 1
    return proc.returncode


def main():
    if "--cycle" in sys.argv[1:]:
        return cycle_layout()
    colors = load_colors()
    if any(a in ("--stream", "--watch") for a in sys.argv[1:]):
        return run_stream(colors)
    state = get_state()
    if state is None:
        print(json.dumps({"text": "", "tooltip": "", "class": "layout"}))
        return 0
    print(render(state, colors))
    return 0


if __name__ == "__main__":
    sys.exit(main())

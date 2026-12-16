#!/usr/bin/env python3
"""qwertywm-ws.py — workspaces de qwertywm para waybar (módulo custom).

Modo normal: lee `qwertywmctl get state`.
Modo --stream/--watch: escucha `qwertywmctl subscribe` y renderiza cada
evento con el state que trae.
La barra de cada output muestra su mitad de workspaces: 1..10 en el primario
y 11..20 en el secundario.
"""

import json
import os
import subprocess
import sys

ROMAN = [
    "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X",
    "XI", "XII", "XIII", "XIV", "XV", "XVI", "XVII", "XVIII", "XIX", "XX",
]

DEFAULTS = {
    "fg": "#ffffff",
    "muted": "#aaaaaa",
    "dim": "#888888",
    "sep": "#555555",
    "accent": "#ffffff",
    "accent2": "#ffffff",
    "alert": "#ffffff",
    "mid": "#aaaaaa",
}


def roman(n: int) -> str:
    if 1 <= n <= len(ROMAN):
        return ROMAN[n - 1]
    return str(n)


def load_colors() -> dict:
    colors = dict(DEFAULTS)
    path = os.path.expanduser("~/.config/waybar/colors.json")
    try:
        with open(path, encoding="utf-8") as fh:
            data = json.load(fh)
        if isinstance(data, dict):
            for key in colors:
                if isinstance(data.get(key), str) and data[key]:
                    colors[key] = data[key]
    except (OSError, ValueError):
        pass
    return colors


def get_state() -> dict | None:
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


def pick_outputs(outputs: list) -> tuple[str | None, str | None]:
    """Devuelve (primario, secundario) según nombre/posición."""
    if not outputs:
        return None, None

    primary = next((o for o in outputs if str(o.get("name", "")).startswith("HDMI")), None)
    if primary is None:
        primary = min(outputs, key=lambda o: o.get("x", 0))

    others = [o for o in outputs if o is not primary and o.get("name") != primary.get("name")]
    secondary = next((o for o in others if str(o.get("name", "")).startswith("DP")), None)
    if secondary is None and others:
        secondary = others[0]
    if secondary is None:
        secondary = primary

    return primary.get("name"), secondary.get("name")


def render(state: dict, colors: dict) -> str:
    outputs = state.get("outputs") or []
    workspaces = state.get("workspaces") or []

    primary, secondary = pick_outputs(outputs)
    out_name = os.environ.get("WAYBAR_OUTPUT_NAME") or state.get("focused_output") or primary

    if secondary and secondary != primary and out_name == secondary:
        start, end = 11, 20
    else:
        start, end = 1, 10

    # Mapa nombre -> workspace.
    ws_by_name = {}
    for ws in workspaces:
        if isinstance(ws, dict) and ws.get("name") is not None:
            ws_by_name[str(ws.get("name"))] = ws

    # Workspace actual/visible del output de esta barra.
    cur_name = None
    for o in outputs:
        if isinstance(o, dict) and o.get("name") == out_name:
            if o.get("workspace") is not None:
                cur_name = str(o.get("workspace"))
            break

    def wins_count(ws: dict) -> int:
        wins = ws.get("windows") or []
        return len(wins) if isinstance(wins, list) else 0

    # Mostrar: el workspace actual del output + los del rango con ventanas.
    shown = {}
    for name, ws in ws_by_name.items():
        if not name.isdigit():
            continue
        n = int(name)
        if start <= n <= end and wins_count(ws) > 0:
            shown[name] = (n, ws)
    if cur_name is not None:
        ws = ws_by_name.get(cur_name)
        if ws is None:
            ws = {"name": cur_name, "windows": []}
        n = int(cur_name) if cur_name.isdigit() else cur_name
        shown[cur_name] = (n, ws)

    def sort_key(item):
        n = item[0]
        return (0, n) if isinstance(n, int) else (1, str(n))

    in_range = sorted(shown.values(), key=sort_key)

    # Mapa workspace -> output según .outputs (para estado visible/focused).
    output_by_ws = {}
    for o in outputs:
        if isinstance(o, dict) and o.get("workspace") is not None:
            output_by_ws[str(o.get("workspace"))] = o.get("name")

    focused_here = set()
    for o in outputs:
        if isinstance(o, dict) and o.get("name") == out_name and o.get("workspace") is not None:
            focused_here.add(str(o.get("workspace")))

    spans = []
    tips = ["<b>Workspaces qwertywm</b>"]
    for n, ws in in_range:
        name = str(ws.get("name", n))
        icon = roman(n) if isinstance(n, int) else str(n)
        ws_out = ws.get("output")
        if ws_out is None:
            ws_out = output_by_ws.get(name)
        is_focused = name in focused_here
        if is_focused:
            spans.append(
                f'<span foreground="{colors["fg"]}" weight="bold" underline="single">{icon}</span>'
            )
        elif ws.get("visible") or (ws_out is not None and ws_out != out_name):
            spans.append(f'<span foreground="{colors["muted"]}">{icon}</span>')
        else:
            spans.append(f'<span foreground="{colors["dim"]}">{icon}</span>')

        wins = ws.get("windows") or []
        nwin = len(wins) if isinstance(wins, list) else 0
        tips.append(f"{name} · {ws_out or out_name or '?'} · {nwin} ventanas")

    text = "  ".join(spans)
    tooltip = "\n".join(tips)
    return json.dumps({
        "text": text,
        "tooltip": tooltip,
        "class": "qwertywm-ws",
    }, ensure_ascii=False)


def run_stream(colors: dict) -> int:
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


def main() -> int:
    colors = load_colors()
    if any(a in ("--stream", "--watch") for a in sys.argv[1:]):
        return run_stream(colors)

    state = get_state()
    if state is None:
        print(json.dumps({"text": "", "tooltip": ""}))
        return 0
    print(render(state, colors))
    return 0


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""kbd.py — layout de teclado para waybar.

Lee `swaymsg -t get_inputs -r`. Texto [latam]/[us]/nombre corto.
Si falla, imprime {"text":""}.
"""

import json
import os
import subprocess
import sys

DIM = _TC["dim"]
MID = _TC["mid"]
SEP = _TC["sep"]


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def short(name):
    low = (name or "").lower()
    if "spanish" in low or "latam" in low:
        return "latam"
    if "english" in low or low == "us":
        return "us"
    return (name or "?").split("(")[0].strip()[:6]


def inputs():
    try:
        proc = subprocess.run(
            ["swaymsg", "-t", "get_inputs", "-r"],
            capture_output=True, text=True, timeout=1.5,
        )
        data = json.loads(proc.stdout or "[]")
        return data if isinstance(data, list) else []
    except Exception:
        return []


def main(argv):
    data = inputs()
    keyboards = [i for i in data if isinstance(i, dict) and i.get("type") == "keyboard"]
    layout = ""
    for k in keyboards:
        name = k.get("xkb_active_layout_name")
        if name:
            layout = name
            break
    if not layout:
        cache = os.path.join(os.path.expanduser("~"), ".cache", "qwertywm", "kbd")
        try:
            with open(cache, encoding="utf-8") as fh:
                cached = fh.read().strip()
        except OSError:
            cached = ""
        layout = cached or "latam"

    lay = short(layout)
    text = span(SEP, "  ·  ") + span(MID, f"[{lay}]")

    devices = []
    for k in keyboards:
        ident = k.get("identifier") or k.get("name")
        name = k.get("name") or ident
        if name and name not in devices:
            devices.append(name)

    lines = [
        "<b>Teclado</b>",
        span(DIM, "layout") + " " + span(_TC["fg"], f"[{esc(lay)}]"),
    ]
    if devices:
        lines.append(
            span(DIM, "devices") + " " + span(_TC["fg"], esc(" · ".join(devices)))
        )
    lines.append(span(DIM, "click: elegir · right: siguiente"))

    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": "",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""vol.py — volumen y audio para waybar.

Texto `vol N%` o `vol mute`. Tooltip con salida por defecto, volumen, mute
y las apps que están sonando (máximo 6). Si falla, {"text":""}.
"""

import json
import os
import re
import shutil
import subprocess
import sys

DIM = _TC["dim"]
SEP = _TC["sep"]
FG = _TC["fg"]

ENV = dict(os.environ, LC_ALL="C", LANG="C")


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def sh(cmd, timeout=1.5):
    try:
        return subprocess.run(
            cmd, capture_output=True, text=True, timeout=timeout, env=ENV
        ).stdout
    except Exception:
        return ""


def sink_description(default):
    out = sh(["pactl", "list", "sinks"])
    first = None
    for block in re.split(r"^Sink #", out, flags=re.M)[1:]:
        name_m = re.search(r"^\s*Name:\s*(.+)$", block, re.M)
        desc_m = re.search(r"^\s*Description:\s*(.+)$", block, re.M)
        desc = desc_m.group(1).strip() if desc_m else None
        if first is None and desc:
            first = desc
        if name_m and name_m.group(1).strip() == default:
            return desc or default
    return first or default or "—"


def playing_apps():
    out = sh(["pactl", "list", "sink-inputs"])
    apps = []
    for block in re.split(r"^Sink Input #", out, flags=re.M)[1:]:
        corked = re.search(r"^\s*Corked:\s*(\w+)", block, re.M)
        if corked and corked.group(1).lower() == "yes":
            continue
        app = re.search(r'^\s*application\.name\s*=\s*"([^"]*)"', block, re.M)
        if app:
            name = app.group(1).strip()
            if name and name not in apps:
                apps.append(name)
    return apps[:6]


def main(argv):
    if not shutil.which("pactl"):
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    vol_out = sh(["pactl", "get-sink-volume", "@DEFAULT_SINK@"])
    mute_out = sh(["pactl", "get-sink-mute", "@DEFAULT_SINK@"])
    m = re.search(r"(\d+)%", vol_out)
    if not m:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    pct = int(m.group(1))
    muted = "yes" in mute_out.lower()
    default = sh(["pactl", "get-default-sink"]).strip()

    text = span(SEP, "  ·  ") + span(FG, "vol mute" if muted else f"vol {pct}%")

    apps = playing_apps()
    lines = [
        "<b>Audio</b>",
        span(DIM, "salida") + " " + span(FG, esc(sink_description(default))),
        span(DIM, "volumen") + " " + span(FG, f"{pct}%"),
        span(DIM, "mute") + " " + span(FG, "sí" if muted else "no"),
        span(DIM, "apps") + " " + span(FG, esc(", ".join(apps) if apps else "sin apps")),
    ]
    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": "",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

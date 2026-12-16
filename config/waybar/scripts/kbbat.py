#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""kbbat.py — batería del teclado AULA para waybar.

Lee `openaula status --json`. Si no hay batería o el teclado no está
conectado, imprime {"text":""}.
"""

import json
import subprocess
import sys

DIM = _TC["dim"]
SEP = _TC["sep"]
FG = _TC["fg"]


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def status_json():
    try:
        proc = subprocess.run(
            ["openaula", "status", "--json"],
            capture_output=True, text=True, timeout=5,
        )
        data = json.loads(proc.stdout or "{}")
    except Exception:
        return None
    return data if isinstance(data, dict) else None


def battery_value(raw):
    if isinstance(raw, dict):
        raw = raw.get("percent", raw.get("level", raw.get("value")))
    try:
        return int(round(float(raw)))
    except (TypeError, ValueError):
        return None


def main(argv):
    data = status_json()
    if data is None:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    device = data.get("device") or {}
    connected = bool(device.get("connected"))
    has_battery = bool(data.get("has_battery"))
    battery = battery_value(data.get("battery"))

    if not has_battery or not connected or battery is None:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    if battery <= 15:
        cls = "critical"
    elif battery <= 30:
        cls = "low"
    else:
        cls = ""

    text = span(SEP, "  ·  ") + span(DIM, "KB") + " " + f"{battery}%"

    lines = [
        "<b>Teclado AULA</b>",
        span(DIM, "producto") + " " + span(FG, esc(device.get("product") or "—")),
        span(DIM, "transporte") + " " + span(FG, esc(device.get("transport") or "—")),
        span(DIM, "batería") + " " + span(FG, f"{battery}%"),
        span(DIM, "conectado") + " " + span(FG, "sí" if connected else "no"),
    ]

    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": cls,
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

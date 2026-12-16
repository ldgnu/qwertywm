#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""notifs.py — contador de notificaciones de mako para waybar.

Lee `makoctl list -j`. Si no hay notificaciones, text vacío (módulo oculto).
Clase "criticas" si alguna tiene urgency=critical.
"""

import json
import shutil
import subprocess
import sys

DIM = _TC["dim"]
SEP = _TC["sep"]


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def prefix():
    return span(SEP, "  ·  ")


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def listar():
    if not shutil.which("makoctl"):
        return []
    try:
        proc = subprocess.run(
            ["makoctl", "list", "-j"],
            capture_output=True, text=True, timeout=3,
        )
        data = json.loads(proc.stdout or "[]")
    except Exception:
        return []
    if isinstance(data, dict):
        data = data.get("data") or data.get("notifications") or []
    if not isinstance(data, list):
        return []
    out = []
    for n in data:
        if not isinstance(n, dict):
            continue
        out.append({
            "id": n.get("id"),
            "summary": n.get("summary") or "",
            "body": n.get("body") or "",
            "app_name": n.get("app_name") or "",
            "urgency": str(n.get("urgency") or "").lower(),
        })
    return out


def main(argv):
    notifs = listar()
    if not notifs:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    crit = any(n["urgency"] == "critical" for n in notifs)
    tooltip = "\n".join(
        esc(n["summary"] or n["app_name"] or "notificación") for n in notifs
    )
    text = prefix() + span(DIM, "✉") + " " + str(len(notifs))
    print(json.dumps({
        "text": text,
        "tooltip": tooltip,
        "class": "criticas" if crit else "",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

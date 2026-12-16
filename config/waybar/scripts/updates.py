#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""updates.py — paquetes pendientes en Gentoo para waybar.

Basado en ~/Proyectos/rolight/updates.py, pero con la rama Gentoo:
`emerge --pretend --update --deep --newuse --quiet @world`.

Imprime una línea JSON {"text","tooltip","class"}. Si no hay nada, text vacío
(waybar oculta el módulo). Cachea 12 h en ~/.cache/rolight/updates.json.
"""

import json
import os
import re
import shutil
import subprocess
import sys
import time

SEP = _TC["sep"]

CACHE_DIR = os.path.expanduser("~/.cache/rolight")
CACHE_FILE = os.path.join(CACHE_DIR, "updates.json")
TTL = 12 * 3600

EBUILD = re.compile(r"^\[ebuild")


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def prefix():
    return span(SEP, "  ·  ")


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def read_cache():
    try:
        with open(CACHE_FILE, encoding="utf-8") as f:
            data = json.load(f)
        if not isinstance(data, dict):
            return None
        if time.time() - float(data.get("ts", 0)) >= TTL:
            return None
        count = int(data.get("count", 0))
        lines = [str(x) for x in (data.get("lines") or [])]
        return count, lines
    except Exception:
        return None


def write_cache(count, lines):
    try:
        os.makedirs(CACHE_DIR, exist_ok=True)
        tmp = CACHE_FILE + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump({"ts": time.time(), "count": count, "lines": lines}, f)
        os.replace(tmp, CACHE_FILE)
    except Exception:
        pass


def list_updates():
    env = dict(os.environ)
    env["NOCOLOR"] = "true"
    env["LC_ALL"] = "C"
    env["LANG"] = "C"
    try:
        proc = subprocess.run(
            [
                "emerge", "--pretend", "--update", "--deep", "--newuse",
                "--quiet", "@world",
            ],
            capture_output=True, text=True, timeout=180, env=env,
        )
        out = (proc.stdout or "") + (proc.stderr or "")
    except Exception:
        out = ""
    lines = [ln.rstrip() for ln in out.splitlines() if EBUILD.match(ln)]
    return len(lines), lines[:10]


def main(argv):
    cached = read_cache()
    if cached is None:
        if not shutil.which("emerge"):
            print(json.dumps({"text": "", "tooltip": "", "class": ""}))
            return 0
        count, lines = list_updates()
        write_cache(count, lines)
    else:
        count, lines = cached

    if count <= 0:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    text = prefix() + "↑ " + str(count)
    tooltip = "\n".join(esc(ln) for ln in lines)
    print(json.dumps(
        {"text": text, "tooltip": tooltip, "class": ""}, ensure_ascii=False
    ))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

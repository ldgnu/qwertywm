#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""clima.py — temperatura actual para waybar, vía wttr.in.

Ciudad opcional en ROLIGHT_WEATHER_CITY. Cachea 15 min en
~/.cache/rolight/clima.json. Si no hay dato, text vacío (módulo oculto).
"""

import json
import os
import subprocess
import sys
import time
import urllib.parse

DIM = _TC["dim"]
SEP = _TC["sep"]

CACHE_DIR = os.path.expanduser("~/.cache/rolight")
CACHE_FILE = os.path.join(CACHE_DIR, "clima.json")
TTL = 15 * 60


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def prefix():
    return span(SEP, "  ·  ")


def read_cache():
    try:
        with open(CACHE_FILE, encoding="utf-8") as f:
            data = json.load(f)
        if not isinstance(data, dict):
            return None
        if time.time() - float(data.get("ts", 0)) >= TTL:
            return None
        temp = str(data.get("temp") or "").strip()
        return temp or None
    except Exception:
        return None


def write_cache(temp):
    try:
        os.makedirs(CACHE_DIR, exist_ok=True)
        tmp = CACHE_FILE + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump({"ts": time.time(), "temp": temp}, f)
        os.replace(tmp, CACHE_FILE)
    except Exception:
        pass


def fetch():
    city = (os.environ.get("ROLIGHT_WEATHER_CITY") or "").strip()
    url = "https://wttr.in/"
    if city:
        url += urllib.parse.quote(city)
    url += "?format=%t&lang=es"
    try:
        proc = subprocess.run(
            ["curl", "-fsS", "--max-time", "5", url],
            capture_output=True, text=True, timeout=8,
        )
        temp = (proc.stdout or "").strip()
    except Exception:
        temp = ""
    if not temp or "unknown" in temp.lower():
        return ""
    return temp.splitlines()[0].strip()


def main(argv):
    temp = read_cache()
    if temp is None:
        temp = fetch()
        if temp:
            write_cache(temp)

    if not temp:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    text = prefix() + span(DIM, "☁") + " " + temp
    print(json.dumps({
        "text": text, "tooltip": temp, "class": ""
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

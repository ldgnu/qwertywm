#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""now.py — now playing vía MPRIS/playerctl para waybar.

Elige el reproductor en estado Playing; si no hay, el primero.
Si no hay reproductor o título, imprime {"text":""}.
"""

import json
import subprocess
import sys

DIM = _TC["dim"]
SEP = _TC["sep"]
FG = _TC["fg"]
MAXLEN = 28

ICONS = {"Playing": "▶", "Paused": "⏸", "Stopped": "⏹"}


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def sh(cmd, timeout=1.5):
    try:
        proc = subprocess.run(
            cmd, capture_output=True, text=True, timeout=timeout
        )
        return proc.stdout
    except Exception:
        return ""


def players():
    out = sh(["playerctl", "-l"])
    return [line.strip() for line in out.splitlines() if line.strip()]


def choose(plist):
    for p in plist:
        if sh(["playerctl", "-p", p, "status"]).strip() == "Playing":
            return p
    return plist[0]


def main(argv):
    plist = players()
    if not plist:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    player = choose(plist)
    status = sh(["playerctl", "-p", player, "status"]).strip()

    fmt = "{{artist}}\t{{title}}\t{{album}}\t{{playerName}}"
    out = sh(["playerctl", "-p", player, "metadata", "--format", fmt])
    fields = out.rstrip("\n").split("\t", 3)
    while len(fields) < 4:
        fields.append("")
    artist, title, album, player_name = [f.strip() for f in fields]
    if not title:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    shown = f"{artist} - {title}" if artist else title
    if len(shown) > MAXLEN:
        shown = shown[: MAXLEN - 1] + "…"

    icon = ICONS.get(status, "▶")
    text = span(SEP, "  ·  ") + span(DIM, icon) + " " + esc(shown)

    lines = [
        "<b>Now Playing</b>",
        span(DIM, "reproductor") + " " + span(FG, esc(player_name or player)),
        span(DIM, "estado") + " " + span(FG, esc(status or "—")),
        span(DIM, "artista") + " " + span(FG, esc(artist or "—")),
        span(DIM, "título") + " " + span(FG, esc(title)),
        span(DIM, "álbum") + " " + span(FG, esc(album or "—")),
    ]

    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": "",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

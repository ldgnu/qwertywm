#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""tailnet.py — estado de Tailscale para waybar (stdlib pura).

Muestra peers online/total y un tooltip con self + una línea por peer.
Si tailscale falta o falla, imprime {"text":""}.
"""

import datetime as dt
import json
import shutil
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
    if not shutil.which("tailscale"):
        return None
    try:
        proc = subprocess.run(
            ["tailscale", "status", "--json"],
            capture_output=True, text=True, timeout=4,
        )
    except Exception:
        return None
    if proc.returncode != 0:
        return None
    try:
        data = json.loads(proc.stdout or "{}")
    except ValueError:
        return None
    return data if isinstance(data, dict) and data.get("Self") else None


def primary_ip(ips):
    if not isinstance(ips, list) or not ips:
        return "—"
    for ip in ips:
        if isinstance(ip, str) and ":" not in ip:
            return ip
    return str(ips[0])


def rel(ts):
    if not ts or ts.startswith("0001-"):
        return None
    try:
        when = dt.datetime.fromisoformat(ts.replace("Z", "+00:00"))
    except ValueError:
        return None
    if when.tzinfo is None:
        when = when.replace(tzinfo=dt.timezone.utc)
    sec = max(0, int((dt.datetime.now(dt.timezone.utc) - when).total_seconds()))
    if sec < 60:
        return f"hace {sec} s"
    if sec < 3600:
        return f"hace {sec // 60} min"
    if sec < 86400:
        return f"hace {sec // 3600} h"
    return f"hace {sec // 86400} d"


def peer_state(peer):
    if peer.get("Online"):
        return "online"
    ago = rel(peer.get("LastSeen"))
    return f"offline ({ago})" if ago else "offline"


def main(argv):
    data = status_json()
    if data is None:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    self_node = data.get("Self") or {}
    peers = data.get("Peer") or {}
    if isinstance(peers, dict):
        peer_list = [p for p in peers.values() if isinstance(p, dict)]
    elif isinstance(peers, list):
        peer_list = [p for p in peers if isinstance(p, dict)]
    else:
        peer_list = []

    online = sum(1 for p in peer_list if p.get("Online"))
    total = len(peer_list)
    any_off = any(not p.get("Online") for p in peer_list)

    text = (
        span(SEP, "  ·  ")
        + span(DIM, "TS") + " "
        + f"{online}/{total}"
    )

    lines = [
        "<b>Tailscale</b>",
        span(DIM, "self") + " "
        + span(FG, esc(self_node.get("HostName") or "—")) + " "
        + span(FG, esc(primary_ip(self_node.get("TailscaleIPs")))),
        span(DIM, "peers") + " " + span(FG, f"{online}/{total} online"),
    ]
    if peer_list:
        lines.append("")
        for p in peer_list:
            state = peer_state(p)
            lines.append(
                span(FG, esc(p.get("HostName") or "—"))
                + " " + span(DIM, "·") + " "
                + span(FG, esc(primary_ip(p.get("TailscaleIPs"))))
                + " " + span(DIM, "·") + " "
                + span(FG, esc(p.get("OS") or "—"))
                + " " + span(DIM, "·") + " "
                + span(FG, esc(state))
            )

    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": "off" if any_off else "ok",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

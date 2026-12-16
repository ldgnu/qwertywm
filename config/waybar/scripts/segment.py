#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""segment.py — segmentos sueltos para waybar, calcados de sway-status.

Uso:  segment.py temp|gpu|net|vol|layout

Siempre imprime una línea JSON {"text","tooltip","class"} y sale con 0.
Si algo falla imprime {"text":""} (waybar oculta el módulo).
"""

import glob
import json
import os
import subprocess
import time

DIM = _TC["dim"]
MID = _TC["mid"]
FG = _TC["fg"]
SEP = _TC["sep"]

RUNTIME = os.environ.get("XDG_RUNTIME_DIR") or "/tmp"
NET_FILE = os.path.join(RUNTIME, "waybar-net.json")


def sh(cmd, timeout=1.5):
    try:
        return subprocess.run(
            cmd, capture_output=True, text=True, timeout=timeout
        ).stdout.strip()
    except Exception:
        return ""


def read(path):
    try:
        with open(path) as f:
            return f.read().strip()
    except Exception:
        return ""


def human(n):
    n = float(n)
    for unit in ("B", "K", "M", "G"):
        if n < 1024 or unit == "G":
            return f"{n:.0f}{unit}" if unit == "B" else f"{n:.1f}{unit}"
        n /= 1024
    return f"{n:.1f}G"


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def prefix():
    return span(SEP, "  ·  ")


# ── lecturas (idénticas a sway-status) ───────────────────────────────

def cpu_temp():
    best = None
    for hw in glob.glob("/sys/class/hwmon/hwmon*"):
        name = read(os.path.join(hw, "name"))
        for t in glob.glob(os.path.join(hw, "temp*_input")):
            try:
                val = int(read(t)) / 1000.0
            except ValueError:
                continue
            if val <= 0 or val > 150:
                continue
            if name == "coretemp":
                best = max(best, val) if best is not None else val
            elif best is None:
                best = val
    return best


def gpu_percent():
    for p in glob.glob("/sys/class/drm/card*/device/gpu_busy_percent"):
        v = read(p)
        if v:
            try:
                return int(v)
            except ValueError:
                pass
    return None


def net_iface():
    for line in read("/proc/net/route").splitlines()[1:]:
        parts = line.split()
        if len(parts) > 3 and parts[1] == "00000000":
            return parts[0]
    return None


def net_bytes(iface):
    base = f"/sys/class/net/{iface}/statistics"
    try:
        return int(read(f"{base}/rx_bytes")), int(read(f"{base}/tx_bytes"))
    except ValueError:
        return 0, 0


def volume():
    out = sh(["wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@"])
    if out:
        muted = "[MUTED]" in out
        try:
            pct = round(float(out.split()[1]) * 100)
        except (IndexError, ValueError):
            return "vol --"
        return "vol mute" if muted else f"vol {pct}%"
    out = sh(["pactl", "get-sink-volume", "@DEFAULT_SINK@"])
    mute = sh(["pactl", "get-sink-mute", "@DEFAULT_SINK@"])
    if not out:
        return "vol --"
    try:
        pct = int(out.split("/")[1].strip().split("%")[0])
    except (IndexError, ValueError):
        return "vol --"
    return "vol mute" if mute.endswith("yes") else f"vol {pct}%"


def layout():
    out = sh(["swaymsg", "-t", "get_inputs", "-r"], timeout=1.0)
    if not out:
        return "?"
    try:
        for i in json.loads(out):
            n = i.get("xkb_active_layout_name")
            if i.get("type") == "keyboard" and n:
                low = n.lower()
                if "spanish" in low or "latam" in low:
                    return "latam"
                if "english" in low or "us" == low:
                    return "us"
                return n.split("(")[0].strip()[:6]
    except Exception:
        pass
    return "?"


# ── tasas de red persistentes ────────────────────────────────────────

def net_rates(iface):
    """Lee el estado previo de $XDG_RUNTIME_DIR/waybar-net.json y lo actualiza.

    Waybar lanza un proceso nuevo cada 2 s, así que la única forma de calcular
    la tasa es guardar rx/tx y timestamp entre invocaciones.
    """
    rx, tx = net_bytes(iface)
    now = time.time()
    prev = None
    try:
        with open(NET_FILE) as f:
            prev = json.load(f)
    except Exception:
        prev = None
    if not isinstance(prev, dict) or prev.get("iface") != iface:
        prev = None
    if prev is not None:
        try:
            dt = max(0.1, now - float(prev.get("ts", now)))
            down = max(0.0, (rx - int(prev.get("rx", rx))) / dt)
            up = max(0.0, (tx - int(prev.get("tx", tx))) / dt)
        except (TypeError, ValueError):
            down = up = 0.0
    else:
        down = up = 0.0
    try:
        tmp = NET_FILE + ".tmp"
        with open(tmp, "w") as f:
            json.dump({"iface": iface, "rx": rx, "tx": tx, "ts": now}, f)
        os.replace(tmp, NET_FILE)
    except Exception:
        pass
    return down, up


# ── modos ────────────────────────────────────────────────────────────

def modo_temp():
    t = cpu_temp()
    if t is None:
        return ""
    return prefix() + span(DIM, "T") + " " + span(FG, f"{t:.0f}°C")


def modo_gpu():
    g = gpu_percent()
    if g is None:
        return ""
    return prefix() + span(DIM, "GPU") + " " + span(FG, f"{g}%")


def modo_net():
    iface = net_iface()
    if not iface:
        return prefix() + span(DIM, "net --")
    down, up = net_rates(iface)
    return (
        prefix()
        + span(DIM, "↓") + span(FG, human(down) + "/s")
        + " "
        + span(DIM, "↑") + span(FG, human(up) + "/s")
    )


def modo_vol():
    return prefix() + span(FG, volume())


def modo_layout():
    return prefix() + span(MID, f"[{layout()}]")


MODOS = {
    "temp": modo_temp,
    "gpu": modo_gpu,
    "net": modo_net,
    "vol": modo_vol,
    "layout": modo_layout,
}


def main(argv):
    if len(argv) < 2 or argv[1] not in MODOS:
        print('{"text":""}')
        return 0
    try:
        text = MODOS[argv[1]]()
        print(json.dumps({"text": text, "tooltip": "", "class": ""}, ensure_ascii=False))
    except Exception:
        print('{"text":""}')
    return 0


if __name__ == "__main__":
    raise SystemExit(main(__import__("sys").argv))

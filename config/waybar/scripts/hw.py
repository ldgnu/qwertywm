#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""hw.py — módulos de hardware para waybar, con tooltips ricos.

Uso: hw.py cpu|ram|gpu|temp|disk

Siempre imprime una línea JSON {"text","tooltip","class"} y sale con 0.
Si falla, {"text":""}. Los timeouts internos mantienen cada corrida < 2 s.
"""

import glob
import json
import os
import shutil
import subprocess
import sys

import psutil

DIM = _TC["dim"]
SEP = _TC["sep"]

ENV = dict(os.environ, LC_ALL="C", LANG="C")


def span(color, text):
    return f'<span foreground="{color}">{text}</span>'


def prefix():
    return span(SEP, "  ·  ")


def esc(s):
    return str(s).replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def read(path):
    try:
        with open(path) as f:
            return f.read().strip()
    except Exception:
        return ""


def sh(cmd, timeout=1.0):
    try:
        return subprocess.run(
            cmd, capture_output=True, text=True, timeout=timeout, env=ENV
        ).stdout.strip()
    except Exception:
        return ""


def human(n):
    n = float(n or 0)
    for unit in ("B", "KiB", "MiB", "GiB", "TiB"):
        if n < 1024 or unit == "TiB":
            return f"{n:.0f} {unit}" if unit == "B" else f"{n:.1f} {unit}"
        n /= 1024
    return f"{n:.1f} TiB"


def temp_input(path):
    try:
        return int(read(path)) / 1000.0
    except ValueError:
        return None


# ── CPU ──────────────────────────────────────────────────────────────

def cpu_temp():
    """Igual que sway-status: coretemp manda; si no hay, primer sensor válido."""
    best = None
    for hw in glob.glob("/sys/class/hwmon/hwmon*"):
        name = read(os.path.join(hw, "name"))
        for t in glob.glob(os.path.join(hw, "temp*_input")):
            val = temp_input(t)
            if val is None or val <= 0 or val > 150:
                continue
            if name == "coretemp":
                best = max(best, val) if best is not None else val
            elif best is None:
                best = val
    return best


def package_temp():
    best = None
    for hw in glob.glob("/sys/class/hwmon/hwmon*"):
        if read(os.path.join(hw, "name")) != "coretemp":
            continue
        for t in glob.glob(os.path.join(hw, "temp*_input")):
            label = read(t.replace("_input", "_label"))
            if "package" not in label.lower():
                continue
            val = temp_input(t)
            if val is not None and 0 < val <= 150:
                best = max(best, val) if best is not None else val
    if best is None:
        best = cpu_temp()
    return best


def cpu_freq_mhz():
    try:
        freqs = [f.current for f in psutil.cpu_freq(percpu=True) if f and f.current]
        if freqs:
            return sum(freqs) / len(freqs)
        f = psutil.cpu_freq()
        if f and f.current:
            return f.current
    except Exception:
        pass
    vals = []
    for line in read("/proc/cpuinfo").splitlines():
        if line.lower().startswith("cpu mhz"):
            try:
                vals.append(float(line.split(":", 1)[1]))
            except ValueError:
                pass
    return sum(vals) / len(vals) if vals else None


def ps_lines(args, sort, n=6):
    try:
        out = subprocess.run(
            ["ps", "-eo", args, "--sort=-" + sort],
            capture_output=True, text=True, timeout=1.0, env=ENV,
        ).stdout
    except Exception:
        return []
    return out.splitlines()[:n]


def tooltip_cpu(usage):
    lines = [
        "<b>CPU</b>",
        f"uso        {usage:5.1f}%",
    ]
    try:
        l1, l5, l15 = os.getloadavg()
        lines.append(f"load        {l1:.2f} / {l5:.2f} / {l15:.2f} (1/5/15)")
    except Exception:
        pass
    mhz = cpu_freq_mhz()
    if mhz:
        lines.append(f"frecuencia  {mhz:.0f} MHz (media)")
    pkg = package_temp()
    if pkg is not None:
        lines.append(f"package     {pkg:.0f}°C")

    top = ps_lines("pcpu,pmem,rss,comm", "pcpu")
    if top:
        lines += ["", "<b>Top 5 por CPU</b>", "<tt>" + "\n".join(esc(x) for x in top) + "</tt>"]
    return "\n".join(lines)


def modo_cpu():
    usage = psutil.cpu_percent(interval=0.1)
    text = prefix() + span(DIM, "CPU") + " " + f"{round(usage)}%"
    return text, tooltip_cpu(usage)


# ── RAM ──────────────────────────────────────────────────────────────

def tooltip_ram(vm, sw):
    lines = [
        "<b>RAM</b>",
        f"usado       {human(vm.used)} / {human(vm.total)} ({vm.percent:.1f}%)",
        f"disponible  {human(vm.available)}",
        f"caché       {human(getattr(vm, 'cached', 0))}",
        f"swap        {human(sw.used)} / {human(sw.total)}"
        + (f" ({sw.percent:.1f}%)" if sw.total else ""),
    ]
    top = ps_lines("pmem,rss,comm", "rss")
    if top:
        lines += ["", "<b>Top 5 por RSS</b>", "<tt>" + "\n".join(esc(x) for x in top) + "</tt>"]
    return "\n".join(lines)


def modo_ram():
    vm = psutil.virtual_memory()
    sw = psutil.swap_memory()
    text = prefix() + span(DIM, "RAM") + " " + f"{round(vm.percent)}%"
    return text, tooltip_ram(vm, sw)


# ── GPU ──────────────────────────────────────────────────────────────

def gpu_dir():
    for d in glob.glob("/sys/class/drm/card*/device"):
        if os.path.exists(os.path.join(d, "gpu_busy_percent")):
            return d
    return None


def gpu_busy():
    d = gpu_dir()
    if not d:
        return None
    try:
        return int(read(os.path.join(d, "gpu_busy_percent")))
    except ValueError:
        return None


def gpu_hwmon(d):
    temps = {}
    power = None
    for hw in glob.glob(os.path.join(d, "hwmon", "hwmon*")):
        for t in glob.glob(os.path.join(hw, "temp*_input")):
            val = temp_input(t)
            if val is None or val <= 0 or val > 150:
                continue
            label = read(t.replace("_input", "_label")).lower() or os.path.basename(t)
            temps[label] = val
        for name in ("power1_average", "power1_input"):
            p = read(os.path.join(hw, name))
            if p:
                try:
                    power = int(p) / 1e6
                    break
                except ValueError:
                    pass
        if power is not None:
            break
    return temps, power


def tooltip_gpu(d, busy):
    lines = ["<b>GPU</b>", f"busy        {busy}%"]
    used = read(os.path.join(d, "mem_info_vram_used"))
    total = read(os.path.join(d, "mem_info_vram_total"))
    try:
        u, t = int(used), int(total)
        pct = 100.0 * u / t if t else 0.0
        lines.append(f"VRAM        {human(u)} / {human(t)} ({pct:.1f}%)")
    except ValueError:
        pass
    temps, power = gpu_hwmon(d)
    for key in ("edge", "junction", "mem"):
        if key in temps:
            lines.append(f"{key:<11} {temps[key]:.0f}°C")
    if power is not None:
        lines.append(f"potencia    {power:.1f} W")
    return "\n".join(lines)


def modo_gpu():
    d = gpu_dir()
    busy = gpu_busy()
    if not d or busy is None:
        return "", ""
    text = prefix() + span(DIM, "GPU") + " " + f"{busy}%"
    return text, tooltip_gpu(d, busy)


# ── TEMP ─────────────────────────────────────────────────────────────

def hwmon_dump():
    lines = []
    for hw in sorted(glob.glob("/sys/class/hwmon/hwmon*")):
        name = read(os.path.join(hw, "name")) or os.path.basename(hw)
        rows = []
        for t in sorted(glob.glob(os.path.join(hw, "temp*_input"))):
            val = temp_input(t)
            if val is None:
                continue
            label = read(t.replace("_input", "_label")) or os.path.basename(t)
            rows.append(f"  {label:<16} {val:.1f}°C")
        if rows:
            lines.append(name)
            lines.extend(rows)
    return "\n".join(lines)


def tooltip_temp(t):
    lines = ["<b>Temperatura</b>", f"máxima CPU  {t:.0f}°C"]
    out = sh(["sensors"], timeout=1.5)
    body = out if out else hwmon_dump()
    if body:
        lines += ["", "<tt>" + esc(body) + "</tt>"]
    return "\n".join(lines)


def modo_temp():
    t = cpu_temp()
    if t is None:
        return "", ""
    text = prefix() + span(DIM, "T") + " " + f"{t:.0f}°C"
    return text, tooltip_temp(t)


# ── DISCO ────────────────────────────────────────────────────────────

def uso(path):
    try:
        return shutil.disk_usage(path)
    except Exception:
        return None


def tooltip_disk(root):
    lines = ["<b>Disco</b>"]
    for path in ("/", "/home"):
        u = uso(path)
        if not u:
            continue
        pct = 100.0 * u.used / u.total if u.total else 0.0
        lines.append(
            f"{path:<6} {human(u.used)} usados / {human(u.total)} ({pct:.0f}%)"
            f"  ·  {human(u.free)} libres"
        )
    return "\n".join(lines)


def modo_disk():
    u = uso("/")
    if not u:
        return "", ""
    pct = round(100.0 * u.used / u.total) if u.total else 0
    text = prefix() + span(DIM, "/") + " " + f"{pct}%"
    return text, tooltip_disk(u)


MODOS = {
    "cpu": modo_cpu,
    "ram": modo_ram,
    "gpu": modo_gpu,
    "temp": modo_temp,
    "disk": modo_disk,
}


def main(argv):
    if len(argv) < 2 or argv[1] not in MODOS:
        print('{"text":""}')
        return 0
    try:
        text, tooltip = MODOS[argv[1]]()
        print(json.dumps(
            {"text": text, "tooltip": tooltip, "class": ""}, ensure_ascii=False
        ))
    except Exception:
        print('{"text":""}')
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

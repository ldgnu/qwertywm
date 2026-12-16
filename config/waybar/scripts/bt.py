#!/usr/bin/env python3

from theme_colors import load as _load_theme_colors
_TC = _load_theme_colors()
"""bt.py — estado de Bluetooth para waybar.

Texto `BT N`, `BT off` o `BT --`. Tooltip con adapter, conectados y
cantidad de emparejados. Si falla, {"text":""}.
"""

import json
import re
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


def sh(cmd, timeout=2.0):
    try:
        return subprocess.run(
            cmd, capture_output=True, text=True, timeout=timeout
        ).stdout
    except Exception:
        return ""


def connected_devices():
    out = sh(["bluetoothctl", "devices", "Connected"])
    devices = []
    for line in out.splitlines():
        parts = line.split(maxsplit=2)
        if len(parts) >= 3 and parts[0] == "Device":
            devices.append((parts[1], parts[2]))
    return devices


def device_info(mac):
    info = sh(["bluetoothctl", "info", mac])
    name_m = re.search(r"^\s*Name:\s*(.+)$", info, re.M) or \
        re.search(r"^\s*Alias:\s*(.+)$", info, re.M)
    name = name_m.group(1).strip() if name_m else ""
    batt_m = re.search(
        r"Battery Percentage:\s*(?:0x[0-9a-fA-F]+\s*\()?(\d+)", info, re.M
    )
    return name, (int(batt_m.group(1)) if batt_m else None)


def main(argv):
    if not shutil.which("bluetoothctl"):
        text = span(SEP, "  ·  ") + span(DIM, "BT") + " --"
        print(json.dumps({
            "text": text,
            "tooltip": span(DIM, "bluetoothctl no está instalado"),
            "class": "",
        }, ensure_ascii=False))
        return 0

    show = sh(["bluetoothctl", "show"])
    powered_m = re.search(r"^\s*Powered:\s*(\w+)", show, re.M)
    alias_m = re.search(r"^\s*Alias:\s*(.+)$", show, re.M)
    if not powered_m:
        print(json.dumps({"text": "", "tooltip": "", "class": ""}))
        return 0

    powered = powered_m.group(1).lower() == "yes"
    alias = alias_m.group(1).strip() if alias_m else "—"

    connected = connected_devices()
    n = len(connected)

    if not powered:
        label = "off"
    else:
        label = str(n)
    text = span(SEP, "  ·  ") + span(DIM, "BT") + " " + label

    paired_out = sh(["bluetoothctl", "devices", "Paired"])
    paired = sum(1 for line in paired_out.splitlines() if line.startswith("Device "))

    lines = [
        "<b>Bluetooth</b>",
        span(DIM, "adapter") + " " + span(FG, esc(alias)),
        span(DIM, "powered") + " " + span(FG, "sí" if powered else "no"),
        span(DIM, "paired") + " " + span(FG, str(paired)),
        "",
        "<b>Conectados</b>",
    ]
    if connected:
        for mac, dev_name in connected:
            name, batt = device_info(mac)
            row = (
                span(FG, esc(name or dev_name))
                + " " + span(DIM, "·") + " "
                + span(FG, esc(mac))
            )
            if batt is not None:
                row += " " + span(DIM, "·") + " " + span(FG, f"batería {batt}%")
            lines.append(row)
    else:
        lines.append(span(DIM, "sin dispositivos"))

    print(json.dumps({
        "text": text,
        "tooltip": "\n".join(lines),
        "class": "",
    }, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))

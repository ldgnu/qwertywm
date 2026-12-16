"""Carga ~/.config/waybar/colors.json con fallback a los colores originales."""
import json
import os

DEFAULTS = {
    "dim": "#888888", "sep": "#555555", "fg": "#ffffff", "mid": "#aaaaaa",
    "accent": "#ffffff", "accent2": "#ffffff", "alert": "#ffffff",
    "muted": "#888888",
}


def load():
    colors = dict(DEFAULTS)
    path = os.path.expanduser("~/.config/waybar/colors.json")
    try:
        with open(path, encoding="utf-8") as fh:
            data = json.load(fh)
        if isinstance(data, dict):
            colors.update({k: v for k, v in data.items() if isinstance(v, str)})
    except (OSError, ValueError):
        pass
    return colors

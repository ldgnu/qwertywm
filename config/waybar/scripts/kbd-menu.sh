#!/bin/sh
# kbd-menu.sh — elige layout/variant de teclado con wmenu monocromo.

PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:/opt/bin"
export PATH
LC_ALL=C
export LC_ALL

choice=$(printf '%s\n' "latam · deadtilde" "us · intl" |
    wmenu -N '#000000' -n '#ffffff' -M '#000000' -m '#ffffff' \
        -S '#ffffff' -s '#000000' -p kbd -l 4)

[ -n "$choice" ] || exit 0

case "$choice" in
    "latam · deadtilde")
        layout=latam
        variant=deadtilde
        ;;
    "us · intl")
        layout=us
        variant=intl
        ;;
    *)
        exit 0
        ;;
esac

"$HOME/.local/bin/qwerty-kbd-set" "$layout"
exit 0

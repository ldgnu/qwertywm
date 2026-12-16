#!/bin/sh
# tailnet-action.sh — acciones de Tailscale para la waybar.
# Uso: tailnet-action.sh down|up|status

PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin:/opt/bin"
export PATH

case "$1" in
    down)
        tailscale down
        notify-send -a waybar Tailscale "Desconectado"
        ;;
    up)
        tailscale up
        notify-send -a waybar Tailscale "Conectado"
        ;;
    status)
        kitty -e sh -c 'tailscale status; printf "\n(Enter para cerrar) "; read x'
        ;;
    *)
        exit 2
        ;;
esac

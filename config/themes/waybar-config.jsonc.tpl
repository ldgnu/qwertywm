// waybar — réplica monocroma de ~/.local/bin/sway-status
// fase 3: config + CSS + scripts. No toca ~/.config/sway (fase 5).
{
  "layer": "top",
  "position": "top",
  "height": 24,
  "spacing": 0,
  "exclusive": true,

  "modules-left": [
    "custom/logo",
    "sway/workspaces",
    "custom/layout",
    "custom/now"
  ],
  "modules-right": [
    "custom/opencode",
    "custom/updates",
    "custom/clima",
    "custom/notifs",
    "custom/tailnet",
    "custom/bt",
    "custom/kbbat",
    "custom/cpu",
    "custom/ram",
    "custom/temp",
    "custom/gpu",
    "custom/disk",
    "custom/vol",
    "custom/kbd",
    "clock"
  ],

  "custom/logo": {
    // U+200B solo para dar altura; el logo va por background-image
    "exec": "printf '\\342\\200\\213'",
    "format": "{}",
    "interval": "once",
    "tooltip": true,
    "tooltip-format": "rolight",
    "on-click": "rolight recent",
    "on-click-right": "rolight power",
    "on-click-middle": "rolight"
  },

  "sway/workspaces": {
    "format": "{icon}",
    "format-icons": {
      "1": "@WS_1@",
      "2": "@WS_2@",
      "3": "@WS_3@",
      "4": "@WS_4@",
      "5": "@WS_5@",
      "6": "@WS_6@",
      "7": "@WS_7@",
      "8": "@WS_8@",
      "9": "@WS_9@",
      "10": "@WS_10@",
      "11": "@WS_11@",
      "12": "@WS_12@",
      "13": "@WS_13@",
      "14": "@WS_14@",
      "15": "@WS_15@",
      "16": "@WS_16@",
      "17": "@WS_17@",
      "18": "@WS_18@",
      "19": "@WS_19@",
      "20": "@WS_20@",
      "default": "•"
    },
    "all-outputs": false,
    "disable-scroll": false,
    "on-click": "activate",
    "on-click-right": "move",
    "on-click-middle": "activate",
    "tooltip": false
  },

  "custom/layout": {
    "exec": "python3 $HOME/.config/waybar/scripts/qwertywm-layout.py --stream",
    "return-type": "json",
    "escape": false,
    "restart-interval": 2,
    "tooltip": true,
    "on-click": "$HOME/.config/waybar/scripts/qwertywm-layout.py --cycle",
    "on-scroll-up": "$HOME/.config/waybar/scripts/qwertywm-layout.py --cycle",
    "on-scroll-down": "$HOME/.config/waybar/scripts/qwertywm-layout.py --cycle"
  },

  "custom/now": {
    "exec": "python3 $HOME/.config/waybar/scripts/now.py",
    "return-type": "json",
    "escape": false,
    "interval": 2,
    "tooltip": true,
    "on-click": "playerctl play-pause",
    "on-click-right": "playerctl next",
    "on-click-middle": "playerctl previous",
    "on-scroll-up": "playerctl volume 0.05+",
    "on-scroll-down": "playerctl volume 0.05-"
  },

  "custom/opencode": {
    "exec": "python3 $HOME/.config/waybar/scripts/usage.py waybar opencode",
    "return-type": "json",
    "escape": false,
    "interval": 60,
    "tooltip": true,
    "on-click": "rolight usage",
    "on-click-right": "python3 $HOME/.config/waybar/scripts/usage.py refresh >/dev/null 2>&1; pkill -USR2 -x waybar",
    "on-click-middle": "rolight usage"
  },

  "custom/updates": {
    "exec": "python3 $HOME/.config/waybar/scripts/updates.py",
    "return-type": "json",
    "escape": false,
    "interval": 21600,
    "tooltip": true,
    "on-click": "foot -e sh -c 'emerge -uDNp @world; echo; read -r'",
    "on-click-right": "python3 $HOME/.config/waybar/scripts/updates.py >/dev/null 2>&1; pkill -USR2 -x waybar",
    "on-click-middle": "rolight updates"
  },

  "custom/clima": {
    "exec": "python3 $HOME/.config/waybar/scripts/clima.py",
    "return-type": "json",
    "escape": false,
    "interval": 900,
    "tooltip": true,
    "on-click": "rolight weather",
    "on-click-right": "python3 $HOME/.config/waybar/scripts/clima.py >/dev/null 2>&1",
    "on-click-middle": "rolight weather"
  },

  "custom/notifs": {
    "exec": "python3 $HOME/.config/waybar/scripts/notifs.py",
    "return-type": "json",
    "escape": false,
    "interval": 5,
    "tooltip": true,
    "on-click": "makoctl dismiss -a",
    "on-click-right": "makoctl mode -t do-not-disturb",
    "on-click-middle": "rolight notifs"
  },

  "custom/tailnet": {
    "exec": "python3 $HOME/.config/waybar/scripts/tailnet.py",
    "return-type": "json",
    "escape": false,
    "interval": 30,
    "tooltip": true,
    "on-click": "sh $HOME/.config/waybar/scripts/tailnet-action.sh down",
    "on-click-right": "sh $HOME/.config/waybar/scripts/tailnet-action.sh up",
    "on-click-middle": "sh $HOME/.config/waybar/scripts/tailnet-action.sh status"
  },

  "custom/bt": {
    "exec": "python3 $HOME/.config/waybar/scripts/bt.py",
    "return-type": "json",
    "escape": false,
    "interval": 30,
    "tooltip": true,
    "on-click": "foot -e bluetui",
    "on-click-right": "bluetoothctl power toggle && notify-send Bluetooth \"$(bluetoothctl show | grep Powered)\"",
    "on-click-middle": "foot -e sh -c 'bluetoothctl devices; printf \"\\n(Enter) \"; read x'"
  },

  "custom/kbbat": {
    "exec": "python3 $HOME/.config/waybar/scripts/kbbat.py",
    "return-type": "json",
    "escape": false,
    "interval": 300,
    "tooltip": true,
    "on-click": "foot -e openaula",
    "on-click-right": "foot -e openaula battery",
    "on-click-middle": "foot -e openaula status"
  },

  "custom/cpu": {
    "exec": "python3 $HOME/.config/waybar/scripts/hw.py cpu",
    "return-type": "json",
    "escape": false,
    "interval": 2,
    "tooltip": true,
    "on-click": "foot -e s-tui",
    "on-click-right": "foot -e btop",
    "on-click-middle": "rolight stats"
  },

  "custom/ram": {
    "exec": "python3 $HOME/.config/waybar/scripts/hw.py ram",
    "return-type": "json",
    "escape": false,
    "interval": 2,
    "tooltip": true,
    "on-click": "foot -e sh -c 'smem -tk; printf \"\\n(Enter) \"; read x'",
    "on-click-right": "foot -e btop",
    "on-click-middle": "rolight stats"
  },

  "custom/temp": {
    "exec": "python3 $HOME/.config/waybar/scripts/hw.py temp",
    "return-type": "json",
    "escape": false,
    "interval": 5,
    "tooltip": true,
    "on-click": "foot -e sh -c 'watch -n 1 sensors'",
    "on-click-right": "foot -e sh -c 'sensors; printf \"\\n(Enter) \"; read x'",
    "on-click-middle": "rolight stats"
  },

  "custom/gpu": {
    "exec": "python3 $HOME/.config/waybar/scripts/hw.py gpu",
    "return-type": "json",
    "escape": false,
    "interval": 3,
    "tooltip": true,
    "on-click": "foot -e amdgpu_top",
    "on-click-right": "foot -e sh -c 'sensors | grep -iA3 amdgpu; printf \"\\n(Enter) \"; read x'",
    "on-click-middle": "rolight stats"
  },

  "custom/disk": {
    "exec": "python3 $HOME/.config/waybar/scripts/hw.py disk",
    "return-type": "json",
    "escape": false,
    "interval": 30,
    "tooltip": true,
    "on-click": "foot -e sh -c 'df -h; printf \"\\n(Enter para cerrar) \"; read x'",
    "on-click-right": "rolight stats",
    "on-click-middle": "foot -e sh -c 'df -i; printf \"\\n(Enter) \"; read x'"
  },

  "custom/vol": {
    "exec": "python3 $HOME/.config/waybar/scripts/vol.py",
    "return-type": "json",
    "escape": false,
    "interval": 1,
    "tooltip": true,
    "on-click": "foot -e pulsemixer",
    "on-click-right": "pactl set-sink-mute @DEFAULT_SINK@ toggle",
    "on-click-middle": "foot -e sh -c 'wpctl status; printf \"\\n(Enter) \"; read x'",
    "on-scroll-up": "pactl set-sink-volume @DEFAULT_SINK@ +5%",
    "on-scroll-down": "pactl set-sink-volume @DEFAULT_SINK@ -5%"
  },

  "custom/kbd": {
    "exec": "python3 $HOME/.config/waybar/scripts/kbd.py",
    "return-type": "json",
    "escape": false,
    "interval": 2,
    "tooltip": true,
    "on-click": "sh $HOME/.config/waybar/scripts/kbd-menu.sh",
    "on-click-right": "$HOME/.local/bin/qwerty-kbd-set toggle",
    "on-click-middle": "rolight actions"
  },

  "clock": {
    "interval": 60,
    "format": "<span foreground='#555555'>  ·  </span>{:%a %d %b  %H:%M}",
    "tooltip": false,
    "on-click": "rolight calendar",
    "on-click-right": "rolight time",
    "on-click-middle": "rolight calendar"
  }
}

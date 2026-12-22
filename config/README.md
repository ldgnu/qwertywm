# Configuración de la máquina (Gentoo + river + qwertywm)

Esta carpeta guarda la configuración actual de la sesión de Javi, adaptada a
Gentoo con river + qwertywm. Los archivos se copian desde el home respetando
este mapeo:

| Repo | Destino en el home |
|---|---|
| `config/qwertywm/*` | `~/.config/qwertywm/` |
| `config/river/init` | `~/.config/river/init` |
| `config/bin/*` | `~/.local/bin/` |
| `config/waybar/*` | `~/.config/waybar/` |
| `config/themes/*` | `~/.local/share/qwerty-themes/themes/tpl/` |
| `config/xdg-desktop-portal/*` | `~/.config/xdg-desktop-portal/` |

Los ejecutables de `config/bin/` deben quedar con permiso de ejecución
(`chmod +x`), al igual que `~/.config/river/init`.

## Hot-reload de la config

qwertywm vigila `~/.config/qwertywm/config` (inotify sobre el directorio, con
debounce de ~200 ms y fallback a polling si inotify no está disponible) y
cuando guardás el archivo re-sourcea la config automáticamente, sin esperar
nada. Los guardados atómicos de editores (escribir un temporal y renombrarlo)
también se detectan.

Cada recarga es **completa**: antes de re-sourcear se resetea todo lo que sale
de la config (bindings, pointer-bindings, reglas de ventanas, keyboard-layout,
input, gaps/main-*, bordes, focus-follows-cursor, xcursor, workspace-mode), así
que los binds/reglas/settings que borrás del archivo desaparecen de verdad. Las
ventanas, los workspaces y sus layouts actuales se preservan, igual que el
`default-layout` vigente (para no retargetear workspaces al recargar).

- Si la config tiene un error de sintaxis, la recarga se aborta y se mantiene
  la config anterior (se loguea el error en el log de qwertywm).
- `Super+Shift+c` (o `qwertywmctl reload-config`) fuerza una recarga manual.
- Un binario nuevo de qwertywm necesita `Super+Shift+r` (restart).

## Arranque de la sesión

La sesión se inicia con `config/bin/start-qwertywm`, que prepara el entorno
Wayland y ejecuta `dbus-run-session -- river`. River corre `~/.config/river/init`,
que aplica monitores, lanza las apps de fondo (portales incluidos), inicia
qwertywm, carga `~/.config/qwertywm/config`, levanta waybar/wallpapers y deja
corriendo los helpers (`qwertywm-helper daemon`, `swayidle`, etc.).

También se puede autostartear al loguear en una tty local desde
`~/.bash_profile`, que ejecuta `$HOME/.local/bin/start-qwertywm` cuando no hay
sesión gráfica y no existe `~/.config/qwertywm/NO_AUTOSTART`.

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
qwertywm, carga `~/.config/qwertywm/config`, aplica las views iniciales
(`1`/`11`/`1`), restaura la sesión guardada si está habilitada, arranca
`qwertywm-helper daemon`, levanta waybar/wallpapers y deja corriendo
`qwertywm-pointer-focus`, `swayidle`, etc.

Orden relevante del init: las views iniciales van **antes** de
`qwertywm-helper session restore --timeout 3`; el restore corre en primer
plano (máximo 3 s, nunca aborta el login) **antes** de `bar-start`,
`theme-borders` y `wallpaper-rotate restore`; y `qwertywm-helper daemon`
arranca **después** del restore para no persistir el estado parcial durante la
restauración.

También se puede autostartear al loguear en una tty local desde
`~/.bash_profile`, que ejecuta `$HOME/.local/bin/start-qwertywm` cuando no hay
sesión gráfica y no existe `~/.config/qwertywm/NO_AUTOSTART`.

## Restauración de sesión (issue #12)

La restauración es opt-in mediante el setting `session-restore` del core:

```sh
qwertywmctl set session-restore on   # ya está en config/qwertywm/config
qwertywmctl set session-restore off
```

Con el setting en `on`, `qwertywm-helper daemon` guarda el estado de la sesión
en:

- `~/.local/state/qwertywm/session.json` (o `$XDG_STATE_HOME/qwertywm/session.json`;
  override con `QWERTYWM_SESSION_FILE`). Se escribe de forma atómica con permisos
  `0600` (directorio `0700`), con debounce de 1.5 s y máximo 5 s, y flush final
  al recibir SIGTERM/SIGINT. Incluye outputs, workspaces visibles/layouts/params,
  ventanas (app_id, título, workspace, floating/rect, fullscreen, foco) y los
  lanzamientos (`argv`/`cwd` de `/proc/<pid>`), deduplicados por PID.

**El archivo puede contener títulos, rutas y argumentos sensibles** (URLs,
tokens pasados por CLI). No está cifrado y no se debe compartir. No se guarda
el entorno ni secretos adicionales.

### Desactivar o borrar

- `touch ~/.config/qwertywm/NO_RESTORE` — el init y el comando de restore lo
  respetan sin tocar el config.
- `QWERTYWM_NO_RESTORE=1` en el entorno del init.
- `qwertywmctl set session-restore off` — detiene el guardado (quitarlo también
  de `config/qwertywm/config` para el próximo login).
- `qwertywm-helper session clear` — borra `session.json`.
- `qwertywm-helper session show` — imprime el JSON guardado.
- `qwertywm-helper session save` — pide al daemon un guardado inmediato por el
  socket del helper.
- `qwertywm-helper session restore [--timeout 3s] [--dry-run] [--force]` —
  restaura manualmente; `--dry-run` imprime el plan sin lanzar ni mutar nada.
  El timeout se clampea a 8 s como máximo.

Si una app no aparece dentro del timeout, se registra como `unmatched` en
`~/.cache/qwertywm/session-restore.log` (truncado en cada corrida) y se sigue.
No se restauran diálogos hijos (`parent != 0`), XWayland, ni procesos del
WM/helper; el `session.json` se rechaza si no pertenece al uid actual, es
symlink, supera 1 MiB o está corrupto.

### Fallback de apps

`config/qwertywm/session-apps.json` (copiar a `~/.config/qwertywm/`) permite
definir `apps` (`app_id` → `argv` o glob) para ventanas cuyo proceso ya no
estaba vivo al guardar, y `deny` adicional (además de la lista por defecto:
`swaylock`, `XWayland`, `gcr-prompter`, `mako`, `qwertywm`, `qwertywm-helper`,
`river`). Si no hay argv de `/proc` ni entrada en el mapa, la ventana se guarda
para workspace/layout pero no se relanza. Los `argv` se ejecutan sin shell y
con el `cwd` guardado (o `$HOME` si no existe).

Limitaciones v1: no se restaura estado interno de apps (pestañas, buffers,
scrollback), ni el árbol exacto de splits/pesos, ni apps XWayland.

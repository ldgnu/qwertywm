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

### Bordes y tema activo

El reset de cada recarga también devuelve los colores de borde a default, así
que `config/qwertywm/config` no fija colores: después de `border-width 2` y
`smart-borders on` llama a `$bin/theme-borders --go`, que aplica la paleta del
tema activo (`~/.local/state/themes/current`) a focused/unfocused/urgent. Como
el bloque corre en cada sourceo, los bordes siguen al tema tras un hot-reload,
`Super+Shift+c` o `Super+Shift+t`/`theme-cycle`; si falla o no hay tema, el
fallback silencioso (`|| true`) deja seguir la carga de la config.

### GTK e iconos del tema

`theme-apply` (config/bin/theme-apply) también renderiza
`~/.config/gtk-3.0/gtk.css` y `~/.config/gtk-4.0/gtk.css` con la paleta del
tema activo (colores, radios `x_gtk_radius`, `-gtk-icon-style: symbolic`) y
suma ambos archivos al backup/rollback y a `last-apply.json`. `--no-gtk` los
saltea. Las apps GTK ya abiertas necesitan reiniciarse para tomar el CSS
nuevo. El tint de iconos de Rolight lo hace `~/.local/share/rolight/local.py`
(lee el `accent` de `~/.local/share/qwerty-themes/themes/palette/<tema>.conf`)
y requiere relanzar Rolight tras cambiar de tema; los iconos se normalizan a
canvas 32x32 RGBA (contenido 28x28 + 2px padding). La tipografía de Rolight
(`x_rolight_font`) se aplica a todo el texto/controles del panel con fallback
`"Share Tech Mono", "DejaVu Sans Mono", monospace` (matrix cae a Share Tech
Mono sin Terminus) y `.glyph` conserva `JetBrainsMono Nerd Font`.
Los temas OpenCode generados validan colores `#rrggbb` (sin `##` ni refs
`$...`); tras regenerarlos hay que recargar/`/themes` o reiniciar la TUI.
Waybar usa base 12px con `"height": 26`. `theme-apply` también cubre mpv,
bat, wofi, tmux, Obsidian y fzf (flags
`--no-mpv`, `--no-bat`, `--no-wofi`, `--no-tmux`, `--no-obsidian`); wmenu lee
la paleta activa en cada apertura. Los archivos parcialmente mergeados
(`herdr/config.toml`, `btop.conf`, `mpv.conf`, `bat/config`, `tmux.conf`,
Obsidian `appearance.json`, `opencode/cli.json`) preservan contenido ajeno y
no bloquean por deriva; los render puros sí (exit 3 salvo `--force`).
`theme-cycle` notifica por `notify-send` si el apply falla. Detalle y tabla de
cobertura por app en `~/Proyectos/qwerty-themes/themes/README.md`.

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

## Reinicio rápido del WM (issue #20)

`Super+Shift+r` ejecuta `qwertywm-helper restart` (en
`config/qwertywm/config`), que reinicia el proceso `qwertywm` cargando el
binario instalado sin relogear ni reiniciar waybar/helper daemon. Las ventanas
siguen vivas en river y el WM nuevo las adopta; el comando reaplica los
workspaces visibles por output, layouts/params, ventanas ocultas, floating con
su rect, fullscreen y foco usando `restore-workspace`/`restore-window` y
correlacionando cada ventana por su `identifier` de river v4 (fallback
`app_id`+título/PID). `Super+Shift+c` sigue siendo `qwertywmctl reload-config`.

Detalles:

- Toma el snapshot con `get state`, lo guarda temporalmente en
  `$XDG_RUNTIME_DIR/qwertywm-restart-<pid>.json` (`0600`; se borra al terminar,
  y si el proceso muere de forma anormal queda como diagnóstico para
  inspeccionar/borrar a mano), valida primero que haya un binario `qwertywm`
  ejecutable (`QWERTYWM_BIN`, `PATH`, exe del WM actual, `/usr/local/bin`
  como fallback) sin matar el WM viejo si no hay candidatos, mata el
  `qwertywm` de esta sesión (`SIGTERM`, `SIGKILL` tras 2 s), lanza el binario
  nuevo desacoplado con `-config`, y espera el socket (hasta 3 s), el marker
  `$XDG_RUNTIME_DIR/qwertywm-config.ready` que escribe qwertywm al terminar
  de sourcear la config (hasta `min(3s, --timeout)`; si no aparece avisa y
  sigue) y las ventanas (hasta `--timeout`, default 5 s). Recién después
  aplica `restore-workspace`/`restore-window`, así la carga async de config
  no pisa layouts restaurados. Si un candidato lanzado no abre el socket en
  su ventana se termina (`SIGTERM`/`SIGKILL`) y se prueba el siguiente.
- Usa flock en `$XDG_RUNTIME_DIR/qwertywm-restart.lock` para evitar reinicios
  concurrentes y mantiene el lock de restore (`qwertywm-restore.lock`) durante
  el proceso para que el daemon postergue `session.json` hasta tener estado
  consistente.
- Log/summary en `~/.cache/qwertywm/restart.log` y stdout
  (`restart ok: ventanas restauradas N/M en Xms`); el log del WM nuevo va a
  `~/.cache/qwertywm/qwertywm.log`. Si algo falla intenta el binario de respaldo,
  avisa con `notify-send` si está disponible y sale con error legible.
- Overrides útiles: `QWERTYWM_BIN`, `QWERTYWM_CONFIG`, `QWERTYWM_CONFIG_READY`,
  `QWERTYWM_RESTART_LOG`, `QWERTYWM_LOG`, `QWERTYWM_RESTART_LOCK`,
  `QWERTYWM_RESTART_SNAPSHOT` y `QWERTYWM_RESTORE_LOCK`.

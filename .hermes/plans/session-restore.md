# Plan: Restauración de sesión (issue #12) — tipo GNOME/KDE en qwertywm

> Estado: plan listo para revisión. Repo: `/home/ldgnu/Proyectos/qwertywm`.
> Entorno objetivo: Gentoo / OpenRC / river 0.5.2, sin systemd, Wayland puro.
> Restricciones del proyecto: Go puro, sin cgo, sin dependencias externas.

## 1. Objetivo y alcance

Al reiniciar sesión (logout/login o reboot), reabrir automáticamente:

- Los **outputs** con su workspace visible y el **layout** de cada workspace.
- Las **ventanas** que había: app, workspace, output, flotante/rect, fullscreen,
  foco.
- Las **apps**: relanzarlas con su argv y cwd reales, una sola vez por proceso
  aunque tengan varias ventanas.

Requisito de experiencia: las ventanas deben empezar a aparecer **antes de que
se muestre el escritorio** (barra, fondos/wallpaper). No debe bloquear el login:
espera máxima acotada (3 s por defecto), y si una app no aparece se continúa.

Fuera de alcance v1: estado interno de apps (pestañas, buffers, contraseñas),
scrollback, árbol de splits con pesos exactos, restauración de apps XWayland,
archivos abiertos que el argv original no incluya.

## 2. Investigación del código actual (resumen)

- **Protocolo river** (`protocol/river-window-management-v1.xml`):
  - `river_window_v1.unreliable_pid` (since=2) y `identifier` (since=4) existen.
  - `protocols/river/river.go` ya genera `OnUnreliablePid func(int32)` y
    `OnIdentifier func(string)` (líneas ~316-323, 687, 708).
  - **`bridge/bridge.go` no los escucha**: `addWindow` (línea 347) solo cablea
    `OnClosed`, `OnAppId`, `OnTitle`, `OnParent`, `OnDimensionsHint`,
    `OnDimensions`, `OnDecorationHint`, requests de fullscreen/pointer.
- **Modelo/snapshot** (`core/model.go`, `core/snapshot.go`):
  - `Window` tiene `AppID`, `Title`, `Parent`, `Workspace`, `Floating`,
    `FloatRect`, `FullscreenOn`, `ActualW/H`, hints.
  - `WindowSnapshot` expone `app_id`, `title`, `workspace`, `floating`,
    `fullscreen`, `parent`, `x/y/width/height`, `visible`, `focused`; **no**
    `pid` ni `identifier`.
  - `WorkspaceSnapshot` expone `name`, `output`, `visible`, `layout`, `params`,
    `windows`, `focus`, `floating`, `tree`.
  - `OutputSnapshot` expone `name`, geometría, `workspace`, `focused`, `usable`.
- **Comandos** (`core/command.go`): tabla única `commands`, `Dispatch`.
  - Existentes útiles: `view`, `send`, `layout`, `set-layout`, `focus-output`,
    `send-to-output`, `toggle-float`, `toggle-fullscreen`, `layout`, `rule`,
    `set`, `spawn`, `get state|outputs|windows|workspaces|settings`.
  - Todos los comandos de ventana operan sobre la **ventana enfocada**
    (`focusedWorkspace()`/target); no hay comando para mover/floatear/rect
    una ventana por ID. `spawn` ejecuta `/bin/sh -c` vía bridge.
- **Bridge spawn** (`bridge/input.go:183`): `exec.Command("/bin/sh","-c",line)`
  con `cmd.Start()` y `go cmd.Wait()`. Sirve para `spawn`, pero para restore
  conviene `exec.Command(argv[0], argv[1:]...)` sin shell (ver 3.4).
- **Helper** (`internal/helper/`):
  - `daemon.go`: un proceso daemon, subscribe único a qwertywm (`applyState`
    en línea 257 actualiza cache y publica a helper/i3/hotplug), socket helper
    JSON-lines, i3-ipc, hotplug. `Close()` cierra listeners.
  - `state.go`: `State` solo parsea `mode`, `focused_output`, `settings`
    (`focus_follows_cursor`), `outputs`, `workspaces` (con `windows` como
    `[]json.RawMessage`). **No parsea ventanas top-level ni layouts/params**;
    hay que extenderlo.
  - `cmd/qwertywm-helper/main.go`: submodos por `argv[1]` o basename
    (`daemon`, `layout`, `ws`, `monitors`); `runDaemon` atiende SIGTERM/SIGINT
    y llama `d.Close()`.
- **Init** (`config/river/init`): orden actual: monitores → daemons de fondo →
  `qwertywm` → wait-for-socket → source config → helper daemon → bar-start →
  theme-borders → sleep 0.6 → wallpaper-rotate restore → views iniciales
  (`ws view 1`, `11`, `1`) → pointer-focus → swayidle.
  - `bar-start` espera hasta 1 s el socket swayipc (que crea `qwertywm-helper
    daemon`); por eso hoy el daemon arranca antes de bar-start.
  - `wallpaper-rotate restore` aplica fondos con `swaybg`/similar; es lo que
    hoy "abre el escritorio" visualmente.
- **Config** (`config/qwertywm/config`): usa `qwertywmctl set ...`, `rule add`
  (ej. `mpv workspace 4`, floats), binds. `config/qwertywm/monitors.json` define
  monitores (`HDMI-A-1`, `DP-3`).
- **IPC**: `qwertywmctl` / `ipc.Request{Command}`; helper usa `IPCClient`
  persistente y `SendCommand` de corta vida.

## 3. Decisiones de diseño

### 3.1 Qué persistir y dónde

**Archivo**: `$XDG_STATE_HOME/qwertywm/session.json` (default
`~/.local/state/qwertywm/session.json`; el init ya crea `~/.local/state`).
Override por env `QWERTYWM_SESSION_FILE` (tests y CLI).

- Dueño: el **daemon helper** (ve cada `state` por su subscribe único).
- Escritura **atómica**: escribir en `session.json.tmp.<pid>` en el mismo
  directorio (modo 0600, `os.OpenFile` con `O_WRONLY|O_CREATE|O_EXCL`), opcional
  `Sync()`, `Rename` sobre `session.json`; directorio 0700.
- **Debounced**: 1.5 s tras el último cambio de estado, con **max-wait 5 s**
  para que títulos que cambian seguido (browser/mpv) no posterguen infinito.
  Se compara un hash/fingerprint del contenido normalizado; si no cambió, no
  se escribe.
- **Al salir**: `Daemon.Close()` (SIGTERM/SIGINT en `runDaemon`) hace un flush
  final sincrónico si hay cambios pendientes y el guardado está habilitado.
  Un SIGKILL/reboot pierde a lo sumo 1.5-5 s de cambios (aceptable).
- **Durante restore no se guarda**: en `init` el daemon arranca **después** de
  que termina `session restore`, para no pisar `session.json` con el estado
  parcial (ver 3.2). Además el archivo tiene lock `flock` para evitar dos
  restores concurrentes.
- `qwertywm-helper session save` fuerza guardado inmediato (útil para tests y
  shutdown scripts); `session show` imprime el JSON; `session clear` borra.

**Esquema** (`version: 1`; validar versión y límites al leer):

```json
{
  "version": 1,
  "saved_at": "2026-12-19T12:00:00Z",
  "uid": 1000,
  "hostname": "gentoobox",
  "mode": "independent",
  "focused_output": "HDMI-A-1",
  "outputs": [
    {"name": "HDMI-A-1", "workspace": "2", "width": 1920, "height": 1080}
  ],
  "workspaces": [
    {"name": "2", "output": "HDMI-A-1", "visible": true,
     "layout": "fibonacci",
     "params": {"main_ratio": 0.6, "main_count": 1, "main_location": "left"}}
  ],
  "launches": [
    {"id": 0, "argv": ["zen"], "cwd": "/home/ldgnu", "exe": "/usr/bin/zen",
     "pid": 4321, "starttime": 123456, "app_id": "zen", "window_count": 2},
    {"id": 1, "argv": ["kitty"], "cwd": "/home/ldgnu", "exe": "/usr/bin/kitty",
     "pid": 4400, "starttime": 123500, "app_id": "kitty", "window_count": 1}
  ],
  "windows": [
    {"order": 0, "app_id": "zen", "title": "Inbox", "workspace": "2",
     "output": "HDMI-A-1", "floating": false, "fullscreen": false,
     "focused": true, "launch_id": 0, "pid": 4321, "identifier": "abc123"},
    {"order": 1, "app_id": "kitty", "title": "~/Proyectos",
     "workspace": "1", "output": "HDMI-A-1", "floating": true,
     "rect": {"x": 200, "y": 150, "w": 900, "h": 600},
     "focused": false, "launch_id": 1, "pid": 4400, "identifier": "abc124"}
  ]
}
```

Notas:
- `identifier` es único dentro de una sesión river, **no** estable entre
  reinicios; se guarda para dedupe/correlación intra-sesión y diagnóstico, no
  como clave de matching entre sesiones.
- `pid`/`starttime` se guardan para trazabilidad y para verificar que el
  `/proc` leído corresponde al proceso (evitar reuso de PID).
- `argv` es **array de strings** (nunca un string shell). `cwd` es ruta
  absoluta; `exe` es el readlink de `/proc/<pid>/exe` (informativo).
- Límites al escribir y al leer (anti-abuso/corrupción): `windows` ≤ 64,
  `launches` ≤ 64, `argv` ≤ 64 elementos, cada arg ≤ 4096 bytes, `cwd` ≤ 4096,
  `app_id` ≤ 256, `title` ≤ 1024, `workspace`/`output` ≤ 128, `identifier` ≤ 64,
  string total del archivo ≤ 1 MiB. Fechas/uid/hostname son informativos.
- Solo se guardan ventanas de **toplevel** actuales del snapshot (las que ya
  están en `state.windows`); no se guardan workspaces vacíos salvo su layout si
  están visibles en algún output.

**Captura del comando de lanzamiento**:

- Para cada ventana con `pid > 0` (de `unreliable_pid`), mientras el proceso
  vive:
  - `/proc/<pid>/cmdline` → split por `\x00`, ignorar trailing vacío. Si queda
    vacío o el proceso es zombie/kernel thread → sin argv.
  - `/proc/<pid>/cwd` → `os.Readlink` (puede fallar por permisos; fallback
    `$HOME` o vacío).
  - `/proc/<pid>/exe` → `os.Readlink` (informativo; puede tener " (deleted)").
  - `/proc/<pid>/stat` campo 22 (`starttime`) para cachear e identificar
    proceso; si no legible, `starttime=0`.
- **Cache por PID+starttime** en el daemon; se refresca si el proceso cambió o
  si el argv guardado está vacío.
- **Dedupe de procesos**: agrupar ventanas por `pid` (o si dos procesos son
  padre/hijo del mismo wrapper, por `argv+cwd` cuando el hijo es simple fork:
  buscar solo si hace falta; v1: por `pid`). Cada grupo genera **un** `launch`
  con `window_count`; las ventanas referencian `launch_id`. Varias ventanas de
  Zen (mismo PID) o de un solo kitty → un solo spawn. `unreliable_pid` en river
  es el PID del creador; si es un wrapper que hace fork y el hijo es quien mapea
  (ej. flatpak/script), el PID puede ser el del wrapper: se guarda su
  `argv+cwd`, que al re-ejecutarse relanza la app (comportamiento deseado).
- **Fallback configurable**: `~/.config/qwertywm/session-apps.json` (opcional;
  en el repo se provee ejemplo en `config/qwertywm/session-apps.json`):

  ```json
  {
    "apps": {
      "kitty": ["kitty"],
      "org.mozilla.zen": ["zen"],
      "mpv": ["mpv"]
    },
    "deny": ["qwertywm-helper", "XWayland", "gcr-prompter", "swaylock"]
  }
  ```

  - Si no hay argv de `/proc` (proceso muerto al guardar, `cmdline` vacío,
    `/proc` ilegible) se usa el mapa `apps` por `app_id` exacto o glob simple;
    si no hay entrada, la ventana se guarda igual (para workspace/layout) pero
    **no se relanza** (se omitirá su ventana; se loguea).
  - Se evalúa `.desktop` como mejora futura (requiere parsear `Exec=` y field
    codes); **no** en v1 para no sumar parser/riesgo.
  - Wrappers raros (node/electron/python/sh) se guardan tal cual su argv; no se
    intenta adivinar. Si el proceso murió antes del guardado, solo fallback.
  - Si el argv es demasiado largo o inválido (vacío, NUL embebido), se descarta
    y se usa fallback.

**Filtros (qué no se guarda / no se restaura)**:

- `Parent != 0` (diálogos/popups/transients hijos).
- `app_id == ""`.
- Proceso dueño igual al WM/helper o cuyo `exe`/comm sea
  `qwertywm`, `qwertywm-helper`, `river` (indicado por PID del helper
  actual y por basename de exe).
- `app_id` o exe en `deny` (default: `swaylock`, `XWayland`, `gcr-prompter`,
  `mako`… configurable; los `.desktop` de portals rara vez mapean toplevel).
- XWayland: si `exe` es `Xwayland` o `app_id` empieza con `XWayland`, **no**
  se restaura (se guarda solo como diagnóstico o se omite; decisión: omitir).
- Ventanas con `title` vacío: **se permiten** si tienen `app_id`, usando
  `app_id` para matching (títulos llegan tarde).
- Workspaces/outputs que no existen al restaurar: se reasignan al output
  enfocado/primero (ver 3.3).
- Límite total de ventanas restaurables: primeras 64 por orden estable; el
  resto se descarta logueando.

### 3.2 Cuándo restaurar e integración con `config/river/init`

**Quién restaura**: comando de un solo tiro
`qwertywm-helper session restore [--timeout 3s] [--dry-run] [--force]`,
ejecutado en **foreground** por `init` con timeout estricto. No es un daemon
aparte; crea ventanas con `os/exec` directo y usa IPC de qwertywm para
consultar estado y aplicar comandos. El daemon helper (persistencia) arranca
después.

**Chequeos de habilitación** (en este orden, ninguno bloquea):

1. ¿Existe `~/.config/qwertywm/NO_RESTORE` (o
   `$XDG_CONFIG_HOME/qwertywm/NO_RESTORE`)? → salir 0 sin hacer nada.
2. ¿Env `QWERTYWM_NO_RESTORE=1`? (el init lo propaga si se lanzó con flag) →
   salir 0.
3. Leer setting `session-restore` desde qwertywm (`qwertywmctl get settings` vía
   IPC, campo `settings.session_restore`). Si está `off` → salir 0.
   Default del core: **off** (opt-in). En `config/qwertywm/config` se agrega
   `qwertywmctl set session-restore on` para habilitarlo en este setup.
4. ¿Existe y es válido `session.json` (dueño = uid actual, versión 1, JSON
   válido, ≤1 MiB)? Si no/está corrupto → log y salir 0 (no abortar login).

**Orden nuevo de `config/river/init`** (cambio clave):

```sh
# ... exports, mkdir, monitors apply, daemons de fondo igual que hoy ...

qwertywm >"$HOME/.cache/qwertywm/qwertywm.log" 2>&1 &
qwertywmctl wait-for-socket 10
. "$HOME/.config/qwertywm/config"
printf 'latam\n' > "$HOME/.cache/qwertywm/kbd"

# Views iniciales por defecto ANTES de restore (si no hay sesión, quedan estas)
"$HOME/.local/bin/qwertywm-ws" view 1
"$HOME/.local/bin/qwertywm-ws" view 11
"$HOME/.local/bin/qwertywm-ws" view 1

# Restaurar sesión: acotado a <=3s, en primer plano, antes de barra/fondos.
if [ -z "$QWERTYWM_NO_RESTORE" ] && [ ! -e "$HOME/.config/qwertywm/NO_RESTORE" ]; then
    qwertywm-helper session restore --timeout 3 >/dev/null 2>&1
fi

# Helper único: arranca después de restore para no persistir estado parcial
qwertywm-helper daemon >/dev/null 2>&1 &

# Waybar (espera swayipc del daemon) y bordes del tema
"$HOME/.local/bin/bar-start" >/dev/null 2>&1 &
"$HOME/.local/bin/theme-borders" --go >/dev/null 2>&1 &

# Wallpaper: recién cuando restore terminó (o expiró su timeout)
sleep 0.6
"$HOME/.local/bin/wallpaper-rotate" restore >/dev/null 2>&1 &

"$HOME/.local/bin/qwertywm-pointer-focus" >/dev/null 2>&1 &
swayidle ... &
```

Decisiones y motivos:
- **Antes de los fondos**: `wallpaper-rotate restore` y `bar-start` van
  **después** de restore. Durante restore la pantalla queda negra (river no
  pinta fondo); es el comportamiento aceptable ("antes de abrir el escritorio y
  ver los fondos"). No se oculta/relanza wallpaper dinámicamente: simplemente
  se posterga su arranque.
- **Views iniciales** se mueven antes de restore para no pisar las visibles
  restauradas. Si la sesión tiene outputs visibles, `restore` aplica
  `restore-workspace` con `visible` y `focus-output` guardado.
- **Daemon después de restore**: garantiza que el cache inicial del daemon ya
  sea el estado post-restore y que no se escriba `session.json` durante el
  proceso. `bar-start` espera hasta 1 s el swayipc; el daemon arranca
  inmediatamente antes, igual que hoy.
- **Presupuesto de tiempo**: `--timeout 3s` (máximo permitido 8s; >8s se
  clampea). El CLI mide el deadline global desde el arranque; el lanzamiento de
  procesos y el polling (cada 100-150 ms) comparten ese deadline. Al expirar:
  no mata procesos ya lanzados, no reintenta; las ventanas que aparezcan tarde
  quedan donde river las ponga. Todo el comando debe salir en ~timeout + 200ms
  como máximo (spawns son no bloqueantes, sin `Wait()` síncrono).
- **Si una app no aparece** en el timeout: se loguea `unmatched` y se sigue.
- **Apps ya abiertas**: al inicio del restore se lee el snapshot actual; las
  ventanas existentes se usan para satisfacer entradas guardadas y **no** se
  relanza su launch si ya están todas representadas (evita duplicar si el
  usuario corre restore manualmente o una app se autolanzó).
- **Fallos de spawn**: `exec.Command` error (no existe, EACCES, cwd inválido)
  se loguea y se continúa con las demás; cwd inexistente → usar `$HOME`.
- **Log**: `~/.cache/qwertywm/session-restore.log` (truncado en cada corrida)
  con decisiones: outputs reasignados, launches lanzados (pid), matches,
  timeouts, errores. `--dry-run` imprime el plan y no lanza ni muta nada.

### 3.3 Recuperación y correlación de ventanas

**Planner puro** (`PlanRestore(session, currentState, env) Plan`), sin efectos:

1. Validar sesión y filtrar entradas no restaurables.
2. Construir mapa de ventanas actuales (`id_snapshot`) y marcar las que
   satisfacen entradas guardadas por `app_id` + (`title` exacto si no vacío) +
   workspace si coincide; nunca reutilizar una ventana actual para dos
   entradas.
3. **Outputs/workspaces**:
   - Para cada output guardado que exista hoy: planear
     `restore-workspace <output> <workspace> <layout> [params]` (setea layout y
     params y hace visible ese workspace en ese output).
   - Si el output guardado no existe (monitor desenchufado): reasignar sus
     workspaces al output actual que corresponda (primero el enfocado, luego el
     de nombre más parecido/primero) o dejarlos accesibles sin visible; log.
   - Outputs actuales que no estaban en la sesión: conservan su view por
     defecto (1/11).
   - Luego planear `focus-output <saved.focused_output>` si existe.
4. **Launches**: agrupar por `launch_id`; omitir launches cuyas ventanas ya
   están todas satisfechas por ventanas actuales; ordenar por primera aparición
   (orden de la sesión guardada). Cada launch se lanza **una vez**.
5. **Expectativas**: lista ordenada de entradas pendientes con `launch_id`,
   `app_id`, `title`, `workspace`, `output`, flags, rect, `focus`. Límite ya
   aplicado.

**Executor** (`RunRestore(plan, deps)`), con `deps` inyectables (`Spawn`,
`GetState`, `Command`, `Now/Sleep`, `Log`, `Proc`) para tests:

1. Aplicar primero los comandos de workspaces/outputs/foco (sin ventanas aún).
2. Lanzar cada launch con `exec.Command(argv[0], argv[1:]...)`:
   - `cmd.Dir = cwd` si existe y es directorio, si no `$HOME`; `cmd.Env =
     os.Environ()` (hereda `WAYLAND_DISPLAY`, `XDG_RUNTIME_DIR`, `DISPLAY`, etc.);
     `Stdin=nil`, `Stdout/Stderr` a `/dev/null` o al log de restore (archivo,
     nunca a la terminal del init); `SysProcAttr{Setsid: true}` para desacoplar
     del proceso restore; `Start()` y **no** `Wait()` (reaper: goroutine
     `cmd.Wait()` para evitar zombies mientras el restore viva; al salir el
     proceso queda adoptado).
   - Registrar `spawned_pid` por launch.
   - Si `argv` está vacío o falla `Start()`: log, continuar.
3. Bucle de polling hasta deadline:
   - `get state` (IPC) → snapshot.
   - Candidatos = ventanas nuevas (ID no visto en el snapshot inicial y no
     matched aún), filtrando las de denylist.
   - **Correlación** para cada candidato (orden de llegada estable por ID):
     1. **Por proceso**: `pid` de la ventana == `spawned_pid` del launch o
        descendiente (leer `/proc/<pid>/stat` ppid subiendo hasta 4 niveles, o
        `/proc/<pid>/stat` de la ventana y caminar ppids; cachear por poll).
        Si coincide con expectativas de ese launch, matchear la primera
        pendiente de ese launch (preferir título exacto/normalizado si hay
        varias).
     2. **Por identidad**: `app_id` exacto y `title` igual (si la guardada no
        era vacía); si no, `title` prefijo/comienza igual (títulos como
        `"~/x — kitty"`).
     3. **Fallback**: `app_id` exacto, entrada pendiente más antigua (FIFO).
        Esto maneja varios kitty del mismo app_id y ventanas de Zen que abre
        su propia sesión; también permite adoptar ventanas de un launch que no
        reporta PID confiable.
   - Para cada match: ejecutar
     `restore-window <live_id> workspace <ws> [floating <x> <y> <w> <h>] [fullscreen] [focus]`
     (ver 4.1). El workspace se resuelve primero: si la ventana ya está en el
     workspace correcto, el comando es no-op para eso. Aplicar `focus` solo a
     la entrada guardada con `focused: true` y al final (no robar foco durante
     el restore; evitar parpadeo). Se marca matched y se elimina de pendientes.
   - Si no hay pendientes o pasó el deadline: terminar.
4. **No duplicar**: ventanas iniciales nunca se matchean como nuevas; una
   ventana no se matchea dos veces; si el snapshot ya contiene ventanas que
   corresponden a entradas (caso restore manual), se aplican los `restore-window`
   a esas ventanas existentes directamente durante la fase 1 (sin respawn).
5. **Varias instancias del mismo app_id**: cada kitty normalmente es un
   proceso/PID distinto → un launch cada uno, matching por PID/descendiente;
   si el PID no sirve, FIFO por `app_id`. No se fusionan ventanas de distintos
   launches.
6. **El usuario sigue usando la PC**: el restore dura ≤3 s y no captura teclado
   ni foco global salvo el `focus` final; todos los comandos apuntan a IDs
   específicos. Si el usuario abre/mueve algo durante esos 3 s, puede ser
   reubicado solo si coincide con una expectativa pendiente (ventana creada por
   un launch nuestro o mismo app_id); para reducir ese riesgo, el matching por
   `app_id` fallback solo considera ventanas cuyo PID sea el launch spawneado o
   descendiente cuando hay PIDs disponibles, y el fallback puro se usa únicamente
   en el primer poll tras un launch sin PID (y solo con ventanas nuevas).
7. **Anti-loop**: restore es one-shot (lo invoca `init` una vez), no reintenta
   lanzamientos fallidos, no mata procesos, no se auto-relanza. `--force` solo
   ignora la marca de "ya restaurado en este boot" si se agrega; v1 no la
   necesita porque `init` corre una vez por sesión, pero se agrega lockfile
   `$XDG_RUNTIME_DIR/qwertywm-restore.lock` (`flock`) para impedir ejecuciones
   concurrentes. Un `flock` fallido → salir 0.
8. Tras restore, el daemon arranca y a los 1.5 s (o antes) empieza a persistir
   el estado real (incluyendo ventanas que no se pudieron restaurar).

### 3.4 Opt-in, desactivación y seguridad

- **Opt-in**: setting `session-restore on|off` en core (`set`), default `off`.
  `config/qwertywm/config` incluye `qwertywmctl set session-restore on`.
  - El daemon solo persiste si `state.settings.session_restore == true`.
  - El restore CLI consulta `get settings`; si `off`, sale sin hacer nada.
  - Cambiarlo en caliente afecta al daemon en la próxima actualización de
    estado; para persistir el cambio hay que editar el config (documentado).
- **Desactivación rápida**:
  - Crear `~/.config/qwertywm/NO_RESTORE` (el init y el CLI lo respetan).
  - `QWERTYWM_NO_RESTORE=1` en el entorno del init.
  - `qwertywmctl set session-restore off` (detiene el guardado; para el próximo
    login quitarlo del config).
  - `qwertywm-helper session clear` borra `session.json`.
- **Riesgo de ejecución de comandos**: `session.json` contiene argv de la
  propia sesión del usuario. Mitigaciones:
  - Archivo/directorio 0600/0700, verificación de dueño (`stat.Uid ==
    os.Getuid()`) antes de leer; rechazar symlinks (`O_NOFOLLOW` / Lstat) y
    archivos de más de 1 MiB.
  - `argv` se ejecuta **sin shell** (`exec.Command(argv[0], args...)`), nunca
    concatenado; cada arg se valida sin NUL y con límites de longitud. Esto
    elimina inyección por títulos/app_id (que no se usan en el comando).
  - `cwd` solo `cmd.Dir`; si no es directorio existente, `$HOME`. No se permiten
    rutas con NUL.
  - No se restaura si el archivo no es del usuario actual; no se sigue symlink.
  - El fallback `session-apps.json` es del usuario (mismo control de permisos
    recomendado 0600; si falta se ignora).
  - No se restauran ventanas con `Parent != 0` ni procesos del WM/helper.
  - Documentar que `session.json` puede contener títulos/rutas/argumentos
    sensibles (certificados, URLs, tokens en CLI): borrarlo con `session clear`
    o `NO_RESTORE`, y no compartirlo. No se guarda entorno (`cmd.Env`) ni
    secretos extra.
  - Rechazar entradas con `app_id`/argv vacíos, longitudes excesivas, o más de
    64 ventanas/launches.
- **Logout normal vs reboot/crash**:
  - Logout normal: el daemon recibe SIGTERM y hace flush final.
  - Reboot/crash: se usa el último guardado debounced (≤1.5-5 s de antigüedad).
  - No se distingue "clean" vs "crash" para restaurar: siempre se restaura si
    hay archivo y el setting está on. Hard power loss puede perder los últimos
    cambios (limitación documentada).
- **Sin systemd**: todo se apoya en el init de river y `~/.local/state`; no hay
  unidades ni D-Bus.

### 3.5 Modelo de datos y validación (resumen)

- `internal/helper/session.go`: structs `Session`, `SessionOutput`,
  `SessionWorkspace`, `SessionWindow`, `Launch`, `Rect`; `Version = 1`.
  `Validate()` y `Normalize()` (clamp/truncate conservador o rechazar; decisión:
  **rechazar** entradas inválidas individualmente y loguear, nunca confiar en
  límites implícitos). `MarshalNoEscape` / `json.MarshalIndent` + newline.
- Lectura tolerante: archivo corrupto/JSON inválido/versión desconocida/uid
  distinto → error controlado, se ignora restore y el daemon lo sobrescribirá
  en el próximo guardado válido.
- Escritura atómica + `os.Chmod(path, 0600)`.

## 4. Cambios por componente

### 4.1 `core/`

1. **`core/model.go`**:
   - `Window`: agregar `PID int` y `Identifier string`.
   - Métodos: `WindowPID(id WindowID, pid int)`, `WindowIdentifier(id
     WindowID, ident string)` (marcan changed? no afectan layout; no hace falta
     `markChanged`, igual que AppID/Title; ver `WindowAppID` para patrón).
   - Setting `SessionRestore bool` en `Model` (default false); métodos
     `SetSessionRestore(bool)` si sigue el patrón de `set`.
2. **`core/snapshot.go`**:
   - `WindowSnapshot`: `PID int \`json:"pid,omitempty"\``, `Identifier string
     \`json:"identifier,omitempty"\``.
   - `SettingsSnapshot`: `SessionRestore bool \`json:"session_restore"\``.
   - No romper nombres existentes (el comentario del archivo pide cuidado).
3. **`core/command.go`**:
   - `set session-restore on|off` en `cmdSet` (grupo settings) + test de
     `get settings`.
   - Nuevos comandos en grupo `session` (nuevo archivo
     `core/sessioncmd.go`, registrados en la tabla `commands`):
     - `restore-workspace <output> <workspace> <layout> [main-ratio=<f>]
       [main-count=<n>] [main-location=<loc>]`: crea/obtiene workspace (semántica
       `ResolveWorkspace`/`ensureWorkspace`), valida layout con
       `ValidLayout`, clampa params con `Clamp()`, y si `output != "-"` y el
       output existe, lo hace visible en ese output (equivalente a la lógica de
       `view` sobre un output específico, sin cambiar el foco salvo que el
       output no tenga workspace). `markChanged()`.
     - `restore-window <window-id> [workspace <ws>] [floating <x> <y> <w> <h> |
       tiled] [fullscreen on|off] [focus]`: valida que el ID exista; mueve la
       ventana al workspace con la lógica existente de `MoveWindowToWorkspace`
       (por ID, no por foco); si `floating`, aplica `setFloating(w,true)` y fija
       `FloatRect` validando `w>0,h>0`, `x/y` en rango razonable (p. ej.
       `-32768..32768`, `w/h <= 16384`) y `ClampToOutput`/lo que use el modelo
       para floats; si `tiled`, `setFloating(w,false)`; fullscreen: aplicar
       mismo camino que `WindowFullscreenRequested`/`toggle` sobre el output
       visible del workspace (respetar `FullscreenOn`); `focus`: enfocar
       ventana/workspace correspondiente (solo si está visible o mover foco de
       output al output del workspace). No hace nada si el ID ya no existe
       (error de usuario `cmdErrf("no such window ...")`, que el helper ignora
       y loguea).
     - `window <id>` / `focus-window` **no** se agregan; con `restore-window
       ... focus` y `restore-workspace` alcanza.
   - Evaluar en implementación si `restore-workspace` necesita tocar
     `Workspace.Visible`/`Output.Workspace` directamente; usar métodos
     existentes para mantener invariantes (correr `go test ./core` y los
     property tests).
4. **Tests**: nuevos `core/sessioncmd_test.go` + ampliaciones de
   `model_test.go`/`snapshot` y `setusage_test.go`/`help_test.go` si verifican
   grupos.

### 4.2 `bridge/`

1. **`bridge/bridge.go`** `addWindow`:
   ```go
   w.OnUnreliablePid = func(pid int32) { b.model.WindowPID(ws.id, int(pid)) }
   w.OnIdentifier = func(ident string) { b.model.WindowIdentifier(ws.id, ident) }
   ```
   Verificar que el binding de `river.WindowV1` negocie la versión 4 para
   recibir `identifier` (si el protocolo generado no lo hace, subir la versión
   pedida en `protocols/river/river.go` / `bridge/bridge.go`, con test de que
   `unreliable_pid` e `identifier` llegan). `unreliable_pid` viene desde v2.
2. No se agregan decisiones de política en bridge; `restore-*` son core puro.
3. **Tests**: `bridge/bridge_test.go` / `fakeriver_test.go`: inyectar eventos
   `unreliable_pid` (int32) e `identifier` (string) en una ventana y verificar
   que `model.Snapshot().Windows` los expone.

### 4.3 `internal/helper/`

1. **`state.go`**:
   - Extender `Settings` con `SessionRestore bool \`json:"session_restore"\``.
   - Extender `State` con `Windows []Window \`json:"windows"\``:
     `Window{ID uint64, AppID, Title, Workspace string, Floating, Fullscreen
     bool, Parent uint64, X, Y, Width, Height int, Focused bool, PID int,
     Identifier string}`.
   - Extender `Workspace` con `Output string` (ya existe), `Params` si hace
     falta (raw map o struct) y cambiar `Windows` de `[]json.RawMessage` a
     `[]uint64` (el snapshot emite números; ajustar `i3.go` que solo usa
     `len(ws.Windows)` y tests existentes).
   - Tests: parsear snapshot real con `windows`, `settings.session_restore`,
     `pid`, `identifier`.
2. **Nuevo `internal/helper/session.go`** (lógica pura, sin I/O global):
   - Tipos del esquema 3.1, `BuildSession(st State, proc ProcReader, opts
     SessionOptions) Session`, `FilterEntries`, `Validate`, `Marshal/Unmarshal`,
     `AtomicWriteFile`/`AtomicWrite`, `DefaultSessionPath()` (respeta
     `QWERTYWM_SESSION_FILE`), `NoRestorePath()`.
   - `ProcReader` interface: `Cmdline(pid int) ([]string, error)`,
     `Cwd(pid int) (string, error)`, `Exe(pid int) (string, error)`,
     `StartTime(pid int) (uint64, error)`, `PPid(pid int) (int, error)`; impl
     real `ProcFSReader` en `session_proc.go`; cache `pid -> procInfo`.
   - Carga de `session-apps.json` (`LoadLaunchMap(path)`), globs simples para
     `deny`/`apps`.
   - Fingerprint/hash para debounce.
3. **Nuevo `internal/helper/session_plan.go`**:
   - `PlanRestore(session Session, current State, env RestoreEnv) Plan`;
     `MatchWindow(entry SessionWindow, cand candidate, hint matchHint) bool`;
     resolución de outputs faltantes; agrupación/dedupe de launches; detección
     de ventanas ya existentes.
4. **Nuevo `internal/helper/session_exec.go`**:
   - `Execute(plan Plan, deps RestoreDeps) RestoreReport` con lógica de
     polling/correlación/timeout/restore-window; `RestoreDeps{Spawn func(argv
     []string, cwd string) (pid int, err error), State func() (State, error),
     Command func(args ...string) error, Proc ProcReader, Now func() time.Time,
     Sleep func(time.Duration), Log func(string), Timeout time.Duration,
     DryRun bool, Initial State}`.
   - Implementación real de `State`/`Command` vía `IPCClient` y `Spawn` con
     `os/exec` (detallado en 3.3).
   - `RunSessionRestore(args)` para CLI: chequeos de habilitación, lockfile,
     carga, plan, execute, escribe `~/.cache/qwertywm/session-restore.log`,
     retorna código 0 salvo error de uso (nunca rompe login).
5. **`daemon.go`**:
   - `DaemonConfig`: `SessionFile string` (default `DefaultSessionPath()`),
     `Proc ProcReader` (default real), `SessionDebounce`/`SessionMaxWait`,
     `LaunchMapPath` (default `$XDG_CONFIG_HOME/qwertywm/session-apps.json`),
     `SessionLogPath`? (errores a hotplug log o log dedicado).
   - Campos nuevos: `sessionMu`, `sessionTimer *time.Timer`, `sessionDirty
     bool`, `sessionFirstDirty time.Time`, `sessionProcCache`.
   - En `applyState` (después de actualizar cache): si
     `st.Settings.SessionRestore`, programar save debounced (reset timer 1.5 s,
     max-wait 5 s desde el primer dirty); si está off, cancelar timer y limpiar
     dirty.
   - `saveSessionNow()`: construye con `BuildSession`, valida, serializa,
     escribe atómico; errores se loguean (no rompen daemon).
   - `Close()`: cancelar timer y, si dirty y habilitado, `saveSessionNow()`
     sincrónico antes de cerrar sockets. `runDaemon` ya llama `Close()` en
     SIGTERM/SIGINT.
   - `HelperRequest`: nueva op `"session"` con `Action save|clear|status|show`
     (para `qwertywm-helper`? La CLI puede leer el archivo directo; el socket
     permite forzar flush al daemon). Decisión: implementar `save` en socket y
     que `session save` del CLI lo llame si el socket existe; si no, guardado
     desde CLI? Sin estado fresco imposible, así que `session save` usa socket
     y si falla sale con error. `session show/clear` operan sobre archivo.
6. **Tests** (`session_test.go`, `session_plan_test.go`,
   `session_exec_test.go`, `daemon_session_test.go`):
   - Serialización roundtrip, validación (versión, límites, uid/owner, JSON
     corrupto, symlink), atomic write modo 0600, archivo previo preservado si
     falla.
   - `BuildSession`: filtros (Parent, app_id vacío, XWayland, deny, WM PID),
     dedupe por PID (una launch con 2 ventanas), varios kitty con PIDs
     distintos, fallback map, argv/cwd capturados con `ProcReader` fake, cache
     por pid+starttime, proceso muerto → sin launch.
   - Planner: ventanas existentes no duplicadas, outputs faltantes reasignados,
     orden de launches, límite 64, sesión vacía/deshabilitada, dry-run.
   - Matcher: pid directo/descendiente, título exacto/prefijo, app_id FIFO
     (varios kitty), no matchear ventana inicial, no doble match, ventanas de
     Zen extra de un mismo launch.
   - Executor con fake spawn/IPC: comandos `restore-workspace`/`restore-window`
     correctos, timeouts (no espera de más, no reintenta, no mata), error de
     spawn continúa, `--timeout` acotado, lockfile, NO_RESTORE/off/archivo
     inválido sales temprano.
   - Daemon: debounce y max-wait con reloj/fake (se puede inyectar `Now`/timer
     o test con duraciones cortas), flush en `Close`, no guarda con setting off,
     guarda tras applyState, op socket `session save`.

### 4.4 `cmd/`

- **`cmd/qwertywm-helper/main.go`**: agregar modo `session`:
  `qwertywm-helper session restore [--timeout 3s] [--dry-run] [--force]`,
  `session save`, `session show`, `session clear`. Actualizar `printUsage`.
- **Nuevo `cmd/qwertywm-helper/session_cli.go`**: parseo de flags con
  `flag.NewFlagSet` (sin deps), llamada a `helper.RunSessionRestore` etc.
- **`cmd/qwertywmctl`**: sin cambios obligatorios (usa `qwertywmctl set
  session-restore on` y `get settings` por IPC genérico). Verificar que
  `qwertywmctl get settings` reenvía tal cual.
- **`cmd/qwertywm/main.go`**: sin cambios (el setting vive en el modelo; se
  aplica por config).
- **Tests**: `cmd/qwertywm-helper` no tiene tests de main; cubrir parseo en
  helper o tests de CLI si existe patrón (revisar `cmd/qwertywm-helper`).
  `go vet ./...` debe pasar.

### 4.5 `config/`

- **`config/river/init`** (ver orden exacto en 3.2):
  - Mover las views iniciales antes de restore.
  - Insertar bloque `qwertywm-helper session restore --timeout 3` con guardas
    `QWERTYWM_NO_RESTORE` y `NO_RESTORE`.
  - Mover `qwertywm-helper daemon` después de restore (antes de bar-start).
  - Mantener `bar-start`, `theme-borders`, `sleep 0.6`, `wallpaper-rotate
    restore` después.
  - No tocar daemons de fondo previos (mako/portales/pipewire/etc.) salvo que
    alguno muestre UI antes (mako no muestra nada hasta notificación).
- **`config/qwertywm/config`**: en sección Sesión agregar
  `qwertywmctl set session-restore on`.
- **Nuevo `config/qwertywm/session-apps.json`**: ejemplo de `apps` y `deny`
  (documentado; el usuario lo copia/edita si quiere fallbacks; el repo ya
  tiene configs en `config/qwertywm/`).
- **`config/README.md`**: documentar `session-restore`, `NO_RESTORE`,
  `session.json` (ruta, permisos, cómo borrarlo), `session-apps.json`, flags
  de `qwertywm-helper session`, y el orden del init.
- **Test del init**: test Go (p. ej. en `core/` o `internal/helper`/script)
  que lea `config/river/init` y verifique que `session restore` aparece antes
  de `wallpaper-rotate` y `bar-start`, y que `qwertywm-helper daemon` aparece
  después de `session restore`. Alternativa shell en `scripts/`; preferir Go
  test puro (sin cgo) para `go test ./...`.

### 4.6 Documentación

- `config/README.md` (o `docs/session-restore.md` si se crea `docs/`; decisión:
  sección clara en `config/README.md` + comentarios en `config/river/init` y
  `config/qwertywm/config`).
- Actualizar `AGENTS.md`? No es necesario para la funcionalidad; opcional
  mencionar `session` en comandos. Evitar cambios innecesarios.
- Documentar limitaciones de sección 9 y riesgos de sesión.

## 5. Tests y verificación

- **Estáticos**: `gofmt -l .` (sin cambios), `go vet ./...`, `go test ./...`.
- **Unitarios puros**: core (nuevos comandos/snapshot/setting), helper
  (sesión, filtros, planner, matcher, executor con fakes, daemon debounce/Close,
  `/proc` con fake), bridge (eventos pid/identifier con fakeriver), test de
  orden del init.
- **Property/invariants**: `core/invariants_test.go` debe seguir pasando tras
  `restore-window`/`restore-workspace`; agregar secuencia que ejecute restore
  sobre un modelo con varios outputs/workspaces y verifique invariantes.
- **Headless/integración**: `scripts/smoke-test.sh` / river headless:
  - Levantar qwertywm headless, ejecutar `qwertywm-helper session restore
    --dry-run` con `session.json` fixture y verificar plan.
  - Con fakes de ejecución: spawn de `true`/`sleep`? Mejor test Go con fake
    spawn (determinista) y una prueba headless real opcional usando `foot`/kitty
    si está disponible; si no, fakes.
- **Prueba real (manual, en la máquina de Javi)**:
  1. Habilitar setting, abrir: 2 kitty en ws 1 (una floating con tamaño
     movido), zen con 2 ventanas en ws 2 output DP-3 (o ws 12), mpv en ws 4
     (por regla), una app fullscreen (ej. kitty/zen F11), foco en una ventana
     concreta.
  2. Esperar ≥2 s, verificar `session.json` (contenido, modo 600, argv/cwd,
     dedupe Zen).
  3. Logout/login real (o reboot): medir con timestamps (`date +%s.%N` en log
     de init/restore) que restore corre antes de wallpaper/waybar; observar que
     las ventanas reaparecen ≤3 s, sin duplicados, con layouts/floating/rect/
     fullscreen/workspace/output/foco correctos; verificar que la pantalla no
     muestra wallpaper/bar antes de que terminen de aparecer (hasta 3 s de
     negro es aceptable).
  4. Casos: `NO_RESTORE` file; setting off; borrar/corromper `session.json`;
     app que no existe (argv inválido); monitor secundario desconectado;
     matar una app antes del login.
- **No objetivos de verificación**: XWayland, apps con estado interno.

## 6. Matriz de riesgos y rollback

| Riesgo | Prob. | Impacto | Mitigación |
|---|---|---|---|
| Relanzar comando equivocado (wrapper raro/argv cambiado) | Media | Medio | argv/cwd reales de `/proc`, fallback configurable, `--dry-run`, log, filtros, `session clear` |
| Inyección/ejecución arbitraria desde `session.json` | Baja | Alto | argv sin shell, archivo 0600 del uid, sin symlinks, validación de longitudes, no se usan títulos/app_id en comandos; documentar |
| Loop de spawn/restore | Baja | Alto | CLI one-shot, un intento por launch, sin retry, timeout 3 s, flock, daemon arranca después |
| Duplicar ventanas (Zen/restore manual) | Media | Medio | Snapshot inicial, dedupe por PID, launch una vez, matching sin doble uso, skip si ya satisfecho |
| Ventana no aparece a tiempo | Media | Bajo | Timeout acotado, se deja donde river la ponga, log, no bloquea login |
| PID reusado / proceso muerto al capturar | Media | Medio | Leer `/proc` en vivo, `starttime`, cache, fallback, skip si no hay argv |
| Output desconectado | Media | Bajo | Reasignar workspace a output actual, log |
| Init se cuelga por restore | Media | Alto | Deadline estricto en executor, spawn no bloqueante, `Close`/timeout, test de duración, se puede quitar línea del init |
| Orden de init rompe waybar/wallpaper | Media | Medio | Daemon antes de bar-start, wallpaper después, mantener sleeps/fallbacks existentes, test de orden, rollback por fase |
| `session.json` con datos sensibles | Media | Medio | 0600, directorio 0700, no guardar env ni secretos, `session clear`, `NO_RESTORE` |
| No guardar durante restore pisa sesión previa | Baja | Medio | Daemon arranca post-restore, flock, archivo solo se sobrescribe con estado válido |
| Apps single-instance/sesión propia (Zen) duplican | Media | Bajo | Launch una vez, matching extra, documentado |
| Compilación/versión river sin `identifier` | Baja | Bajo | pid/identifier opcionales, fallback a app_id/título; test fakeriver y verificación real 0.5.2 |

**Rollback por fase**:
- Desactivar: `qwertywmctl set session-restore off` o quitar la línea del
  config + comentar la línea `session restore` en `config/river/init`.
- Crear `~/.config/qwertywm/NO_RESTORE` (desactiva sin tocar archivos).
- Borrar `~/.local/state/qwertywm/session.json`.
- Revertir commit de la fase correspondiente; las fases 0-4 son aditivas y no
  cambian comportamiento hasta habilitar el setting/init (fase 5).
- Si el init nuevo falla: restaurar el commit anterior de
  `config/river/init`/`config/qwertywm/config` (la UI vuelve al arranque
  actual sin restore).

## 7. Fases verificables (0 a 6)

### Fase 0 — Infraestructura de identidad y setting
- `core`: `Window.PID`, `Window.Identifier`, snapshot `pid`/`identifier`,
  setting `session-restore` (+ `get settings`), tests.
- `bridge`: handlers `OnUnreliablePid`/`OnIdentifier`, verificar versión 4,
  fakeriver tests.
- `internal/helper/state.go`: parsear `windows`, `settings.session_restore`,
  `Workspace.Windows []uint64`; tests.
- **Verificación**: `go test ./...`, `go vet ./...`; en vivo opcional:
  `qwertywmctl get state | jq '.windows[] | {id,app_id,pid,identifier}'` con
  una ventana abierta en river 0.5.2.
- **Rollback**: revertir commit; no hay cambio de comportamiento.

### Fase 1 — Sesión pura: esquema, filtros, `/proc`, fallback
- `internal/helper/session.go`, `session_proc.go`, `session-apps.json` example.
- `BuildSession`, validación, límites, filtros, dedupe de launches, `ProcReader`
  real/fake, `AtomicWrite`.
- Tests puros completos (sección 4.3/5).
- **Verificación**: `go test ./internal/helper`, `go vet`.
- **Rollback**: revertir commit (aún no cableado a daemon/CLI).

### Fase 2 — Persistencia en daemon + CLI save/show/clear
- `daemon.go`: debounce/max-wait, escritura atómica, flush en `Close`,
  setting off no guarda, socket op `session save`.
- `cmd/qwertywm-helper`: submodos `session save|show|clear`.
- Tests de daemon (tiempos cortos/fakes).
- **Verificación**: `go test ./...`; prueba manual: con
  `qwertywmctl set session-restore on` y daemon, abrir/cerrar ventanas, ver
  `session.json` actualizado ≤~2-5 s con modo 600; SIGTERM al daemon y ver
  flush final; `session clear` borra.
- **Rollback**: setting off (aún no hay restore automático); revertir commit.

### Fase 3 — Comandos core de restauración
- `core/sessioncmd.go`: `restore-workspace`, `restore-window`; validaciones;
  `cmdLayout`/params; fullscreen/floating/rect por ID; tests + invariantes.
- **Verificación**: `go test ./core` (incluye property tests), `go vet`;
  prueba manual con `qwertywmctl` sobre ventana abierta (mover workspace,
  cambiar layout/params, float+rect, fullscreen, focus).
- **Rollback**: revertir commit; comandos aditivos.

### Fase 4 — Planner, matcher y executor (con fakes)
- `internal/helper/session_plan.go`, `session_exec.go`; CLI `session restore
  [--dry-run] [--timeout]`; chequeos NO_RESTORE/off/archivo inválido/lock;
  logging; tests con fake spawn/IPC; test `--dry-run` con fixture.
- **Verificación**: `go test ./...`; `session restore --dry-run` sobre
  `session.json` real imprime plan coherente; tests de timeout/correlación.
- **Rollback**: revertir commit (init aún no invoca restore).

### Fase 5 — Integración con init y prueba real
- `config/river/init` (orden 3.2), `config/qwertywm/config` (`set
  session-restore on`), test de orden del init, docs `config/README.md`.
- Prueba real de relogin/reboot en la máquina (matriz de 5): kitty×2 (una
  floating con rect), zen (2 ventanas), mpv (regla ws 4), fullscreen, dos
  outputs/workspaces, foco. Medir tiempos y revisar que no aparezcan fondos
  antes de tiempo.
- **Verificación**: `go test ./...`, `go vet`, `./scripts/smoke-test.sh` si
  aplica, prueba manual documentada en el issue/PR; `gofmt -l .` vacío.
- **Rollback**: `touch ~/.config/qwertywm/NO_RESTORE`, `session clear`, o
  revertir commit de config/init (fases 0-4 quedan inertes).

### Fase 6 — Endurecimiento y mejoras opcionales (post-v1)
- Restauración del árbol de splits/pesos (usar `WorkspaceSnapshot.Tree` y un
  comando `restore-tree`), fallback `.desktop` si se pide, `focus-history`,
  validación de argv contra exe actual, telemetría de tiempos.
- **Verificación**: tests nuevos + prueba real; mantener rollback por setting.
- **Nota**: no bloquea el issue #12; v1 entrega fases 0-5.

## 8. Estimación de archivos y esfuerzo

Archivos modificados (~10):
- `core/model.go`, `core/snapshot.go`, `core/command.go`
- `bridge/bridge.go` (y tests/fakeriver)
- `internal/helper/state.go`, `internal/helper/daemon.go`
- `cmd/qwertywm-helper/main.go`
- `config/river/init`, `config/qwertywm/config`, `config/README.md`

Archivos nuevos (~8-10):
- `core/sessioncmd.go` (+ `core/sessioncmd_test.go`)
- `internal/helper/session.go`, `session_proc.go`, `session_plan.go`,
  `session_exec.go` (+ tests `session*_test.go`, `daemon_session_test.go`)
- `cmd/qwertywm-helper/session_cli.go`
- `config/qwertywm/session-apps.json`
- test de orden de init (ubicación según convención del repo)

Volumen estimado: ~1.200-1.800 líneas Go (incluyendo tests) + cambios de
init/config/docs. Esfuerzo: 2-3 días de implementación + 0.5 día de prueba real
y ajustes.

## 9. Limitaciones explícitas y trabajo futuro

- **PID no fiable**: `unreliable_pid` es el PID del creador según river; clientes
  que hacen fork/wrapper, setproctitle, o sandbox pueden no reflejar el proceso
  real o no exponerlo. Sin PID o con `/proc` ilegible → fallback por mapa; si
  no hay entrada, la app no se relanza.
- **XWayland**: excluido en v1; no se restaura ventana ni proceso.
- **Apps sin argv recuperable** (proceso muerto al guardar, `cmdline` vacío,
  wrappers que reescriben argv, flatpak/electron raros): solo fallback manual.
- **Estado interno no restaurado**: pestañas/contenido de Zen, buffers de nvim,
  historial/scrollback de terminal, posición de reproducción de mpv,
  contraseñas/sesiones de apps, archivos no abiertos por argv. Apps con su
  propia restauración de sesión (Zen) pueden reabrir sus tabs además de las
  ventanas correlacionadas; se evita duplicar el proceso pero no el contenido.
- **Árbol de tiling**: v1 restaura layout por workspace, pertenencia,
  floating/rect, fullscreen, output y foco; no reproduce pesos/splits exactos
  del árbol (fase 6). El orden de ventanas en el árbol puede diferir.
- **Momentos de fallo**: reboot/crash usa el último autosave (pérdida de hasta
  1.5-5 s); logout normal hace flush final. Si el usuario cambia layout/estado y
  apaga a lo bruto inmediatamente, puede no quedar guardado.
- **Outputs**: si cambian monitores/nombres entre sesiones, los workspaces se
  reasignan de forma heurística al output disponible.
- **Tiempo**: restore bloquea la secuencia del init hasta 3 s (8 s máximo
  configurable); con muchas apps lentas algunas ventanas pueden aparecer
  después del timeout ya sin reubicar. La pantalla puede quedar negra durante
  ese intervalo (sin wallpaper/bar), lo cual es el comportamiento buscado.
- **Seguridad**: `session.json` es local del usuario y contiene argv/cwd/títulos
  que pueden ser sensibles; no está cifrado. Solo se restaura si el archivo es
  del uid actual y el setting/guardas lo permiten.
- **Sin systemd**: no hay integración con `loginctl`/systemd user services;
  depende del script `config/river/init` y OpenRC/elogind.
- **Un solo restore por login**: si una app falla o el usuario la cierra durante
  restore, no se reintenta espontáneamente. Restaurar manualmente con
  `qwertywm-helper session restore` (respetando el archivo actual).

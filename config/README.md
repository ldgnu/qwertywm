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

## Arranque de la sesión

La sesión se inicia con `config/bin/start-qwertywm`, que prepara el entorno
Wayland y ejecuta `dbus-run-session -- river`. River corre `~/.config/river/init`,
que aplica monitores, lanza las apps de fondo (portales incluidos), inicia
qwertywm, carga `~/.config/qwertywm/config`, levanta waybar/wallpapers y deja
corriendo los helpers (`qwertywm-helper daemon`, `swayidle`, etc.).

También se puede autostartear al loguear en una tty local desde
`~/.bash_profile`, que ejecuta `$HOME/.local/bin/start-qwertywm` cuando no hay
sesión gráfica y no existe `~/.config/qwertywm/NO_AUTOSTART`.

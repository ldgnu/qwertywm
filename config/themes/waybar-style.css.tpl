/* waybar — monocromo, réplica de sway-status
   paleta permitida: #@bg0@ #@x_wb_border@ #@muted@ #888888 #@x_wb_fg2@ #@fg@ */

* {
  font-family: "DejaVu Sans Mono";
  font-size: 12px;
  border: none;
  border-radius: 0;
  box-shadow: none;
  text-shadow: none;
  min-height: 0;
  padding: 0;
  margin: 0;
  transition: none;
}

window#waybar {
  background-color: #@bg0@;
  color: #@fg@;
}

/* workspaces a la izquierda: texto plano, enfocado subrayado */
#workspaces {
  padding: 0 2px;
  background: transparent;
}

#workspaces button {
  background: transparent;
  color: #@muted@;
  border-bottom: 2px solid transparent;
  padding: 0 6px;
  margin: 0 1px;
  border-radius: 0;
  box-shadow: none;
  text-shadow: none;
}

#workspaces button:hover {
  color: #@fg@;
  background: transparent;
  border-bottom-color: #@x_wb_border@;
  box-shadow: none;
  text-shadow: none;
}

#workspaces button.visible {
  color: #@x_wb_fg2@;
}

#workspaces button.empty,
#workspaces button.inactive {
  color: #@muted@;
}

#workspaces button.focused,
#workspaces button.active {
  color: #@fg@;
  font-weight: bold;
  background: transparent;
  border-bottom: 2px solid #@fg@;
}

#workspaces button.focused label,
#workspaces button.active label {
  color: #@fg@;
  font-weight: bold;
}

#workspaces button.urgent {
  color: #@fg@;
  border-bottom-color: #@x_wb_border@;
}

/* todos los módulos: texto plano, separadores en el propio formato */
#custom-logo,
#custom-opencode,
#custom-updates,
#custom-clima,
#custom-notifs,
#custom-tailnet,
#custom-bt,
#custom-kbbat,
#custom-cpu,
#custom-ram,
#custom-temp,
#custom-gpu,
#custom-disk,
#custom-vol,
#custom-kbd,
#custom-qwertywm-ws,
#custom-layout,
#custom-now,
#clock {
  padding: 0 2px;
  color: #@fg@;
}

#custom-qwertywm-ws {
  padding: 0 2px 0 4px;
}

#custom-layout {
  padding: 0 5px 0 4px;
}

#custom-kbbat.critical {
  color: #@fg@;
  font-weight: bold;
}

/* logo Gentoo: glifo Nerd Font, más grande que el texto global */
#custom-logo {
  background-image: url("/home/ldgnu/.config/waybar/assets/gentoo-flip.png");
  background-repeat: no-repeat;
  background-position: center;
  background-size: 20px 21px;
  min-width: 26px;
  min-height: 24px;
  padding: 0 4px;
  color: transparent;
}

#custom-clima,
#custom-notifs {
  color: #@x_wb_fg2@;
}

#custom-notifs.criticas {
  color: #@fg@;
}

#custom-updates.critical {
  background-color: #@x_wb_border@;
}

/* tooltips: caja negra con borde fino gris */
tooltip {
  background-color: #@bg0@;
  border: 1px solid #@x_wb_border@;
  border-radius: 0;
  box-shadow: none;
}

tooltip label {
  color: #@x_wb_fg2@;
}
@SIGNATURE_CSS@
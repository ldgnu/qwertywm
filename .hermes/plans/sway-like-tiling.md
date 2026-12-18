# Plan: motor de tiling en árbol estilo sway para qwertywm

Fecha: 2026-12-17
Repo: `/home/ldgnu/Proyectos/qwertywm`
Objetivo: reemplazar/ampliar el tiling xmonad master/stack por un árbol de splits estilo sway/i3, con foco y movimiento direccional, `split`/`toggle-split`, layouts `splith`/`splitv`/`stacking`/`tabbed`/`monocle`, resize en `px`/`ppt`, `focus parent`/`focus mode_toggle`, floating/fullscreen, y dejar el camino preparado para sticky y scratchpad.

Restricciones de diseño (se mantienen):
- `core/` es puro, determinístico, sin imports de Wayland.
- `bridge/` no toma decisiones de política: solo traduce eventos ↔ modelo y `Arrangement` ↔ protocolo river.
- `Arrangement` sigue teniendo un `Placement` por ventana (`map[WindowID]Placement`), `Order` y `Focus`. No cambia su forma pública.
- Sin cgo ni dependencias externas.
- Todo comando nuevo se registra en la tabla de `core/command.go` y se documenta en `example/init` (`core/exampleinit_test.go` falla si falta).
- Un solo camino de dispatch para teclado, IPC y puntero.

---

## 0. Decisiones clave (resumen ejecutable)

| Decisión | Elección | Motivo |
| --- | --- | --- |
| Estructura del árbol | Árbol de contenedores **n-ario** (`Node` hoja con `Window`, o contenedor con `Axis`, `Children []*Node`, `Weights []float64`) | Es lo que hace sway/i3: al abrir una ventana en un contenedor del mismo eje se agrega como hermano (3 ventanas = 3 columnas), y `split` fuerza un contenedor anidado. Un árbol binario estricto obligaría a anidar y daría anchos 50/25/25 en vez de 1/3. |
| Layout por defecto | `Workspace.Layout = "splith"` (hijo izquierda→derecha) | Corrige el problema reportado: las ventanas nuevas ya no quedan apiladas en una columna vertical. |
| Layouts legacy | `tile` (master/stack), `fibonacci`, `columns`, y params `main-ratio`/`main-count`/`main-location` se conservan **deprecados** y se renderizan desde el orden pre-order de hojas del árbol | No se rompe la API existente ni los tests de layouts viejos; la config nueva deja de usarlos. |
| Fuente de verdad de ventanas | El árbol (`Root`) + lista `Floating []WindowID` por workspace. `Workspace.Windows`/`Focus int` desaparecen del modelo interno; el snapshot sigue exponiendo `windows`/`focus` derivados por compatibilidad | Evita dos modelos sincronizados. |
| Fullscreen | La ventana tiled sigue siendo hoja del árbol; el cálculo de tiling la **saltea** y se coloca en la capa fullscreen | Al salir de fullscreen vuelve sola a su slot. El test `TestFullscreen` (la otra ventana ocupa todo) se mantiene. |
| Floating | Las flotantes viven en `Workspace.Floating []WindowID` (orden z bottom→top), fuera del árbol. `toggle-float` saca la hoja del árbol / la reinserta | Igual que sway: al flotar, el tiling restante se reacomoda. |
| Foco | `Workspace.Focus WindowID` + `Workspace.FocusHistory []WindowID` (MRU para cerrar ventanas) | Necesario para que al cerrar un diálogo o una ventana recién abierta el foco vuelva a la ventana anterior. |
| Foco de contenedor | `Workspace.FocusContainer NodeID` (0 = foco de ventana). `FocusMode` se deriva: `window` si 0, `container` si != 0 | Implementa `focus parent` y `focus mode_toggle` sin duplicar estado. |
| Sticky | Flotante, fuera del árbol, atada a **un output** (`StickyOutput`); visible en todos los workspaces de ese output | Encaja con `Arrangement` (un solo `Placement` por ventana). Un sticky global multi-output requeriría cambiar `Arrangement` a `map[WindowID]map[OutputID]Placement`; se descarta explícitamente. |
| Stacking/tabbed | Emulación “monocle con foco arriba”: todas las hojas tiled ocupan el área usable, la enfocada se eleva al final de `Order` | `river_window_v1` no permite dibujar tabs/decoraciones desde qwertywm. No hay barra de tabs propia; la limitación se documenta. |
| Scratchpad | Fase posterior opcional sobre un workspace reservado `__qwertywm_scratchpad` | No bloquea el árbol; mantiene la invariante “toda ventana vive en un workspace”. |
| Modos de teclado (sway `mode resize`) | No se implementan en este plan; los binds directos `Super+Ctrl+h/j/k/l` cubren el resize | qwertywm lista “binding modes” como no-goal en `PLAN.md`. |

---

## 1. Estado actual y causas del problema

Archivos relevantes leídos:

- `core/model.go`
  - `Workspace` es `{Name, Windows []WindowID, Focus int, Layout LayoutName, Params LayoutParams}` (líneas 71-81).
  - `WindowAdded` inserta en el índice de foco (`insertUp`, líneas 513-534).
  - `removeFromWorkspace` (346-374), `focusWindow` (761-779), `FocusedWindow` usa `ws.Windows[ws.Focus]` (782-792).
  - `setFloating` (679-699), fullscreen (705-738), diálogos por `Window.Parent` (608-621).
- `core/arrange.go`
  - `partition` separa `tiled`, `floating`, `fullscreen` desde `ws.Windows` (157-173).
  - `Arrange` llama a `ComputeLayout(ws.Layout, usable, len(tiled), ws.Params)` (92) y reparte `rects[i]` según el orden de `tiled`.
  - Render: tiled (foco arriba), floating, fullscreen; bordes por índice de stack (`borderFor`, 176-182).
- `core/layout.go`
  - `arrangeTile` master/stack: main a la izquierda/arriba y stack apilado en columna/fila; por eso con >1 ventana el stack queda “en vertical”.
- `core/command.go`
  - `focus next|prev|main`, `swap next|prev|main`, `zoom` (125-195).
  - `set-layout`, `cycle-layout` (483-563), `set main-ratio|main-count|main-location|gaps|smart-gaps` (568-737).
- `core/floatcmd.go`
  - `move <dir> <px>` flota la ventana tiled y la desplaza (25-43).
  - `resize horizontal|vertical <px>` flota la ventana tiled y la redimensiona centrada (76-118).
- `core/pointerop.go`: drag/resize interactivo ya funciona; `StartPointerOp` flota la tiled adoptando su rect actual (36-44).
- `core/snapshot.go`: `WorkspaceSnapshot.Windows`/`Focus` y `WindowSnapshot` (65-100); `Snapshot()` itera `ws.Windows` (145-159).
- `core/rule.go`: acciones `float|no-float|ssd|csd|workspace` (12-18, 75-98).
- `core/invariants_test.go`: invariantes de stack, foco índice, no solapamiento, determinismo (231-374).
- `bridge/bridge.go`: consume `Arrangement.Placements`, `Order`, `Focus`; no toca el stack interno (593-655, 660-720, 732-785).
- `config/qwertywm/config`: binds actuales `focus prev/next`, `swap prev/next`, `cycle-layout monocle,left,top`, `resize vertical ...`, `set main-ratio`, reglas `mpv workspace 4`, etc.
- Consumidores del snapshot: `config/waybar/scripts/qwertywm-ws.py` (workspaces/`windows` count/outputs), `config/qwertywm/bar-status.sh` (outputs focused / windows focused title), `cmd/wmsim/main.go` (Snapshot + Arrange), `cmd/qwertywm/main.go` (subscribe), `scripts/integration-test.sh` (geometría/orden), `bridge/bridge_test.go`.

Problemas concretos:
1. El único orden es una lista; no hay relaciones espaciales padre/hijo ni ejes.
2. `move` de 2 argumentos flota la ventana; no existe mover dentro del tiling.
3. `focus` solo cicla next/prev en la lista; no hay `left/right/up/down`.
4. No hay resize de splits: `set main-ratio` cambia el maestro, no la ventana enfocada.
5. No hay `split h/v`, `toggle-split`, `stacking`, `tabbed`, `focus parent`, `focus mode_toggle`, scratchpad ni sticky.

---

## 2. Modelo de datos nuevo

### 2.1 Árbol (`core/tree.go`, nuevo)

```go
type SplitAxis uint8

const (
    AxisNone SplitAxis = 0
    AxisHorizontal SplitAxis = 1 // hijos uno al lado del otro: izq→der = sway "splith" / "split h"
    AxisVertical   SplitAxis = 2 // hijos uno arriba/abajo:     top→bottom = sway "splitv" / "split v"
)

type NodeID uint64

type Node struct {
    ID     NodeID
    Window WindowID // != 0 => hoja; == 0 => contenedor
    Axis   SplitAxis // solo contenedor; AxisHorizontal o AxisVertical
    Children []*Node
    Weights  []float64 // paralelo a Children; len == len(Children) >= 2; suma == 1; cada uno >= minWeight(n)

    // PendingAxis se fija con "split h|v" y se consume en la próxima inserción
    // que envuelva este nodo. 0 = heredar el eje del contenedor padre.
    PendingAxis SplitAxis
}
```

Notas de diseño:
- **Hoja**: `Window != 0`, `Children == nil`, `Weights == nil`, `Axis == AxisNone`.
- **Contenedor**: `Window == 0`, `len(Children) >= 2` (los contenedores de un solo hijo se colapsan siempre), `Axis` válido, `len(Weights) == len(Children)`.
- `NodeID` se asigna con un contador monotónico `Model.nextNodeID` (nunca se reutiliza), incluso para hojas y para nodos internos. Las hojas pueden tener un `NodeID` distinto del `WindowID`; esto permite inspeccionar el árbol en `get state` y sirve para `focus parent`/`mode_toggle`. La relación ventana→nodo se puede buscar por recorrido o cachear; el plan recomienda un helper `findLeaf(root, WindowID) (*Node, []*Node)` que devuelve el nodo y el camino de ancestros. No se guarda un puntero `Parent *Node` persistente: se deriva del recorrido para no tener estado redundante que pueda quedar inconsistente al reemplazar/colapsar nodos.
- El `Parent` de `Window.Parent` (línea 38 de `model.go`) sigue siendo **solo** el padre de diálogo de xdg; no se mezcla con el padre del árbol.

### 2.2 Workspace

```go
type Workspace struct {
    Name string
    Root *Node       // nil si no hay ventanas tiled (no floating)
    Floating []WindowID // ventanas flotantes, orden z bottom→top
    Focus WindowID      // ventana enfocada (tiled o floating); 0 si el workspace está vacío
    FocusHistory []WindowID // MRU de ventanas enfocadas anteriormente (última = más reciente)

    FocusContainer NodeID // 0 = modo ventana; != 0 = contenedor enfocado para comandos
    Layout LayoutName     // "splith" por defecto; "splitv", "stacking", "tabbed", "monocle", "tile" legacy...
    Params LayoutParams   // gaps/smart-gaps y (legacy) main_ratio/main_count/main_location

    // Opcional Fase 6/7:
    // LastTiledFocus WindowID // última hoja tiled enfocada, para reinsertar al desflotar
}
```

- `Workspace.Windows` y `Workspace.Focus int` **se eliminan** del struct. Se reemplazan por helpers puros:
  - `func (ws *Workspace) TiledLeaves() []WindowID`: recorrido pre-order de `Root`.
  - `func (ws *Workspace) AllWindows() []WindowID`: `TiledLeaves()` seguido de `Floating`.
  - `func (ws *Workspace) WindowCount() int`: `len(tiled leaves) + len(Floating)`.
  - `func (ws *Workspace) FocusedIndex() int`: índice de `ws.Focus` en `AllWindows()`, o `-1` si vacío.
- El snapshot mantiene los campos viejos `windows` y `focus` con estos valores derivados (ver sección 5).
- `LayoutParams` se conserva tal cual (incluidos `main_ratio`/`main_count`/`main_location`) para no romper el schema JSON ni los tests legacy; solo se usan por el renderer `tile` legacy.

### 2.3 Foco, foco de contenedor y “parent”

Tres conceptos distintos y explícitos:

1. **Foco de ventana** (`Workspace.Focus WindowID`): la ventana que recibe foco de teclado y la que `FocusedWindow()` devuelve. Debe ser una ventana viva del workspace, o estar en una hoja del árbol (no floating) o en `Floating`.
2. **Foco de contenedor** (`Workspace.FocusContainer NodeID`):
   - `0` ⇒ modo ventana (`focus_mode = "window"`).
   - `!= 0` ⇒ el nodo contenedor del árbol con ese `ID` está “enfocado” a nivel contenedor (`focus_mode = "container"`). `Workspace.Focus` sigue siendo la ventana de teclado y debe ser una hoja descendiente de ese contenedor (invariante).
   - `focus parent`: con hoja enfocada, sube al contenedor padre de la hoja (si existe); si ya hay contenedor enfocado, sube al padre de ese contenedor (`Parent` derivado); si no hay padre, no-op. Floating/fullscreen-floating no tienen contenedor padre ⇒ no-op.
   - `focus mode_toggle`: si `FocusContainer != 0` lo limpia (vuelve a modo ventana, mismo `Focus`); si es 0 y la hoja enfocada tiene contenedor padre, lo fija. Si está en root hoja, no-op.
   - Comandos que actúan sobre el objetivo (`TargetNode`): si `FocusContainer != 0`, el contenedor enfocado; si no, la hoja de `Focus`.
     - `split h|v`: fija `PendingAxis` en el `TargetNode`.
     - `layout splith|splitv` / `toggle-split`: cambia el eje del contenedor objetivo (o del padre de la hoja si el objetivo es hoja).
     - `move <dir>`: mueve el `TargetNode` como unidad (en modo ventana mueve la hoja).
     - `resize`: arranca la búsqueda de ancestro desde el `TargetNode`.
   - Al cambiar de foco de ventana (`focus <dir>`, `focus next/prev`, `focus main`, click, `WindowAdded`, `WindowInteracted`, `view`), se limpia `FocusContainer = 0`.
   - Visualmente `Arrangement.Focused` sigue marcando la ventana de teclado; no hay borde de contenedor porque river solo pinta bordes por ventana. Se documenta como limitación (opcionalmente en una fase posterior se puede pintar con color de foco a todas las hojas del contenedor enfocado, pero no es necesario para la lógica).
3. **Padre de diálogo** (`Window.Parent WindowID`): se mantiene igual (xdg parent). `WindowParent` auto-flota como hoy.

### 2.4 Historial de foco (`FocusHistory`)

- Se actualiza en toda transición de foco (`focus*`, `WindowInteracted`, `WindowAdded`, `WindowClosed`, `MoveWindowToWorkspace`, `toggle-float` que cambie foco, etc.):
  - helper `ws.setFocus(m, id WindowID)`:
    - si `ws.Focus != 0 && ws.Focus != id`, quitar `ws.Focus` de `FocusHistory` y agregarlo al final;
    - fijar `ws.Focus = id`;
    - deduplicar y cap a 32 entradas.
  - `ary`/`prune`: sacar IDs que ya no estén vivos o no pertenezcan al workspace (se hace en close/move y en el chequeo de invariantes).
- Al cerrar la ventana enfocada:
  1. Si `w.Parent != 0` y el padre vive en el mismo workspace, preferirlo (comportamiento actual de diálogos).
  2. Si no, recorrer `FocusHistory` desde el final y tomar la primera ventana viva del mismo workspace.
  3. Si no hay, tomar la primera hoja tiled del árbol o la primera flotante en orden determinístico.
  4. Si el workspace quedó vacío: `Focus = 0`, `FocusContainer = 0`, `FocusHistory = nil`.
- Esto conserva `TestDialogCloseReturnsFocusToParent` y `TestParentlessWindowCloseReturnsToPreviousFocus` sin depender de índices de stack.

### 2.5 Floating, fullscreen, sticky y la relación con el árbol

- **Tiled**: `Window.Floating == false` (esté o no fullscreen). Vive como hoja exacta del árbol (`Root`).
- **Floating**: `Window.Floating == true`. Vive en `Workspace.Floating`, **no** es hoja del árbol. `Workspace.Floating` contiene también a las flotantes fullscreen.
- **Fullscreen** (`Window.FullscreenOn != 0`) es una propiedad ortogonal:
  - Si la ventana es tiled, su hoja **sigue** en `Root`, pero el cálculo de layout de tiling la saltea (sus hermanos ocupan el área como si no estuviera). Al salir de fullscreen reaparece en su slot.
  - Si es floating, sigue en `Floating`; la capa fullscreen la renderiza arriba con `out.Rect`.
- **`Arrangement`** sigue partiendo el workspace en:
  - tiled = hojas del árbol (las fullscreen se excluyen del cálculo de rects y van a fullscreen),
  - floating = `Workspace.Floating` menos fullscreen,
  - fullscreen = ventanas con `FullscreenOn != 0`.
  El orden de render dentro de tiled/floating es determinístico (pre-order del árbol / orden de `Floating`) con la ventana enfocada elevada al final (`raiseToTop`, ya existente).
- **Sticky** (diseño propuesto; Fase 6): `Window.Sticky bool`, `Window.StickyOutput OutputID`. Sticky implica `Floating == true` y **nunca** entra al árbol. Pertenece a su workspace de origen (`Window.Workspace`) para foco/cerrado/reglas, pero `Arrange` lo coloca en el output `StickyOutput` mientras ese output exista, sea cual sea el workspace que muestre. Esto es compatible con un único `Placement` por ventana porque el sticky se ve solo en un output (en todos sus workspaces, pero un output a la vez). Ver sección 3.11.
- **Scratchpad** (Fase 7 opcional): workspace reservado `__qwertywm_scratchpad` con ventanas flotantes; ver 3.12.

### 2.6 `Model`

- Agregar `nextNodeID NodeID`, `FocusedOutput` sigue igual.
- No se agrega estado de foco sticky al `Model` en la Fase 1-5; en Fase 6 se agrega `Output.focusedSticky WindowID` (ver 3.11).
- `changed` y `markChanged()` se mantienen; toda mutación de árbol/orden/pesos/foco debe marcar changed. Operaciones no-op (resize sin ancestro, mover en borde, split sin ventana) no deben marcar changed.

### 2.7 Determinismo

- Toda iteración sobre hijos usa el slice `Children` (orden estable), nunca `map`.
- `NodeID` se asigna en el momento de la operación (create leaf/container), no durante `Arrange`/`Snapshot`; `Snapshot` no muta el modelo.
- La geometría direccional usa el layout puro del workspace; si el workspace está oculto, usa el área usable del output que lo muestra o un fallback determinístico `1920x1080` (misma convención que `outputAreaForWorkspace`).

---

## 3. Semántica exacta de operaciones (estilo sway/i3)

### 3.1 Cálculo de layout del árbol (función pura)

Nueva función pura (sin `Model`) en `core/tree_layout.go` o `core/layout.go`:

```go
// ComputeTreeLayout devuelve el rect de cada hoja visible (no fullscreen)
// dentro de area. skip indica ventanas que no deben ocupar espacio (p.ej.
// fullscreen tiled). No modifica el árbol.
func ComputeTreeLayout(root *Node, area Rect, params LayoutParams, skip map[WindowID]bool) map[WindowID]Rect
```

Algoritmo:
1. Contar hojas “activas” (no `skip`). Si es 0, devolver mapa vacío. Si es 1 y `SmartGaps`, `outerGap = 0` e `innerGap = 0`; si no, usar `params.OuterGap`/`params.InnerGap`.
2. `usable = area.Inset(outerGap)` (como `applyOuterGap` actual).
3. Recursión `layoutNode(node, rect)`:
   - Hoja: si está skipped, no devuelve rect; si no, `rects[node.Window] = rect`.
   - Contenedor: filtrar hijos con al menos una hoja activa (usando conteo precomputado). Si 0 hijos activos, nada. Si 1 hijo activo, ese hijo recibe todo `rect` (su subárbol se layouta dentro de `rect`). Si `m >= 2`:
     - Renormalizar los pesos de los hijos activos: `nw_i = w_i / sum(w_activos)`.
     - `gapTotal = innerGap * int32(m-1)`; `avail = axisSize(rect) - gapTotal` sobre el eje `node.Axis`.
     - Si `avail < int32(m)`: degradar de forma determinística a slots de 1 px dentro del eje (misma idea que `splitEven` actual) para no producir tamaños negativos; los tests de propiedades de geometría usan áreas suficientemente grandes, y la invariante de modelo exige no solapamiento solo cuando el área lo permite (misma condición que `layout_test.go:235`).
     - Repartir `avail` entre los hijos activos según `nw_i` con redondeo por fronteras acumuladas:
       `bound_i = round(sum_{k<=i} nw_k * avail)`, forzando mínimo 1 px por hijo y terminando la última frontera en `avail`; el rect de cada hijo es `[bound_{i-1}, bound_i)` en el eje, desplazado con `gap` entre hijos.
       - Eje `AxisHorizontal`: `X` avanza, `W` = ancho del hijo, `H = rect.H`, `Y = rect.Y`.
       - Eje `AxisVertical`: `Y` avanza, `H` = alto del hijo, `W = rect.W`, `X = rect.X`.
     - Llamar recursivamente a cada hijo con su rect.
   - Garantías: cada píxel del `avail` pertenece exactamente a un hijo; sin solapes; sin huecos no-gap; suma de tamaños + gaps = tamaño del contenedor; determinístico (mismos pesos/área ⇒ mismos rects); idempotente.
4. `Params.InnerGap` se aplica **en cada contenedor**, `Params.OuterGap` una vez en la raíz.
5. Para layouts de “foco único” (`monocle`, `stacking`, `tabbed`): ignorar la geometría de splits y asignar a **todas** las hojas tiled activas el mismo `usable` (con outer gap y smart gaps como hoy `arrangeMonocle`), dejando la enfocada arriba en render order. Ver 3.10.

Integración en `Arrange` (`core/arrange.go`):
- Reemplazar la llamada a `ComputeLayout` para layouts de árbol por `ComputeTreeLayout` con `skip` = hojas cuya ventana tiene `FullscreenOn != 0`.
- `partition` se reescribe para leer `ws.Root` (hojas) + `ws.Floating`, no `ws.Windows`:
  - `tiled`: hojas del árbol (en orden pre-order), incluyendo fullscreen tiled;
  - `floating`: `ws.Floating` sin fullscreen;
  - `fullscreen`: todas las ventanas con `FullscreenOn != 0` (de árbol o floating), en orden determinístico.
- `tiledEdges`, `insetForBorder`, `raiseToTop`, bordes se mantienen; el borde enfocado se calcula por `ws.Focus` (ya no por índice de `ws.Windows`).
- **Layouts legacy** (`tile`, `fibonacci`, `columns`): usar `tiledLeaves := ws.TiledLeaves()` como orden de `ComputeLayout(ws.Layout, usable, len(tiled), ws.Params)`; así siguen funcionando con tests existentes (después de adaptar expectativas de orden) y `main-ratio` etc. solo afectan a `tile`.

### 3.2 Inserción de ventana nueva (`WindowAdded`)

Objetivo: ventanas nuevas se abren como split horizontal por defecto (side-by-side), no apiladas; respetan `split h/v` y la orientación del contenedor enfocado; el foco va a la nueva; cerrar la nueva devuelve el foco a la anterior (vía `FocusHistory`).

Orden exacto:
1. Crear `Window{ID: id}` y asignar workspace `wsName = m.currentWorkspaceName()` (como hoy), `ws = ensureWorkspace(wsName)`. `w.Workspace = wsName`.
2. Guardar el foco actual del workspace en `FocusHistory` (helper `setFocus` se llama al final con `newID`, empujando el foco previo).
3. Elegir **nodo objetivo** `target`:
   - Si hay `FocusContainer != 0`: `target = node(FocusContainer)`.
   - Si no, y `ws.Focus != 0` y es ventana tiled: `target = leaf(ws.Focus)`.
   - Si el foco es floating o no hay foco tiled: usar `LastTiledFocus` (última hoja tiled enfocada) si sigue viva; si no, la hoja más a la izquierda/primera hoja pre-order de `Root`; si `Root == nil`, no hay target.
4. Si `ws.Root == nil` (o no hay target):
   - `ws.Root = &Node{ID: newNodeID(), Window: id}`; `setFocus(id)`; `markChanged`; listo.
5. Calcular **eje efectivo** para el nuevo split:
   - Si `target.PendingAxis != 0`: `axis = target.PendingAxis` y limpiarlo (`target.PendingAxis = 0`) tras usarlo.
   - Si no: si `parent := parentOf(Root, target)` existe y `parent.Axis != AxisNone` y `ws.Layout` es un layout de split (`splith`/`splitv`): `axis = parent.Axis` (herencia: al abrir otra ventana en el mismo contenedor se agrega como hermano del mismo eje).
   - Si no: `axis = axisForLayout(ws.Layout)` (`splith` → Horizontal, `splitv` → Vertical; `stacking`/`tabbed`/`monocle`/legacy ⇒ Horizontal por defecto; `ws.Params`/futuro `DefaultOrientation` si se agrega).
6. Insertar:
   - **Caso A: `target` es hoja y su padre `p` es un contenedor con `p.Axis == axis`:**
     - Crear hoja `newLeaf`.
     - Insertar `newLeaf` en `p.Children` inmediatamente **después** de `target` (índice `idx(target)+1`; si era el último, al final).
     - `newWeight = average(p.Weights)` (suma de pesos actuales / `len(p.Weights)`); insertar en `p.Weights`; luego normalizar todos los pesos de `p` para que sumen 1. Con pesos por defecto iguales, 3 ventanas en un contenedor horizontal quedan 1/3 cada una, igual que sway.
     - `setFocus(id)` (nueva ventana enfocada).
   - **Caso B: `target` es contenedor o su padre no existe / tiene otro eje:**
     - Crear contenedor `c := &Node{ID: newNodeID(), Axis: axis, Children: [target, newLeaf], Weights: [0.5, 0.5]}`.
     - Reemplazar `target` por `c` en el padre de `target` (mismo índice y mismo peso en el padre), o `ws.Root = c` si `target == Root`.
     - Limpiar `target.PendingAxis = 0`.
     - `setFocus(id)`.
7. `ws.FocusContainer = 0` (foco de ventana).
8. Las reglas (`applyRules`) corren después en `WindowAppID`/`WindowTitle`/`WindowParent`/`WindowDimensionsHint` como hoy; si una regla `float` se aplica, `setFloating` saca la hoja del árbol y colapsa, como se describe en 3.8.

Ejemplo: workspace vacío → ventana A = hoja root. Abrir B: parent nil ⇒ contenedor Horizontal `[A,B]` 50/50 (lado a lado). Abrir C con foco en B: parent Horizontal == axis ⇒ `[A,B,C]` 1/3 cada una. Si el usuario ejecuta `split v` con foco en B y abre C: `B.PendingAxis = Vertical` ⇒ se envuelve B en contenedor Vertical `[B,C]`; A queda 50%, B y C 25% arriba/abajo.

### 3.3 Cierre de ventana (`WindowClosed`) y colapso de splits

1. Si `w.Floating`: quitarlo de `ws.Floating` (no toca el árbol).
2. Si no es floating y está en el árbol:
   - Encontrar hoja y su padre `p` (y abuelo `g`).
   - Quitar la hoja de `p.Children` y su peso de `p.Weights`.
   - Si `p` queda con 0 hijos: no puede pasar en un árbol válido (contenedor mínimo 2 hijos), pero si pasa por corrupción, quitar `p` de `g`/`Root`.
   - Si `p` queda con 1 hijo `only`: **colapsar** `p`: reemplazar `p` por `only` en `g` (mismo índice y mismo peso que tenía `p` en `g`); si `p == Root`, `ws.Root = only`.
   - Si `p` queda con >=2 hijos: normalizar los pesos restantes para que sumen 1 (repartir proporcionalmente el peso del hijo eliminado; simplemente `w_i / sum(w)`).
   - `ws.Root` puede quedar `nil` si no quedan ventanas tiled.
3. Borrar `w` de `m.Windows` y limpiar `Window.Parent` colgantes como hoy (566-571).
4. Foco:
   - Si la ventana cerrada no era `ws.Focus`: no cambiar foco; solo quitar de `FocusHistory` si aparecía.
   - Si era `ws.Focus`: aplicar la regla de 2.4 (padre de diálogo vivo en el workspace → si no, MRU en `FocusHistory` → si no, primer hijo/floating determinístico → si no, 0). `FocusContainer = 0` si el contenedor enfocado desapareció/colapsó o ya no contiene la nueva ventana enfocada.
5. `window markChanged`.
6. Casos especiales:
   - Si se cierra una ventana fullscreen tiled, su hoja se va y sus hermanos se reacomodan (el layout se recalcula sin ella).
   - Si se cierra la última ventana de un workspace, `Root=nil`, `Floating=nil`, `Focus=0`, `FocusHistory=nil`, `FocusContainer=0`; el workspace sigue existiendo (regla actual: se crea al referenciar, nunca se destruye).

### 3.4 Foco direccional (`focus left|right|up|down`)

Usa geometría real de `Arrange` (rects de tiling + `FloatRect` de flotantes) para ser predecible con splits anidados y ventanas flotantes. Semántica:

1. Si no hay workspace/ventana enfocada, no-op.
2. Si la ventana enfocada está fullscreen: no-op (sway no mueve foco direccional fuera de fullscreen).
3. Calcular rects del workspace con el mismo layout puro que `Arrange` (sin inset de borde; usar slots del layout; si el workspace está oculto usar `outputAreaForWorkspace(ws.Name)` o fallback `1920x1080`).
   - Candidatos: hojas tiled no fullscreen + ventanas flotantes del workspace. Excluir la enfocada. Los fullscreen no enfocados se ignoran como candidatos. (Sticky: ver 3.11; en Fase 1-5 no hay sticky).
4. **Caso layouts de solapamiento** (`stacking`/`tabbed`/`monocle`) o si todos los rects de candidatos se solapan con el enfocado (rects idénticos):
   - Fallback determinístico sobre el orden `AllWindows()`:
     - `left`/`up`: ir a la ventana anterior en el orden (con wrap), salvo que sea fullscreen;
     - `right`/`down`: ir a la siguiente (con wrap).
   - Limpiar `FocusContainer`, actualizar `Focus` con `setFocus`.
5. **Caso geométrico normal**:
   - Centro enfocado `(fx, fy)` y de candidato `(cx, cy)`; rects `f`, `c`.
   - Filtrar por dirección (centro estrictamente en la dirección):
     - `left`: `cx < fx`; `right`: `cx > fx`; `up`: `cy < fy`; `down`: `cy > fy`.
   - Calcular por candidato:
     - `overlapPerp`: solapamiento en el eje perpendicular (eje X para `up/down`, eje Y para `left/right`), `max(0, min(a2,b2)-max(a1,b1))`.
     - `primaryGap`: distancia entre bordes que se miran, clamp a 0 si se solapan en el eje primario:
       - `left`: `f.X - (c.X+c.W)`; `right`: `c.X - (f.X+f.W)`; `up`: `f.Y - (c.Y+c.H)`; `down`: `c.Y - (f.Y+f.H)`; `max(0, ...)`.
     - `secondary`: `abs(cy - fy)` para `left/right`; `abs(cx - fx)` para `up/down`.
   - Si hay candidatos con `overlapPerp > 0`, quedarse solo con esos; si no, usar todos los filtrados.
   - Elegir el mínimo de la tupla `(primaryGap, secondary, overlapPerp negativo? no, WindowID)` — es decir: menor `primaryGap`; desempate por menor `secondary`; desempate final por menor `WindowID` (determinístico).
   - Si no hay candidatos: no-op (no cruza outputs; para monitores usar `focus-output left|right...`).
   - Aplicar: `ws.FocusContainer = 0`; `setFocus(candidateWindow)`; el output ya es el enfocado (misma workspace).
6. Cualquier otro cambio de foco (click, `focus next/prev/main`, nuevo window) también limpia `FocusContainer`.

Por qué centro en el half-plane y no solo bordes: funciona con flotantes superpuestos, splits anidados y ventanas de distinto tamaño; el filtro por solapamiento perpendicular reproduce la sensación de i3/sway (primero vecinos que comparten franja, luego el más cercano en la dirección).

### 3.5 Movimiento direccional (`move left|right|up|down`)

Dos formas de invocación (ver comandos):
- `move <dir> <px>` (2 args): **legacy** para flotantes; flota si es tiled y desplaza `FloatRect` en píxeles. Se mantiene para no romper tests/config vieja; se documenta como deprecado.
- `move <dir>` (1 arg): comportamiento nuevo sway-like.

Semántica de `move <dir>` (1 arg):
1. Si no hay ventana enfocada: no-op.
2. Si la ventana enfocada es **floating**: desplazar `FloatRect` en la dirección con un paso fijo documentado (`FloatMoveStep = 20` px, o el que se defina en constantes) y marcar changed; no cambia el árbol.
3. Si es **fullscreen**: no-op.
4. Si `ws.Layout` es `stacking`/`tabbed`/`monocle`: no-op o reordenar en el orden pre-order (mover `left/up` intercambia con el anterior, `right/down` con el siguiente; si está en el borde, no-op). Recomendación: reordenar en el árbol usando el fallback de orden (para que `move` en monocle siga teniendo efecto en el orden de tabs); documentar.
5. **Tiled normal**:
   - Objetivo a mover: `moved = node(FocusContainer)` si `FocusContainer != 0`, si no la hoja de `Focus`.
   - Encontrar **candidato destino** en la dirección usando el mismo algoritmo geométrico de 3.4 pero sobre **hojas tiled no fullscreen** (no flotantes), excluyendo al propio `moved` y a todos sus descendientes si `moved` es contenedor. Si no hay candidato: no-op.
   - Sea `target = hoja destino`.
   - **Caso 1: mismo padre y el padre es un contenedor con eje coincidente con la dirección** (`left/right` ⇒ `AxisHorizontal`, `up/down` ⇒ `AxisVertical`):
     - Reordenar `moved` en `parent.Children` pasando al otro lado de `target`:
       - `left`/`up`: quitar `moved` y reinsertarlo en el índice de `target` (antes de target).
       - `right`/`down`: quitar `moved` y reinsertarlo inmediatamente después de `target`.
     - Los pesos viajan con cada nodo (no se intercambian pesos entre ventanas; cada nodo conserva su `Weights` en el padre). No hace falta normalizar.
     - Foco sigue en la ventana movida (`ws.Focus` no cambia; si `moved` era contenedor, `FocusContainer` sigue su ID).
   - **Caso 2: padre distinto o eje perpendicular** (por ejemplo, mover una ventana de una columna vertical hacia la izquierda, o sacarla de un split anidado):
     1. **Desprender** `moved` de su padre:
        - quitar de `Children` y `Weights`;
        - colapsar el padre si quedó con 1 hijo (como en 3.3);
        - si quedó con >=2, normalizar pesos.
        - (Nota: si `moved` es `Root` y tiene target, no ocurre; un contenedor raíz no se mueve como unidad fuera de sí mismo.)
     2. Buscar de nuevo o usar `target` (el target original sigue en el árbol; si `target` estuviera dentro de `moved` se habría excluido).
     3. Insertar `moved` al lado de `target` en el lado opuesto a la dirección (el lado “origen”):
        - `axis = Horizontal` para `left/right`, `Vertical` para `up/down`.
        - Si el padre de `target` es un contenedor con ese `axis`: insertar `moved` como hermano de `target`:
          - `left`/`up`: índice de `target` (antes);
          - `right`/`down`: índice de `target` + 1 (después);
          - peso de `moved` = promedio de los pesos del padre (luego normalizar).
        - Si no: crear contenedor `c` con `Axis=axis`, hijos en orden `[moved, target]` para `left`/`up` o `[target, moved]` para `right`/`down`, pesos `[0.5, 0.5]`; reemplazar `target` por `c` en el padre de `target` (o `Root = c`).
     4. Foco sigue en la ventana movida (si `moved` es hoja, `ws.Focus` = su WindowID; si es contenedor, `FocusContainer` = su NodeID y `ws.Focus` sigue siendo la hoja enfocada dentro).
   - Ejemplo: root Horizontal `[A, B]`, foco en B, `move left` ⇒ mismo padre/eje ⇒ `[B, A]` (B pasa a la izquierda). Si A y B están en Vertical `[A arriba, B abajo]` y `move right` sobre B: padre Vertical ≠ Horizontal ⇒ se desprende B (A queda solo), se crea wrapper Horizontal `[A, B]` (o según dirección `[A,B]`? `right` sobre B desde abajo: target A está arriba de B, pero geométricamente no hay candidato `right` porque están alineados en X con centros iguales! Para `move right` en un stack vertical, el algoritmo geométrico no encuentra candidato a la derecha salvo que otro exista. Esto es esperado: en sway, mover en dirección perpendicular sin vecino en esa dirección no hace nada salvo que haya un contenedor/ventana a ese lado. Con 3 ventanas `A | (B/C)` foco en B, `move left` sí tiene target A a la izquierda: B se desprende de Vertical, se inserta como hermano a la izquierda de A en el Horizontal raíz ⇒ `[B, A, C]` o wrapper. Es el comportamiento buscado.)
   - Si `ws.Focus`/`FocusContainer` apuntan a algo válido, el invariante y el foco se preservan; no se permite que el moved quede dentro de sí mismo.

### 3.6 `split h|v`, `toggle-split`, `layout splith|splitv`

- Nombres y ejes (documentar en help para evitar ambigüedad):
  - `splith` / `split h` / `split horizontal`: `AxisHorizontal` = hijos lado a lado (divisoria vertical; nueva ventana a la derecha).
  - `splitv` / `split v` / `split vertical`: `AxisVertical` = hijos apilados (divisoria horizontal; nueva ventana abajo).
- `split h|v`: sobre el `TargetNode` (contenedor enfocado o hoja enfocada) fija `PendingAxis = axis`; no cambia geometría actual hasta que se abra una nueva ventana o se haga un split que envuelva. Si no hay ventana enfocada, no-op. Si el target es floating/fullscreen-floating, no-op (no tiene árbol).
- `toggle-split` (alias de `layout toggle split`): cambia el eje del contenedor objetivo:
  - Si `FocusContainer != 0`: contenedor enfocado.
  - Si no: el contenedor padre de la hoja enfocada; si no hay padre y `Root` es un contenedor, `Root`; si `Root` es una hoja o nil, cambia el layout del workspace (`splith` ↔ `splitv`) para futuras inserciones.
  - Cambiar `Axis = opposite(Axis)` (`Horizontal` ↔ `Vertical`) y, si el contenedor es `Root` o no hay contenedor, actualizar `ws.Layout` entre `splith` y `splitv`. Mantiene `Children` en el mismo orden; el render recoloca los rects (izquierda↔arriba).
  - No cambia pesos ni orden de hijos; determinístico.
- `layout splith|splitv`:
  - Fija `ws.Layout = splith|splitv`.
  - Si `TargetNode` es contenedor (o padre de hoja): cambia `Axis` de ese contenedor al eje pedido; si es `Root`, además `ws.Layout` coincide. Si no hay árbol, solo fija el layout para que la próxima ventana use ese eje.
  - `layout stacking|tabbed|monocle` no toca el árbol (solo `ws.Layout`); al volver a `splith/splitv` se recupera la geometría del árbol. Si se pasa de `stacking/tabbed/monocle` a `splith|splitv`, además se mantiene el `Root.Axis` que hubiera (se puede tocar con `toggle-split`/`layout splith`).
- `layout toggle split`: si el layout actual es `splith`/`splitv`, hace `toggle-split`; si es otro, alterna el eje del contenedor objetivo y fija `ws.Layout` al resultado (`splith`/`splitv`).
- `layout toggle <spec1> <spec2> ...` (estilo sway, ver sección 4): si la lista es exactamente `split`, equivale a `layout toggle split`; si es una lista de layouts (`stacking tabbed splith splitv`, etc.), cicla el `ws.Layout` por la lista desde el valor actual usando la misma lógica determinística que `cycle-layout` (si no está en la lista, va al primero).

### 3.7 Resize de splits (`resize ...`)

Gramática (sección 4): se distinguen dos familias:
1. **Legacy flotante**: `resize horizontal|vertical <±px>` (2 args, comportamiento actual en `floatcmd.go`): flota si es tiled, conserva centro, respeta `MinW/MaxW/MinH/MaxH`. Tests actuales quedan igual.
2. **Nueva tiled/flotante**:
   - `resize shrink|grow width|height <amount> [px|ppt]`
   - `resize left|right|up|down <amount> [px|ppt]`
   - (Los `<amount>` admiten `10`, `10px`, `10px` separado o `10 ppt`; parser en `core/command.go`/`floatcmd.go` acepta token con sufijo pegado o siguiente arg `px|ppt`; default `px`.)

Semántica para **ventana tiled** (no fullscreen):
1. Si `ws.Layout` es `stacking`/`tabbed`/`monocle`: no-op (no hay split visible que redimensionar).
2. Determinar dimensión: `width` ⇒ buscar ancestro con `Axis == AxisHorizontal`; `height` ⇒ buscar ancestro con `Axis == AxisVertical`. Empezar desde el `TargetNode` (contenedor si `FocusContainer != 0`, hoja si no) y subir por padres hasta encontrar un contenedor con >=2 hijos que contenga al objetivo. Si no existe, no-op.
3. Sea `p` ese contenedor, `idx` el índice del hijo que contiene a `TargetNode` (el “hijo enfocado”, `i`).
4. Determinar el **hijo vecino** `j` del que se quita/entrega espacio:
   - `grow width|height`: primero `i+1` (derecha/abajo); si no existe, `i-1` (izquierda/arriba); si no hay, no-op.
   - `shrink width|height`: primero `i+1`; si no, `i-1`; si no, no-op.
   - `left`: el vecino es `i-1` si existe (el borde izquierdo se expande hacia la izquierda); si no, `i+1`.
   - `right`: el vecino es `i+1` si existe; si no, `i-1`.
   - `up`: vecino es `i-1` si existe; si no, `i+1`.
   - `down`: vecino es `i+1` si existe; si no, `i-1`.
   - Signo: `grow`/`right`/`down` con amount positivo **agrandan** el hijo enfocado; `shrink`/`left`/`up` con amount positivo **agrandan** también? Definición clara y consistente con sway:
     - `grow` ⇒ `delta = +amount`; `shrink` ⇒ `delta = -amount`.
     - `resize right <amount>` ⇒ `delta = +amount` (mueve el borde derecho hacia afuera si es positivo).
     - `resize left <amount>` ⇒ `delta = +amount` expandiendo hacia la izquierda (el borde izquierdo se mueve a la izquierda, ganando ancho del vecino izquierdo). Un amount negativo invierte (`-50` encoge). Documentar esta convención en `help resize`.
     - `resize down <amount>` ⇒ `delta = +amount`; `resize up <amount>` ⇒ `delta = +amount` expandiendo hacia arriba (gana del vecino de arriba).
   - Para `shrink/grow width|height`, el `delta` se aplica al hijo enfocado: `newWi = w_i + delta` y `newWj = w_j - delta`.
5. Conversión de unidades a fracción de peso:
   - `ppt`: `delta = amount / 100.0` (puntos porcentuales del tamaño del contenedor padre; 10 ppt = 10% del padre). Sway usa `ppt` como porcentaje del contenedor padre.
   - `px` (o sin unidad): obtener el rect actual del contenedor `p` desde `ComputeTreeLayout` (con el mismo `skip` de fullscreen; si el workspace está oculto, usar área fallback del output/1920x1080). `avail = axisSize(rectP) - innerGap * int32(visibleChildrenActivos(p)-1)`. Si `avail <= 0`, no-op. `delta = float64(amountPx) / float64(avail)`.
   - Nota: el tamaño del rect del contenedor incluye el área asignada al padre en el árbol; si un hijo dentro de `p` está fullscreen/skipped, usar la misma renormalización que el layout.
6. Aplicar con límites:
   - `minW := minWeight(len(p.Children))` con `minWeight(n) = min(0.05, 0.5/float64(n))` (garantiza que exista una solución `n*minW <= 0.5 < 1` para cualquier n; ver invariantes).
   - `newWj = clamp(w_j - delta, minW, w_i + w_j - minW)`; si el clamp no deja un valor válido (`w_i+w_j < 2*minW`, no debería pasar por invariante), no-op.
   - `newWi = w_i + w_j - newWj`.
   - Si `newWi == w_i` y `newWj == w_j`: no-op (no marcar changed).
   - Escribir pesos y **normalizar** el array completo de `p.Weights` a suma 1 (ajustando el error de coma flotante de forma determinística; p.ej. el residuo al último o al par ajustado). Invariante: suma ≈ 1 con tolerancia 1e-9.
7. Para **ventana floating**:
   - `shrink/grow width|height <amount> [px|ppt]`: mismo comportamiento que `resize horizontal|vertical` actual (centro fijo; `ppt` = porcentaje del tamaño actual de `FloatRect`), respetando `MinW/MaxW/MinH/MaxH` y mínimos `minResizeW/H`.
   - `left/right/up/down <amount> [px|ppt]`: mover el borde correspondiente de `FloatRect` (si `left`/`up`, ajustar `X`/`Y` y `W`/`H`; clamp a mínimos y a hint min/max). No toca el árbol.
8. Extras opcionales (Fase 5) para replicar `$mod+Shift+space floating toggle + resize 820x710 center`:
   - Extender `toggle-float` a `toggle-float [<w>x<h>]`: al pasar a flotante, si se da tamaño, fijar `FloatRect = area.CenterIn(w,h)` (marcar `pendingFloatCenter=false`); sin argumento conserva el comportamiento actual (centro con `ActualW/H` o mitad del área).
   - Opcional: comandos `resize set width <px> height <px>` y `move position center` para flotantes. Si no se quieren agregar, `toggle-float 820x710` cubre el bind.

### 3.8 Floating, fullscreen, mover entre workspaces y reglas

- `setFloating(w, true)`:
  - Si `w` estaba en el árbol, quitar su hoja y colapsar/normalizar como en 3.3 (pasos 2), preservando `ws.Focus` (si era la ventana, sigue enfocada ahora flotante; si no, foco igual).
  - Agregar `w.ID` al final de `ws.Floating` (arriba del stack flotante), sin duplicar.
  - Mantener la lógica actual de `FloatRect`: si está vacío, centrar con `ActualW/H` o mitad del área + `pendingFloatCenter` (líneas 684-696). `floatFocused()` y `StartPointerOp()` siguen adoptando el rect tiled actual antes de flotar para drag/resize (ya lo hacen con `Arrange()`; funcionará igual).
  - `ws.FocusContainer = 0` si estaba en un contenedor del árbol eliminado.
- `setFloating(w, false)`:
  - Quitar de `ws.Floating`.
  - Insertar en el árbol con el mismo algoritmo de inserción de 3.2, usando como target la hoja tiled enfocada / `LastTiledFocus` / primera hoja; si el árbol está vacío, `Root = leaf(w.ID)`.
  - Foco se mantiene en `w` si lo estaba; `markChanged`.
  - `FloatRect` se conserva (sirve si se vuelve a flotar); no se usa mientras está tiled.
- `toggle-float`: usa `setFloating(!w.Floating)`, con la extensión opcional de tamaño.
- Fullscreen:
  - `toggle-fullscreen` / `WindowFullscreenRequested` / `WindowExitFullscreenRequested` no cambian la membresía árbol/floating; solo `FullscreenOn` y `markChanged` (como hoy).
  - `Arrange` excluye hojas fullscreen del cálculo tiled y las pone en la capa fullscreen; el resto se reacomoda.
- `MoveWindowToWorkspace(w, destName)`:
  - Si `w.Workspace == destName`: no-op.
  - Quitar de origen: si floating, quitar de `Floating`; si tiled, quitar hoja y colapsar árbol. Foco del origen: si era `ws.Focus`, aplicar fallback de 3.3 paso 4; `FocusContainer` del origen se limpia si apuntaba a algo removido.
  - Cambiar `w.Workspace = destName`; `dst := ensureWorkspace(destName)`.
  - Insertar en destino respetando estado:
    - Si `w.Floating` (o sticky/scratchpad flotante): agregar a `dst.Floating` (al final).
    - Si tiled: insertar hoja con `insertWindowLeaf(dst, w.ID)` como en 3.2 (target foco tiled de `dst` / primera hoja / root hoja), **sin** obligar a que el destino sea visible.
  - Foco del destino: como hoy, el destino pasa a tener `dst.Focus = w.ID` (o mantener si es hidden? El tests actual `TestSendMovesWindow` espera que el foco de origen pase a 10 y el destino tenga la ventana; no verifica foco destino; mantener `dst.Focus = w.ID` y empujar el foco previo a `dst.FocusHistory` es consistente con el modelo actual `MoveWindowToWorkspace` líneas 364-365).
  - Si `w` era sticky (Fase 6), actualizar `StickyOutput`/home según 3.11.
- Reglas (`core/rule.go`):
  - `RuleWorkspace` llama a `MoveWindowToWorkspace`; al aplicarse desde `WindowAppID`/`WindowTitle`/etc., la ventana ya está en el árbol del workspace actual; el movimiento la saca/inserta en el workspace destino (p.ej. `mpv workspace 4`).
  - `RuleFloat` / `RuleNoFloat`: `setFloating` saca/inserta del árbol; los tests de reglas (`rule_test.go`) siguen pasando (verifican `Floating` y `Workspace`).
  - `RuleNoFloat` sobre una ventana que había sido auto-flotada por diálogo/fixed-size debe reinsertarla en el árbol, no dejarla “floating=false pero ausente”: garantizar que `setFloating(false)` siempre inserte en árbol si no lo estaba.
  - `RuleSticky` (Fase 6): `setFloating(w, true)` + `w.Sticky = true` + asignar `StickyOutput` (ver 3.11).
- Puntero: `core/pointerop.go` no requiere cambios de política; `StartPointerOp` sigue flotando la tiled adoptando el rect de `Arrange` y `PointerOpDelta` mueve/redimensiona `FloatRect`. Los binds `bind-pointer $mod+Left move` y `$mod+Right resize` siguen igual.

### 3.9 `focus parent` / `focus mode_toggle` (detalle)

- `focus parent`:
  - Si no hay ventana o `ws.Focus` es flotante: no-op.
  - Encontrar hoja `leaf` de `ws.Focus` y su lista de ancestros `[root, ..., parent]`.
  - Si `FocusContainer != 0`: buscar el índice de `FocusContainer` en los ancestros; si hay un ancestro anterior (más arriba), fijarlo; si ya es root, no-op.
  - Si `FocusContainer == 0`: si `len(ancestros) >= 1`, `FocusContainer = parent.ID`; si la hoja es root (sin padre), no-op.
  - No cambia `ws.Focus`; asegurar que la hoja enfocada sea descendiente del contenedor (si no, descender a la primera hoja del contenedor y actualizar `Focus`).
- `focus mode_toggle`:
  - Si `FocusContainer != 0`: `FocusContainer = 0` (vuelve a foco de ventana, mantiene `Focus`).
  - Si `FocusContainer == 0`: si la hoja de `Focus` tiene padre contenedor, `FocusContainer = parent.ID`; si no, no-op.
- `focus next|prev` / `focus main` / click / `focus <dir>` limpian `FocusContainer = 0`.
- `close` sobre una ventana en modo contenedor: cierra la ventana de teclado (`ws.Focus`) como hoy; si el contenedor enfocado deja de existir o de contener el nuevo foco, limpiar `FocusContainer`.
- `toggle-float`/fullscreen/`split` con `FocusContainer != 0`: `split` aplica al contenedor; `toggle-float`/fullscreen aplican a la ventana enfocada (`ws.Focus`) y si flota se limpia `FocusContainer` si era el contenedor padre.

### 3.10 Layouts `stacking`, `tabbed`, `monocle`: emulación y límite

- `monocle`: ya existe; todas las hojas tiled ocupan el área usable, foco arriba.
- `tabbed` y `stacking`: **no existe forma de dibujar una barra de tabs/títulos ni decoraciones de stack desde qwertywm**. `river_window_v1` no expone una superficie para eso; el árbol de ventanas y `Arrangement` solo tienen rects, orden de render y flags por ventana.
- Emulación elegida (viable y sin flicker):
  - Todas las hojas tiled activas reciben el mismo rect usable (como `monocle`), el orden de render es el pre-order del árbol y la ventana enfocada se eleva al final (`raiseToTop`).
  - `stacking` y `tabbed` se distinguen en `ws.Layout` (snapshot, comandos, y semántica de ciclo de foco) pero visualmente se comportan como monocle sin barra.
  - El usuario ve el título/workspace en waybar/bar-status (`.focused`); puede apilar/ordenar con `focus next/prev` o direccional (fallback de orden).
- Alternativa evaluada y descartada: marcar `Visible=false` a las no enfocadas para “ocultar tabs”. Rompe la invariante “ventana en workspace visible es visible”, puede causar parpadeo al cambiar foco y complica el protocolo `show/hide`; no se adopta.
- Limitación documentada en README/help: `tabbed`/`stacking` son “foco único a pantalla completa” sin barra de tabs; una barra externa puede consultar el snapshot (`tree`/`windows` + `focused`) para mostrar pistas.
- `layout toggle stacking tabbed splith splitv` cicla `ws.Layout` entre esos 4 sin perder el árbol; al volver a `splith`/`splitv` se ve la geometría de splits guardada.

### 3.11 Sticky (diseño propuesto, Fase 6)

Requisito del diseño existente: “flotante visible en todos los workspaces del output donde vive”, coordinado con el árbol sin romperlo.

- Campos nuevos:
  - `Window.Sticky bool`
  - `Window.StickyOutput OutputID` (0 = aún no asignado)
  - `Output.focusedSticky WindowID` (opcional para foco de teclado en sticky visible fuera de su workspace de origen; ver abajo)
- Regla de membresía:
  - Sticky ⇒ `Floating == true` y **fuera del árbol** (si se activa en una tiled, `setFloating(w, true)` primero: se saca la hoja y se colapsa el split).
  - La ventana sigue perteneciendo a su `Window.Workspace` de origen y en `Workspace.Floating` de ese workspace (para foco/cierre/reglas y para saber su home). No se duplica en otros workspaces.
  - `StickyOutput` se fija al activar sticky: al output que muestra `w.Workspace` (`workspaceVisibleOn`) o al `FocusedOutput` si no está visible; si el output se elimina, se reasigna al `FocusedOutput` restante o se limpia (política documentada: si no hay outputs, queda 0 y oculta hasta que haya output).
- `Arrange`:
  - Para cada output `outID` que muestra `out.Workspace`:
    - En la capa float, además de las flotantes normales de `out.Workspace`, incluir las ventanas sticky cuyo `StickyOutput == outID` (o `StickyOutput == 0` y `w.Workspace == out.Workspace`), **una sola vez**, con `Visible=true`, `Rect=w.FloatRect` (clamp/centrar si el output cambió de tamaño) y sin tocar la capa tiled.
    - Recorrer solo workspaces de outputs con `w.Sticky` excluido del loop normal del workspace de origen para no duplicar `Order`/`Placement`.
    - `Placement` sigue siendo uno por ventana: el sticky está atado a un solo output, por eso es compatible.
  - El resto de flotantes de un workspace no sticky solo se muestran si su workspace está visible, como hoy.
- Foco:
  - `WindowInteracted(id)` de un sticky: `FocusedOutput = StickyOutput` (sin cambiar el workspace mostrado), y `out.focusedSticky = id`; `FocusedWindow()`/`Arrangement.Focus` devuelven `focusedSticky` si vive y es visible en el output enfocado; si no, el foco normal del workspace.
  - `view`/`pull`/cambio de workspace del output limpia `out.focusedSticky`; cerrar/unfloat/desactivar sticky lo limpia; `focus <dir>` desde sticky usa su rect como origen y si elige una ventana normal limpia `focusedSticky` (y viceversa si elige un sticky).
  - Snapshot: `WindowSnapshot.Sticky bool`, `WorkspaceSnapshot` no cambia más; `OutputSnapshot.FocusedSticky WindowID omitempty` opcional; `FocusedWindow` sigue saliendo de `Arrangement.Focus`.
- Reglas/config:
  - Nueva acción de regla `sticky`: `setFloating(true)` + `Sticky=true` + `StickyOutput` como arriba (si la ventana tiene además `workspace 4`, el orden de reglas decide; al reasignar workspace actualizar `StickyOutput` si era 0 y el nuevo workspace es visible).
  - Config: `rule add -app-id mpv-float sticky` (junto a `float`) y `mpv workspace 4`.
- Invariantes específicas sticky:
  - Sticky siempre floating y nunca hoja del árbol.
  - `StickyOutput` existe (o 0 si no hay outputs) y la ventana aparece exactamente una vez en `Order` si el output existe.
  - `Output.focusedSticky` es 0 o un sticky visible en ese output; puede no pertenecer al workspace visible del output (excepción a la invariante “focused window debe estar en el workspace visible”).
  - En `Arrange`: se relaja la invariante “visible ⇒ workspace visible” para sticky: visible si su `StickyOutput` es visible (o su workspace visible si StickyOutput==0).

### 3.12 Scratchpad (Fase 7 opcional)

Si entra en alcance:
- Workspace reservado `"__qwertywm_scratchpad"` (constante `ScratchpadWorkspace`), fuera de `DefaultWorkspaces`, de `cycleWorkspaces()` y filtrado de la UI de workspace en bar (el script ya ignora nombres no numéricos; wmsim puede ocultarlo de la lista de hidden o mostrarlo etiquetado).
- Campos: `Window.Scratchpad bool` (oculta en scratchpad), `Window.ScratchpadShown bool` (mostrada temporalmente en un workspace normal), `Window.ScratchpadRect Rect` o reutilizar `FloatRect` guardando el último rect.
- `move scratchpad`:
  - Toma la ventana enfocada (o contenedor? en sway mueve ventana/container; para simplificar ventana enfocada), `setFloating(true)` (saca del árbol), la saca de su workspace actual, la mueve a `__qwertywm_scratchpad` (agregada a `Floating`), `Scratchpad=true`, `ScratchpadShown=false`, conserva `FloatRect`.
  - Foco del workspace origen: fallback de 3.3 paso 4.
- `scratchpad show`:
  - Si `ws.Focus` actual (o `FocusedWindow`) es una ventana con `ScratchpadShown == true`: ocultarla de vuelta a `__qwertywm_scratchpad` (`MoveWindowToWorkspace`, `Scratchpad=false?` no: sigue siendo scratchpad pero `ScratchpadShown=false`; mantener `Scratchpad=true` y flag shown), foco fallback.
  - Si no: tomar la ventana más reciente de `Workspaces["__qwertywm_scratchpad"].Floating` (orden MRU; si está vacío no-op), moverla al workspace del output enfocado, `ScratchpadShown=true`, `Floating=true`, `FloatRect` guardado/centrado 820x710 si se desea, foco en ella. `scratchpad show` repetido con otra ventana enfocada alterna/rota; documentar la política exacta (más reciente).
  - Los workspaces internos no se muestran en outputs por `View`/`Pull` (rechazar `view __qwertywm_scratchpad` como error de usuario o tratarlo como workspace normal no listado; recomiendo rechazar en `cmdView`/`cmdPull` para no dejar output mostrando el scratchpad).
- Binds de config: `Super+minus scratchpad show`, `Super+Shift+minus move scratchpad`.

---

## 4. Comandos nuevos y cambios en `core/command.go`

La tabla `commands` sigue siendo la única fuente. Cambios propuestos:

| Comando | Uso nuevo | Comportamiento |
| --- | --- | --- |
| `focus` | `focus next\|prev\|main\|left\|right\|up\|down\|parent\|mode_toggle` | Direccional geométrico (3.4); `parent`/`mode_toggle` (3.9); `next/prev` recorre `AllWindows()` en orden determinístico con wrap; `main` primera hoja tiled (o primera ventana); limpia `FocusContainer`. |
| `move` | `move left\|right\|up\|down [<px>]` ó `move scratchpad` | 1 arg dirección: mover en árbol (3.5) o flotante 20px; 2 args dirección+px: legacy float exacto (actual `floatcmd.go`); `move scratchpad`: Fase 7. |
| `resize` | `resize left\|right\|up\|down <amount> [px\|ppt]`<br>`resize shrink\|grow width\|height <amount> [px\|ppt]`<br>`resize horizontal\|vertical <±px>` | Nuevas formas redimensionan splits tiled (3.7) o flotantes; la forma de 2 args horizontal/vertical mantiene el comportamiento legacy (flota tiled). Aceptar `10px` pegado o `10 px` separado; unit default `px`; `ppt` = puntos porcentuales del contenedor/float. |
| `split` | `split h\|v` (aceptar `horizontal\|vertical`, `splith\|splitv`) | Fija `PendingAxis` del objetivo (3.6). |
| `toggle-split` | `toggle-split` | Alterna `Axis` del contenedor objetivo (3.6). |
| `layout` | `layout splith\|splitv\|stacking\|tabbed\|monocle\|tile`<br>`layout toggle split`<br>`layout toggle <spec> [<spec>...]` | `splith/splitv` cambia eje del contenedor objetivo + `ws.Layout`; `stacking/tabbed/monocle` cambia layout de workspace sin tocar árbol; `toggle split` = `toggle-split`; `toggle lista` cicla layouts como `cycle-layout` (soporta exactamente `layout toggle stacking tabbed splith splitv` de sway). `tile` = layout legacy. |
| `set-layout` | `set-layout <layout>` | Se mantiene como alias de `layout <layout>` (validar con `ValidLayout`; help actualizado). |
| `cycle-layout` | `cycle-layout <l>[,<l>...]` | Se mantiene compat; specs válidos ampliados: `monocle`, `splith`, `splitv`, `stacking`, `tabbed`, `tile`, y `left\|right\|top\|bottom` (legacy tile + main-location). `currentLayoutSpec`/`applyLayoutSpec` actualizados; test `cyclelayout_test.go` adaptado. |
| `swap` | `swap next\|prev\|main` | Compat deprecado: intercambia `WindowID` entre la ventana enfocada y el vecino/main en el orden `AllWindows()` (hojas/floating), preserva foco en la ventana movida. |
| `zoom` | `zoom` | Compat deprecado: promueve la ventana enfocada al primer slot (`main`) intercambiando con la primera hoja/ventana; si ya es la primera, intercambia con la segunda (comportamiento actual). |
| `toggle-float` | `toggle-float [<w>x<h>]` | Sin args: comportamiento actual; con tamaño (Fase 5): al flotar fija `FloatRect` centrado `w×h`. |
| `toggle-fullscreen` | sin cambio | Propiedad ortogonal; no toca árbol. |
| `scratchpad` | `scratchpad show` | Fase 7; ver 3.12. |
| `rule` | acciones actuales + `sticky` (Fase 6) | `rule add ... sticky`; parseo/help/list actualizados. |
| `set` | mismas opciones | `main-ratio`/`main-count`/`main-location` se mantienen pero documentadas como **legacy (solo layout `tile`)**; `gaps`/`smart-gaps` aplican a todos los layouts (incluido árbol). No se agregan opciones nuevas obligatorias; opcional `set default-orientation` en el futuro. |
| `set-layout` / `layout` en help | Actualizar `usage`/`summary` de la tabla | `core/exampleinit_test.go` exige que `example/init` mencione todo comando y cada opción de `setUsage`; actualizar `example/init` en la misma fase. |
| `help` | mismo | Agregar comandos al grupo `layout`/`windows`; `help resize` y `help layout` documentan sintaxis y unidades. |

Detalles de parseo/errores:
- Todo error de uso sigue siendo `*CmdError` vía `cmdErrf`.
- `validateBindingCommand` (`core/binding.go:149`) valida solo el nombre del comando; no necesita cambios salvo que se agreguen comandos nuevos a la tabla (automático).
- `cmdFocus` actualmente retorna error si `len(args)!=1`; extender a los nuevos valores manteniendo el mismo estilo.
- `cmdMove` está en `core/floatcmd.go`; mover la parte de árbol a `core/tree_cmd.go` o extender `floatcmd.go` importando helpers del mismo package. Mantener los tests `floatcmd_test.go` (2 args) y agregar nuevos.
- `cmdResize` parsea `<amount>` flexible:
  - helper `parseResizeAmount(args []string) (amount int32, unit ResizeUnit, ok bool)` que acepte `["10"]` ⇒ px, `["10px"]`, `["10","px"]`, `["10ppt"]`, `["10","ppt"]`.
  - validar `amount` entero (signed para permitir negativos en formas legacy/direccionales; para `grow|shrink` aceptar positivo/negativo y combinar signo).
- `layout toggle`:
  - Si `len(args) == 2 && args[0]=="toggle" && args[1]=="split"` ⇒ `toggleSplit`.
  - Si `len(args) >= 3 && args[0]=="toggle"` ⇒ lista de specs `args[1:]`; validar cada uno con `validLayoutSpec` ampliado; aplicar siguiente desde `currentLayoutSpec(ws)` (si no está en la lista va al primero).
  - Si `len(args)==2 && args[0]=="toggle"` y un solo spec? error de uso (sway requiere al menos dos en la lista salvo `split`).
- `layout <name>` valida `ValidLayout`.
- `set-layout` llama a la misma función `applyLayoutName` que `layout <name>` (sin `toggle`).

---

## 5. Snapshot JSON y consumidores

### 5.1 Schema propuesto (`core/snapshot.go`)

Cambios **aditivos** en su mayoría; se preservan nombres viejos donde hay consumidores:

```json
{
  "mode": "independent",
  "focused_output": "HDMI-A-1",
  "focused_window": 12,
  "settings": { ... },
  "outputs": [
    {
      "name": "HDMI-A-1", "x": 0, "y": 0, "width": 1920, "height": 1080,
      "workspace": "1", "focused": true,
      "usable": { ... }
    }
  ],
  "workspaces": [
    {
      "name": "1",
      "output": "HDMI-A-1",
      "visible": true,
      "layout": "splith",
      "params": { "main_ratio": 0.6, "main_count": 1, "main_location": "left", "inner_gap": 2, "outer_gap": 2, "smart_gaps": true },

      "windows": [12, 10, 11],       // compat: hojas pre-order + floating
      "focus": 0,                     // compat: índice en windows o -1
      "focused_window": 12,
      "focus_mode": "window",         // window | container
      "focused_container": 0,         // NodeID si focus_mode=container
      "floating": [11],
      "tree": {
        "id": 3,
        "axis": "h",
        "children": [
          { "id": 4, "window": 12, "weight": 0.5 },
          { "id": 5, "axis": "v", "weight": 0.5,
            "children": [
              { "id": 6, "window": 10, "weight": 0.5 },
              { "id": 7, "window": 11, "weight": 0.5 }
            ]
          }
        ]
      }
    }
  ],
  "windows": [
    {
      "id": 12, "app_id": "foot", "title": "~", "workspace": "1",
      "floating": false, "fullscreen": false,
      "sticky": false, "scratchpad": false,
      "node_id": 4,
      "parent": 0, "min_width": 0, "...": "...",
      "x": 2, "y": 2, "width": 634, "height": 1076,
      "visible": true, "focused": true
    }
  ],
  "bindings": [ ... ]
}
```

Tipos Go:
- `WorkspaceSnapshot`: agregar `FocusedWindow WindowID`, `FocusMode string`, `FocusedContainer NodeID`, `Floating []WindowID`, `Tree *NodeSnapshot`. Mantener `Windows []WindowID` (derivado de `AllWindows()`) y `Focus int` (`FocusedIndex()`).
- `NodeSnapshot` nuevo:
  ```go
  type NodeSnapshot struct {
      ID NodeID `json:"id"`
      Window WindowID `json:"window,omitempty"`
      Axis string `json:"axis,omitempty"` // "h"|"v"
      Weight float64 `json:"weight,omitempty"` // peso dentro del padre (informativo)
      PendingSplit string `json:"pending_split,omitempty"`
      Children []NodeSnapshot `json:"children,omitempty"`
  }
  ```
- `WindowSnapshot`: agregar `NodeID NodeID json:"node_id,omitempty"` (hoja en árbol; 0 si floating), `Sticky bool json:"sticky,omitempty"`, `Scratchpad bool json:"scratchpad,omitempty"`, quizás `ScratchpadShown bool json:"scratchpad_shown,omitempty"` y `FloatWidth/Height` no; `Parent` sigue siendo el de diálogo.
- `OutputSnapshot`: opcional `FocusedSticky WindowID json:"focused_sticky,omitempty"` (Fase 6).
- `Snapshot()` debe:
  - Aplanar el árbol a `windows`/`focus` sin mutar ni asignar IDs; `Snapshot` no debe cambiar el modelo (determinismo/idempotencia de `get state`).
  - Serializar `tree` con recorrido pre-order estable.
  - `WorkspaceSnapshot.Visible`/`Output`: igual que hoy (`workspaceVisibleOn`); sticky no cambia `visible` del workspace.
  - `WindowSnapshot.X/Y/Width/Height`: vienen de `arr.Placements[id].Rect`, como hoy; para sticky visible en otro workspace el placement puede ser visible aunque `w.Workspace` esté oculto (consumidores deben mirar `visible`, no `workspace`).
- `exit`: `cmdExit` y `Snapshot` no cambian por exit; `exit` sigue poniendo `ExitRequested` y no requiere campos nuevos. (Si se interpreta “éxito/exit”, no hay JSON de salida nuevo.)

### 5.2 Consumidores a verificar/actualizar

- `config/waybar/scripts/qwertywm-ws.py`: usa `outputs[].name/workspace`, `workspaces[].name/windows/visible/output`, `focused_output`, `subscribe`/`state`. Los campos viejos siguen existiendo y `windows` sigue siendo lista ⇒ no rompe. Opcional: mostrar `layout`/`focus_mode` en tooltip.
- `config/qwertywm/bar-status.sh`: usa `.outputs[] | select(.focused) | .workspace` y `.windows[] | select(.focused) | .title`; `windows[].focused` sigue viniendo de `Placement.Focused` / `arr.Focus` ⇒ no rompe.
- `cmd/qwertywm/main.go` (línea 115): publica `model.Snapshot()` en `subscribe`; se actualiza solo (aditivo). No hay parsing propio.
- `cmd/wmsim/main.go`: usa `Snapshot().Outputs/Workspaces` y `Arrange()`; `render` dibuja cajas según `Order`/`Placements` (ya soporta cualquier geometría, incluida árbol) y lista `hidden` con `ws.Windows` (sigue existiendo). Agregar directivas útiles:
  - `show` ya sirve para splits; agregar quizás `tree` para imprimir `ws.Tree` legible (opcional).
  - Ejemplos nuevos `example/sway-tiling.txt` con 3 ventanas en columnas, split v, focus/move/resize, floating.
- `scripts/smoke-test.sh`: no parsea snapshot; 3 foot windows en headless; el árbol horizontal propone 3 columnas y todas mapean; debe seguir pasando (verificar).
- `scripts/integration-test.sh`: aserciones de geometría xmonad (líneas 66-78, 80-94):
  - “newest holds main slot 60% width 764” debe cambiar a geometría de árbol: con 3 ventanas y layout `splith` por defecto, 3 columnas iguales (ancho `(1280 - gaps/borders)/3`; calcular en el test con el border inset de 2px); actualizar las expectativas o fijar `layout tile` explícito en las aserciones legacy. Mejor: actualizar tests para el nuevo comportamiento por defecto y agregar checks de `layout`, `focus left/right`, `move`, `resize`, `split`.
  - `set-layout monocle`, `focus main`, `send 5`, `view 5`, `close`: adaptar al modelo de foco por `WindowID`; `focus main` sigue enfocando la primera hoja.
- `bridge/bridge_test.go` (líneas 323-332): solo `.Snapshot().Windows` length; no rompe.
- `bridge/input_test.go`: accede `b.Model().Windows[2].Floating` etc; `Windows` map sigue existiendo ⇒ no rompe.
- `core/model_test.go`, `core/layout_test.go`, `core/raise_test.go`, `core/dialogfocus_test.go`, `core/floatcmd_test.go`, `core/globalset_test.go`, `core/cyclelayout_test.go`, `core/exampleinit_test.go`, `core/setusage_test.go`, `core/help_test.go`: actualizar expectativas/estructuras (ver secciones 7 y 9).

---

## 6. Reglas existentes (`workspace 4`, floating) y sticky

- `rule add -app-id mpv workspace 4`:
  - `WindowAdded` inserta al mpv primero en el workspace enfocado (árbol); al llegar `AppID`, `applyRules` llama `MoveWindowToWorkspace(w, "4")`: quita del árbol/lista origen, inserta en el árbol del ws 4 (hoja root o junto al foco tiled de 4) y actualiza foco del destino como hoy. No queda duplicado en ningún lugar.
  - Test nuevo: ventana con regla workspace 4 + 2 ventanas en ws1 → raíz de ws4 tiene leaf mpv, ws1 conserva sus hojas, foco de ws1 fallback correcto.
- `rule add ... float` (mpv-float, pulsemixer, bluetui, openwiz, openbroadlink, gcr-prompter):
  - Cuando la regla corre, `setFloating(true)` saca la hoja del árbol y la pone en `Floating`; si corre antes de dimensiones (`ActualW/H == 0`), `FloatRect` queda pending-center como hoy. Al abrir otra ventana tiled, el árbol restante se recalcula sin la flotante.
- `rule add ... no-float`: reinserta en el árbol si estaba flotante; conservar orden de reglas.
- `rule add -app-id mpv-float float` + `rule add -app-id mpv-float sticky` (Fase 6):
  - El diseño sticky propuesto (3.11) se implementa como acción nueva `sticky`; activar sticky implica flotante y fuera del árbol. El orden en config será `float` y luego `sticky` (o `sticky` ya implica float).
  - Para no romper el árbol, sticky nunca es hoja; `Arrange` lo inyecta en la capa flotante de su `StickyOutput` en todos sus workspaces, una sola vez, y los invariantes tienen la excepción documentada (3.11 y 7).
- Diálogos: `WindowParent` sigue auto-flotando (`setFloating(true)`) y `WindowDimensionsHint` con min==max sigue flotando; ambos sacan la hoja del árbol si estaba; al cerrar se usa `FocusHistory`/padre.
- Config:
  - Mantener todas las reglas actuales de `config/qwertywm/config` líneas 150-158.
  - Agregar la regla sticky de `mpv-float` cuando Fase 6 esté lista.
  - `mpv workspace 4` no cambia de nombre de regla; `example/init` menciona acciones actuales y nueva `sticky`.

---

## 7. Invariantes (`core/invariants_test.go`) y pruebas de corrupción

### 7.1 Invariantes actuales a adaptar

1. **Toda ventana viva pertenece a exactamente un workspace**:
   - Recorrer `ws.Root` (hojas) + `ws.Floating` para construir `seen[WindowID] = wsName`.
   - Detectar duplicados (en dos workspaces, dos veces en el árbol, hoja y floating a la vez).
   - Referencias a ventanas muertas (`!m.Windows[id]`) ⇒ error.
   - Cada `Window.Workspace` debe coincidir con el workspace que la lista.
   - Para cada `ws`, hojas del árbol ⇔ ventanas del ws con `Floating == false`; `ws.Floating` ⇔ ventanas del ws con `Floating == true` (conjuntos exactos, sin duplicados). Un sticky sigue en `Floating` de su home.
2. **Foco**:
   - Si el workspace no tiene ventanas (`Root == nil && len(Floating)==0`): `ws.Focus == 0`, `FocusContainer == 0`, `FocusHistory` vacío.
   - Si tiene: `ws.Focus != 0`, existe en `m.Windows`, pertenece al ws, y está en alguna hoja del árbol o en `Floating`.
   - `FocusHistory`: todos IDs vivos del mismo ws, sin duplicados (puede estar vacío); se prunea en close/move.
3. **Outputs/workspaces**: igual que hoy (cada output muestra exactamente un workspace existente; no dos outputs el mismo; `FocusedOutput` existe o 0 sin outputs).
4. **No solapamiento / dentro del output**:
   - Para `Layout` de árbol de splits (`splith`/`splitv`) y tiled visibles no fullscreen: no solapan y `out.Rect.ContainsRect(p.Rect)` (usar slots antes del inset? los placements ya vienen inset por borde; el test actual usa `Placement.Rect`; mantener la condición actual `out.Rect.ContainsRect(pi.Rect)` y `Overlaps` entre tiled no fullscreen).
   - Para `monocle`/`tabbed`/`stacking`: permitir solapamiento (todos comparten rect usable) y verificar que cada tiled visible no escape del output y tenga el rect del área usable (con inset de borde si hay borde; smart borders).
   - Fullscreen excluido del chequeo de solapamiento (capa aparte, como hoy `partition`).
   - Floating/sticky excluidos del solapamiento tiled.
5. **Visibilidad**:
   - Ventana en workspace oculto no visible, salvo sticky (Fase 6: visible si su `StickyOutput` está visible en algún output o si `StickyOutput==0` y home visible).
   - Todas las ventanas están en `Placements` (incluso ocultas).
   - Cada ventana visible aparece exactamente una vez en `Order`; las invisibles no aparecen.
   - `Order` respeta capas: tiled → floating → fullscreen (con sticky en floating) y foco elevado dentro de cada grupo (determinismo).
6. **`Arrange()` determinístico e idempotente**: comparar dos `Arrange()` consecutivos; además verificar que `Arrange()` no muta el modelo (NodeIDs/weights/focus/pesos iguales antes/después; se puede comparar un snapshot o copia de árbol). `Snapshot()` dos veces igual.
7. **Fullscreen**: ventana fullscreen tiene `FullscreenOn != 0` y en `Arrangement` su placement `Fullscreen == FullscreenOn`; las demás tiled se calculan ignorando hojas fullscreen.

### 7.2 Nuevas invariantes del árbol

- **Estructura**:
  - `Root == nil` ⇔ no hay ventanas no-floating.
  - Recorrido sin ciclos, sin nodos compartidos (cada `*Node` visitado una vez; detectar con set de punteros/IDs), cada `Node.ID != 0`, IDs únicos en todo el modelo (hojas y contenedores), no se reutilizan entre workspaces.
  - Hoja: `Window != 0`, `len(Children)==0`, `Axis==AxisNone`, `PendingAxis` válido (`0/h/v`).
  - Contenedor: `Window==0`, `len(Children)>=2` (sin contenedores de un hijo), `Axis` es `h`/`v`, `len(Weights)==len(Children)`, cada peso finito (`!NaN`, `!Inf`), `>= minWeight(n)-eps`, suma `1 ± 1e-9`.
  - Ningún contenedor tiene un hijo que sea fullscreen? No: fullscreen tiled sigue en árbol; permitido.
  - Cada hoja corresponde a una ventana viva del ws con `Floating == false`; ninguna ventana no-floating falta ni sobra; `ws.Floating` contiene exactamente las floating vivas del ws.
  - `PendingAxis` solo en hojas/contenedores con ventana/árbol; no invalida.
- **Foco de contenedor**:
  - `FocusContainer == 0` o es un `NodeID` de un contenedor existente en el árbol del ws, y `ws.Focus` es una hoja descendiente de ese contenedor (o si hay floating focus, `FocusContainer` debe ser 0; regla: no se puede enfocar contenedor mientras la ventana enfocada es floating).
  - Si `FocusContainer != 0`, la hoja de `ws.Focus` está bajo ese contenedor.
- **Operaciones**:
  - Inserción: abrir una ventana agrega exactamente una hoja y no cambia las demás; cerrar una hoja la elimina y colapsa cualquier contenedor de un hijo; el número de ventanas tiled+floating == len(m.Windows).
  - `split` con `PendingAxis` se consume en la siguiente inserción (no persiste si se usó).
  - Determinismo de `focus/move/resize`: mismas entradas ⇒ mismas salidas; no-op no marca `changed`.
  - Idempotencia de `toggle-float` doble: ventana vuelve a ser hoja del árbol y `Floating` no la contiene; el conjunto de ventanas no cambia. (El slot exacto puede ser el del foco; invariante solo exige membership y foco válido.)
- **Sticky (Fase 6)**:
  - `w.Sticky` ⇒ `w.Floating == true` y ninguna hoja del árbol con `Window == w.ID`.
  - Si `w.Sticky`, `w.StickyOutput == 0` o existe en `m.Outputs`; si hay outputs y home visible, `StickyOutput` apunta a un output existente.
  - `Order` contiene el sticky como máximo una vez; si `StickyOutput` existe, está visible en `Arrangement` (placement visible) incluso si su home workspace está oculto.
  - `Output.focusedSticky == 0` o ventana sticky visible en ese output.
- **Scratchpad (Fase 7)**:
  - Ventanas scratchpad tienen `Floating==true` y `Workspace == "__qwertywm_scratchpad"` cuando están ocultas; ninguna hoja del árbol en el workspace reservado (siempre flotantes).
  - Ningún output muestra `__qwertywm_scratchpad` (o si se permite, invariante única según política; recomendado rechazar `view`).
  - `ScratchpadShown` solo en ventanas en workspace normal, flotantes.

### 7.3 `core/invariants_test.go` y `core/invariants_meta_test.go`

- Adaptar `opGenerator` y `commandPool`:
  - Agregar `WindowAdded`, `WindowClosed`, `setParent`, `reportDimensions` etc. ya existentes; agregar comandos:
    `{"focus","left"}`, `{"focus","right"}`, `{"focus","up"}`, `{"focus","down"}`, `{"focus","parent"}`, `{"focus","mode_toggle"}`, `{"move","left"}`, `{"move","right"}`, `{"move","up"}`, `{"move","down"}`, `{"move","left","30"}`, `{"resize","grow","width","10"}`, `{"resize","shrink","height","10","px"}`, `{"resize","left","20","px"}`, `{"resize","right","10","ppt"}`, `{"resize","horizontal","10"}`, `{"split","h"}`, `{"split","v"}`, `{"toggle-split"}`, `{"layout","splith"}`, `{"layout","splitv"}`, `{"layout","stacking"}`, `{"layout","tabbed"}`, `{"layout","monocle"}`, `{"layout","tile"}`, `{"layout","toggle","split"}`, `{"layout","toggle","stacking","tabbed","splith","splitv"}`, `{"cycle-layout","monocle,splith,splitv"}`, `{"set-layout","tile"}` (compat), `{"toggle-float"}`, `{"toggle-fullscreen"}`, etc.
  - En Fase 6/7 agregar `rule` no necesariamente al pool de ops (las reglas se aplican vía eventos `WindowAppID`), y `move scratchpad`/`scratchpad show` en pool cuando existan.
  - El generador también debe poder alternar `WindowParent` y floating/fullscreen para cubrir combinaciones árbol+floating+fullscreen.
- `checkInvariants` reescrito con las funciones de 7.1/7.2; usar helpers puros del árbol (`walkTree`, `checkTree`) para que también los tests unitarios puedan llamarlos.
- `invariants_meta_test.go`: actualizar corrupciones:
  - duplicar ventana en dos workspaces: insertar hoja duplicada en árbol de otro ws (o `Floating` duplicado);
  - ventana en ningún workspace: `ws.Root = nil; ws.Floating = nil; ws.Focus = 0` (o quitar hoja);
  - referencia a ventana muerta: `Root = &Node{ID: ..., Window: 999}`;
  - foco fuera de rango/inexistente: `ws.Focus = 999` (muerta), `ws.Focus = 0` con árbol no vacío, o ventana de otro workspace;
  - workspace vacío con foco: `ws.Focus = 10` y árbol/floating vacíos;
  - dos outputs mismo workspace, output inexistente, focused output inexistente: igual;
  - `w.Workspace` desalineado: cambiar `Window.Workspace` sin mover del árbol;
  - nuevas: hoja con `Window=0` o contenedor con `Window!=0`, contenedor con 1 hijo, pesos que no suman 1, peso <=0/NaN, `len(Weights)!=len(Children)`, `Axis=None` en contenedor, `NodeID` duplicado, `FocusContainer` apuntando a nodo inexistente o a contenedor que no contiene a `Focus`, hoja con ventana `Floating==true` (o floating no listada), `PendingAxis` inválido.
- Tests de mutación/permutación: no depender de `ws.Windows[0]` ni `ws.Focus` entero; usar helpers `ws.TiledLeaves()`, `ws.AllWindows()`, `ws.Focus` WindowID.

---

## 8. Fases de implementación (pequeñas, verificables)

Cada fase termina con `go test ./... && go vet ./...` verdes, wmsim cuando aplique, y smoke/integración headless en las fases que toquen protocolo/geometría. No se avanza a la siguiente con tests rojos.

### Fase 0 — Preparación y baseline (riesgo: bajo)
- Archivos: `.hermes/plans/sway-like-tiling.md` (este plan), opcional scripts de ejemplo.
- Acciones:
  - Capturar comportamiento actual con `go test ./...`, `go vet ./...`, `go run ./cmd/wmsim example/two-outputs.txt` (si existe) y guardar expectativas de tests que se van a adaptar.
  - Confirmar que `core/` no importa nada nuevo y que `bridge/` solo depende de `Arrangement`.
- Verificación: suite actual verde; leer este plan; no code changes de `src`.

### Fase 1 — Módulo puro de árbol (`core/tree.go`, `core/tree_layout.go`) (riesgo: bajo)
- Archivos nuevos:
  - `core/tree.go`: tipos `SplitAxis`, `NodeID`, `Node`; helpers puros:
    - `newLeaf(id, window, nodeID)`, `newContainer(id, axis, children, weights, nodeID)`;
    - `walkTree(root, fn)`, `leaves(root) []WindowID`, `findLeaf(root, WindowID) (*Node, []*Node)`, `findNodeByID(root, NodeID) (*Node, []*Node)`, `parentOf(root, target) *Node`;
    - `normalizeWeights([]float64)`, `minWeight(n int) float64`;
    - `insertSibling(root, target, axis, newLeaf, nodeAlloc) (*Node, error)` / `removeLeaf(root, window) (*Node, bool)`;
    - `swapLeafWindows`, `moveNodeDirectional` helpers geométricos reutilizables (sin Model si se pasan rects), `resizeWeights`.
  - `core/tree_layout.go`: `ComputeTreeLayout(root, area, params, skip) map[WindowID]Rect` puro.
  - Tests: `core/tree_test.go`, `core/tree_layout_test.go` (propiedades: suma de pesos, no solape, cobertura exacta sin gaps, determinismo, colapso al remover, inserción en mismo eje vs wrapper, `minWeight`, redondeo con 3+ hijos y áreas raras; test de pathologically small area sin pánicos).
- No se cambia `Model` todavía; `go test ./...` debe seguir verde (sólo se agregan archivos/tests).
- Verificación: `go test ./...`, `go vet ./...`.

### Fase 2 — Integración del árbol en `Model`, `Arrange`, `Snapshot` e invariantes (riesgo: medio-alto)
- Archivos:
  - `core/model.go`: reemplazar campos `Workspace.Windows`/`Focus int` por `Root`, `Floating`, `Focus WindowID`, `FocusHistory`, `FocusContainer`, `Layout` default `splith`; agregar `nextNodeID`, helpers `setFocus`, `insertWindowLeaf`, `removeTreeLeaf`, `focusedWorkspace`.
  - `core/arrange.go`: nueva partición sobre árbol+Floating; usar `ComputeTreeLayout` para layouts de árbol; fullscreen skip; legacy `tile/fibonacci/columns` usan `ws.TiledLeaves()`; bordes por `ws.Focus` WindowID; render order determinístico.
  - `core/command.go`: adaptar `focus next/prev/main` (sobre `AllWindows`), `swap`/`zoom` compat sobre árbol, `set-layout`/`cycle-layout` aceptan nuevos layouts; mínimo para compilar y mantener tests actualizados.
  - `core/floatcmd.go`: `setFloating`/`floatFocused` integrados con árbol/Floating (captura de rect actual y toggle).
  - `core/snapshot.go`: nuevos campos (`tree`, `focused_window`, `focus_mode`, `focused_container`, `floating`, `node_id`, flags sticky/scratchpad); `windows`/`focus` derivados; `Snapshot()` no muta.
  - `core/rule.go`: `MoveWindowToWorkspace`/`setFloating` compatibles con árbol (cambios en `model.go`/`command.go` para `MoveWindowToWorkspace`).
  - `core/pointerop.go`: verificar `StartPointerOp`/`floatFocused` con `Arrange` nuevo (puede requerir sólo ajustes de llamada; no cambia API).
  - Tests: actualizar `core/model_test.go`, `layout_test.go`, `cyclelayout_test.go`, `floatcmd_test.go`, `dialogfocus_test.go`, `raise_test.go`, `globalset_test.go`, `rule_test.go`, `fixedsize_test.go`, `usablearea_test.go`, `invariants_test.go`, `invariants_meta_test.go`, `exampleinit_test.go` (si nuevas opciones) y `bridge/bridge_test.go` si hace falta; actualizar `scripts/integration-test.sh` cuando la geometría por defecto cambie (puede posponerse a Fase 5 si se deja `tile` como default temporalmente; recomendación: cambiar default a `splith` en esta fase y actualizar tests de una vez).
  - `cmd/wmsim/main.go`: verificar que render de árbol se vea bien; actualizar hidden list/ejemplos si hace falta.
- Decisiones de migración en esta fase:
  - `LayoutSplith = "splith"`, `LayoutSplitV = "splitv"`, `LayoutStacking = "stacking"`, `LayoutTabbed = "tabbed"`, `LayoutMonocle = "monocle"` existentes/agregados; `LayoutTile = "tile"` legacy; `ValidLayout` ampliado.
  - `DefaultLayout` para nuevos workspaces = `LayoutSplith`.
  - Tests que dependían de `ws.Windows`/`ws.Focus` se reescriben usando `ws.AllWindows()`, `ws.Focus WindowID`, `ws.TiledLeaves()` y geometría esperada de columnas (ej. 3 ventanas = 3 columnas iguales).
- Verificación: `go test ./...`, `go vet ./...`, `go run ./cmd/wmsim` con script de 3 ventanas (deben verse 3 columnas), `scripts/smoke-test.sh` (si river/foot disponibles; los tests unitarios no requieren compositor).
- Riesgo: alto por cantidad de tests que asumen xmonad stack; mitigación: mantener `ComputeLayout` legacy intacto, hacer commits/fases pequeñas dentro de esta fase (a) modelo+foco/close, (b) arrange+snapshot, (c) tests.

### Fase 3 — Comandos de foco/movimiento direccional, `split`, `toggle-split`, `layout` (riesgo: medio)
- Archivos:
  - `core/model.go` / `core/tree.go` / nuevo `core/tree_cmd.go`: `focus<dir>` geométrico; `move<dir>` (reorder/reinsertar); `focus parent`/`mode_toggle`; `split h|v`, `toggle-split`, `layout splith|splitv|stacking|tabbed|monocle|toggle ...`.
  - `core/command.go`: extender tabla/usage/errores; `cmdFocus`/`cmdMove`/`cmdSplit`/`cmdLayout`/`cmdToggleSplit`.
  - `core/arrange.go`: asegurar que stacking/tabbed/monocle se rendericen full-area y foco arriba.
  - Tests nuevos: `core/directional_test.go` (grillas 2x2, L-shape, splits anidados, flotantes, foco en bordes sin candidato), `core/tree_move_test.go` (mismo eje reorder, cruce de padre con wrapper, contenedor como unidad, no mover dentro de sí mismo), `core/layout_sway_test.go` (split h/v, toggle-split, stacking/tabbed/monocle, layout toggle lista), `core/focuscontainer_test.go` (focus parent/mode_toggle, invariantes).
  - Actualizar `commandPool` del property test con los nuevos comandos.
- Verificación: `go test ./...`, `go vet ./...`, `go run ./cmd/wmsim example/sway-tiling.txt` (nuevo ejemplo con 3 ventanas, focus left/right, move, split v), `scripts/smoke-test.sh`.

### Fase 4 — Resize tiled en px/ppt y floating (riesgo: medio)
- Archivos:
  - `core/floatcmd.go` (o `core/resize.go` nuevo): parser de `<amount> [px|ppt]`, resize de pesos sobre ancestro correcto, clamp a `minWeight`, normalización, resize flotante por bordes; conservar `resize horizontal|vertical` legacy.
  - `core/command.go`: tabla/usage `resize`.
  - Tests: `core/resize_test.go` con casos:
    - 2 columnas, `grow width 10px`/`shrink width 10 ppt` (verificar pesos/rects);
    - 3 hijos, resize del hijo del medio toma del vecino correcto;
    - `resize left/right/up/down` y signos;
    - clamp en `minWeight`, no-op en layout monocle/sin ancestro, no-op no marca changed;
    - flotante center-fixed y hints min/max; legacy horizontal/vertical sigue igual;
    - propiedad: después de cualquier secuencia de resizes, pesos finitos, `sum≈1`, cada `>=minWeight`, no solape/coverage.
  - Actualizar property test `commandPool` con resizes.
- Verificación: `go test ./...`, `go vet ./...`, wmsim con resize; smoke.

### Fase 5 — Compatibilidad de comandos/config y cerrar superficie (riesgo: bajo-medio)
- Archivos:
  - `core/command.go`: `set-layout` alias de `layout`, `cycle-layout` ampliado, `swap`/`zoom` compat documentados, `set main-*` legacy documentado; `toggle-float [WxH]` si se elige; opcional `resize set`/`move position center`.
  - `example/init`: mencionar todos los comandos nuevos y opciones (`layout`, `split`, `toggle-split`, `focus left/right/up/down/parent/mode_toggle`, `move`, `resize`, `scratchpad` si existe), actualizar sección layout/binds legacy/deprecaciones; `core/exampleinit_test.go` debe pasar.
  - `core/setusage_test.go`, `core/help_test.go`, `cmd/qwertywmctl/main.go` (ayuda) si aplica.
  - `config/qwertywm/config`: reemplazar binds de foco/move/resize/layout por los de la sección 10; quitar/las `set main-ratio|main-count|main-location` (comentarlas o dejarlas documentadas como legacy), mantener gaps/smart-gaps/workspaces/reglas.
  - `install.sh` (config embebida) y `README.md` (ejemplos de uso/binds) actualizar para no recomendar `focus prev/next`, `cycle-layout monocle,left,top` ni `resize vertical` como tiling; documentar `layout`/`split`/direccional.
  - `cmd/wmsim` + `example/` scripts nuevos; `scripts/integration-test.sh` actualizar aserciones de geometría y agregar pruebas de `focus left/right`, `move`, `resize`, `split`, `layout` en headless.
- Verificación: `go test ./...`, `go vet ./...`, `go run ./cmd/wmsim example/sway-tiling.txt`, `scripts/smoke-test.sh`, `scripts/integration-test.sh` (si river/foot/jq disponibles; `eval "$(scripts/fetch-river.sh)"`).
- Riesgo: bajo en core; medio en scripts headless por expectativas de píxeles/redondeo.

### Fase 6 — Sticky (riesgo: medio-alto)
- Archivos: `core/model.go` (`Window.Sticky/StickyOutput`, `Output.focusedSticky`, `setSticky`), `core/arrange.go` (inyección en capa float por output, sin duplicar), `core/rule.go` (`RuleSticky`), `core/command.go` (si se agrega `toggle-sticky`/`sticky on|off`, opcional), `core/snapshot.go`, `core/invariants_test.go`, `config/qwertywm/config` (`rule add -app-id mpv-float sticky`), `example/init`, tests `core/sticky_test.go` (visible en todos los workspaces del mismo output, no en otro output; no duplicado en Order; foco sticky sin cambiar workspace; output removido; invariantes y meta-casos).
- Verificación: `go test ./...`, `go vet ./...`, wmsim (sticky visible al cambiar workspace), smoke headless; prueba manual con mpv-float.
- Riesgo: alto por excepción de foco/visibilidad; mantener el árbol sin cambios (sticky siempre fuera) reduce el riesgo.

### Fase 7 — Scratchpad (optativa) (riesgo: medio)
- Archivos: `core/model.go`/`core/scratchpad.go`, `core/command.go` (`scratchpad show`, `move scratchpad`), `core/arrange.go`/`snapshot.go`, `core/invariants_test.go`, config binds `Super+minus`/`Super+Shift+minus`, tests `core/scratchpad_test.go`.
- Verificación: `go test ./...`, `go vet ./...`, wmsim, smoke.
- Riesgo: medio por workspace reservado y visibilidad/foco; no bloquea las fases anteriores.

### Fase 8 — Limpieza, documentación y verificación final (riesgo: bajo)
- Revisar deprecaciones (`swap`, `zoom`, `set main-*`, layouts legacy) en help/README/PLAN.md; actualizar `PLAN.md`/`AGENTS.md` si describe el modelo viejo (workspace stack, default tile).
- Correr toda la matriz: `go test ./...`, `go vet ./...`, `go test -race ./...` (si aplica), wmsim con scripts, smoke-test, integration-test, integration-test-multioutput.
- Revisar que `git diff` no haya tocado `protocol/`, `wire/`, `bridge/` salvo lo mínimo (idealmente `bridge/` sin cambios).
- Prueba manual real: 3 terminales → 3 columnas; `Super+Shift+h/j/k/l` mueven; `Super+Ctrl+h/j/k/l` redimensionan; `Super+v` toggle split; `Super+s/t` stacking/tabbed; `Super+space` cicla; `Super+Shift+space` flota 820x710 centrado; `Super+minus` scratchpad; mpv-float sticky; mpv workspace 4.

Estimación global de riesgo: **medio-alto**, concentrado en Fase 2 (reemplazo del modelo interno y adaptación de tests) y Fase 6 (sticky). El resto son incrementos acotados y verificables.

---

## 9. Archivos a tocar y tests nuevos (resumen)

### Archivos de producción
- Nuevos: `core/tree.go`, `core/tree_layout.go`, `core/tree_cmd.go` (o helpers en `command.go`), `core/scratchpad.go` (Fase 7).
- Modificados:
  - `core/model.go` (Workspace nuevo, Window fields sticky/scratchpad, `WindowAdded`, `WindowClosed`, `focusWindow`, `FocusedWindow`, `setFloating`, `WindowParent`, `move`/insertion helpers, `nextNodeID`, FocusHistory).
  - `core/arrange.go` (partición árbol+Floating, `ComputeTreeLayout`, fullscreen skip, bordes/foco).
  - `core/layout.go` (nuevos `LayoutName`, `ValidLayout`; mantener funciones legacy).
  - `core/command.go` (tabla y handlers nuevos/cambios; `setUsage`; `cycle-layout`).
  - `core/floatcmd.go` (move legacy/direccional, resize nuevo, toggle-float opcional).
  - `core/pointerop.go` (solo verificar/adaptar si `setFloating` cambia; sin política nueva).
  - `core/rule.go` (acción `sticky` y parseo; `workspace` sin cambios de API).
  - `core/snapshot.go` (NodeSnapshot, WorkspaceSnapshot/WindowSnapshot nuevos campos derivados).
  - `core/invariants_test.go` (checker y generator).
- Sin cambios esperados (verificar): `bridge/bridge.go`, `bridge/*_test.go` (solo intake `Arrangement`, salvo tests de snapshot), `ipc/*` (el protocolo JSON reenvía comandos/outputs), `wire/`, `protocol/`, `protocols/`.
- Config/docs/scripts:
  - `config/qwertywm/config`, `config/qwertywm/bar-status.sh` (verificar, no requiere cambios), `config/waybar/scripts/qwertywm-ws.py` (verificar/opcional tooltip), `example/init`, `install.sh`, `README.md`, `PLAN.md` (si se documenta el modelo nuevo), `cmd/wmsim/main.go` (opcional mostrar tree), `example/*.txt` nuevos, `scripts/integration-test.sh`, opcional `scripts/tiling-integration-test.sh`.

### Tests nuevos/adaptados
- Nuevos:
  - `core/tree_test.go`: insert/remove/collapse/normalize/minWeight/weight properties/IDs/determinismo.
  - `core/tree_layout_test.go`: coverage, gaps, rounding, fullscreen skip, smart gaps, 1..20 hijos, areas chicas, idempotencia.
  - `core/directional_test.go`: focus left/right/up/down en grillas/splits anidados/flotantes/sin candidato/stacking fallback.
  - `core/tree_move_test.go`: move reorder, cross-parent reinsert, wrapper, container focus unit, bordes/no-op.
  - `core/layout_sway_test.go`: split h/v, toggle-split, stacking/tabbed/monocle, layout toggle list, cycle-layout ampliado, legacy tile.
  - `core/resize_test.go`: px/ppt, shrink/grow, direcciones, clamp minWeight, no-op, floating legacy/nuevo, propiedades de pesos.
  - `core/focuscontainer_test.go`: focus parent/mode_toggle, comandos sobre contenedor, invariantes.
  - `core/sticky_test.go` (Fase 6): visibilidad por output, foco, reglas, invariantes.
  - `core/scratchpad_test.go` (Fase 7): hide/show/toggle, workspace reservado, invariantes.
- Adaptados:
  - `core/model_test.go` (orden de árbol, inserción, cierre, foco, envío entre ws, fullscreen).
  - `core/layout_test.go` (legacy tile se mantiene; agregar tests de `ComputeTreeLayout` o separar).
  - `core/cyclelayout_test.go` (nuevos specs y default splith).
  - `core/floatcmd_test.go` (legacy se mantiene; nuevos resize/move).
  - `core/dialogfocus_test.go` (historial de foco y cierre).
  - `core/raise_test.go` (render order en árbol/monocle).
  - `core/globalset_test.go` (params legacy se mantienen; gaps aplican a árbol).
  - `core/usablearea_test.go`, `core/fixedsize_test.go`, `core/rule_test.go` (verificar geometría con fresh default splith y reglas float/workspace).
  - `core/invariants_test.go`, `core/invariants_meta_test.go`.
  - `core/exampleinit_test.go` (debe seguir pasando con `example/init` actualizado; no cambiar el test salvo que se agregue documentación de nuevas opciones).
  - `core/help_test.go`, `core/setusage_test.go` (si cambian usos/opciones/orden).
  - `scripts/integration-test.sh` (geometría/orden; agregar comandos nuevos).
  - `bridge/bridge_test.go` solo si el snapshot cambia expectations.

### Comandos de verificación por fase
```sh
go test ./...
go vet ./...
go run ./cmd/wmsim example/sway-tiling.txt   # o scripts de ejemplo
./build.sh                                   # binarios
# con river disponible:
eval "$(scripts/fetch-river.sh)"
scripts/smoke-test.sh
scripts/integration-test.sh
```
(si river no está instalado, las fases 1-4 se validan con tests unitarios/wmsim y las fases 5/8 ejecutan la matriz headless en CI/entorno con river/foot/jq).

---

## 10. Mapping final de binds para `~/.config/qwertywm/config` (equivalente a sway)

Reemplazo del bloque `# ── Foco / layout / ventanas ──` (líneas 72-94 actuales) y reglas relacionadas:

```sh
# ── Foco direccional (equivalente sway: focus left/down/up/right) ──
qwertywmctl bind $mod+h focus left
qwertywmctl bind $mod+j focus down
qwertywmctl bind $mod+k focus up
qwertywmctl bind $mod+l focus right
qwertywmctl bind $mod+Left focus left
qwertywmctl bind $mod+Down focus down
qwertywmctl bind $mod+Up focus up
qwertywmctl bind $mod+Right focus right

# ── Mover ventanas en el tiling (equivalente sway: move left/down/up/right) ──
qwertywmctl bind $mod+Shift+h move left
qwertywmctl bind $mod+Shift+j move down
qwertywmctl bind $mod+Shift+k move up
qwertywmctl bind $mod+Shift+l move right
qwertywmctl bind $mod+Shift+Left move left
qwertywmctl bind $mod+Shift+Down move down
qwertywmctl bind $mod+Shift+Up move up
qwertywmctl bind $mod+Shift+Right move right

# ── Resize de splits / ventanas (sway config usaba px o ppt) ──
qwertywmctl bind $mod+Ctrl+h resize shrink width 10 px
qwertywmctl bind $mod+Ctrl+j resize grow height 10 px
qwertywmctl bind $mod+Ctrl+k resize shrink height 10 px
qwertywmctl bind $mod+Ctrl+l resize grow width 10 px
qwertywmctl bind $mod+Ctrl+Left resize shrink width 10 px
qwertywmctl bind $mod+Ctrl+Down resize grow height 10 px
qwertywmctl bind $mod+Ctrl+Up resize shrink height 10 px
qwertywmctl bind $mod+Ctrl+Right resize grow width 10 px
# variante en porcentaje (reemplazar o duplicar en otros mods si se prefiere):
# qwertywmctl bind $mod+Alt+h resize shrink width 5 ppt
# qwertywmctl bind $mod+Alt+l resize grow width 5 ppt

# ── Layouts estilo sway ──
qwertywmctl bind $mod+s layout stacking
qwertywmctl bind $mod+t layout tabbed
qwertywmctl bind $mod+v layout toggle split
qwertywmctl bind $mod+space layout toggle stacking tabbed splith splitv

# ── Foco de contenedor ──
qwertywmctl bind $mod+a focus parent
qwertywmctl bind $mod+Shift+x focus mode_toggle

# ── Floating / fullscreen / scratchpad ──
qwertywmctl bind $mod+Shift+space toggle-float 820x710
qwertywmctl bind $mod+minus scratchpad show
qwertywmctl bind $mod+Shift+minus move scratchpad
qwertywmctl bind $mod+f toggle-fullscreen
qwertywmctl bind $mod+q close

# ── Mouse (se mantiene lo existente; ver nota de conflictos) ──
qwertywmctl bind-pointer $mod+Left move
qwertywmctl bind-pointer $mod+Right resize
# sway tenía: floating_modifier Super normal / Super+button3 floating toggle / Super+button2 kill.
# En qwertywm el botón derecho con Super ya está tomado por resize (pedido del usuario),
# así que se conserva; alternativas opcionales:
# qwertywmctl bind-pointer $mod+Middle close        # ~ kill con botón central
# qwertywmctl bind-pointer $mod+Ctrl+Right toggle-float
```

Notas de mapping:
- **`Super+r` modo resize**: sway usa `bindsym $mod+r mode "resize"` con `h/j/k/l`, flechas, Return/Escape. qwertywm no tiene binding modes (lista no-goal en `PLAN.md`); los binds `Super+Ctrl+h/j/k/l` y `Super+Ctrl+flechas` son el equivalente directo y están siempre activos. `Super+r` queda libre (o se puede usar para otra cosa); si se quiere el modo literal, hacerlo sería una feature separada de “binding modes” (no incluida en este plan).
- **Reglas**: mantener las actuales:
  ```sh
  qwertywmctl rule add -app-id mpv-float float
  qwertywmctl rule add -app-id mpv-float sticky     # Fase 6
  qwertywmctl rule add -app-id mpv workspace 4      # existente
  ```
  y el resto de reglas float (pulsemixer, ncpamixer, bluetui, openwiz, openbroadlink, gcr-prompter) igual.
- **`toggle-float 820x710`**: requiere la extensión opcional de `toggle-float` (Fase 5). Si no se implementa, usar `qwertywmctl bind $mod+Shift+space toggle-float` y el tamaño/centro por defecto; o un wrapper `spawn` con `qwertywmctl togg...` si se agregan `resize set`/`move position center`.
- **`Super+minus` / `Super+Shift+minus`**: requieren Fase 7 (scratchpad). Hasta entonces se pueden comentar; si no se implementa scratchpad, usar el workspace oculto `scratch` como hasta ahora (no equivalente exacto).
- **`Super+s` / `Super+t`**: no chocan con los binds actuales (`$mod+Shift+s`, `$mod+Shift+t` existentes quedan igual).
- **Workspaces 1-20**: se mantienen sin cambios (bloque de `qwertywm-ws`).
- En `config/qwertywm/config` actual también quitar/reemplazar:
  - líneas 73-80 `focus prev/next` → direccional;
  - 81-84 `swap prev/next` → `move`;
  - 85-86 `cycle-layout` → `layout ...`;
  - 89-92 `spawn qwertywmctl set main-ratio`/`resize vertical` → `resize shrink/grow width/height`;
  - opcionalmente las líneas 15-17 `set main-ratio/main-count/main-location` se dejan comentadas como legacy o se eliminan (no afectan al layout de árbol).
- `example/init` debe documentar todos los comandos nuevos con el prefijo `weirctl`/`bind` para que `TestExampleInitMentionsEveryCommand` pase; incluir variantes comentadas de `layout`, `split`, `toggle-split`, `focus parent|mode_toggle|left...`, `move left...`, `resize ...`, `scratchpad`, `rule ... sticky`.

---

## 11. Limitaciones y decisiones abiertas (explícitas)

1. **Sin barra de tabs/stacking real**: `tabbed`/`stacking` se emulan como monocle con foco arriba; no se dibujan títulos ni tabs dentro de qwertywm (river no ofrece superficie de decoración al WM; el diseño de qwertywm es no dibujar). Una barra externa puede leer `tree`/`windows`/`focused` del snapshot.
2. **Sin binding modes**: `mode resize` de sway no se implementa; binds directos `Super+Ctrl+...` cubren resize.
3. **Sticky limitado a un output**: por `Arrangement` con un solo `Placement` por ventana; sticky en todos los workspaces del output donde vive, no en todos los outputs a la vez. Si en el futuro se quiere sticky global multi-output, habría que cambiar `Arrangement` a placements por (ventana, output) o duplicar render en bridge; fuera de este plan.
4. **Foco direccional no cruza outputs**: al borde no hay candidato → no-op; para monitores está `focus-output left|right|up|down`. (Se puede agregar fallback configurable en una fase posterior si se desea replicar el cruce entre outputs de sway.)
5. **`focus parent`/`mode_toggle` sin feedback visual de contenedor**: river pinta bordes por ventana; la ventana de teclado conserva el borde enfocado. El estado se expone en snapshot (`focus_mode`, `focused_container`) y afecta comandos.
6. **Legacy layouts y `main-*`**: quedan como compatibilidad deprecada; no tienen efecto visual en `splith`/`splitv`/`stacking`/`tabbed`/`monocle`. `swap`/`zoom` se mantienen como alias deprecados sobre el árbol.
7. **Scratchpad**: Fase 7 opcional; no bloquea el objetivo principal. Si no se implementa, los binds `Super+minus`/`Super+Shift+minus` quedan sin efecto/comentados.
8. **`move <dir>` sobre flotante sin `<px>`**: paso fijo `20px` (decisión documentada en help); `move <dir> <px>` conserva exactitud en píxeles.
9. **Reglas aplicadas antes de la primera dimensión**: las reglas `float`/`sticky`/`workspace` pueden mover la ventana fuera del árbol antes de `ActualW/H`; `setFloating`/`MoveWindowToWorkspace` deben tolerar `Root == nil` y no asumir hoja presente (ver Fase 2 tests de reglas).

---

## 12. Referencias rápidas del código actual

- `core/model.go`: `Workspace` 71-81; `NewModel` 235-254; `ensureWorkspace` 270-284; `removeFromWorkspace` 344-374; `WindowAdded` 506-534; `WindowClosed` 552-585; `WindowParent` 605-621; `WindowDimensionsHint` 623-644; `setFloating` 677-699; `focusWindow` 759-779; `FocusedWindow` 782-792.
- `core/arrange.go`: `Placement`/`Arrangement` 3-55; `Arrange` 59-153; `partition` 157-173; `borderFor` 175-182; `tiledEdges` 187-202; `insetForBorder` 241-246.
- `core/layout.go`: `LayoutName` 16-25; `LayoutParams` 30-45; `Clamp` 64-87; `ComputeLayout` 96-113; `arrangeMonocle/Tabbed/Fibonacci/Columns/Tile` 124-225; `splitEven` 302-358.
- `core/command.go`: tabla 52-95; `cmdFocus` 125-146; `cmdSwap` 148-172; `cmdZoom` 174-195; `MoveWindowToWorkspace` 355-367; layout commands 483-563; `setUsage` 568-586; `cmdSet` 606-737; toggles 799-827; `cmdGet` 848-872.
- `core/floatcmd.go`: `floatFocused` 8-23; `cmdMove` 25-43; `cmdSnap` 45-71; `cmdResize` 73-118; `direction` 120-138.
- `core/pointerop.go`: `StartPointerOp` 25-49; `PointerOpDelta` 56-94.
- `core/rule.go`: `RuleAction` 12-18; `applyRules` 75-98; `parseRule` 141-181.
- `core/snapshot.go`: `Snapshot` 12-21; `WorkspaceSnapshot` 65-73; `WindowSnapshot` 75-100; `Snapshot()` 109-213.
- `core/invariants_test.go`: generator 57-227; `checkInvariants` 231-374.
- `bridge/bridge.go`: `manage` 593-656; `applyWindowManageState` 660-720; `render/applyRenderState` 732-785.
- Consumidores: `config/qwertywm/bar-status.sh`; `config/waybar/scripts/qwertywm-ws.py`; `cmd/qwertywm/main.go:115`; `cmd/wmsim/main.go`; `scripts/integration-test.sh:66-94`; `core/exampleinit_test.go`.

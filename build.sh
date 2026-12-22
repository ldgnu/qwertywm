#!/bin/sh
set -e

echo "==> qwertywm build"
echo ""

build() {
    echo "  go build ./cmd/$1"
    go build -trimpath -ldflags="-s -w" ./cmd/$1
}

build qwertywm
build qwertywmctl
build qwertywm-helper

echo ""
echo "==> qwertywm-pointer-focus build (C)"
echo ""
POINTER_DIR=cmd/qwertywm-pointer-focus
PROTO_XML="$POINTER_DIR/wlr-layer-shell-unstable-v1.xml"
PROTO_H="$POINTER_DIR/wlr-layer-shell-unstable-v1-client-protocol.h"
PROTO_C="$POINTER_DIR/wlr-layer-shell-unstable-v1-protocol.c"
wayland-scanner client-header "$PROTO_XML" "$PROTO_H"
wayland-scanner private-code "$PROTO_XML" "$PROTO_C"
"${CC:-gcc}" -O2 -Wall -Wextra $(pkg-config --cflags wayland-client) \
    -I"$POINTER_DIR" \
    -o qwertywm-pointer-focus \
    "$POINTER_DIR/pointer-focus.c" "$PROTO_C" \
    $(pkg-config --libs wayland-client)

echo ""
echo "Listo:"
ls -lh qwertywm qwertywmctl qwertywm-helper qwertywm-pointer-focus
echo ""
echo "Instalar: sudo cp qwertywm qwertywmctl qwertywm-helper /usr/local/bin/"
echo "          install -m755 qwertywm-pointer-focus ~/.local/bin/qwertywm-pointer-focus"
echo "Symlinks: ln -sf /usr/local/bin/qwertywm-helper ~/.local/bin/qwertywm-ws"
echo "          ln -sf /usr/local/bin/qwertywm-helper ~/.local/bin/qwerty-monitors"

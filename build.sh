#!/bin/sh
set -e

echo "==> qwertywm build"
echo ""

build() {
    echo "  go build ./cmd/$1"
    go build -ldflags="-s -w" ./cmd/$1
}

build qwertywm
build qwertywmctl
build qwertywm-helper

echo ""
echo "Listo:"
ls -lh qwertywm qwertywmctl qwertywm-helper
echo ""
echo "Instalar: sudo cp qwertywm qwertywmctl qwertywm-helper /usr/local/bin/"
echo "Symlinks: ln -sf /usr/local/bin/qwertywm-helper ~/.local/bin/qwertywm-ws"
echo "          ln -sf /usr/local/bin/qwertywm-helper ~/.local/bin/qwerty-monitors"

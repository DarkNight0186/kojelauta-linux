#!/bin/sh
# Builds the window and the program into dist/. Needs Go, a C compiler and the development files of GTK 4.
# The game mod is already built (app/mod/Kojelauta.dll); mod/build.sh makes it again.
set -e
cd "$(dirname "$0")"
VERSION="${VERSION:-2.0.0}"
mkdir -p app/window dist
${CC:-gcc} -O2 -Wall -Wextra -Wno-unused-parameter -Wno-deprecated-declarations window/window.c -o app/window/window $(pkg-config --cflags --libs gtk4 gio-unix-2.0) -lm -s
cd app
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o ../dist/kojelauta .
echo "built dist/kojelauta"

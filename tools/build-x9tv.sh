#!/bin/sh
# build-x9tv.sh — static ARMv7 build of tv/ (the on-projector TV service) for
# the TOPTRO X9 (Linux 4.19 armv7l). Produces ./out/x9tv; the web page and
# channel list are embedded. Needs the Go toolchain (GOARM=7, no cgo).
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/out"
mkdir -p "$OUT"
cd "$HERE/../tv"
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags='-s -w' -o "$OUT/x9tv" .
file "$OUT/x9tv"

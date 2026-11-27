#!/bin/sh
# build-x9snap.sh — static ARMv7 build of tools/x9snap.c for the TOPTRO X9
# (Linux 4.19 armv7l, glibc 2.31), same toolchain as exploit/build-dropbear.sh.
# Produces ./out/x9snap.
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
OUT="$HERE/out"
mkdir -p "$OUT"

docker run --rm -v "$HERE/..":/src:ro -v "$OUT":/out debian:bookworm-slim bash -exc '
apt-get update -qq && apt-get install -qq gcc-arm-linux-gnueabihf libc6-dev-armhf-cross >/dev/null
arm-linux-gnueabihf-gcc -static -O2 -Wall -o /tmp/x9snap /src/tools/x9snap.c
arm-linux-gnueabihf-strip /tmp/x9snap
cp /tmp/x9snap /out/
echo BUILT; ls -la /out/'

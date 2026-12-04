#!/bin/sh
# Packs <cache>/rootfs, the yip binary and the guest init script into an
# initramfs. Everything is owned by root inside the archive, no root is needed
# to build it.
set -eu

cache=${1:?usage: build-initramfs.sh <cache dir> <yip binary> <init script> <output>}
yip=${2:?}
init=${3:?}
out=${4:?}

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

cp -a "$cache/rootfs/." "$stage/"
mkdir -p "$stage/proc" "$stage/sys" "$stage/dev" "$stage/tmp" "$stage/run"
install -m 0755 "$yip" "$stage/usr/bin/yip"
install -m 0755 "$init" "$stage/init"

(cd "$stage" && find . | cpio --quiet -o -H newc -R 0:0) | gzip -1 >"$out"

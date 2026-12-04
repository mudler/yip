#!/bin/sh
# Installs the userland of the test guest (busybox, kpartx, mkfs.ext4 and a
# kernel with its modules) from Alpine packages into <cache>/rootfs. It runs as
# a normal user and does nothing when the rootfs already exists.
#
# It downloads apk-tools-static from the Alpine mirror and runs it to unpack
# the packages. Alpine signs its repositories, but the signatures are not
# checked here (--allow-untrusted), so run it only where you trust the mirror
# connection.
set -eu

cache=${1:?usage: build-rootfs.sh <cache dir>}
branch=${ALPINE_BRANCH:-v3.24}
mirror=https://dl-cdn.alpinelinux.org/alpine/$branch

[ -e "$cache/rootfs/boot/vmlinuz-virt" ] && exit 0

mkdir -p "$cache/dl"
cd "$cache/dl"

curl -fsSL -o APKINDEX.tar.gz "$mirror/main/x86_64/APKINDEX.tar.gz"
version=$(tar -xzOf APKINDEX.tar.gz APKINDEX | awk '/^P:/{p=$0} /^V:/{if (p=="P:apk-tools-static") {print substr($0,3); exit}}')
curl -fsSL -o apk-tools-static.apk "$mirror/main/x86_64/apk-tools-static-$version.apk"
tar -xzf apk-tools-static.apk sbin/apk.static 2>/dev/null

rm -rf "$cache/rootfs"
./sbin/apk.static --usermode --no-scripts --no-cache --allow-untrusted --arch x86_64 \
  -X "$mirror/main" -X "$mirror/community" \
  --root "$cache/rootfs" --initdb add \
  busybox-static multipath-tools e2fsprogs e2fsprogs-extra xfsprogs btrfs-progs blkid util-linux-misc cryptsetup kmod linux-virt

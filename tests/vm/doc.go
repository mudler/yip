// Package vm runs yip inside a small QEMU guest, on a real kernel, so that the
// layout plugin meets real device-mapper devices, kpartx and sysfs.
//
// Run it on purpose, it is not part of a plain `go test ./...`:
//
//	YIP_VM=1 go test -tags vm -v -timeout 15m ./tests/vm
//
// It needs qemu-system-x86_64, curl, cpio and gzip. The first run downloads an
// Alpine userland into the cache directory (YIP_VM_CACHE, default
// <user cache dir>/yip-vm). Nothing is created on the host besides files under
// the cache and a temporary directory: the loop device, the device-mapper disk
// and the partitions all live in the guest. YIP_VM_SRC points at another yip
// checkout to test instead of this one.
package vm

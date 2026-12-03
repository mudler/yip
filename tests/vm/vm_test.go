//go:build vm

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

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLayoutOnADeviceMapperDisk(t *testing.T) {
	log := bootGuest(t, "loop", nil)
	for _, step := range []string{"add_partitions", "expand_partition"} {
		expectPass(t, log, step)
	}
}

// TestLayoutOnAMultipathDisk gives the guest one disk image through two SCSI
// controllers, with the same serial and WWN on both. multipathd in the guest
// merges them into one device-mapper disk, which yip then partitions.
func TestLayoutOnAMultipathDisk(t *testing.T) {
	image := filepath.Join(t.TempDir(), "multipath.img")
	f, err := os.Create(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(512 << 20); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	args := []string{}
	for i := 0; i < 2; i++ {
		args = append(args,
			"-drive", fmt.Sprintf("if=none,id=path%d,file=%s,format=raw,file.locking=off", i, image),
			"-device", fmt.Sprintf("virtio-scsi-pci,id=ctl%d", i),
			"-device", fmt.Sprintf("scsi-hd,bus=ctl%d.0,drive=path%d,serial=YIPMPATH0001,wwn=0x5000c50015ea71ac,share-rw=on", i, i),
		)
	}
	log := bootGuest(t, "multipath", args)
	for _, step := range []string{"multipath_map", "add_partitions", "expand_partition"} {
		expectPass(t, log, step)
	}
}

func expectPass(t *testing.T, log, step string) {
	t.Helper()
	if !strings.Contains(log, "VM-RESULT PASS "+step) {
		t.Errorf("step %s did not pass in the guest", step)
	}
}

// bootGuest builds yip and the initramfs, boots the guest with the given
// scenario and returns what it printed on the console.
func bootGuest(t *testing.T, scenario string, extra []string) string {
	t.Helper()
	if os.Getenv("YIP_VM") == "" {
		t.Skip("set YIP_VM=1 to boot the QEMU guest")
	}
	qemu, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		t.Skip("qemu-system-x86_64 is not installed")
	}

	here, _ := os.Getwd()
	src := os.Getenv("YIP_VM_SRC")
	if src == "" {
		src = filepath.Join(here, "..", "..")
	}
	cache := os.Getenv("YIP_VM_CACHE")
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		cache = filepath.Join(dir, "yip-vm")
	}
	work := t.TempDir()

	run(t, here, nil, "sh", "guest/build-rootfs.sh", cache)

	yip := filepath.Join(work, "yip")
	run(t, src, []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64"}, "go", "build", "-o", yip, ".")

	initramfs := filepath.Join(work, "initramfs.gz")
	run(t, here, nil, "sh", "guest/build-initramfs.sh", cache, yip, filepath.Join(here, "guest", "init"), initramfs)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	args := []string{
		"-m", "1024",
		"-nographic", "-no-reboot",
		"-kernel", filepath.Join(cache, "rootfs", "boot", "vmlinuz-virt"),
		"-initrd", initramfs,
		"-append", "console=ttyS0 panic=-1 quiet yip_scenario=" + scenario,
	}
	if _, err := os.Stat("/dev/kvm"); err == nil && runtime.GOARCH == "amd64" {
		args = append(args, "-enable-kvm", "-cpu", "host")
	}
	args = append(args, extra...)
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, qemu, args...)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Logf("guest output:\n%s", out.String())
		t.Fatalf("qemu: %v", err)
	}
	t.Cleanup(func() {
		if t.Failed() || testing.Verbose() {
			t.Logf("guest output:\n%s", out.String())
		}
	})
	return out.String()
}

func run(t *testing.T, dir string, env []string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

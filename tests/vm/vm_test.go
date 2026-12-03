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

// TestLayoutOnPlainDisks attaches a SCSI, an NVMe and a virtio disk. Their
// partitions are named differently by the kernel (sda1, nvme0n1p1, vdb1), and
// yip finds each one through sysfs.
func TestLayoutOnPlainDisks(t *testing.T) {
	dir := t.TempDir()
	disk := func(name string) string {
		image := filepath.Join(dir, name+".img")
		f, err := os.Create(image)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(512 << 20); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return image
	}

	args := []string{
		"-drive", "if=none,id=scsi0,format=raw,file=" + disk("scsi"),
		"-device", "virtio-scsi-pci,id=ctl0",
		"-device", "scsi-hd,bus=ctl0.0,drive=scsi0,serial=YIPSCSI0001",
		"-drive", "if=none,id=nvme0,format=raw,file=" + disk("nvme"),
		"-device", "nvme,drive=nvme0,serial=YIPNVME0001",
		"-drive", "if=none,id=virt0,format=raw,file=" + disk("virtio"),
		"-device", "virtio-blk-pci,drive=virt0,serial=YIPVIRT0001",
	}
	log := bootGuest(t, "plain", args)
	for _, kind := range []string{"scsi", "nvme", "virtio"} {
		for _, step := range []string{"add_partitions_", "expand_partition_"} {
			expectPass(t, log, step+kind)
		}
	}
}

// TestLayoutLeavesAnEncryptedPersistentPartitionAlone puts the persistent
// filesystem inside a LUKS volume. The stage that grows the partition finds the
// label on the opened mapping and must skip it without failing the boot, on a
// plain disk and on a device-mapper disk whose partition comes from kpartx.
func TestLayoutLeavesAnEncryptedPersistentPartitionAlone(t *testing.T) {
	image := filepath.Join(t.TempDir(), "virtio.img")
	f, err := os.Create(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(512 << 20); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	t.Run("plain disk", func(t *testing.T) {
		log := bootGuest(t, "luks", []string{
			"-drive", "if=none,id=virt0,format=raw,file=" + image,
			"-device", "virtio-blk-pci,drive=virt0,serial=YIPVIRT0001",
		})
		for _, step := range []string{"luks_skipped_virtio", "luks_untouched_virtio"} {
			expectPass(t, log, step)
		}
	})
	t.Run("device-mapper disk", func(t *testing.T) {
		log := bootGuest(t, "luks-dm", nil)
		for _, step := range []string{"luks_skipped_dm", "luks_untouched_dm"} {
			expectPass(t, log, step)
		}
	})
}

// TestLayoutOnTwoDisksWithTheSamePartitionName gives two disks a partition with
// the same name. /dev/disk/by-partlabel/<name> is global and can point to the
// partition of either disk, so the partition to format has to be found through
// the disk that was asked for.
func TestLayoutOnTwoDisksWithTheSamePartitionName(t *testing.T) {
	dir := t.TempDir()
	args := []string{}
	for i, serial := range []string{"YIPVIRTA001", "YIPVIRTB001"} {
		image := filepath.Join(dir, fmt.Sprintf("disk%d.img", i))
		f, err := os.Create(image)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(512 << 20); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		args = append(args,
			"-drive", fmt.Sprintf("if=none,id=virt%d,format=raw,file=%s", i, image),
			"-device", fmt.Sprintf("virtio-blk-pci,drive=virt%d,serial=%s", i, serial),
		)
	}
	log := bootGuest(t, "twodisks", args)
	for _, step := range []string{"first_disk_untouched", "second_disk_formatted", "reinstall_first_disk", "expand_second_disk"} {
		expectPass(t, log, step)
	}
}

// TestLayoutWithOtherFilesystems creates the partition with xfs and btrfs and
// grows it, on a plain disk and on a device-mapper disk. Each filesystem is
// grown by its own code.
func TestLayoutWithOtherFilesystems(t *testing.T) {
	for _, fs := range []string{"xfs", "btrfs"} {
		t.Run(fs+" on a plain disk", func(t *testing.T) {
			image := filepath.Join(t.TempDir(), "virtio.img")
			f, err := os.Create(image)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Truncate(400 << 20); err != nil {
				t.Fatal(err)
			}
			_ = f.Close()
			log := bootGuest(t, "plain yip_fs="+fs, []string{
				"-drive", "if=none,id=scsi0,format=raw,file=" + image,
				"-device", "virtio-scsi-pci,id=ctl0",
				"-device", "scsi-hd,bus=ctl0.0,drive=scsi0,serial=YIPSCSI0001",
			})
			for _, step := range []string{"add_partitions_scsi", "expand_partition_scsi"} {
				expectPass(t, log, step)
			}
		})
		t.Run(fs+" on a device-mapper disk", func(t *testing.T) {
			log := bootGuest(t, "loop yip_fs="+fs, nil)
			for _, step := range []string{"add_partitions", "expand_partition"} {
				expectPass(t, log, step)
			}
		})
	}
}

// TestLayoutAfterARebootFindsThePartitionAgain creates the partition in one
// boot of the guest and grows it in a second boot with the same disks. In the
// second boot nothing runs kpartx: the partition devices have to come back from
// the disk (on multipath, from multipathd and udev) and the label has to
// resolve to them.
func TestLayoutAfterARebootFindsThePartitionAgain(t *testing.T) {
	newImage := func(t *testing.T) string {
		image := filepath.Join(t.TempDir(), "disk.img")
		f, err := os.Create(image)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(512 << 20); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return image
	}

	t.Run("multipath disk", func(t *testing.T) {
		image := newImage(t)
		args := []string{}
		for i := 0; i < 2; i++ {
			args = append(args,
				"-drive", fmt.Sprintf("if=none,id=path%d,file=%s,format=raw,file.locking=off", i, image),
				"-device", fmt.Sprintf("virtio-scsi-pci,id=ctl%d", i),
				"-device", fmt.Sprintf("scsi-hd,bus=ctl%d.0,drive=path%d,serial=YIPMPATH0001,wwn=0x5000c50015ea71ac,share-rw=on", i, i),
			)
		}
		first := bootGuest(t, "multipath yip_phase=1", args)
		for _, step := range []string{"multipath_map", "add_partitions"} {
			expectPass(t, first, step)
		}
		second := bootGuest(t, "multipath yip_phase=2", args)
		for _, step := range []string{"multipath_map", "partition_after_reboot", "expand_partition"} {
			expectPass(t, second, step)
		}
	})
	t.Run("plain disk", func(t *testing.T) {
		image := newImage(t)
		args := []string{
			"-drive", "if=none,id=virt0,format=raw,file=" + image,
			"-device", "virtio-blk-pci,drive=virt0,serial=YIPVIRT0001",
		}
		first := bootGuest(t, "plain yip_phase=1", args)
		expectPass(t, first, "add_partitions_virtio")
		second := bootGuest(t, "plain yip_phase=2", args)
		for _, step := range []string{"partition_after_reboot_virtio", "expand_partition_virtio"} {
			expectPass(t, second, step)
		}
	})
}

// TestLayoutOnAMultipathDiskWithAFailedPath takes one of the two paths offline
// before yip runs. All I/O on that path fails, multipath has to carry the layout
// through the other one.
func TestLayoutOnAMultipathDiskWithAFailedPath(t *testing.T) {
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
	log := bootGuest(t, "multipath yip_pathfail=1", args)
	for _, step := range []string{"multipath_map", "path_offline", "path_unusable", "add_partitions", "expand_partition"} {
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

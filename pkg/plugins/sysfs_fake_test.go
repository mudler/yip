package plugins

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// fakeSysfs builds the parts of /sys that the block device helpers read, under
// a temporary root. It lays out the same symlinks the kernel does: every
// /sys/class/block/<name> points into /sys/devices, a partition lives in the
// directory of its disk, and a device-mapper device has a dm/ directory, one
// slaves/ entry per device it sits on and a holders/ entry per device on top.
type fakeSysfs struct {
	t    *testing.T
	root string
}

func newFakeSysfs(t *testing.T) *fakeSysfs {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sys/class/block"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeSysfs{t: t, root: root}
}

// dir is the fake /sys/class/block.
func (f *fakeSysfs) dir() string {
	return filepath.Join(f.root, "sys/class/block")
}

// sysfs reads the fake tree.
func (f *fakeSysfs) sysfs() blockSysfs {
	return blockSysfs{dir: f.dir(), isNode: func(os.FileInfo) bool { return true }}
}

// useFakeSysfs points the layout plugin at the fake tree for the test.
func useFakeSysfs(t *testing.T, f *fakeSysfs) {
	t.Helper()
	prev := sysfsBlock
	sysfsBlock = f.sysfs()
	prevTimeout := deviceNodeTimeout
	// The devices of a fake sysfs have no node under /dev to wait for.
	deviceNodeTimeout = 0
	t.Cleanup(func() { sysfsBlock = prev; deviceNodeTimeout = prevTimeout })
}

// write creates a file below /sys/class/block, with its directories.
func (f *fakeSysfs) write(rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.dir(), rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// link points /sys/class/block/<name> at the device directory devDir, given
// relative to /sys/devices.
func (f *fakeSysfs) link(name, devDir string) string {
	f.t.Helper()
	target := filepath.Join(f.root, "sys/devices", devDir)
	if err := os.MkdirAll(target, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(f.dir(), name)); err != nil {
		f.t.Fatal(err)
	}
	return target
}

func (f *fakeSysfs) disk(name, parentDir string) {
	f.link(name, filepath.Join(parentDir, "block", name))
}

func (f *fakeSysfs) partition(disk, name, parentDir string) {
	f.link(name, filepath.Join(parentDir, "block", disk, name))
}

// plainDisk adds a disk with the given partitions, numbered from 1.
func (f *fakeSysfs) plainDisk(disk string, parts ...string) {
	f.t.Helper()
	pci := filepath.Join("pci0000:00", disk)
	f.disk(disk, pci)
	for i, p := range parts {
		f.partition(disk, p, pci)
		f.write(filepath.Join(disk, p, "partition"), strconv.Itoa(i+1)+"\n")
	}
}

// mapper adds a device-mapper device sitting on the given devices.
func (f *fakeSysfs) mapper(name string, slaves ...string) {
	f.t.Helper()
	dir := f.link(name, filepath.Join("virtual/block", name))
	for _, sub := range []string{"dm", "slaves"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			f.t.Fatal(err)
		}
	}
	for _, slave := range slaves {
		target, err := filepath.EvalSymlinks(filepath.Join(f.dir(), slave))
		if err != nil {
			f.t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "slaves", slave)); err != nil {
			f.t.Fatal(err)
		}
	}
}

// holder lists part among the holders of disk.
func (f *fakeSysfs) holder(disk, part string) {
	f.t.Helper()
	target, err := filepath.EvalSymlinks(filepath.Join(f.dir(), part))
	if err != nil {
		f.t.Fatal(err)
	}
	holders := filepath.Join(f.dir(), disk, "holders")
	if err := os.MkdirAll(holders, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(holders, part)); err != nil {
		f.t.Fatal(err)
	}
}

// dmPartition adds a device-mapper device that kpartx made for partition
// number of disk. kpartx names the dm uuid "part<N>-<uuid of the disk>".
func (f *fakeSysfs) dmPartition(disk, name, diskUUID string, number int) {
	f.t.Helper()
	f.mapper(name, disk)
	f.write(filepath.Join(name, "dm", "uuid"), "part"+strconv.Itoa(number)+"-"+diskUUID+"\n")
	f.holder(disk, name)
}

// dmDisk adds a device-mapper disk whose partitions are the given dm devices,
// numbered from 1.
func (f *fakeSysfs) dmDisk(disk, diskUUID string, parts ...string) {
	f.t.Helper()
	f.mapper(disk)
	f.write(filepath.Join(disk, "dm", "uuid"), diskUUID+"\n")
	if err := os.MkdirAll(filepath.Join(f.dir(), disk, "holders"), 0o755); err != nil {
		f.t.Fatal(err)
	}
	for i, p := range parts {
		f.dmPartition(disk, p, diskUUID, i+1)
	}
}

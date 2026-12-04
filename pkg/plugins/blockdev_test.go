package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLookupPartition(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(f *fakeSysfs)
		disk   string
		number int
		want   string
	}{
		{
			name:   "plain disk without separator",
			setup:  func(f *fakeSysfs) { f.plainDisk("sda", "sda1", "sda2") },
			disk:   "/dev/sda",
			number: 2,
			want:   "/dev/sda2",
		},
		{
			name:   "nvme disk",
			setup:  func(f *fakeSysfs) { f.plainDisk("nvme0n1", "nvme0n1p1", "nvme0n1p2") },
			disk:   "/dev/nvme0n1",
			number: 1,
			want:   "/dev/nvme0n1p1",
		},
		{
			name:   "device-mapper disk resolves to the dm node of the partition",
			setup:  func(f *fakeSysfs) { f.dmDisk("dm-0", "mpath-3600a0", "dm-5", "dm-6") },
			disk:   "/dev/dm-0",
			number: 2,
			want:   "/dev/dm-6",
		},
		{
			name: "partition of another disk with the same number is ignored",
			setup: func(f *fakeSysfs) {
				f.plainDisk("sda", "sda1")
				f.plainDisk("sdb", "sdb1")
			},
			disk:   "/dev/sdb",
			number: 1,
			want:   "/dev/sdb1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeSysfs(t)
			tt.setup(f)
			got, err := f.sysfs().lookupPartition(tt.disk, tt.number)
			if err != nil {
				t.Fatalf("lookupPartition() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("lookupPartition() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLookupPartitionErrors(t *testing.T) {
	t.Run("disk missing from sysfs reports ErrNotBlockDevice", func(t *testing.T) {
		f := newFakeSysfs(t)
		_, err := f.sysfs().lookupPartition("/tmp/disk.img", 1)
		if !errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want ErrNotBlockDevice", err)
		}
	})
	t.Run("missing partition number is an error", func(t *testing.T) {
		f := newFakeSysfs(t)
		f.plainDisk("sda", "sda1")
		_, err := f.sysfs().lookupPartition("/dev/sda", 2)
		if err == nil || errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want a partition-not-found error", err)
		}
	})
	t.Run("a partition of a sibling disk is never returned", func(t *testing.T) {
		f := newFakeSysfs(t)
		f.plainDisk("sda")
		f.plainDisk("sdb", "sdb1")
		if got, err := f.sysfs().lookupPartition("/dev/sda", 1); err == nil {
			t.Errorf("lookupPartition() = %q, want an error", got)
		}
	})
	t.Run("two partitions with the same number on a plain disk is an error", func(t *testing.T) {
		f := newFakeSysfs(t)
		f.plainDisk("sda", "sda1")
		f.write("sda/sda9/partition", "1\n")
		got, err := f.sysfs().lookupPartition("/dev/sda", 1)
		if err == nil {
			t.Errorf("lookupPartition() = %q, want an ambiguity error", got)
		}
	})
	t.Run("two partition maps with the same number on a dm disk is an error", func(t *testing.T) {
		f := newFakeSysfs(t)
		f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
		f.dmPartition("dm-0", "dm-6", "mpath-3600a0", 1)
		got, err := f.sysfs().lookupPartition("/dev/dm-0", 1)
		if err == nil {
			t.Errorf("lookupPartition() = %q, want an ambiguity error", got)
		}
	})
	t.Run("dm disk without the partition map is an error", func(t *testing.T) {
		f := newFakeSysfs(t)
		f.dmDisk("dm-0", "mpath-3600a0")
		_, err := f.sysfs().lookupPartition("/dev/dm-0", 1)
		if err == nil || errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want a partition-not-found error", err)
		}
	})
}

func TestIsDeviceMapper(t *testing.T) {
	f := newFakeSysfs(t)
	f.plainDisk("sda", "sda1")
	f.dmDisk("dm-0", "mpath-3600a0")
	if !f.sysfs().isDeviceMapper("/dev/dm-0") {
		t.Error("dm-0 should be a device-mapper disk")
	}
	if f.sysfs().isDeviceMapper("/dev/sda") {
		t.Error("sda should not be a device-mapper disk")
	}
	if f.sysfs().isDeviceMapper("/tmp/disk.img") {
		t.Error("an image file should not be a device-mapper disk")
	}
}

func TestIsDeviceMapperFollowsLinks(t *testing.T) {
	f := newFakeSysfs(t)
	f.dmDisk("dm-0", "mpath-3600a0")

	// /dev/mapper/<name> is a link to /dev/dm-N, and sysfs only knows the dm-N name.
	devDir := t.TempDir()
	node := filepath.Join(devDir, "dm-0")
	if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(devDir, "mp")
	if err := os.Symlink(node, link); err != nil {
		t.Fatal(err)
	}

	if !f.sysfs().isDeviceMapper(link) {
		t.Errorf("isDeviceMapper(%s) = false, want true for a link to a device-mapper disk", link)
	}
}

func TestResolveDisk(t *testing.T) {
	dir := t.TempDir()
	disk := filepath.Join(dir, "sda")
	if err := os.WriteFile(disk, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "by-id-link")
	if err := os.Symlink(disk, link); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveDisk(link)
	if err != nil {
		t.Fatalf("ResolveDisk() error = %v", err)
	}
	want, _ := filepath.EvalSymlinks(disk)
	if got != want {
		t.Errorf("ResolveDisk() = %q, want %q", got, want)
	}

	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "missing"), dangling); err != nil {
		t.Fatal(err)
	}
	_, err = ResolveDisk(dangling)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ResolveDisk(dangling) error = %v, want os.ErrNotExist", err)
	}
	if err == nil || !strings.Contains(err.Error(), "failed to read device link for "+dangling) {
		t.Errorf("ResolveDisk(dangling) error = %v, want it to name the link", err)
	}
}

// A disk image file is not known to sysfs, its partition device is the file
// name with the partition number appended, which is what loop devices created
// from it are named after.
func TestPartitionDeviceOfAnImageFileIsDerivedFromItsName(t *testing.T) {
	useFakeSysfs(t, newFakeSysfs(t))
	dir := t.TempDir()
	image := filepath.Join(dir, "test.img")
	if err := os.WriteFile(image, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "by-id-link")
	if err := os.Symlink(image, link); err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(image)

	for _, disk := range []string{image, link} {
		got, err := PartitionDevice(disk, 2)
		if err != nil {
			t.Fatalf("PartitionDevice(%s) error = %v", disk, err)
		}
		if got != resolved+"2" {
			t.Errorf("PartitionDevice(%s) = %q, want %q", disk, got, resolved+"2")
		}
	}

	if _, err := PartitionDevice(filepath.Join(dir, "missing"), 1); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("PartitionDevice(missing) error = %v, want os.ErrNotExist", err)
	}
}

// kpartxDisk builds a device-mapper disk dm-0 over a loop device, with the
// partitions kpartx made for it: dm-7 is partition 3, which sits on dm-0.
func kpartxDisk(t *testing.T) *fakeSysfs {
	t.Helper()
	f := newFakeSysfs(t)
	f.plainDisk("loop0")
	f.mapper("dm-0", "loop0")
	f.write("dm-0/dm/uuid", "mpath-x\n")
	f.dmPartition("dm-0", "dm-7", "mpath-x", 3)
	return f
}

func TestBackingDeviceStopsAtAKpartxPartition(t *testing.T) {
	f := kpartxDisk(t)

	got, isMapper, err := f.sysfs().backingDevice("/dev/dm-7")
	if err != nil {
		t.Fatalf("backingDevice() error = %v", err)
	}
	if got != "/dev/dm-7" || isMapper {
		t.Errorf("backingDevice() = %s, mapper %v, want /dev/dm-7, false: a kpartx partition is a partition, not a layer to follow down", got, isMapper)
	}
}

func TestBackingDeviceOfAMappingOnAKpartxPartition(t *testing.T) {
	f := kpartxDisk(t)
	f.mapper("dm-8", "dm-7") // a LUKS volume opened on the partition

	got, isMapper, err := f.sysfs().backingDevice("/dev/dm-8")
	if err != nil {
		t.Fatalf("backingDevice() error = %v", err)
	}
	if got != "/dev/dm-7" || !isMapper {
		t.Errorf("backingDevice() = %s, mapper %v, want /dev/dm-7, true", got, isMapper)
	}
}

func TestParentDiskOfAKpartxPartitionIsTheDeviceMapperDisk(t *testing.T) {
	f := kpartxDisk(t)

	got, err := f.sysfs().parentDisk("/dev/dm-7")
	if err != nil {
		t.Fatalf("parentDisk() error = %v", err)
	}
	if got != "/dev/dm-0" {
		t.Errorf("parentDisk() = %s, want /dev/dm-0", got)
	}
}

func TestPartitionNumberOfAKpartxPartitionComesFromTheDmUUID(t *testing.T) {
	f := kpartxDisk(t)

	n, err := f.sysfs().partitionNumber("/dev/dm-7")
	if err != nil {
		t.Fatalf("partitionNumber() error = %v", err)
	}
	if n != 3 {
		t.Errorf("partitionNumber() = %d, want 3, not the 7 of the device name", n)
	}
	n, err = f.sysfs().partitionNumber("/dev/sda4")
	if err != nil || n != 4 {
		t.Errorf("partitionNumber(/dev/sda4) = %d, %v, want 4", n, err)
	}
}

// A regular file is an image, whatever its name is. An image called sda must
// not be taken for the host disk /dev/sda: sysfs lists names, and the name
// alone says nothing about what the path points to.
func TestAnImageFileNamedLikeAHostDiskIsNotThatDisk(t *testing.T) {
	f := newFakeSysfs(t)
	f.plainDisk("sda", "sda1")
	f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
	// No isNode override: only a device node counts as a block device.
	sysfs := blockSysfs{dir: f.dir()}

	dir := t.TempDir()
	for _, name := range []string{"sda", "dm-0"} {
		image := filepath.Join(dir, name)
		if err := os.WriteFile(image, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := sysfs.partitionDevice(image, 1)
		if err != nil {
			t.Fatalf("partitionDevice(%s) error = %v", image, err)
		}
		if want := partitionDevicePath(image, 1); got != want {
			t.Errorf("partitionDevice(%s) = %q, want %q", image, got, want)
		}
		if sysfs.isDeviceMapper(image) {
			t.Errorf("isDeviceMapper(%s) = true, want false for an image file", image)
		}
	}
}

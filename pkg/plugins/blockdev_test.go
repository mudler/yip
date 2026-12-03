package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSysClassBlock builds a /sys/class/block look-alike in a temp dir.
type fakeSysClassBlock struct {
	t    *testing.T
	root string
}

func newFakeSysClassBlock(t *testing.T) *fakeSysClassBlock {
	t.Helper()
	return &fakeSysClassBlock{t: t, root: t.TempDir()}
}

func (f *fakeSysClassBlock) write(rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSysClassBlock) mkdir(rel string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.root, rel), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

// plainDisk adds a disk with the given partition names, numbered from 1.
func (f *fakeSysClassBlock) plainDisk(disk string, parts ...string) {
	f.t.Helper()
	f.mkdir(disk)
	for i, p := range parts {
		f.write(filepath.Join(disk, p, "partition"), string(rune('1'+i))+"\n")
	}
}

// dmDisk adds a device-mapper disk with the given dm partition devices, each
// the holder of the disk and numbered from 1 through its dm uuid.
func (f *fakeSysClassBlock) dmDisk(disk, diskUUID string, parts ...string) {
	f.t.Helper()
	f.write(filepath.Join(disk, "dm", "uuid"), diskUUID+"\n")
	f.mkdir(filepath.Join(disk, "holders"))
	for i, p := range parts {
		n := string(rune('1' + i))
		f.write(filepath.Join(p, "dm", "uuid"), "part"+n+"-"+diskUUID+"\n")
		if err := os.Symlink(filepath.Join("..", "..", p), filepath.Join(f.root, disk, "holders", p)); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestPartitionDeviceFrom(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(f *fakeSysClassBlock)
		disk   string
		number int
		want   string
	}{
		{
			name:   "plain disk without separator",
			setup:  func(f *fakeSysClassBlock) { f.plainDisk("sda", "sda1", "sda2") },
			disk:   "/dev/sda",
			number: 2,
			want:   "/dev/sda2",
		},
		{
			name:   "nvme disk",
			setup:  func(f *fakeSysClassBlock) { f.plainDisk("nvme0n1", "nvme0n1p1", "nvme0n1p2") },
			disk:   "/dev/nvme0n1",
			number: 1,
			want:   "/dev/nvme0n1p1",
		},
		{
			name:   "device-mapper disk resolves to the dm node of the partition",
			setup:  func(f *fakeSysClassBlock) { f.dmDisk("dm-0", "mpath-3600a0", "dm-5", "dm-6") },
			disk:   "/dev/dm-0",
			number: 2,
			want:   "/dev/dm-6",
		},
		{
			name: "partition of another disk with the same number is ignored",
			setup: func(f *fakeSysClassBlock) {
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
			f := newFakeSysClassBlock(t)
			tt.setup(f)
			got, err := PartitionDeviceFrom(f.root, tt.disk, tt.number)
			if err != nil {
				t.Fatalf("PartitionDeviceFrom() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("PartitionDeviceFrom() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPartitionDeviceFromErrors(t *testing.T) {
	t.Run("disk missing from sysfs reports ErrNotBlockDevice", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		_, err := PartitionDeviceFrom(f.root, "/tmp/disk.img", 1)
		if !errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want ErrNotBlockDevice", err)
		}
	})
	t.Run("missing partition number is an error", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		f.plainDisk("sda", "sda1")
		_, err := PartitionDeviceFrom(f.root, "/dev/sda", 2)
		if err == nil || errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want a partition-not-found error", err)
		}
	})
	t.Run("a partition of a sibling disk is never returned", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		f.plainDisk("sda")
		f.plainDisk("sdb", "sdb1")
		if got, err := PartitionDeviceFrom(f.root, "/dev/sda", 1); err == nil {
			t.Errorf("PartitionDeviceFrom() = %q, want an error", got)
		}
	})
	t.Run("two partitions with the same number on a plain disk is an error", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		f.plainDisk("sda", "sda1")
		f.write("sda/sda9/partition", "1\n")
		got, err := PartitionDeviceFrom(f.root, "/dev/sda", 1)
		if err == nil {
			t.Errorf("PartitionDeviceFrom() = %q, want an ambiguity error", got)
		}
	})
	t.Run("two partition maps with the same number on a dm disk is an error", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
		f.write("dm-6/dm/uuid", "part1-mpath-3600a0\n")
		if err := os.Symlink(filepath.Join("..", "..", "dm-6"), filepath.Join(f.root, "dm-0", "holders", "dm-6")); err != nil {
			t.Fatal(err)
		}
		got, err := PartitionDeviceFrom(f.root, "/dev/dm-0", 1)
		if err == nil {
			t.Errorf("PartitionDeviceFrom() = %q, want an ambiguity error", got)
		}
	})
	t.Run("dm disk without the partition map is an error", func(t *testing.T) {
		f := newFakeSysClassBlock(t)
		f.dmDisk("dm-0", "mpath-3600a0")
		_, err := PartitionDeviceFrom(f.root, "/dev/dm-0", 1)
		if err == nil || errors.Is(err, ErrNotBlockDevice) {
			t.Errorf("error = %v, want a partition-not-found error", err)
		}
	})
}

func TestIsDeviceMapperDiskIn(t *testing.T) {
	f := newFakeSysClassBlock(t)
	f.plainDisk("sda", "sda1")
	f.dmDisk("dm-0", "mpath-3600a0")
	if !IsDeviceMapperDiskIn(f.root, "/dev/dm-0") {
		t.Error("dm-0 should be a device-mapper disk")
	}
	if IsDeviceMapperDiskIn(f.root, "/dev/sda") {
		t.Error("sda should not be a device-mapper disk")
	}
	if IsDeviceMapperDiskIn(f.root, "/tmp/disk.img") {
		t.Error("an image file should not be a device-mapper disk")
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

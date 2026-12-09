package plugins

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diskfs/go-diskfs"
	fileBackend "github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/partition/gpt"
	"github.com/mudler/yip/pkg/schema"
	consoletests "github.com/mudler/yip/tests/console"
	"github.com/sirupsen/logrus"
)

// newGPTImage creates a 1GiB disk image named name with an empty GPT.
func newGPTImage(t *testing.T, name string) Disk {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	const size = 1024*1024*1024 + 2048*512
	f, err := fileBackend.CreateFromPath(path, size)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	d, err := diskfs.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	table := &gpt.Table{
		ProtectiveMBR:      true,
		LogicalSectorSize:  int(d.LogicalBlocksize),
		PhysicalSectorSize: int(d.PhysicalBlocksize),
	}
	if err := d.Partition(table); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	return Disk{Device: path, SectorS: 512, LastS: size / 512}
}

func commandIndex(console *consoletests.TestConsole, prefix string) int {
	for i, c := range console.Commands {
		if strings.HasPrefix(c, prefix) {
			return i
		}
	}
	return -1
}

func TestAddPartitionsCreatesPartitionMapsOnDeviceMapperDisks(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "dm-0")

	f := newFakeSysfs(t)
	f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
	useFakeSysfs(t, f)

	console := &consoletests.TestConsole{}
	parts := []schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}
	if err := dev.AddPartitions(parts, l, console); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}

	kpartx := commandIndex(console, "kpartx -a "+dev.Device)
	mkfs := commandIndex(console, "mkfs.ext4")
	if kpartx < 0 {
		t.Fatalf("AddPartitions() ran %q, want kpartx -a %s", console.Commands, dev.Device)
	}
	if mkfs < kpartx {
		t.Errorf("mkfs ran before kpartx: %q", console.Commands)
	}
}

func TestAddPartitionsDoesNotRunKpartxOnPlainDisks(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "disk.img")
	useFakeSysfs(t, newFakeSysfs(t))

	console := &consoletests.TestConsole{}
	parts := []schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}
	if err := dev.AddPartitions(parts, l, console); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}
	if i := commandIndex(console, "kpartx"); i >= 0 {
		t.Errorf("AddPartitions() ran %q, want no kpartx", console.Commands)
	}
}

type recordingDetector struct{}

func (recordingDetector) DetectFileSystemType(*gpt.Partition, *disk.Disk) (string, error) {
	return "ext4", nil
}

// recordingGrow notes the grow in the console history so its order relative to
// the other commands can be checked.
type recordingGrow struct{ console *consoletests.TestConsole }

func (g recordingGrow) GrowFSToMax(device, filesystem string) error {
	g.console.Commands = append(g.console.Commands, "grow "+device)
	return nil
}

// The partition map of a device-mapper disk keeps its old size when the table
// grows, so it has to be updated before the filesystem is grown into it.
func TestExpandLastPartitionUpdatesThePartitionMapOfDeviceMapperDisks(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "dm-0")
	f := newFakeSysfs(t)
	f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
	useFakeSysfs(t, f)

	setup := &consoletests.TestConsole{}
	parts := []schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}
	if err := dev.AddPartitions(parts, l, setup); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}

	console := &consoletests.TestConsole{}
	prevDetector, prevGrow := DefaultFilesystemDetector, DefaultGrowFsToMax
	DefaultFilesystemDetector, DefaultGrowFsToMax = recordingDetector{}, recordingGrow{console}
	t.Cleanup(func() { DefaultFilesystemDetector, DefaultGrowFsToMax = prevDetector, prevGrow })

	if err := dev.ExpandLastPartition(l, 0, console); err != nil {
		t.Fatalf("ExpandLastPartition() error = %v", err)
	}

	update := commandIndex(console, "kpartx -u "+dev.Device)
	grow := commandIndex(console, "grow /dev/dm-5")
	if update < 0 {
		t.Fatalf("ExpandLastPartition() ran %q, want kpartx -u %s", console.Commands, dev.Device)
	}
	if grow < update {
		t.Errorf("the filesystem was grown before the partition map was updated: %q", console.Commands)
	}
}

// udev runs kpartx on a device-mapper disk when a process closes it after a
// write, which is how the new table was written. Two kpartx runs on the same
// map make the kernel reject one of them, so udev has to finish first.
func TestExpandLastPartitionLetsUdevFinishBeforeUpdatingThePartitionMap(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "dm-0")
	f := newFakeSysfs(t)
	f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
	useFakeSysfs(t, f)

	if err := dev.AddPartitions([]schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}, l, &consoletests.TestConsole{}); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}

	console := &consoletests.TestConsole{}
	prevDetector, prevGrow := DefaultFilesystemDetector, DefaultGrowFsToMax
	DefaultFilesystemDetector, DefaultGrowFsToMax = recordingDetector{}, recordingGrow{console}
	t.Cleanup(func() { DefaultFilesystemDetector, DefaultGrowFsToMax = prevDetector, prevGrow })

	if err := dev.ExpandLastPartition(l, 0, console); err != nil {
		t.Fatalf("ExpandLastPartition() error = %v", err)
	}

	settle := commandIndex(console, "udevadm settle")
	update := commandIndex(console, "kpartx -u "+dev.Device)
	if update < 0 {
		t.Fatalf("ExpandLastPartition() ran %q, want kpartx -u %s", console.Commands, dev.Device)
	}
	if settle < 0 || settle > update {
		t.Errorf("udev was not settled before kpartx -u: %q", console.Commands)
	}
}

func TestExpandLastPartitionDoesNotRunKpartxOnPlainDisks(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "disk.img")
	useFakeSysfs(t, newFakeSysfs(t))
	if err := dev.AddPartitions([]schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}, l, &consoletests.TestConsole{}); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}

	console := &consoletests.TestConsole{}
	prevDetector, prevGrow := DefaultFilesystemDetector, DefaultGrowFsToMax
	DefaultFilesystemDetector, DefaultGrowFsToMax = recordingDetector{}, recordingGrow{console}
	t.Cleanup(func() { DefaultFilesystemDetector, DefaultGrowFsToMax = prevDetector, prevGrow })

	if err := dev.ExpandLastPartition(l, 0, console); err != nil {
		t.Fatalf("ExpandLastPartition() error = %v", err)
	}
	if commandIndex(console, "kpartx") >= 0 {
		t.Errorf("ExpandLastPartition() ran %q, want no kpartx", console.Commands)
	}
}

// udev runs kpartx on a device-mapper disk when the writer of the table closes
// it, and two kpartx runs on one map make the kernel reject one of them.
func TestAddPartitionsLetsUdevFinishBeforeCreatingPartitionMaps(t *testing.T) {
	l := logrus.New()
	l.SetOutput(io.Discard)
	dev := newGPTImage(t, "dm-0")
	f := newFakeSysfs(t)
	f.dmDisk("dm-0", "mpath-3600a0", "dm-5")
	useFakeSysfs(t, f)

	console := &consoletests.TestConsole{}
	if err := dev.AddPartitions([]schema.Partition{{PLabel: "data", Size: 100, FileSystem: "ext4"}}, l, console); err != nil {
		t.Fatalf("AddPartitions() error = %v", err)
	}
	settle := commandIndex(console, "udevadm settle")
	add := commandIndex(console, "kpartx -a "+dev.Device)
	if add < 0 || settle < 0 || settle > add {
		t.Errorf("udev was not settled before kpartx -a: %q", console.Commands)
	}
}

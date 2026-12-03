package plugins

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diskfs/go-diskfs"
	fileBackend "github.com/diskfs/go-diskfs/backend/file"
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

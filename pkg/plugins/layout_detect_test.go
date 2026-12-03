package plugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/partition/gpt"
)

// The btrfs superblock starts 64 KiB into the partition and its magic is 64
// bytes into the superblock.
func TestRealDetectorFindsBtrfsByItsSuperblockAtOffset64KiB(t *testing.T) {
	const partitionStart = 2048 // sectors
	image := filepath.Join(t.TempDir(), "disk.img")
	data := make([]byte, 8<<20)
	copy(data[partitionStart*512+0x10040:], "_BHRfS_M")
	if err := os.WriteFile(image, data, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := diskfs.Open(image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()

	got, err := RealFilesystemDetector{}.DetectFileSystemType(&gpt.Partition{Start: partitionStart, End: 16000}, d)
	if err != nil {
		t.Fatalf("DetectFileSystemType() error = %v", err)
	}
	if got != Btrfs {
		t.Errorf("DetectFileSystemType() = %q, want %q", got, Btrfs)
	}
}

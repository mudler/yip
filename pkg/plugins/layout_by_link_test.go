package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	consoletests "github.com/mudler/yip/tests/console"
)

// A layout whose disk is named through a /dev/disk/by-* link must format the
// new partition, not the disk the link points to.
func TestFormatPartitionDoesNotFormatTheDiskBehindAByLink(t *testing.T) {
	useFakeSysfs(t, newFakeSysfs(t))
	root := t.TempDir()
	disk := filepath.Join(root, "disk.img")
	if err := os.WriteFile(disk, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	byID := filepath.Join(root, "dev", "disk", "by-id")
	if err := os.MkdirAll(byID, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(byID, "ata-DISK-1")
	if err := os.Symlink(disk, link); err != nil {
		t.Fatal(err)
	}

	console := &consoletests.TestConsole{}
	if _, err := formatPartition(Partition{PartNumber: 1, FileSystem: "ext4"}, link, console); err != nil {
		t.Fatalf("formatPartition() error = %v", err)
	}

	resolved, err := filepath.EvalSymlinks(disk)
	if err != nil {
		t.Fatal(err)
	}
	want := "mkfs.ext4 " + resolved + "1"
	if len(console.Commands) != 1 || console.Commands[0] != want {
		t.Errorf("formatPartition() ran %q, want only %q", console.Commands, want)
	}
	for _, c := range console.Commands {
		if strings.HasSuffix(c, link) || strings.HasSuffix(c, resolved) {
			t.Errorf("formatPartition() formatted the whole disk: %q", c)
		}
	}
}

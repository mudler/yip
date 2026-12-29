package plugins_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/diskfs/go-diskfs"
	fileBackend "github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/partition/gpt"
	. "github.com/mudler/yip/pkg/plugins"
	"github.com/mudler/yip/pkg/schema"
	console "github.com/mudler/yip/tests/console"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sanity-io/litter"
	"github.com/sirupsen/logrus"
	"github.com/twpayne/go-vfs/v5"
	"github.com/twpayne/go-vfs/v5/vfst"
	"golang.org/x/sys/unix"
)

// diskLockProbe fails the "udevadm settle" call when the disk is still locked:
// udevd holds back the events of a locked disk, so settling would hang.
type diskLockProbe struct {
	*console.TestConsoleMock
	path string
}

func (c diskLockProbe) Run(cmd string, opts ...func(*exec.Cmd)) (string, error) {
	if cmd == "udevadm trigger && udevadm settle" {
		f, err := os.Open(c.path)
		Expect(err).ToNot(HaveOccurred())
		defer f.Close()
		Expect(unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)).To(Succeed(), "disk still locked when udev settles")
	}
	return c.TestConsoleMock.Run(cmd, opts...)
}

// This are the reserved sectors in a GPT partition table (2048 sectors of 512 bytes)
const reservedSectorsInBytes = uint64(2048 * diskfs.SectorSize512)

// Test disks are 1GiB plus the 1MiB reserved at the start.
const testDiskSize = uint64(1024*1024*1024) + reservedSectorsInBytes

// The tail of a GPT disk belongs to the backup GPT: 1 sector for the header plus
// 32 sectors for the 128 entries partition array. The last sector a partition may
// use is therefore LastS-34, and an expansion asking for more is capped to it.
const gptTailSectors = uint64(34)

// maxFixedExpandSize is what a partition starting at 1MiB ends up with when it
// asks for a fixed size that would reach past the end of the disk: everything up
// to (and including) the last usable sector.
const maxFixedExpandSize = (testDiskSize/uint64(diskfs.SectorSize512) - gptTailSectors - 2048 + 1) * uint64(diskfs.SectorSize512)

// maxExpandToAllSize is what "expand to all remaining space" (size 0) yields: the
// disk minus the 1MiB start offset and the 1MiB reserved tail.
const maxExpandToAllSize = uint64(1024*1024*1024) - reservedSectorsInBytes

// This tests run against a real disk image file created in a temp folder
// The mkfs calls are the ones mocked as we cannot run mkfs against a file image partition without
// having to mount it into a loop device and so on, but on a real device these calls would run as expected

// MockFilesystemDetector implements FilesystemDetector for testing.
type MockFilesystemDetector struct {
	DetectFunc func(part *gpt.Partition, d *disk.Disk) (string, error)
}

func (m MockFilesystemDetector) DetectFileSystemType(part *gpt.Partition, d *disk.Disk) (string, error) {
	if m.DetectFunc != nil {
		return m.DetectFunc(part, d)
	}
	fmt.Print("MockFilesystemDetector called\n")
	return "mockfs", nil
}

// MockGrowFSToMax implements GrowFSToMax for testing.
type MockGrowFSToMax struct {
	GrowFunc func(device string, filesystem string) error
}

func (m MockGrowFSToMax) GrowFSToMax(device string, filesystem string) error {
	if m.GrowFunc != nil {
		return m.GrowFunc(device, filesystem)
	}
	return nil
}

var _ = Describe("computeFreeSpace and CheckDiskFreeSpaceMiB", Label("layout"), func() {
	// These tests exercise the Disk helper methods directly (no disk image needed)
	// to verify that sector / byte units are handled consistently.
	// go-diskfs gpt.Partition uses: Start=sectors, End=sectors, Size=bytes.

	It("computes correct free space with one partition", func() {
		// 10 GiB disk, 512-byte sectors
		const sectorSize = uint64(512)
		const diskBytes = uint64(10 * 1024 * 1024 * 1024) // 10 GiB
		totalSectors := diskBytes / sectorSize            // 20971520

		// Partition starting at 1 MiB, spanning 4 GiB
		partStartSectors := uint64(1024 * 1024 / sectorSize) // 2048
		partSizeBytes := uint64(4 * 1024 * 1024 * 1024)      // 4 GiB in bytes
		partEndSectors := partStartSectors + (partSizeBytes / sectorSize) - 1

		dev := Disk{
			SectorS: sectorSize,
			LastS:   totalSectors,
			Parts: []Partition{{
				Start: partStartSectors,
				End:   partEndSectors,
				Size:  partSizeBytes,
			}},
		}

		Expect(dev.CheckDiskFreeSpaceMiB(32)).To(BeTrue())

		// Expected free: totalSectors - partEnd - 1
		expectedFree := totalSectors - partEndSectors - 1
		expectedFreeMiB := expectedFree * sectorSize / (1024 * 1024)
		// Should be roughly 6 GiB (~6143 MiB) — NOT a wrapped uint64
		Expect(expectedFreeMiB > 6000).To(BeTrue(), "expected ~6 GiB free")
		Expect(expectedFreeMiB < 7000).To(BeTrue(), "expected ~6 GiB free")

		// Must return false for a threshold above the actual free space.
		// Under the old buggy code, uint64 wraparound would make this incorrectly return true.
		Expect(dev.CheckDiskFreeSpaceMiB(7000)).To(BeFalse())
	})

	It("computes correct free space with multiple partitions", func() {
		const sectorSize = uint64(512)
		const diskBytes = uint64(100 * 1024 * 1024 * 1024) // 100 GiB
		totalSectors := diskBytes / sectorSize

		// Two partitions: 20 GiB and 30 GiB
		p1Start := uint64(2048)
		p1Size := uint64(20 * 1024 * 1024 * 1024)
		p1End := p1Start + (p1Size / sectorSize) - 1

		p2Start := p1End + 1
		p2Size := uint64(30 * 1024 * 1024 * 1024)
		p2End := p2Start + (p2Size / sectorSize) - 1

		dev := Disk{
			SectorS: sectorSize,
			LastS:   totalSectors,
			Parts: []Partition{
				{Start: p1Start, End: p1End, Size: p1Size},
				{Start: p2Start, End: p2End, Size: p2Size},
			},
		}

		// ~50 GiB free, so 32 MiB check should pass
		Expect(dev.CheckDiskFreeSpaceMiB(32)).To(BeTrue())
		// But 60 GiB check should fail
		Expect(dev.CheckDiskFreeSpaceMiB(60 * 1024)).To(BeFalse())
	})

	It("returns false when disk is nearly full", func() {
		const sectorSize = uint64(512)
		const diskBytes = uint64(1 * 1024 * 1024 * 1024) // 1 GiB
		totalSectors := diskBytes / sectorSize

		// Partition uses almost the entire disk
		partStart := uint64(2048)
		partSize := diskBytes - (4 * 1024 * 1024) // with 1 MiB start offset, leaves ~3 MiB free at disk end
		partEnd := partStart + (partSize / sectorSize) - 1

		dev := Disk{
			SectorS: sectorSize,
			LastS:   totalSectors,
			Parts: []Partition{{
				Start: partStart,
				End:   partEnd,
				Size:  partSize,
			}},
		}

		// Only ~4 MiB free, so 32 MiB check should fail
		Expect(dev.CheckDiskFreeSpaceMiB(32)).To(BeFalse())
	})
})

var _ = Describe("Layout", Label("layout"), func() {
	var deviceLabel string
	var devicePath = "/test.img"
	var rawDevicePath string
	var label = "FAKELABEL"
	var err error
	var fs vfs.FS
	var cleanup func()

	BeforeEach(func() {
		fs, cleanup, err = vfst.NewTestFS(map[string]interface{}{})
		Expect(err).Should(BeNil())
		Expect(fs.Mkdir("/dev/", 0755)).Should(BeNil())
		Expect(fs.Mkdir("/dev/disk", 0755)).Should(BeNil())
		Expect(fs.Mkdir("/dev/disk/by-label", 0755)).Should(BeNil())
		// Create a temp disk image
		rawDevicePath, err = fs.RawPath("/test.img")
		Expect(err).Should(BeNil())
		fileDisk, err := fileBackend.CreateFromPath(rawDevicePath, 1*1024*1024*1024+int64(reservedSectorsInBytes)) // 1GiB + reserved sectors at the start
		Expect(err).To(BeNil())
		Expect(fileDisk.Close()).ToNot(HaveOccurred())
		// create initial gpt table with empty partitions
		d, err := diskfs.Open(rawDevicePath)
		Expect(err).To(BeNil())
		table := &gpt.Table{
			ProtectiveMBR:      true,
			LogicalSectorSize:  int(d.LogicalBlocksize),
			PhysicalSectorSize: int(d.PhysicalBlocksize),
		}
		err = d.Partition(table)
		Expect(err).To(BeNil())
		Expect(d.Close()).ToNot(HaveOccurred())
		DefaultFilesystemDetector = MockFilesystemDetector{func(part *gpt.Partition, d *disk.Disk) (string, error) {
			return "ext4", nil
		}}
		DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error {
			return nil
		}}
	})
	AfterEach(func() {
		// clean up
		cleanup()
	})
	Context("creating", func() {

		l := logrus.New()
		l.SetLevel(logrus.DebugLevel)
		l.SetOutput(io.Discard)

		It("Fails to find device by path", func() {
			testConsole := console.New()
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: "/not/existing/device"},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
		})
		It("Fails to find device by label", func() {
			testConsole := console.New()
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Label: "WEIRDLABELIHOPEITDOESNTEXISTS"},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
		})
		It("Adds a new partition by path", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			// Note that the mkfs.ext2 call goes to device + partition number, but since we mock it,
			// we just check that the call is made, so we use devicePath directly with a 1 at the end to mock it
			// even if this is a image file
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			deviceLabel = table.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"), litter.Sdump(table.Partitions))
			Expect(table.Partitions[0].Size).To(Equal(uint64(100*1024*1024)-reservedSectorsInBytes), litter.Sdump(table))
		})
		It("Waits for the disk lock before writing the partition table and releases it before udev settles", func() {
			// udevd takes this lock while it syncs the kernel partitions with the table.
			udevLock, err := os.Open(rawDevicePath)
			Expect(err).ToNot(HaveOccurred())
			defer udevLock.Close()
			Expect(unix.Flock(int(udevLock.Fd()), unix.LOCK_SH)).To(Succeed())

			testConsole := diskLockProbe{TestConsoleMock: console.New(), path: rawDevicePath}
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})

			done := make(chan error, 1)
			go func() {
				defer GinkgoRecover()
				done <- Layout(l, schema.Stage{
					Layout: schema.Layout{
						Device: &schema.Device{Path: devicePath},
						Parts:  []schema.Partition{{PLabel: label, Size: 100}},
					},
				}, fs, testConsole)
			}()

			Consistently(done, 500*time.Millisecond).ShouldNot(Receive())
			d, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			table, err := gpt.Read(d, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(d.Close()).To(Succeed())
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions).To(BeEmpty())

			Expect(unix.Flock(int(udevLock.Fd()), unix.LOCK_UN)).To(Succeed())
			Eventually(done, 10*time.Second).Should(Receive(BeNil()))
			Expect(testConsole.Cmds.Len()).To(Equal(0))
		})
		It("Adds a new partition by path with fsLabel", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 -L FSLABEL /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, FSLabel: "FSLABEL", Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			deviceLabel = table.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table.Partitions[0].Size).To(Equal(uint64(100*1024*1024) - reservedSectorsInBytes))
		})
		It("Passes mkfs_options to mkfs on a linux filesystem", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{
				Cmd:       regexp.QuoteMeta("mkfs.ext4 -L COS_OEM -O ^metadata_csum_seed ") + fmt.Sprintf("/tmp/go-vfs-.*%s1", devicePath),
				UseRegexp: true,
			})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts: []schema.Partition{{
						PLabel:      label,
						FSLabel:     "COS_OEM",
						Size:        100,
						FileSystem:  "ext4",
						MkfsOptions: []string{"-O", "^metadata_csum_seed"},
					}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Passes mkfs_options to mkfs on a fat filesystem", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{
				Cmd:       fmt.Sprintf("mkfs.fat -n COS_GRUB -F 32 /tmp/go-vfs-.*%s1", devicePath),
				UseRegexp: true,
			})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts: []schema.Partition{{
						PLabel:      label,
						FSLabel:     "COS_GRUB",
						Size:        100,
						FileSystem:  "vfat",
						MkfsOptions: []string{"-F", "32"},
					}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Passes mkfs_options when the partition has no fsLabel", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{
				Cmd:       regexp.QuoteMeta("mkfs.ext4 -O ^metadata_csum_seed ") + fmt.Sprintf("/tmp/go-vfs-.*%s1", devicePath),
				UseRegexp: true,
			})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts: []schema.Partition{{
						PLabel:      label,
						Size:        100,
						FileSystem:  "ext4",
						MkfsOptions: []string{"-O", "^metadata_csum_seed"},
					}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Adds a new partition by label", func() {
			Expect(fs.Symlink(devicePath, "/dev/disk/by-label/SOMELABEL")).Should(BeNil())
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*/test.img1"), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Label: "SOMELABEL"},
					Parts:  []schema.Partition{{PLabel: "PLABEL", Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Adds a new partition by label with fsLabel", func() {
			Expect(fs.Symlink(devicePath, "/dev/disk/by-label/SOMELABEL")).Should(BeNil())
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 -L MYLABEL /tmp/go-vfs-.*/test.img1"), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Label: "SOMELABEL"},
					Parts:  []schema.Partition{{FSLabel: "MYLABEL", Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Formats the new partition, not the disk, when the path is a /dev/disk/by-* link", func() {
			Expect(fs.Mkdir("/dev/disk/by-id", 0755)).Should(BeNil())
			Expect(fs.Symlink(devicePath, "/dev/disk/by-id/SOMEDISK")).Should(BeNil())
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			Expect(Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: "/dev/disk/by-id/SOMEDISK"},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)).To(Succeed())
			Expect(testConsole.Cmds.Len()).To(Equal(0))
		})
		It("Builds the partition device from a link outside /dev/disk/by-* as given", func() {
			Expect(fs.Mkdir("/dev/mapper", 0755)).Should(BeNil())
			Expect(fs.Symlink(devicePath, "/dev/mapper/SOMEDISK")).Should(BeNil())
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: "mkfs.ext2 /tmp/go-vfs-.*/dev/mapper/SOMEDISK1", UseRegexp: true})
			Expect(Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: "/dev/mapper/SOMEDISK"},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)).To(Succeed())
			Expect(testConsole.Cmds.Len()).To(Equal(0))
		})
		It("Fails to add a partition of 1025MiB, there are only 1024MiB available", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 -L %s %s", label, devicePath)})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{FSLabel: label, Size: 1025}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
		})
		It("Ignores an already existing partition", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).ToNot(HaveOccurred())
			// Now we run again with same partition and it should fail to add it
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).ToNot(HaveOccurred())

			// Now lets check if this is true and there is only a single partition
			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			deviceLabel = table.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table.Partitions[0].Size).To(Equal(uint64(100*1024*1024) - reservedSectorsInBytes))

		})
		It("Fails to expand last partition, it can't shrink a partition", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)
			Expect(err).ToNot(HaveOccurred())

			// Now we try to shrink it
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{Size: 256},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
		})
		It("Expands last partition", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			// check that indeed its 512MiB
			disk1, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk1.Close()
			table1, err := gpt.Read(disk1, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table1.Type()).To(Equal("gpt"))
			Expect(table1.Partitions).To(HaveLen(1))
			deviceLabel = table1.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table1.Partitions[0].Size).To(Equal(uint64(512*1024*1024) - reservedSectorsInBytes))
			// Now expand it
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{Size: 1024},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
			// 1024MiB does not fit once the backup GPT tail is reserved, so the
			// partition is capped at the last usable sector instead of overrunning it
			disk2, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk2.Close()
			table2, err := gpt.Read(disk2, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table2.Type()).To(Equal("gpt"))
			Expect(table2.Partitions).To(HaveLen(1))
			deviceLabel = table2.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table2.Partitions[0].Size).To(Equal(maxFixedExpandSize))

		})
		It("Waits for the disk lock before expanding the last partition and releases it before udev settles", func() {
			testConsole := diskLockProbe{TestConsoleMock: console.New(), path: rawDevicePath}
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			Expect(Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)).To(Succeed())

			udevLock, err := os.Open(rawDevicePath)
			Expect(err).ToNot(HaveOccurred())
			defer udevLock.Close()
			Expect(unix.Flock(int(udevLock.Fd()), unix.LOCK_SH)).To(Succeed())

			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			done := make(chan error, 1)
			go func() {
				defer GinkgoRecover()
				done <- Layout(l, schema.Stage{
					Layout: schema.Layout{
						Device: &schema.Device{Path: devicePath},
						Expand: &schema.Expand{Size: 0},
					},
				}, fs, testConsole)
			}()

			Consistently(done, 500*time.Millisecond).ShouldNot(Receive())
			d, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			table, err := gpt.Read(d, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(d.Close()).To(Succeed())
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions).To(HaveLen(1))
			Expect(table.Partitions[0].Size).To(Equal(uint64(512*1024*1024) - reservedSectorsInBytes))

			Expect(unix.Flock(int(udevLock.Fd()), unix.LOCK_UN)).To(Succeed())
			Eventually(done, 10*time.Second).Should(Receive(BeNil()))
			Expect(testConsole.Cmds.Len()).To(Equal(0))
			d, err = fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer d.Close()
			table, err = gpt.Read(d, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions[0].Size).To(Equal(maxExpandToAllSize))
		})
		It("Expands last partition to take all space", func() {
			DefaultFilesystemDetector = MockFilesystemDetector{func(part *gpt.Partition, d *disk.Disk) (string, error) {
				return "ext4", nil
			}}
			DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error {
				return nil
			}}
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			// check that indeed its 512MiB
			disk1, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk1.Close()
			table1, err := gpt.Read(disk1, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table1.Type()).To(Equal("gpt"))
			Expect(table1.Partitions).To(HaveLen(1))
			deviceLabel = table1.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table1.Partitions[0].Size).To(Equal(uint64(512*1024*1024) - reservedSectorsInBytes))

			// Now expand it
			By("expanding to max size")
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			// Now check if the partition size is now 1024MiB
			disk2, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk2.Close()
			table2, err := gpt.Read(disk2, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table2.Type()).To(Equal("gpt"))
			Expect(table2.Partitions).To(HaveLen(1))
			deviceLabel = table2.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table2.Partitions[0].Size).To(Equal(maxExpandToAllSize))

		})
		It("Expanding twice to take all space is a no-op the second time", func() {
			DefaultFilesystemDetector = MockFilesystemDetector{func(part *gpt.Partition, d *disk.Disk) (string, error) {
				return "ext4", nil
			}}
			grows := 0
			DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error {
				grows++
				return nil
			}}
			// One mock per command the two first calls are allowed to run. The
			// second expand is queued nothing, so any command it runs pops an
			// empty queue and fails the spec.
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			By("expanding to max size")
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			By("expanding to max size again, as every subsequent boot does")
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			By("running no command at all on the boot that had nothing to expand")
			Expect(testConsole.Cmds.Len()).To(Equal(0), "a queued command was left unused, so the mocks no longer describe what runs")

			By("skipping the filesystem grow when the partition is already at max")
			Expect(grows).To(Equal(1))

			disk3, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer disk3.Close()
			table3, err := gpt.Read(disk3, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table3.Partitions).To(HaveLen(1))
			Expect(table3.Partitions[0].Size).To(Equal(maxExpandToAllSize))
		})
		It("Grows an ext filesystem that does not fill a partition already at max", func() {
			grows := 0
			var growErr error
			DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error {
				grows++
				Expect(filesystem).To(Equal(Ext4))
				return growErr
			}}
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			Expect(Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
				},
			}, fs, testConsole)).To(Succeed())
			expand := schema.Stage{Layout: schema.Layout{Device: &schema.Device{Path: devicePath}, Expand: &schema.Expand{}}}
			By("failing the stage when the grow that follows a partition grow fails")
			growErr = errors.New("grow failed")
			Expect(Layout(l, expand, fs, testConsole)).To(MatchError(ContainSubstring("grow failed")))
			Expect(grows).To(Equal(1))
			growErr = nil

			partBlocks := uint32(maxExpandToAllSize / 4096)
			writeSuperblock := func(blocks, blocksPerGroup uint32) {
				sb := make([]byte, 1024)
				binary.LittleEndian.PutUint32(sb[0x04:], blocks)
				binary.LittleEndian.PutUint32(sb[0x18:], 2)
				binary.LittleEndian.PutUint32(sb[0x20:], blocksPerGroup)
				binary.LittleEndian.PutUint16(sb[0x38:], 0xEF53)
				f, err := os.OpenFile(rawDevicePath, os.O_RDWR, 0)
				Expect(err).ToNot(HaveOccurred())
				_, err = f.WriteAt(sb, int64(reservedSectorsInBytes)+1024)
				Expect(err).ToNot(HaveOccurred())
				Expect(f.Close()).To(Succeed())
			}
			patchSuperblock := func(offset int64, value uint32) {
				v := make([]byte, 4)
				binary.LittleEndian.PutUint32(v, value)
				f, err := os.OpenFile(rawDevicePath, os.O_RDWR, 0)
				Expect(err).ToNot(HaveOccurred())
				_, err = f.WriteAt(v, int64(reservedSectorsInBytes)+1024+offset)
				Expect(err).ToNot(HaveOccurred())
				Expect(f.Close()).To(Succeed())
			}

			By("leaving behind an ext4 superblock of 1000 4K blocks, as a boot that failed before the grow does")
			writeSuperblock(1000, 32768)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(2))

			By("growing it when it ends exactly one block group short")
			writeSuperblock(partBlocks-32768, 32768)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(3))

			By("leaving it alone when it ends less than a block group short, as mke2fs leaves a dropped tail group")
			writeSuperblock(partBlocks-32767, 32768)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			writeSuperblock(partBlocks-256, 32768)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(3))

			By("leaving it alone when the superblock has no block group size")
			writeSuperblock(1000, 0)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(3))

			By("leaving it alone when the block size is out of range")
			writeSuperblock(1000, 32768)
			patchSuperblock(0x18, 64)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			patchSuperblock(0x18, 7)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(3))

			By("reading the high block count word only on a 64bit filesystem")
			writeSuperblock(1000, 32768)
			patchSuperblock(0x150, 1)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(4))
			patchSuperblock(0x60, 0x80)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(4))

			By("logging and passing the stage when the catch-up grow fails")
			writeSuperblock(1000, 32768)
			growErr = errors.New("grow failed")
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(5))
			growErr = nil

			By("not growing it again once it fills the partition")
			writeSuperblock(partBlocks, 32768)
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grows).To(Equal(5))
			Expect(testConsole.Cmds.Len()).To(Equal(0))
		})
		It("Expands last partition after creating the partitions", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 512}},
					Expand: &schema.Expand{Size: 1024},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			// Now check if the partition size is now 1024MiB
			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			deviceLabel = table.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table.Partitions[0].Size).To(Equal(maxFixedExpandSize))

		})
		It("Grows the last partition by its GPT entry number when an earlier entry is empty", func() {
			var grown []string
			DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error {
				grown = append(grown, device)
				return nil
			}}
			d, err := diskfs.Open(rawDevicePath)
			Expect(err).ToNot(HaveOccurred())
			Expect(d.Partition(&gpt.Table{
				ProtectiveMBR:      true,
				LogicalSectorSize:  int(d.LogicalBlocksize),
				PhysicalSectorSize: int(d.PhysicalBlocksize),
				Partitions: []*gpt.Partition{
					{Index: 1, Start: 2048, End: 206847, Type: gpt.LinuxFilesystem, Name: "first"},
					{Index: 3, Start: 206848, End: 411647, Type: gpt.LinuxFilesystem, Name: "third"},
				},
			})).To(Succeed())
			Expect(d.Close()).To(Succeed())

			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			expand := schema.Stage{Layout: schema.Layout{Device: &schema.Device{Path: devicePath}, Expand: &schema.Expand{}}}
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grown).To(ConsistOf(HaveSuffix(devicePath + "3")))

			By("growing a short ext filesystem on the same partition once it spans the disk")
			sb := make([]byte, 1024)
			binary.LittleEndian.PutUint32(sb[0x04:], 1000)
			binary.LittleEndian.PutUint32(sb[0x18:], 2)
			binary.LittleEndian.PutUint32(sb[0x20:], 32768)
			binary.LittleEndian.PutUint16(sb[0x38:], 0xEF53)
			f, err := os.OpenFile(rawDevicePath, os.O_RDWR, 0)
			Expect(err).ToNot(HaveOccurred())
			_, err = f.WriteAt(sb, 206848*int64(diskfs.SectorSize512)+1024)
			Expect(err).ToNot(HaveOccurred())
			Expect(f.Close()).To(Succeed())
			Expect(Layout(l, expand, fs, testConsole)).To(Succeed())
			Expect(grown).To(HaveExactElements(HaveSuffix(devicePath+"3"), HaveSuffix(devicePath+"3")))
		})
		It("Expands last partition with XFS fs", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.xfs /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100, FileSystem: "xfs"}},
					Expand: &schema.Expand{Size: 1024},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			// Now check if the partition size is now 1024MiB
			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			// check that its type GPT
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			deviceLabel = table.Partitions[0].Name
			Expect(deviceLabel).To(Equal("FAKELABEL"))
			Expect(table.Partitions[0].Size).To(Equal(maxFixedExpandSize))

		})
		It("Fails to expand last partition, if there is not enough space left", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 1000}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
			// Now try to expand over its possible size
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Expand: &schema.Expand{Size: 3073},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
		})
		It("Fails on an xfs fs with a label longer than 12 chars", func() {
			testConsole := console.New()
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{FSLabel: "LABEL_TOO_LONG_FOR_XFS", Size: 1024, FileSystem: "xfs"}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("cannot be longer than 12 chars"))
		})
		It("Works on an non-xfs fs with a label longer than 12 chars", func() {
			label = "LABEL_TOO_LONG_FOR_XFS"
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext4 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 10, FileSystem: "ext4"}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())
		})
		It("Adds a swap partition and fails expanding it", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkswap -L MYLABEL /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})

			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{FSLabel: "MYLABEL", Size: 10, FileSystem: "swap"}},
					Expand: &schema.Expand{Size: 500},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("swap resizing is not supported"))
		})
		It("Resolves device path via script:// and adds a partition", func() {
			script, err := os.CreateTemp("", "pick-disk-*.sh")
			Expect(err).ToNot(HaveOccurred())
			defer os.Remove(script.Name())
			_, err = script.WriteString(fmt.Sprintf("#!/bin/sh\necho %s\n", devicePath))
			Expect(err).ToNot(HaveOccurred())
			Expect(script.Close()).To(Succeed())
			Expect(os.Chmod(script.Name(), 0755)).To(Succeed())

			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext2 /tmp/go-vfs-.*%s1", devicePath), UseRegexp: true})
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: fmt.Sprintf("script://%s", script.Name())},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).Should(BeNil())

			d, err := fileBackend.OpenFromPath(rawDevicePath, true)
			defer d.Close()
			table, err := gpt.Read(d, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			Expect(table.Partitions[0].Name).To(Equal(label))
		})
		It("Returns error when script:// script exits non-zero", func() {
			script, err := os.CreateTemp("", "fail-disk-*.sh")
			Expect(err).ToNot(HaveOccurred())
			defer os.Remove(script.Name())
			_, err = script.WriteString("#!/bin/sh\necho 'disk not found' >&2\nexit 1\n")
			Expect(err).ToNot(HaveOccurred())
			Expect(script.Close()).To(Succeed())
			Expect(os.Chmod(script.Name(), 0755)).To(Succeed())

			testConsole := console.New()
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: fmt.Sprintf("script://%s", script.Name())},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("disk not found"))
		})
		It("Returns error when script:// script produces empty output", func() {
			script, err := os.CreateTemp("", "silent-disk-*.sh")
			Expect(err).ToNot(HaveOccurred())
			defer os.Remove(script.Name())
			_, err = script.WriteString("#!/bin/sh\nexit 0\n")
			Expect(err).ToNot(HaveOccurred())
			Expect(script.Close()).To(Succeed())
			Expect(os.Chmod(script.Name(), 0755)).To(Succeed())

			testConsole := console.New()
			err = Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: fmt.Sprintf("script://%s", script.Name())},
					Parts:  []schema.Partition{{PLabel: label, Size: 100}},
				},
			}, fs, testConsole)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("empty"))
		})
		It("Adds a noformat partition without calling mkfs", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			// Intentionally do not register any mkfs command. The mock console
			// fails the test if any unregistered command is run, so this asserts
			// that no formatting tool is invoked for a noformat partition.
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100, FileSystem: NoFormat}},
				},
			}, fs, testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Type()).To(Equal("gpt"))
			Expect(table.Partitions).To(HaveLen(1))
			Expect(table.Partitions[0].Name).To(Equal(label))
			Expect(table.Partitions[0].Size).To(Equal(uint64(100*1024*1024) - reservedSectorsInBytes))
		})
		It("Adds a partition with FileSystem=\"-\" without calling mkfs", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100, FileSystem: "-"}},
				},
			}, fs, testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions).To(HaveLen(1))
			Expect(table.Partitions[0].Name).To(Equal(label))
		})
		It("Adds a partition with FileSystem=\"none\" without calling mkfs", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts:  []schema.Partition{{PLabel: label, Size: 100, FileSystem: "none"}},
				},
			}, fs, testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions).To(HaveLen(1))
			Expect(table.Partitions[0].Name).To(Equal(label))
		})
		It("Mixes formatted and noformat partitions: only formatted ones invoke mkfs", func() {
			testConsole := console.New()
			testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
			// Only one mkfs call expected, for the ext4 partition. The noformat
			// partition must not produce any mkfs invocation.
			testConsole.AddCmd(console.CmdMock{Cmd: fmt.Sprintf("mkfs.ext4 /tmp/go-vfs-.*%s2", devicePath), UseRegexp: true})
			err := Layout(l, schema.Stage{
				Layout: schema.Layout{
					Device: &schema.Device{Path: devicePath},
					Parts: []schema.Partition{
						{PLabel: "NOFMT", Size: 100, FileSystem: NoFormat},
						{PLabel: "DATA", Size: 100, FileSystem: "ext4"},
					},
				},
			}, fs, testConsole)
			Expect(err).ShouldNot(HaveOccurred())

			disk, err := fileBackend.OpenFromPath(rawDevicePath, true)
			Expect(err).ToNot(HaveOccurred())
			defer disk.Close()
			table, err := gpt.Read(disk, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
			Expect(err).ToNot(HaveOccurred())
			Expect(table.Partitions).To(HaveLen(2))
			Expect(table.Partitions[0].Name).To(Equal("NOFMT"))
			Expect(table.Partitions[1].Name).To(Equal("DATA"))
			// All queued commands consumed (no mkfs call was skipped or duplicated).
			Expect(testConsole.Cmds.Len()).To(Equal(0))
		})
	})
})

var _ = Describe("ExpandLastPartition GPT tail", Label("layout"), func() {
	l := logrus.New()
	l.SetLevel(logrus.DebugLevel)
	l.SetOutput(io.Discard)

	It("keeps the expanded partition inside the last usable sector", func() {
		fs, cleanup, err := vfst.NewTestFS(map[string]interface{}{})
		Expect(err).Should(BeNil())
		defer cleanup()
		rawDevicePath, err := fs.RawPath("/test.img")
		Expect(err).Should(BeNil())
		fileDisk, err := fileBackend.CreateFromPath(rawDevicePath, 1*1024*1024*1024+int64(reservedSectorsInBytes))
		Expect(err).To(BeNil())
		Expect(fileDisk.Close()).ToNot(HaveOccurred())
		d, err := diskfs.Open(rawDevicePath)
		Expect(err).To(BeNil())
		Expect(d.Partition(&gpt.Table{
			ProtectiveMBR:      true,
			LogicalSectorSize:  int(d.LogicalBlocksize),
			PhysicalSectorSize: int(d.PhysicalBlocksize),
		})).To(Succeed())
		Expect(d.Close()).ToNot(HaveOccurred())

		DefaultFilesystemDetector = MockFilesystemDetector{func(part *gpt.Partition, d *disk.Disk) (string, error) {
			return "ext4", nil
		}}
		DefaultGrowFsToMax = MockGrowFSToMax{func(device string, filesystem string) error { return nil }}

		testConsole := console.New()
		testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
		testConsole.AddCmd(console.CmdMock{Cmd: "mkfs.ext2 /tmp/go-vfs-.*/test.img1", UseRegexp: true})
		testConsole.AddCmd(console.CmdMock{Cmd: "udevadm trigger && udevadm settle"})
		Expect(Layout(l, schema.Stage{
			Layout: schema.Layout{
				Device: &schema.Device{Path: "/test.img"},
				Parts:  []schema.Partition{{PLabel: "FAKELABEL", Size: 512}},
			},
		}, fs, testConsole)).To(Succeed())

		Expect(Layout(l, schema.Stage{
			Layout: schema.Layout{
				Device: &schema.Device{Path: "/test.img"},
				Expand: &schema.Expand{},
			},
		}, fs, testConsole)).To(Succeed())

		disk2, err := fileBackend.OpenFromPath(rawDevicePath, true)
		Expect(err).ToNot(HaveOccurred())
		defer disk2.Close()
		table, err := gpt.Read(disk2, int(diskfs.SectorSize512), int(diskfs.SectorSize512))
		Expect(err).ToNot(HaveOccurred())

		diskSectors := uint64(1*1024*1024*1024+int64(reservedSectorsInBytes)) / 512
		// GPT reserves the last sector for the backup header plus 32 sectors for
		// the backup partition array: the last usable sector is diskSectors-34.
		lastUsable := diskSectors - 34
		Expect(table.Partitions[0].End).To(BeNumerically("<=", lastUsable),
			fmt.Sprintf("partition ends at %d, past last usable sector %d (overlaps backup GPT by %d sectors)",
				table.Partitions[0].End, lastUsable, table.Partitions[0].End-lastUsable))
	})
})

var _ = Describe("PartitionNumberFromDevice", Label("layout"), func() {
	It("parses the sdaN convention", func() {
		n, err := PartitionNumberFromDevice("/dev/sda3")
		Expect(err).ToNot(HaveOccurred())
		Expect(n).To(Equal(3))
	})
	It("parses the nvme0n1pN convention", func() {
		n, err := PartitionNumberFromDevice("/dev/nvme0n1p12")
		Expect(err).ToNot(HaveOccurred())
		Expect(n).To(Equal(12))
	})
	It("parses the mmcblk0pN convention", func() {
		n, err := PartitionNumberFromDevice("/dev/mmcblk0p2")
		Expect(err).ToNot(HaveOccurred())
		Expect(n).To(Equal(2))
	})
	It("fails on a whole disk with no partition number", func() {
		_, err := PartitionNumberFromDevice("/dev/sda")
		Expect(err).To(HaveOccurred())
	})
	It("fails on an image file", func() {
		_, err := PartitionNumberFromDevice("/tmp/whatever/test.img")
		Expect(err).To(HaveOccurred())
	})
})

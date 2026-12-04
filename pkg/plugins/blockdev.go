package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// blockSysfsDir is where the kernel lists block devices and their partitions.
const blockSysfsDir = "/sys/class/block"

// maxMapperDepth bounds how many stacked device-mapper devices backingDevice
// follows, so a broken sysfs tree cannot loop forever.
const maxMapperDepth = 8

// ErrNotBlockDevice is returned when a disk has no entry in sysfs, which is
// the case for disk image files.
var ErrNotBlockDevice = errors.New("not a block device known to sysfs")

// blockSysfs reads what the kernel knows about block devices from the sysfs
// directory that lists them.
type blockSysfs struct {
	dir string
	// isNode tells whether a file is a device node. Only tests set it, to use
	// plain files as stand-ins for devices. It defaults to the file mode.
	isNode func(os.FileInfo) bool
}

// sysfsBlock is the sysfs the layout plugin reads. Tests point it at a fake tree.
var sysfsBlock = blockSysfs{dir: blockSysfsDir}

// ResolveDisk follows the symlinks of a disk path, such as a
// /dev/disk/by-id/* link, and returns the device it points to.
func ResolveDisk(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("failed to read device link for %s: %w", path, err)
	}
	return resolved, nil
}

// PartitionDevice returns the device node of partition number of disk. The
// disk can be given as a link, such as /dev/disk/by-id/<id> or /dev/mapper/<name>.
// A disk image file is not known to the kernel, its partition device is
// derived from its file name.
func PartitionDevice(disk string, number int) (string, error) {
	return sysfsBlock.partitionDevice(disk, number)
}

func (s blockSysfs) partitionDevice(disk string, number int) (string, error) {
	resolved, err := ResolveDisk(disk)
	if err != nil {
		return "", err
	}
	node, err := s.lookupPartition(resolved, number)
	if errors.Is(err, ErrNotBlockDevice) {
		return partitionDevicePath(resolved, number), nil
	}
	return node, err
}

// name returns the name sysfs uses for dev, or "" when dev is a regular file:
// an image file is not a block device, whatever its name is. For a device node
// the name is found by device number, so it does not matter whether dev is the
// node itself, /dev/dm-N or a link such as /dev/mapper/<name> or
// /dev/disk/by-id/<id>. A path that does not exist, such as a fake in a test,
// is looked up by the name it points to.
func (s blockSysfs) name(dev string) string {
	if fi, err := os.Stat(dev); err == nil {
		if !s.node(fi) {
			return ""
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && fi.Mode()&os.ModeDevice != 0 {
			rdev := uint64(st.Rdev)
			byNumber := filepath.Join(s.dir, "..", "..", "dev", "block",
				fmt.Sprintf("%d:%d", unix.Major(rdev), unix.Minor(rdev)))
			if real, err := filepath.EvalSymlinks(byNumber); err == nil {
				return filepath.Base(real)
			}
		}
	}
	if resolved, err := filepath.EvalSymlinks(dev); err == nil {
		dev = resolved
	}
	return filepath.Base(dev)
}

func (s blockSysfs) node(fi os.FileInfo) bool {
	if s.isNode != nil {
		return s.isNode(fi)
	}
	return fi.Mode()&os.ModeDevice != 0
}

// isDeviceMapper reports whether dev is a device-mapper device.
func (s blockSysfs) isDeviceMapper(dev string) bool {
	if s.name(dev) == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, s.name(dev), "dm"))
	return err == nil
}

// lookupPartition finds the device node of partition number of an already
// resolved disk.
//
// The kernel records which partitions belong to a disk, so the device is
// looked up there instead of being derived from the disk name. That is the
// only way that works for every kind of disk: the partition of /dev/sda is
// /dev/sda1, of /dev/nvme0n1 it is /dev/nvme0n1p1, and a device-mapper disk
// has no kernel partitions at all, its partitions are separate dm devices
// created by kpartx.
//
// A lookup by name, such as /dev/disk/by-partlabel/<name>, is not used on
// purpose: it is global, so two disks with a partition of the same name make
// it point to either of them.
func (s blockSysfs) lookupPartition(disk string, number int) (string, error) {
	name := s.name(disk)
	diskDir := filepath.Join(s.dir, name)
	if _, err := os.Stat(diskDir); name == "" || err != nil {
		return "", fmt.Errorf("%s: %w", disk, ErrNotBlockDevice)
	}

	var found string
	var err error
	if s.isDeviceMapper(disk) {
		found, err = s.dmPartition(name, number)
	} else {
		found, err = kernelPartition(diskDir, number)
	}
	if err != nil {
		return "", fmt.Errorf("partition %d of %s: %w", number, disk, err)
	}
	return filepath.Join("/dev", found), nil
}

// kernelPartition finds the child of a disk directory whose partition file
// holds number. Two children with the same number are an error, so a wrong
// device is never formatted.
func kernelPartition(diskDir string, number int) (string, error) {
	entries, err := os.ReadDir(diskDir)
	if err != nil {
		return "", err
	}
	var matches []string
	for _, e := range entries {
		n, ok := readSysInt(filepath.Join(diskDir, e.Name(), "partition"))
		if ok && n == number {
			matches = append(matches, e.Name())
		}
	}
	return single(matches, "not found")
}

// dmPartition finds the device-mapper device holding number among the holders
// of a dm disk. kpartx names the dm uuid of the partitions "part<N>-<disk uuid>".
func (s blockSysfs) dmPartition(disk string, number int) (string, error) {
	holders, err := os.ReadDir(filepath.Join(s.dir, disk, "holders"))
	if err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("part%d-", number)
	var matches []string
	for _, h := range holders {
		uuid, err := os.ReadFile(filepath.Join(s.dir, h.Name(), "dm", "uuid"))
		if err != nil {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(string(uuid)), prefix) {
			matches = append(matches, h.Name())
		}
	}
	return single(matches, "not found, the partition maps may not have been created yet")
}

func single(matches []string, notFound string) (string, error) {
	switch len(matches) {
	case 0:
		return "", errors.New(notFound)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("ambiguous, found %s", strings.Join(matches, ", "))
	}
}

// kpartxNumber returns the partition number of dev when it is a partition
// device that kpartx made on a device-mapper disk. kpartx gives those devices
// the dm uuid "part<N>-<uuid of the disk>".
func (s blockSysfs) kpartxNumber(dev string) (int, bool) {
	if s.name(dev) == "" {
		return 0, false
	}
	uuid, err := os.ReadFile(filepath.Join(s.dir, s.name(dev), "dm", "uuid"))
	if err != nil {
		return 0, false
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(string(uuid)), "part")
	if !ok {
		return 0, false
	}
	digits, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil
}

// partitionNumber returns the number of the partition device dev has on its
// disk. A kpartx partition is named dm-N, so its number is not in its name.
func (s blockSysfs) partitionNumber(dev string) (int, error) {
	if n, ok := s.kpartxNumber(dev); ok {
		return n, nil
	}
	return PartitionNumberFromDevice(dev)
}

// backingDevice follows a device-mapper device down to the block device it
// sits on, through <dev>/slaves. An opened LUKS volume /dev/dm-0 on /dev/sda5
// resolves to /dev/sda5. Stacked mappings (LUKS on LVM) are followed all the
// way down. Any other device is returned as is.
// isMapper reports whether dev was a device-mapper device.
func (s blockSysfs) backingDevice(dev string) (backing string, isMapper bool, err error) {
	current := dev
	for depth := 0; depth < maxMapperDepth; depth++ {
		if !s.isDeviceMapper(current) {
			return current, isMapper, nil
		}
		// A partition that kpartx made on a device-mapper disk is a
		// partition, not a layer on top of one.
		if _, ok := s.kpartxNumber(current); ok {
			return current, isMapper, nil
		}
		isMapper = true
		slaves, err := os.ReadDir(filepath.Join(s.dir, s.name(current), "slaves"))
		if err != nil {
			return "", true, fmt.Errorf("list devices under %s: %w", current, err)
		}
		if len(slaves) != 1 {
			return "", true, fmt.Errorf("%s is on %d devices, expected exactly one", current, len(slaves))
		}
		current = filepath.Join("/dev", slaves[0].Name())
	}
	return "", true, fmt.Errorf("%s: more than %d stacked device-mapper devices", dev, maxMapperDepth)
}

// parentDisk returns the disk that a partition device belongs to.
func (s blockSysfs) parentDisk(dev string) (string, error) {
	// First check if its some kind of image file instead of a block device
	// naively check if the path contains /dev/
	if !strings.HasPrefix(dev, "/dev/") {
		// Assume its an image file, return as is
		return dev, ItsImageFileError{}
	}

	// A partition that kpartx made sits on the device-mapper disk it was made from.
	if _, ok := s.kpartxNumber(dev); ok {
		slaves, err := os.ReadDir(filepath.Join(s.dir, s.name(dev), "slaves"))
		if err != nil {
			return "", fmt.Errorf("list devices under %s: %w", dev, err)
		}
		if len(slaves) != 1 {
			return "", fmt.Errorf("%s is on %d devices, expected exactly one", dev, len(slaves))
		}
		return filepath.Join("/dev", slaves[0].Name()), nil
	}

	// Get the base name of the device
	name := filepath.Base(dev) // "sda3", "nvme0n1p3", "mmcblk0p2", ...
	fmt.Printf("Deriving parent disk for block device %s\n", dev)
	sysClass := filepath.Join(s.dir, name)
	fmt.Printf("Deriving parent disk for block device %s\n", sysClass)

	// Read where it points to only if its a symlink
	realSys, err := filepath.EvalSymlinks(sysClass)
	if err != nil {
		return "", fmt.Errorf("sysfs for %s: %w", dev, err)
	}

	// For partitions, realSys ends with ".../block/<disk>/<partition>"
	// So parent directory basename is "<disk>"
	parentName := filepath.Base(filepath.Dir(realSys))

	// Sanity check: parent should exist in /sys/class/block
	if _, err := os.Stat(filepath.Join(s.dir, parentName)); err != nil {
		return "", fmt.Errorf("derive parent disk for %s (got %s): %w", dev, parentName, err)
	}

	return filepath.Join("/dev", parentName), nil
}

func readSysInt(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return n, err == nil
}

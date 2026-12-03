package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SysClassBlock is where the kernel lists block devices and their partitions.
const SysClassBlock = "/sys/class/block"

// ErrNotBlockDevice is returned when a disk has no entry in sysfs, which is
// the case for disk image files.
var ErrNotBlockDevice = errors.New("not a block device known to sysfs")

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
	return partitionDeviceIn(SysClassBlock, disk, number)
}

func partitionDeviceIn(sysClassBlock, disk string, number int) (string, error) {
	resolved, err := ResolveDisk(disk)
	if err != nil {
		return "", err
	}
	node, err := PartitionDeviceFrom(sysClassBlock, resolved, number)
	if errors.Is(err, ErrNotBlockDevice) {
		return partitionDevicePath(resolved, number), nil
	}
	return node, err
}

// IsDeviceMapperDisk reports whether disk is a device-mapper device.
func IsDeviceMapperDisk(disk string) bool {
	return IsDeviceMapperDiskIn(SysClassBlock, disk)
}

// IsDeviceMapperDiskIn is IsDeviceMapperDisk reading the sysfs tree at sysClassBlock.
func IsDeviceMapperDiskIn(sysClassBlock, disk string) bool {
	_, err := os.Stat(filepath.Join(sysClassBlock, filepath.Base(disk), "dm"))
	return err == nil
}

// PartitionDeviceFrom is PartitionDevice reading the sysfs tree at sysClassBlock.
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
func PartitionDeviceFrom(sysClassBlock, disk string, number int) (string, error) {
	name := filepath.Base(disk)
	diskDir := filepath.Join(sysClassBlock, name)
	if _, err := os.Stat(diskDir); err != nil {
		return "", fmt.Errorf("%s: %w", disk, ErrNotBlockDevice)
	}

	var found string
	var err error
	if IsDeviceMapperDiskIn(sysClassBlock, disk) {
		found, err = dmPartition(sysClassBlock, name, number)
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
func dmPartition(sysClassBlock, disk string, number int) (string, error) {
	holders, err := os.ReadDir(filepath.Join(sysClassBlock, disk, "holders"))
	if err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("part%d-", number)
	var matches []string
	for _, h := range holders {
		uuid, err := os.ReadFile(filepath.Join(sysClassBlock, h.Name(), "dm", "uuid"))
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

func readSysInt(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return n, err == nil
}

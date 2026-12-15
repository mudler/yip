package plugins

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/partition/gpt"
)

// extBlocksPerGroup4K is the blocks-per-group value mke2fs writes for 4 KiB
// blocks: one bitmap block of 4096 bytes tracks 8*4096 blocks.
const extBlocksPerGroup4K = 32768

func TestExtFilesystemShortOnLargePartitions(t *testing.T) {
	const tib = uint64(1) << 40
	tests := []struct {
		name         string
		blocks       uint64
		logBlockSize uint32
		noMagic      bool
		is64         bool
		want         bool
	}{
		{
			name:         "filesystem without 64bit at its block count limit is not short",
			blocks:       math.MaxUint32,
			logBlockSize: 2,
		},
		{
			name:         "filesystem without 64bit well under its block count limit is short",
			blocks:       math.MaxUint32 - extBlocksPerGroup4K,
			logBlockSize: 2,
			want:         true,
		},
		{
			name:         "64bit filesystem past the 32bit block count limit is short",
			blocks:       uint64(math.MaxUint32) + 1,
			logBlockSize: 2,
			is64:         true,
			want:         true,
		},
		{
			name:         "64bit filesystem with a block count near 2^64 is not short",
			blocks:       math.MaxUint64,
			logBlockSize: 2,
			is64:         true,
		},
		{
			name:         "filesystem with 64 KiB blocks is trusted",
			blocks:       1000,
			logBlockSize: 6,
			want:         true,
		},
		{
			name:         "superblock with a block size above 64 KiB is not trusted",
			blocks:       1000,
			logBlockSize: 7,
		},
		{
			name:         "superblock without the ext magic is not trusted",
			blocks:       1000,
			logBlockSize: 2,
			noMagic:      true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "disk.img")
			sb := make([]byte, 1024)
			binary.LittleEndian.PutUint32(sb[0x04:], uint32(tt.blocks))
			binary.LittleEndian.PutUint32(sb[0x18:], tt.logBlockSize)
			binary.LittleEndian.PutUint32(sb[0x20:], extBlocksPerGroup4K)
			if !tt.noMagic {
				binary.LittleEndian.PutUint16(sb[0x38:], 0xEF53)
			}
			if tt.is64 {
				binary.LittleEndian.PutUint32(sb[0x60:], 0x80)
				binary.LittleEndian.PutUint32(sb[0x150:], uint32(tt.blocks>>32))
			}
			img := make([]byte, 1024*1024)
			copy(img[1024:], sb)
			if err := os.WriteFile(path, img, 0o600); err != nil {
				t.Fatal(err)
			}
			d, err := diskfs.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = d.Close() }()

			got := extFilesystemShort(d, &gpt.Partition{Start: 0, Size: 20 * tib})
			if got != tt.want {
				t.Errorf("extFilesystemShort() = %v, want %v", got, tt.want)
			}
		})
	}
}

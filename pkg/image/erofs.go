// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// Copyright (c) 2018-2025, Sylabs Inc. All rights reserved.
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package image

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"time"

	"github.com/ccoveille/go-safecast/v2"
)

const (
	// magic for EROFS, little-endian 0xE0F5E1E2
	erofsMagic = "\xe2\xe1\xf5\xe0"

	// erofsSuperOffset is the fixed offset of the EROFS superblock from
	// the start of the filesystem image (the first 1 KiB is reserved
	// padding). See EROFS_SUPER_OFFSET in erofs-utils / the kernel.
	erofsSuperOffset = 1024

	// buildTimeOffset is the offset of the build_time field within the
	// EROFS superblock (144 bytes at maximum).
	erofsBuildTimeOffset = 108
)

// erofsInfo describes the EROFS superblock fields we need for
// reproducible-build detection
type erofsInfo struct {
	Magic     uint32
	BuildTime uint32
}

type erofsFormat struct{}

// parseErofsHeader de-serializes the magic and (if present) build time
// from the first buffer of an EROFS image, returning the offset where the
// partition began (0, or the end of a launch script prefix if one was
// added). Like the other formats, that is the start of the whole partition;
// the superblock itself sits a fixed 1 KiB further in (see erofsSuperOffset).
func parseErofsHeader(b []byte) (*erofsInfo, uint64, error) {
	var start uint64

	launchStart := bytes.Index(b, []byte(launchString))
	if launchStart > 0 {
		launchEnd, err := safecast.Convert[uint64](launchStart + len(launchString) + 1)
		if err != nil {
			return nil, 0, err
		}
		start = launchEnd
	}

	// The EROFS superblock does not sit at the head of the partition; the
	// first 1 KiB is fixed padding before the superblock.
	sb := start + erofsSuperOffset

	erofsMagicLen := uint64(len(erofsMagic))
	if sb+erofsMagicLen > uint64(len(b)) {
		return nil, start, debugError("can't find erofs magic")
	}

	if !bytes.Equal(b[sb:sb+erofsMagicLen], []byte(erofsMagic)) {
		return nil, start, debugError("not a valid erofs image")
	}

	info := &erofsInfo{
		Magic: binary.LittleEndian.Uint32(b[sb : sb+4]),
	}

	if uint64(sb)+erofsBuildTimeOffset+4 <= uint64(len(b)) {
		info.BuildTime = binary.LittleEndian.Uint32(
			b[sb+erofsBuildTimeOffset : sb+erofsBuildTimeOffset+4])
	}

	return info, start, nil
}

// GetSourceDateEpochFromErofs reads the build time from an erofs path
// and returns it as a time.Time for reproducible builds.
func GetSourceDateEpochFromErofs(path string) (time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, fmt.Errorf("could not open erofs file: %v", err)
	}
	defer f.Close()

	header := make([]byte, bufferSize)
	n, err := f.Read(header)
	if err != nil && n == 0 {
		return time.Time{}, fmt.Errorf("could not read erofs header: %v", err)
	}

	info, _, err := parseErofsHeader(header[:n])
	if err != nil {
		return time.Time{}, fmt.Errorf("could not parse erofs header: %v", err)
	}

	return time.Unix(int64(info.BuildTime), 0), nil
}

// CheckErofsHeader checks that the buffer begins with a valid EROFS
// magic at the (possibly launch-string-shifted) offset and returns that
// offset.
func CheckErofsHeader(b []byte) (uint64, error) {
	_, offset, err := parseErofsHeader(b)
	if err != nil {
		return offset, err
	}

	return offset, nil
}

//nolint:dupl
func (f *erofsFormat) initializer(img *Image, fileinfo os.FileInfo, _ bool) error {
	if fileinfo.IsDir() {
		return debugError("not an erofs image")
	}
	b := make([]byte, bufferSize)
	if n, err := img.File.Read(b); err != nil || n != bufferSize {
		return debugErrorf("can't read first %d bytes: %v", bufferSize, err)
	}
	offset, err := CheckErofsHeader(b)
	if err != nil {
		return err
	}
	fSize, err := safecast.Convert[uint64](fileinfo.Size())
	if err != nil {
		return err
	}
	img.Type = EROFS
	img.Partitions = []Section{
		{
			Offset:       offset,
			Size:         fSize - offset,
			ID:           1,
			Type:         EROFS,
			Name:         RootFs,
			AllowedUsage: RootFsUsage | OverlayUsage | DataUsage,
		},
	}

	if img.Writable {
		// we set Writable to appropriate value to match the
		// image open mode as some code may want to ignore this
		// error by using IsReadOnlyFilesystem check
		img.Writable = false

		return &readOnlyFilesystemError{
			"could not set " + img.Path + " image writable: erofs is a read-only filesystem",
		}
	}

	return nil
}

func (f *erofsFormat) openMode(_ bool) int {
	return os.O_RDONLY
}

func (f *erofsFormat) lock(_ *Image) error {
	return nil
}

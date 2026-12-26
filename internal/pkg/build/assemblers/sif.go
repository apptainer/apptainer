// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// Copyright (c) 2018-2025, Sylabs Inc. All rights reserved.
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package assemblers

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/apptainer/apptainer/internal/pkg/build/oci"
	"github.com/apptainer/apptainer/internal/pkg/image/packer"
	"github.com/apptainer/apptainer/internal/pkg/util/crypt"
	"github.com/apptainer/apptainer/internal/pkg/util/machine"
	"github.com/apptainer/apptainer/pkg/build/types"
	"github.com/apptainer/apptainer/pkg/image"
	"github.com/apptainer/apptainer/pkg/sylog"
	"github.com/apptainer/apptainer/pkg/util/cryptkey"
	"github.com/apptainer/sif/v2/pkg/sif"
	"github.com/ccoveille/go-safecast/v2"
	"github.com/google/uuid"
)

// sniffDataPartitionFsType returns the sif.FSType for a data partition
// source file by inspecting its on-disk header. This lets the SIF
// descriptor record the actual filesystem of the data partition rather
// than a flag-derived guess, so that --data works transparently with
// existing bare squashfs / erofs / ext3 files (with or without --erofs).
func sniffDataPartitionFsType(path string) (sif.FSType, error) {
	img, err := image.Init(path, false, false)
	if err != nil {
		return 0, fmt.Errorf("while sniffing data partition file %s: %v", path, err)
	}
	defer img.File.Close()

	switch img.Type {
	case image.SQUASHFS:
		return sif.FsSquash, nil
	case image.EROFS:
		return sif.FsEro, nil
	case image.EXT3:
		return sif.FsExt3, nil
	default:
		return 0, fmt.Errorf("unsupported filesystem type %d for a data partition file", img.Type)
	}
}

// SIFAssembler doesn't store anything.
type SIFAssembler struct {
	MksquashfsProcs     uint
	MksquashfsMem       string
	MksquashfsExtraArgs string
	MksquashfsPath      string
	MkerofsExtraArgs    string
	MkerofsPath         string
}

type encryptionOptions struct {
	keyInfo   cryptkey.KeyInfo
	plaintext []byte
}

func createSIF(path string, b *types.Bundle, squashfile string, encOpts *encryptionOptions, arch string, data, overlay bool) (err error) {
	var dis []sif.DescriptorInput

	// data we need to create a definition file descriptor
	definput, err := sif.NewDescriptorInput(sif.DataDeffile, bytes.NewReader(b.Recipe.FullRaw))
	if err != nil {
		return fmt.Errorf("sif id generation failed: %v", err)
	}

	// add this descriptor input element to creation descriptor slice
	dis = append(dis, definput)

	// add all JSON data object within SIF by alphabetical order
	sorted := make([]string, 0, len(b.JSONObjects))
	for name := range b.JSONObjects {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)

	for _, name := range sorted {
		if len(b.JSONObjects[name]) > 0 {
			// data we need to create a definition file descriptor
			in, err := sif.NewDescriptorInput(
				sif.DataGenericJSON, bytes.NewReader(b.JSONObjects[name]),
				sif.OptObjectName(name),
			)
			if err != nil {
				return err
			}

			// add this descriptor input element to creation descriptor slice
			dis = append(dis, in)
		}
	}

	// open up the data object file for this descriptor
	fp, err := os.Open(squashfile)
	if err != nil {
		return fmt.Errorf("while opening partition file: %s", err)
	}
	defer fp.Close()

	fs := sif.FsSquash
	if data {
		// The data partition is a bare filesystem image already on disk
		// (packed by the packer, or copied from the user's source). Sniff
		// its actual type so the SIF descriptor records squashfs/erofs/
		// ext3 correctly, rather than trusting the --erofs flag.
		sniffed, err := sniffDataPartitionFsType(squashfile)
		if err != nil {
			return err
		}
		fs = sniffed
	} else if b.Opts.UseErofs {
		fs = sif.FsEro
	}
	if encOpts != nil {
		fs = sif.FsEncryptedSquashfs
	}

	if encOpts != nil && b.Opts.Unprivilege {
		fs = sif.FsGocryptfsSquashfs
	}

	pt := sif.PartPrimSys
	if data {
		pt = sif.PartData
	} else if overlay {
		pt = sif.PartOverlay
	}

	// data we need to create a system partition (or data) descriptor
	parinput, err := sif.NewDescriptorInput(
		sif.DataPartition, fp,
		sif.OptPartitionMetadata(fs, pt, arch),
	)
	if err != nil {
		return err
	}

	// add this descriptor input element to the list
	dis = append(dis, parinput)

	if encOpts != nil {
		data, err := cryptkey.EncryptKey(encOpts.keyInfo, encOpts.plaintext)
		if err != nil {
			return fmt.Errorf("while encrypting filesystem key: %s", err)
		}

		if data != nil {
			syspartID, err := safecast.Convert[uint32](len(dis))
			if err != nil {
				return err
			}
			part, err := sif.NewDescriptorInput(
				sif.DataCryptoMessage, bytes.NewReader(data),
				sif.OptLinkedID(syspartID),
				sif.OptCryptoMessageMetadata(sif.FormatPEM, sif.MessageRSAOAEP),
			)
			if err != nil {
				return err
			}

			dis = append(dis, part)
		}
	}

	// remove anything that may exist at the build destination at last moment
	os.RemoveAll(path)

	id, err := uuid.NewRandom()
	if err != nil {
		return fmt.Errorf("sif id generation failed: %v", err)
	}

	idopt := sif.OptCreateWithID(id.String())
	if !b.SourceDateEpoch.IsZero() {
		// create reproducible uuid (nil)
		idopt = sif.OptCreateDeterministic()
	}

	f, err := sif.CreateContainerAtPath(
		path,
		sif.OptCreateWithDescriptors(dis...),
		idopt,
		sif.OptCreateWithLaunchScript("#!/usr/bin/env run-singularity\n"),
	)
	if err != nil {
		return fmt.Errorf("while creating container: %w", err)
	}

	if err := f.UnloadContainer(); err != nil {
		return fmt.Errorf("while unloading container: %w", err)
	}

	// chown the sif file to the calling user
	if uid, gid, ok := changeOwner(); ok {
		if err := os.Chown(path, uid, gid); err != nil {
			return fmt.Errorf("while changing image ownership: %s", err)
		}
	}

	return nil
}

// Assemble creates a SIF image from a Bundle.
func (a *SIFAssembler) Assemble(b *types.Bundle, path string) error {
	sylog.Infof("Creating SIF file...")

	f, err := os.CreateTemp(b.TmpDir, "fs-")
	if err != nil {
		return fmt.Errorf("while creating temporary file for fs image: %v", err)
	}

	fsPath := f.Name()
	f.Close()
	defer os.Remove(fsPath)

	// erofs encryption is out of scope for this version
	if b.Opts.UseErofs && (b.Opts.Unprivilege || b.Opts.EncryptionKeyInfo != nil) {
		return fmt.Errorf("encrypted root filesystems cannot use erofs, build without --encrypt to use --erofs")
	}

	data := b.Opts.DataPartition

	var flags []string
	if b.Opts.UseErofs {
		extraArgs := strings.Fields(a.MkerofsExtraArgs)
		uuidFlag := false
		for _, arg := range extraArgs {
			if strings.HasPrefix(arg, "-U") {
				uuidFlag = true
				break
			}
		}
		if !uuidFlag && !b.SourceDateEpoch.IsZero() {
			// Reproducible build: clear the UUID so the image is
			// bit-for-bit identical across runs.
			flags = append(flags, "-Uclear")
		}
		flags = append(flags, extraArgs...)
	} else {
		flags = []string{"-noappend"}
		if a.MksquashfsMem != "" {
			flags = append(flags, "-mem", a.MksquashfsMem)
		}
		if a.MksquashfsProcs != 0 {
			flags = append(flags, "-processors", fmt.Sprint(a.MksquashfsProcs))
		}

		extraArgs := strings.Fields(a.MksquashfsExtraArgs)
		extraCompArg := false
		for _, arg := range extraArgs {
			if extraCompArg {
				if arg != "gzip" {
					sylog.Infof("Non-gzip squashfs compression might not work with some installations")
				}
				break
			}
			if arg == "-comp" {
				extraCompArg = true
			}
		}
		if !extraCompArg {
			// specify compression type if not already set in extra args,
			// in case it isn't the default
			flags = append(flags, "-comp", "gzip")
		}
		flags = append(flags, extraArgs...)
	}

	arch := runtime.GOARCH

	if !data {
		if b.Opts.Overlay && b.Opts.OverlayBaseArch != "" {
			// RootfsPath is only the overlay upper layer at this point,
			// which typically contains no ELF binary, so inherit the
			// architecture determined from the base image instead.
			arch = b.Opts.OverlayBaseArch
		} else {
			arch = machine.ArchFromContainer(b.RootfsPath)
			if arch == "" {
				sylog.Infof("Architecture not recognized, use native")
				arch = runtime.GOARCH
			}
		}
		if buildarch, ok := oci.LookupArch(b.Opts.Arch, b.Opts.Var); ok {
			if arch != buildarch.Arch {
				// the container arch overrides the build arch (!), for backwards compatibility
				sylog.Warningf("Architecture %s does not match build arch %s", arch, b.Opts.Arch)
			}
		}
	}

	sylog.Verbosef("Set SIF container architecture to %s", arch)

	var encOpts *encryptionOptions
	if data {
		sylog.Debugf("Copying squashfs image")

		fsPath = b.RootfsImage

	} else if b.Opts.Unprivilege {
		sylog.Debugf("Creating squashfs image and will use gocryptfs")
		if b.Opts.EncryptionKeyInfo == nil {
			return fmt.Errorf("no encryption key environment variable or --passphrase provided")
		}

		g := packer.NewGocryptfs(b.Opts.EncryptionKeyInfo)
		g.MksquashfsPath = a.MksquashfsPath

		if err := g.Create([]string{b.RootfsPath}, fsPath, flags, b.TmpDir); err != nil {
			return fmt.Errorf("while employing gocryptfs to create image, err: %v", err)
		}

		encOpts = &encryptionOptions{
			keyInfo:   *b.Opts.EncryptionKeyInfo,
			plaintext: []byte(g.Pass),
		}
	} else {
		if b.Opts.UseErofs {
			sylog.Debugf("Creating erofs image")
			s := packer.NewErofs()
			s.MkfsPath = a.MkerofsPath

			if err := s.Create([]string{b.RootfsPath}, fsPath, flags); err != nil {
				return fmt.Errorf("while creating erofs: %v", err)
			}
		} else {
			sylog.Debugf("Creating squashfs image")
			s := packer.NewSquashfs()
			s.MksquashfsPath = a.MksquashfsPath

			if err := s.Create([]string{b.RootfsPath}, fsPath, flags); err != nil {
				return fmt.Errorf("while creating squashfs: %v", err)
			}

			if b.Opts.EncryptionKeyInfo != nil {
				sylog.Debugf("Using device-mapper encryption")
				plaintext, err := cryptkey.NewPlaintextKey(*b.Opts.EncryptionKeyInfo)
				if err != nil {
					return fmt.Errorf("unable to obtain encryption key: %+v", err)
				}

				// A dm-crypt device needs to be created with squashfs
				cryptDev := &crypt.Device{}

				// TODO (schebro): Fix #3876
				// Detach the following code from the squashfs creation. SIF can be
				// created first and encrypted after. This gives the flexibility to
				// encrypt an existing SIF
				loopPath, err := cryptDev.EncryptFilesystem(fsPath, plaintext, b.TmpDir)
				if err != nil {
					return fmt.Errorf("unable to encrypt filesystem at %s: %+v", fsPath, err)
				}
				defer os.Remove(loopPath)

				fsPath = loopPath

				encOpts = &encryptionOptions{
					keyInfo:   *b.Opts.EncryptionKeyInfo,
					plaintext: plaintext,
				}

			}
		}
	}

	err = createSIF(path, b, fsPath, encOpts, arch, data, b.Opts.Overlay)
	if err != nil {
		return fmt.Errorf("while creating SIF: %v", err)
	}

	return nil
}

// changeOwner check the command being called with sudo with the environment
// variable SUDO_COMMAND. Pattern match that for the apptainer bin.
func changeOwner() (int, int, bool) {
	r := regexp.MustCompile("(apptainer)")
	sudoCmd := os.Getenv("SUDO_COMMAND")
	if !r.MatchString(sudoCmd) {
		return 0, 0, false
	}

	if os.Getenv("SUDO_USER") == "" || syscall.Getuid() != 0 {
		return 0, 0, false
	}

	_uid := os.Getenv("SUDO_UID")
	_gid := os.Getenv("SUDO_GID")
	if _uid == "" || _gid == "" {
		sylog.Warningf("Env vars SUDO_UID or SUDO_GID are not set, won't call chown over built SIF")

		return 0, 0, false
	}

	uid, err := strconv.Atoi(_uid)
	if err != nil {
		sylog.Warningf("Error while calling strconv: %v", err)

		return 0, 0, false
	}
	gid, err := strconv.Atoi(_gid)
	if err != nil {
		sylog.Warningf("Error while calling strconv : %v", err)

		return 0, 0, false
	}

	return uid, gid, true
}

// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// Copyright (c) 2018-2024, Sylabs Inc. All rights reserved.
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package sources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/apptainer/apptainer/pkg/build/types"
	"github.com/apptainer/apptainer/pkg/image"
	"github.com/apptainer/apptainer/pkg/sylog"
	"github.com/apptainer/sif/v2/pkg/integrity"
)

// LocalPacker ...
type LocalPacker interface {
	Pack(context.Context) (*types.Bundle, error)
}

// LocalConveyorPacker only needs to hold the conveyor to have the needed data to pack
type LocalConveyorPacker struct {
	localPacker LocalPacker
}

type CopyPacker struct {
	srcfile string
	b       *types.Bundle
	srcType int
}

func (cp *CopyPacker) Pack(_ context.Context) (*types.Bundle, error) {
	if cp.b.Opts.Reproducible {
		var sourceDateEpoch time.Time
		var err error
		switch cp.srcType {
		case image.EROFS:
			sourceDateEpoch, err = image.GetSourceDateEpochFromErofs(cp.srcfile)
		default:
			sourceDateEpoch, err = image.GetSourceDateEpochFromSquashfs(cp.srcfile)
		}
		if err == nil {
			sylog.Debugf("Setting SourceDateEpoch to %s", sourceDateEpoch)
			cp.b.SourceDateEpoch = sourceDateEpoch
		}
	}

	cp.b.RootfsImage = cp.srcfile
	return cp.b, nil
}

// GetLocalPacker ...
func GetLocalPacker(ctx context.Context, src string, b *types.Bundle) (LocalPacker, error) {
	// Special case: stdin for data partition builds (src == "-")
	if src == "-" && b.Opts.DataPartition {
		return &TarPacker{srcfile: src, b: b}, nil
	}

	imageObject, err := image.Init(src, false, false)
	if err != nil {
		return nil, err
	}

	switch imageObject.Type {
	case image.SIF:
		sylog.Debugf("Packing from SIF")
		// Retrieve list of required fingerprints from definition, if any
		fps := []string{}
		if fpHdr, ok := b.Recipe.Header["fingerprints"]; ok {
			// Remove trailing comment
			fpHdr = strings.Split(fpHdr, "#")[0]
			fpHdr = strings.TrimSpace(fpHdr)
			if fpHdr != "" {
				fps = strings.Split(fpHdr, ",")
				for i, v := range fps {
					fps[i] = strings.TrimSpace(v)
				}
			}
		}
		// Check if the SIF matches the `fingerprints:` specified in the build, if there are any
		if len(fps) > 0 {
			err := checkSIFFingerprint(ctx, src, fps, b.Opts.KeyServerOpts...)
			if err != nil {
				return nil, fmt.Errorf("while checking fingerprint: %s", err)
			}
		} else {
			// Otherwise do a verification and make failures warn, like for push
			err := verifySIF(ctx, src, b.Opts.KeyServerOpts...)
			if err != nil {
				if errors.Is(err, &integrity.SignatureNotFoundError{}) {
					// Ignore missing signature
					sylog.Debugf("%s", err)
				} else {
					sylog.Warningf("%s", err)
					sylog.Warningf("Bootstrap image could not be verified, but build will continue.")
				}
			}
		}
		return &SIFPacker{
			srcFile: src,
			b:       b,
			img:     imageObject,
		}, nil
	case image.SQUASHFS:
		sylog.Debugf("Packing from Squashfs")

		if b.Opts.DataPartition {
			return &CopyPacker{
				srcfile: src,
				b:       b,
				srcType: int(image.SQUASHFS),
			}, nil
		}

		return &SquashfsPacker{
			srcfile: src,
			b:       b,
			img:     imageObject,
		}, nil
	case image.EXT3:
		sylog.Debugf("Packing from Ext3")

		return &Ext3Packer{
			srcfile: src,
			b:       b,
			img:     imageObject,
		}, nil
	case image.EROFS:
		sylog.Debugf("Packing from Erofs")

		if b.Opts.DataPartition {
			return &CopyPacker{
				srcfile: src,
				b:       b,
				srcType: int(image.EROFS),
			}, nil
		}

		return &ErofsPacker{
			srcfile: src,
			b:       b,
			img:     imageObject,
		}, nil
	case image.TAR:
		sylog.Debugf("Packing from Tar")

		if b.Opts.DataPartition {
			return &TarPacker{
				srcfile: src,
				b:       b,
			}, nil
		}

		return nil, fmt.Errorf("tar format only supported for data partition builds")
	case image.SANDBOX:
		sylog.Debugf("Packing from Sandbox")

		return &SandboxPacker{
			srcdir: src,
			b:      b,
		}, nil
	default:
		return nil, fmt.Errorf("invalid image format")
	}
}

// Get just stores the source.
func (cp *LocalConveyorPacker) Get(ctx context.Context, b *types.Bundle) (err error) {
	src := filepath.Clean(b.Recipe.Header["from"])

	cp.localPacker, err = GetLocalPacker(ctx, src, b)
	return err
}

// Delegate to local packer then insert base env
func (cp *LocalConveyorPacker) Pack(ctx context.Context) (*types.Bundle, error) {
	sylog.Infof("Extracting local image...")
	b, err := cp.localPacker.Pack(ctx)
	if err != nil {
		return nil, fmt.Errorf("while unpacking local image: %v", err)
	}

	// Extraction of a local image may remove and recreate the rootfs directory,
	// invalidating the bundle's os.Root handle. Re-open it before we make any
	// rooted modifications below.
	if err := b.ReopenRootfs(); err != nil {
		return nil, fmt.Errorf("while reopening rootfs: %v", err)
	}

	// Insert base metadata after unpacking fs to avoid unsquashfs failure on
	// existing files/symlink. Call makeBaseEnv with overwrite=false so we don't
	// overwrite runscripts etc. that were extracted from the image.
	if err = makeBaseEnv(b, false); err != nil {
		return nil, fmt.Errorf("while inserting base environment: %v", err)
	}

	return b, nil
}

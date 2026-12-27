// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package unpacker

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/apptainer/apptainer/internal/pkg/util/bin"
	"github.com/apptainer/apptainer/pkg/sylog"
)

// Erofs represents a fsck.erofs unpacker.
type Erofs struct {
	FsckPath string
}

// NewErofs initializes and returns an Erofs unpacker instance.
func NewErofs() *Erofs {
	s := &Erofs{}
	s.FsckPath, _ = bin.FindBin("fsck.erofs")
	return s
}

// HasFsck returns if the fsck.erofs binary has been found or not.
func (s *Erofs) HasFsck() bool {
	return s.FsckPath != ""
}

// ExtractAll extracts the erofs filesystem read from reader to a
// destination directory.  fsck.erofs requires the source image to be a
// regular file, so if reader is not an *os.File the content is first
// staged into a temporary file in the parent directory of dest.
func (s *Erofs) ExtractAll(reader io.Reader, dest string, needsRoot bool) error {
	if !s.HasFsck() {
		return fmt.Errorf("could not extract erofs data, fsck.erofs not found: %w", os.ErrNotExist)
	}

	filename := ""
	stagedTmp := ""

	fileReader, ok := reader.(*os.File)
	if ok {
		filename = fileReader.Name()
	} else {
		tmpdir := filepath.Dir(dest)
		tmp, err := os.CreateTemp(tmpdir, "erofs-image-")
		if err != nil {
			return fmt.Errorf("failed to create staging file: %s", err)
		}
		stagedTmp = tmp.Name()
		filename = tmp.Name()
		if _, err := io.Copy(tmp, reader); err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return fmt.Errorf("failed to copy content in staging file: %s", err)
		}
		if err := tmp.Close(); err != nil {
			os.Remove(tmp.Name())
			return fmt.Errorf("failed to close staging file: %s", err)
		}
	}

	defer func() {
		if stagedTmp != "" {
			_ = os.Remove(stagedTmp)
		}
	}()

	args := []string{"--extract=" + dest, "--force", filename}

	// fsck.erofs --extract=X defaults to --no-xattrs; that is safer
	// than the squashfs equivalent.  When the destination supports
	// user xattrs, enable --xattrs so user-only xattrs are preserved.
	ok, err := TestUserXattr(filepath.Dir(dest))
	if err != nil {
		return err
	}
	if ok {
		args = append(args, "--xattrs")
	}

	sylog.Debugf("Calling %s %v", s.FsckPath, args)
	cmd := exec.Command(s.FsckPath, args...)
	if needsRoot {
		sylog.Debugf("fsck.erofs requires root to preserve ownership; running as-is may lose ownership information for non-root files")
	}
	o, err := cmd.CombinedOutput()
	sylog.Debugf("*** BEGIN WRAPPED FSCK.EROFS OUTPUT ***")
	sylog.Debugf("%s", string(o))
	sylog.Debugf("*** END WRAPPED FSCK.EROFS OUTPUT ***")
	if err != nil {
		return fmt.Errorf("extract command failed: %s: %s", string(o), err)
	}
	return nil
}

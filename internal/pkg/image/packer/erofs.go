// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package packer

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/apptainer/apptainer/internal/pkg/client"
	"github.com/apptainer/apptainer/internal/pkg/util/bin"
	"github.com/apptainer/apptainer/pkg/sylog"
	"github.com/apptainer/apptainer/pkg/util/namespaces"
)

// Erofs represents a mkfs.erofs packer
type Erofs struct {
	MkfsPath string
}

// NewErofs initializes and returns an Erofs packer instance
func NewErofs() *Erofs {
	s := &Erofs{}
	s.MkfsPath, _ = bin.FindBin("mkfs.erofs")
	return s
}

// HasMkfs returns if the mkfs.erofs binary has been found or not
func (s Erofs) HasMkfs() bool {
	return s.MkfsPath != ""
}

// Create makes an erofs filesystem from a list of source files/directories
// to a destination file.
//
// Note that mkfs.erofs takes its arguments in the order FILE SOURCE, i.e.
// the destination first and the source(s) after, the reverse order of
// mksquashfs SOURCE DEST.
func (s Erofs) Create(src []string, dest string, opts []string) error {
	if !s.HasMkfs() {
		return fmt.Errorf("could not create erofs, mkfs.erofs not found")
	}

	// Check whether this mkfs.erofs supports --percentage progress output.
	// The bundled erofs-utils ships it, but an unpatched system mkfs.erofs may
	// not: in that case we let the tool show its own progress instead of
	// parsing machine-readable percentages.
	hasPercentage := false
	if out, err := exec.Command(s.MkfsPath, "--help").Output(); err == nil {
		if strings.Contains(string(out), "--percentage") {
			sylog.Debugf("mkfs.erofs supports --percentage progress output")
			hasPercentage = true
		}
	}

	// mkfs.erofs takes args of the form: FILE SOURCE(s) [options]
	args := []string{dest}
	args = append(args, src...)

	progressBar := &client.PercentageProgressBar{}
	defer progressBar.Abort(true)
	if sylog.GetLevel() < int(sylog.VerboseLevel) && hasPercentage {
		args = append(args, "--quiet", "--percentage")
	}

	prog := s.MkfsPath
	if namespaces.IsUnprivileged() {
		// building as unprivileged user, make the files appear as root
		ignoreProot := os.Getenv("APPTAINER_IGNORE_PROOT")
		proot, err := bin.FindBin("proot")
		if ignoreProot == "" && err == nil {
			if hasWorkingPtrace() {
				// Insert proot around mkfs.erofs to take advantage of
				// file owner and group information stored by umoci in
				// a "rootlesscontainers" extended attribute.
				// https://github.com/apptainer/apptainer/issues/2830
				args = append([]string{"-S", "/", prog}, args...)
				prog = proot
			} else {
				sylog.Infof("Skipping preservation of file ownership because ptrace() does not work")
			}
		}
		if prog != proot {
			args = append(args, "--all-root")
		}
	}

	sylog.Verbosef("Executing %s %s", prog, strings.Join(args, " "))
	var stderr bytes.Buffer
	cmd := exec.Command(prog, append(args, opts...)...)
	if sylog.GetLevel() >= int(sylog.VerboseLevel) {
		cmd.Stdout = os.Stdout
	} else if hasPercentage {
		progressBar.Init()
		cmd.Stdout = progressBar.GetWriter()
	} else {
		sylog.Infof("To see mkfs.erofs output with progress bar enable verbose logging")
	}
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s command failed: %v: %s", s.MkfsPath, err, stderr.String())
	}
	progressBar.Done()
	progressBar.Wait()
	return nil
}

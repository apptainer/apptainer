// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package erofs

import (
	"github.com/apptainer/apptainer/internal/pkg/buildcfg"
	"github.com/apptainer/apptainer/internal/pkg/syecl"
	"github.com/apptainer/apptainer/internal/pkg/util/bin"
	"github.com/apptainer/apptainer/pkg/sylog"
	"github.com/apptainer/apptainer/pkg/util/apptainerconf"
	"github.com/apptainer/apptainer/pkg/util/namespaces"
)

// GetPath figures out where the mkfs.erofs binary is
// and return an error is not available or not usable.
func GetPath() (string, error) {
	return bin.FindBin("mkfs.erofs")
}

var (
	setuidMountKnown   bool
	setuidMountAllowed bool
)

// SetuidMountAllowed calculates whether or not it is allowed to
// mount an erofs filesystem using the kernel driver in setuid mode.
func SetuidMountAllowed(cfg *apptainerconf.File) bool {
	if setuidMountKnown {
		return setuidMountAllowed
	}
	setuidMountKnown = true
	str := cfg.AllowSetuidMountErofs
	if !namespaces.IsUnprivileged() {
		setuidMountAllowed = true
		sylog.Debugf("Kernel erofs mount allowed because running as root")
	} else if str == "yes" {
		setuidMountAllowed = true
		sylog.Debugf("Kernel erofs mount allowed by configuration")
	} else if str == "iflimited" {
		if len(cfg.LimitContainerOwners) > 0 ||
			len(cfg.LimitContainerGroups) > 0 ||
			len(cfg.LimitContainerPaths) > 0 {
			setuidMountAllowed = true
			sylog.Debugf("Kernel erofs mount allowed because of limit container")
		} else {
			eclcfg, err := syecl.LoadConfig(buildcfg.ECL_FILE)
			if err != nil {
				sylog.Debugf("Kernel erofs mount not allowed because error loading %s: %v", buildcfg.ECL_FILE, err)
			} else if eclcfg.Activated {
				setuidMountAllowed = true
				sylog.Debugf("Kernel erofs mount allowed because of activated ECL")
			} else {
				sylog.Debugf("Kernel erofs mount not allowed because ECL not activated")
			}
		}
	} else {
		sylog.Debugf("Kernel erofs mount not allowed by configuration")
	}
	return setuidMountAllowed
}

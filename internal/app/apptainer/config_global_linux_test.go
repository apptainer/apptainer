// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package apptainer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/apptainer/apptainer/pkg/util/apptainerconf"
	"gotest.tools/v3/assert"
)

func TestGlobalConfigBindPathOptions(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "apptainer.conf")
	assert.NilError(t, os.WriteFile(configFile, []byte("bind path = /etc/hosts\n"), 0o644))

	err := GlobalConfig([]string{"bind path", "/a::dev,/b:/c:dev"}, configFile, false, GlobalConfigSet)
	assert.NilError(t, err)
	c, err := apptainerconf.Parse(configFile)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.BindPath, []string{"/a::dev", "/b:/c:dev", "/etc/hosts"})

	err = GlobalConfig([]string{"bind path", "/a::dev"}, configFile, false, GlobalConfigUnset)
	assert.NilError(t, err)
	c, err = apptainerconf.Parse(configFile)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.BindPath, []string{"/b:/c:dev", "/etc/hosts"})

	err = GlobalConfig([]string{"bind path", "/a::bogus"}, configFile, false, GlobalConfigSet)
	assert.ErrorContains(t, err, `unsupported mount option "bogus"`)

	err = GlobalConfig([]string{"bind path", "/a::dev,suid"}, configFile, false, GlobalConfigSet)
	assert.ErrorContains(t, err, `unsupported mount option "suid"`)
}

func TestGlobalConfigGroupedBindPaths(t *testing.T) {
	tests := []struct {
		name  string
		op    GlobalConfigOp
		value string
		want  []string
	}{
		{
			name:  "unset first grouped entry",
			op:    GlobalConfigUnset,
			value: "/a::dev",
			want:  []string{"/b:/c:dev"},
		},
		{
			name:  "unset second grouped entry",
			op:    GlobalConfigUnset,
			value: "/b:/c:dev",
			want:  []string{"/a::dev"},
		},
		{
			name:  "set existing grouped entry",
			op:    GlobalConfigSet,
			value: "/a::dev",
			want:  []string{"/a::dev", "/b:/c:dev"},
		},
		{
			name:  "set new entry",
			op:    GlobalConfigSet,
			value: "/d",
			want:  []string{"/d", "/a::dev", "/b:/c:dev"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configFile := filepath.Join(t.TempDir(), "apptainer.conf")
			// A hand-written line holding two comma-separated entries.
			conf := []byte("bind path = /a::dev,/b:/c:dev\n")
			assert.NilError(t, os.WriteFile(configFile, conf, 0o644))

			err := GlobalConfig([]string{"bind path", tt.value}, configFile, false, tt.op)
			assert.NilError(t, err)
			c, err := apptainerconf.Parse(configFile)
			assert.NilError(t, err)
			assert.DeepEqual(t, c.BindPath, tt.want)
		})
	}
}

func TestGlobalConfigUnsupportedBindPathOption(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "apptainer.conf")
	assert.NilError(t, os.WriteFile(configFile, []byte("bind path = /data:/data:ro\n"), 0o644))

	// An existing entry with an unsupported option doesn't block other edits.
	err := GlobalConfig([]string{"bind path", "/a::dev"}, configFile, false, GlobalConfigSet)
	assert.NilError(t, err)
	c, err := apptainerconf.Parse(configFile)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.BindPath, []string{"/a::dev", "/data:/data:ro"})

	err = GlobalConfig([]string{"bind path", "/data:/data:ro"}, configFile, false, GlobalConfigUnset)
	assert.NilError(t, err)
	c, err = apptainerconf.Parse(configFile)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.BindPath, []string{"/a::dev"})

	assert.NilError(t, os.WriteFile(configFile, []byte("bind path = /data:/data:ro\n"), 0o644))
	err = GlobalConfig([]string{"bind path"}, configFile, false, GlobalConfigReset)
	assert.NilError(t, err)
	c, err = apptainerconf.Parse(configFile)
	assert.NilError(t, err)
	assert.Equal(t, len(c.BindPath), 0)
}

// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestCleanCacheBlobAge checks that an old OCI layout can contain recent blobs.
func TestCleanCacheBlobAge(t *testing.T) {
	h := &Handle{rootDir: t.TempDir()}
	layout := h.getCacheTypeDir(OciBlobCacheType)
	blobs := filepath.Join(layout, "blobs")
	dir := filepath.Join(blobs, "sha256")
	require.NoError(t, os.MkdirAll(dir, 0o700))

	old := filepath.Join(dir, "old")
	recent := filepath.Join(dir, "recent")
	index := filepath.Join(layout, "index.json")
	eightDaysAgo := time.Now().Add(-8 * 24 * time.Hour)
	for _, file := range []string{old, index} {
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		require.NoError(t, os.Chtimes(file, eightDaysAgo, eightDaysAgo))
	}
	// Adding a blob updates sha256/ but leaves the mtime of blobs/ unchanged.
	require.NoError(t, os.Chtimes(blobs, eightDaysAgo, eightDaysAgo))
	require.NoError(t, os.WriteFile(recent, nil, 0o600))

	require.NoError(t, h.CleanCache(OciBlobCacheType, true, 7))
	require.FileExists(t, old)
	require.FileExists(t, recent)

	require.NoError(t, h.CleanCache(OciBlobCacheType, false, 7))
	require.NoFileExists(t, old)
	require.FileExists(t, recent)
	require.FileExists(t, index)

	require.NoError(t, h.CleanCache(OciBlobCacheType, false, 0))
	require.NoFileExists(t, recent)
	require.NoFileExists(t, index)
}

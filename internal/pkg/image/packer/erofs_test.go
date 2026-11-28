// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package packer

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func checkErofs(t *testing.T, path string, files []string) {
	fsck, err := exec.LookPath("fsck.erofs")
	if err != nil {
		t.Skip("fsck.erofs not found, skipping")
	}

	dir := t.TempDir()

	cmd := exec.Command(fsck, "--extract="+dir, "--force", path)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	for _, f := range files {
		path := filepath.Join(dir, f)
		if !isExist(path) {
			t.Errorf("erofs verification failed: %s is missing", f)
		}
	}
}

func createErofs(t *testing.T, s *Erofs) (string, error) {
	image, err := os.CreateTemp(t.TempDir(), "packer-")
	if err != nil {
		t.Fatal(err)
	}
	image.Close()

	err = s.Create([]string{"."}, image.Name(), []string{})

	return image.Name(), err
}

func testEmptyMkfsPath(t *testing.T) {
	s := NewErofs()
	s.MkfsPath = ""

	imageName, err := createErofs(t, s)
	defer os.Remove(imageName)

	if err == nil {
		t.Errorf("unexpected success with empty mkfs.erofs path")
	}
}

func testInvalidMkfsPath(t *testing.T) {
	s := NewErofs()
	s.MkfsPath = "/mkfs.erofs-no-exists"

	imageName, err := createErofs(t, s)
	defer os.Remove(imageName)

	if err == nil {
		t.Errorf("unexpected success with bad mkfs.erofs path")
	}
}

func testErofsHappyPath(t *testing.T) {
	s := NewErofs()

	if !s.HasMkfs() {
		t.Skip("mkfs.erofs not found, skipping")
	}

	imageName, err := createErofs(t, s)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(imageName)

	checkErofs(t, imageName, []string{"erofs.go", "erofs_test.go"})
}

func TestErofs(t *testing.T) {
	s := NewErofs()
	if !s.HasMkfs() {
		t.Skip("mkfs.erofs not found, skipping")
	}

	t.Run("empty mkfs.erofs path", testEmptyMkfsPath)
	t.Run("invalid mkfs.erofs path", testInvalidMkfsPath)
	t.Run("happy path", testErofsHappyPath)
}

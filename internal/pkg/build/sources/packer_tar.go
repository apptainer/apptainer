// Copyright (c) Contributors to the Apptainer project, established as
//   Apptainer a Series of LF Projects LLC.
//   For website terms of use, trademark policy, privacy policy and other
//   project policies see https://lfprojects.org/policies
// This software is licensed under a 3-clause BSD license. Please consult the
// LICENSE.md file distributed with the sources of this project regarding your
// rights to use or distribute this software.

package sources

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/apptainer/apptainer/internal/pkg/client"
	"github.com/apptainer/apptainer/internal/pkg/util/bin"
	"github.com/apptainer/apptainer/internal/pkg/util/fs/erofs"
	"github.com/apptainer/apptainer/pkg/build/types"
	"github.com/apptainer/apptainer/pkg/sylog"
)

// TarPacker handles packing from a tar file for data partition builds
type TarPacker struct {
	srcfile string
	b       *types.Bundle
}

// getDecompressCmd returns the decompression command and arguments for the given file extension.
// For compressed tar files, it uses the native compression tools (gzip, xz, zstd, lz4, lzop)
// directly with -dc flags instead of the wrapper programs (zcat, xzcat, zstdcat, lz4cat).
func getDecompressCmd(filename string) (string, []string, error) {
	ext := filepath.Ext(filename)
	switch ext {
	case ".tar", "":
		return "cat", []string{}, nil
	case ".gz", ".tgz":
		return "gzip", []string{"-dc"}, nil
	case ".xz", ".txz":
		return "xz", []string{"-dc"}, nil
	case ".zst":
		return "zstd", []string{"-dc"}, nil
	case ".lz4":
		return "lz4", []string{"-dc"}, nil
	case ".lzo":
		return "lzop", []string{"-dc"}, nil
	default:
		return "", nil, fmt.Errorf("unsupported tar extension: %s", ext)
	}
}

// getSourceDateEpochFromTar returns the file modification time for reproducible builds
func getSourceDateEpochFromTar(path string) (time.Time, error) {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	return fileInfo.ModTime(), nil
}

// mkfsInvocation bundles the mkfs binary, the flags it needs for a tar input,
// and the user-supplied extra args (either --mksquashfs-args or
// --mkerofs-args depending on which fs is being produced).
type mkfsInvocation struct {
	path   string
	fixed  []string
	extra  string
	binary string // used in error messages
}

// mkfsForTar returns the mkfs invocation to use when building a data
// partition from a tar. It honors tp.b.Opts.UseErofs to pick mkfs.erofs
// vs mksquashfs, mirroring the flag-based switch used everywhere else in
// the build path.
func (tp *TarPacker) mkfsForTar() (*mkfsInvocation, error) {
	if tp.b.Opts.UseErofs {
		path, err := erofs.GetPath()
		if err != nil {
			return nil, fmt.Errorf("could not create erofs, mkfs.erofs not found: %v", err)
		}
		// mkfs.erofs takes args of the form: FILE [options].
		// --all-root ensures all files in the tar appear as root-owned,
		// regardless of who's running the build, matching the squashfs
		// path's -all-root.
		// We pipe the (possibly decompressed) tar on stdin; no builtin
		// decoder flags (--ungzip / --unxz) are needed because we do
		// external decompression ourselves, keeping this path symmetric
		// with mksquashfs.
		// mkfs.erofs has no "-" source convention: a missing second
		// positional argument means read the source from stdin.
		return &mkfsInvocation{
			path:   path,
			fixed:  []string{"--tar", "--all-root"},
			extra:  tp.b.Opts.MkerofsArgs,
			binary: "mkfs.erofs",
		}, nil
	}

	path, err := bin.FindBin("mksquashfs")
	if err != nil {
		return nil, fmt.Errorf("could not create squashfs, mksquashfs not found: %v", err)
	}
	// -ignore-zeros: allows mksquashfs to read past EOF markers in concatenated tar archives
	// -all-root: makes all files in the image owned by root
	return &mkfsInvocation{
		path:   path,
		fixed:  []string{"-noappend", "-tar", "-all-root", "-ignore-zeros"},
		extra:  tp.b.Opts.MksquashfsArgs,
		binary: "mksquashfs",
	}, nil
}

// Pack converts a tar file to a rootfs image (squashfs by default, erofs when
// tp.b.Opts.UseErofs is set) and sets b.RootfsImage to the resulting image path.
func (tp *TarPacker) Pack(ctx context.Context) (*types.Bundle, error) {
	sylog.Debugf("Packing from Tar")

	if tp.b.Opts.Reproducible {
		if sourceDateEpoch, err := getSourceDateEpochFromTar(tp.srcfile); err == nil {
			sylog.Debugf("Setting SourceDateEpoch to %s", sourceDateEpoch)
			tp.b.SourceDateEpoch = sourceDateEpoch
			// Need to set the SOURCE_DATE_EPOCH environment variable, for the
			// mkfs tooling.
			os.Setenv("SOURCE_DATE_EPOCH", fmt.Sprintf("%d", sourceDateEpoch.Unix()))
		}
	}

	mkfs, err := tp.mkfsForTar()
	if err != nil {
		return nil, err
	}

	decompressCmd, decompressArgs, err := getDecompressCmd(tp.srcfile)
	if err != nil {
		return nil, err
	}

	sylog.Debugf("Using decompress command: %s %v", decompressCmd, decompressArgs)

	f, err := os.CreateTemp(tp.b.TmpDir, "tar-fs-")
	if err != nil {
		return nil, fmt.Errorf("while creating temporary file for %s image: %v", mkfs.binary, err)
	}
	fsPath := f.Name()
	f.Close()

	if tp.b.Opts.UseErofs && !tp.b.SourceDateEpoch.IsZero() {
		// mkfs.erofs uses a random UUID by default; for a reproducible build
		// we clear it unless the caller already supplied a -U*.
		hasUUIDArg := false
		for _, arg := range strings.Fields(tp.b.Opts.MkerofsArgs) {
			if strings.HasPrefix(arg, "-U") {
				hasUUIDArg = true
				break
			}
		}
		if !hasUUIDArg {
			mkfs.fixed = append(mkfs.fixed, "-Uclear")
		}
	}

	allFlags := append(append([]string{}, mkfs.fixed...), strings.Fields(mkfs.extra)...)

	// commandArgs assembles the positional arguments in the order the given
	// mkfs tool expects, followed by the flags. The tar stream is always
	// fed to the tool on stdin (either from the decompressor, or from the
	// opened tar / os.Stdin), so:
	//   mksquashfs: source "-" destination flags
	//      mkfs.erofs: destination flags (a missing source means read stdin)
	commandArgs := func(fsPath string) []string {
		switch mkfs.binary {
		case "mksquashfs":
			return append([]string{"-", fsPath}, allFlags...)
		default: // mkfs.erofs
			return append([]string{fsPath}, allFlags...)
		}
	}

	var progressBar *client.DownloadProgressBar
	// When creating a data SIF from a tar file, we use our own progress bar
	// rather than the mkfs tool's progress flags because:
	// - the mkfs tool reads from stdin and doesn't know the total size upfront
	// - a machine-readable percentage of the tar read is not the same signal a
	//   user expects (which is "progress through compression of N files")
	// We track bytes read from the source file (tar or compressed archive)
	// and show "X / Y MB" where Y is the source file size.
	// For stdin (srcfile == "-"), we cannot show progress as we don't know
	// the total size.
	if sylog.GetLevel() < int(sylog.VerboseLevel) && sylog.GetLevel() > -1 && tp.srcfile != "-" {
		fileInfo, err := os.Stat(tp.srcfile)
		if err == nil && fileInfo.Size() > 0 {
			progressBar = &client.DownloadProgressBar{}
			progressBar.Init(fileInfo.Size())
			defer progressBar.Abort(true)
		}
	}

	if decompressCmd != "cat" {
		decompressCmdPath, err := exec.LookPath(decompressCmd)
		if err != nil {
			return nil, fmt.Errorf("could not find decompression command: %v", err)
		}

		decompressCmdObj := exec.CommandContext(ctx, decompressCmdPath, decompressArgs...)

		srcFile, err := os.Open(tp.srcfile)
		if err != nil {
			return nil, fmt.Errorf("could not open source file: %v", err)
		}
		defer srcFile.Close()

		if progressBar != nil {
			wrappedFile := progressBar.ProxyReader(srcFile)
			defer wrappedFile.Close()
			decompressCmdObj.Stdin = wrappedFile
		} else {
			decompressCmdObj.Stdin = srcFile
		}

		decompressPipe, err := decompressCmdObj.StdoutPipe()
		if err != nil {
			return nil, fmt.Errorf("could not create pipe for decompress: %v", err)
		}
		if err := decompressCmdObj.Start(); err != nil {
			return nil, fmt.Errorf("could not start decompress command: %v", err)
		}

		mkfsCmdObj := exec.CommandContext(ctx, mkfs.path, commandArgs(fsPath)...)
		mkfsCmdObj.Stdin = decompressPipe
		output, err := mkfsCmdObj.CombinedOutput()
		if err != nil {
			decompressCmdObj.Wait()
			return nil, fmt.Errorf("%s command failed: %v: %s", mkfs.binary, err, output)
		}
		decompressCmdObj.Wait()
		if progressBar != nil {
			progressBar.Wait()
		}
	} else {
		var tarFile *os.File
		var err error
		if tp.srcfile == "-" {
			tarFile = os.Stdin
		} else {
			tarFile, err = os.Open(tp.srcfile)
			if err != nil {
				return nil, fmt.Errorf("could not open tar file %s: %v", tp.srcfile, err)
			}
			defer tarFile.Close()
		}

		cmd := exec.CommandContext(ctx, mkfs.path, commandArgs(fsPath)...)

		if progressBar != nil {
			tarReader := progressBar.ProxyReader(tarFile)
			defer tarReader.Close()
			cmd.Stdin = tarReader
		} else {
			cmd.Stdin = tarFile
		}

		output, err := cmd.CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("%s command failed: %v: %s", mkfs.binary, err, output)
		}
		if progressBar != nil {
			progressBar.Wait()
		}
	}

	tp.b.RootfsImage = fsPath
	return tp.b, nil
}

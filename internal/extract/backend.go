package extract

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Panahifarah/archive-utils/internal/proc"
	"github.com/Panahifarah/archive-utils/internal/progress"
)

// Each backend extracts an archive into an empty staging directory. Their
// argument vectors are built by the pure functions below.

// bsdtarArgs extracts archive ("-" for stdin) into stage. bsdtar refuses
// entries containing "..", refuses to extract through symlinks and strips a
// leading "/", because -P is never given. Recorded ownership is ignored.
func bsdtarArgs(archive, stage string, verbose bool) []string {
	args := []string{bsdtar, "-x", "--no-same-owner", "-f", archive, "-C", stage}
	if verbose {
		args = append(args, "-v")
	}
	return args
}

// sevenZipArgs extracts archive into stage. 7-Zip keeps every entry inside the
// output directory: it rewrites "..", strips a leading "/" and refuses
// dangerous links. For an image with a UDF filesystem it reads the UDF view.
func sevenZipArgs(program, archive, stage string, verbose bool) []string {
	args := []string{program, "x", "-y", "-bsp0", "-o" + stage}
	if verbose {
		args = append(args, "-ba", "-bb1")
	} else {
		args = append(args, "-bso0")
	}
	return append(args, "--", archive)
}

// decompressArgs writes the decompressed content of a standalone compressed
// file to stdout. The source file is never modified.
func decompressArgs(f Format, archive string) []string {
	var args []string
	switch f {
	case Gzip, Compress: // gzip reads the compress (.Z) format too
		args = []string{"gzip", "-dc"}
	case Bzip2:
		args = []string{"bzip2", "-dc"}
	case Xz:
		args = []string{"xz", "-dc"}
	case Lzma:
		args = []string{"xz", "--format=lzma", "-dc"}
	case Zstd:
		args = []string{"zstd", "-dcq"}
	}
	return append(args, "--", archive)
}

// debPayload matches the payload member of a Debian package.
var debPayload = regexp.MustCompile(`^data\.tar(\.[a-z0-9]+)?$`)

// run extracts j into stage with j's backend. Backend output that is not data
// goes to stderr, so stdout stays clean. mon, which may be nil, shows progress.
func (j *job) run(ctx context.Context, stage string, verbose bool, mon *progress.Monitor) error {
	switch {
	case j.format == Deb:
		return extractDeb(ctx, j.path, stage, verbose, mon)
	case j.backend == bsdtar:
		return proc.PipelineIO(ctx, mon.Streams(os.Stdin, os.Stderr, progress.FirstStage), proc.Cmd{Args: bsdtarArgs(j.path, stage, verbose)})
	case j.backend == sevenZip:
		return proc.PipelineIO(ctx, mon.Streams(os.Stdin, os.Stderr, progress.FirstStage), proc.Cmd{Args: sevenZipArgs(j.program, j.path, stage, verbose)})
	default:
		out, err := os.OpenFile(filepath.Join(stage, j.stem), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		err = proc.PipelineIO(ctx, mon.Streams(nil, out, progress.FirstStage), proc.Cmd{Args: decompressArgs(j.format, j.path)})
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

// extractDeb extracts only the payload (the data.tar member) of a Debian
// package, like `dpkg-deb -x`, by streaming that member into a second bsdtar.
func extractDeb(ctx context.Context, archive, stage string, verbose bool, mon *progress.Monitor) error {
	var list bytes.Buffer
	if err := proc.Run(ctx, nil, &list, proc.Cmd{Args: []string{bsdtar, "-tf", archive}}); err != nil {
		return err
	}
	var members []string
	for _, m := range strings.Split(list.String(), "\n") {
		if debPayload.MatchString(m) {
			members = append(members, m)
		}
	}
	if len(members) != 1 {
		return errors.New("not a valid Debian package (no single data.tar member)")
	}
	// The first process reads the package, so it is the one whose progress counts.
	return proc.PipelineIO(ctx, mon.Streams(nil, os.Stderr, progress.FirstStage),
		proc.Cmd{Args: []string{bsdtar, "-x", "-O", "-f", archive, "--", members[0]}},
		proc.Cmd{Args: bsdtarArgs("-", stage, verbose)})
}

// Package extract implements x, which extracts archives and compressed files.
//
// Every archive is extracted into a private staging directory inside the
// destination. The result is renamed into place only after the backend has
// succeeded, so a failed, corrupt, unsafe or interrupted extraction leaves
// nothing behind, and existing files are never touched without --force.
//
// Placement rule, the same for every format:
//
//	one top-level entry       -> DEST/<entry>
//	several top-level entries -> DEST/<archive name without extension>/
//	no entries                -> nothing
//
// Source archives are never modified or removed.
package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Panahifarah/archive-utils/internal/cli"
	"github.com/Panahifarah/archive-utils/internal/fsx"
	"github.com/Panahifarah/archive-utils/internal/proc"
	"github.com/Panahifarah/archive-utils/internal/progress"

	"golang.org/x/sys/unix"
)

const usage = `Usage: x [options] <archive> [archive ...]

Extract archives and compressed files.

An archive with a single top-level entry is extracted as that entry; an archive
with several top-level entries is extracted into a new directory named after
the archive (without its extension). Existing files are never overwritten
unless --force is given, and source archives are never removed.

Options:
  -d, --dest DIR   extract into DIR (created if missing; default: .)
  -f, --force      overwrite existing files and merge into existing directories
  -k, --keep       keep source archives (always the case; accepted for habit)
  -q, --quiet      print errors only
  -v, --verbose    list extracted entries
  -h, --help       show this help and exit
      --version    show version and exit

Formats:
  tar, tar.gz/tgz, tar.bz2/tbz2/tbz, tar.xz/txz, tar.zst/tzst, tar.lzma
  gz, bz2, xz, zst, lzma, Z
  zip, jar, war, ear, 7z, rar, cab, iso, cpio, deb, rpm

Exit status:
  0 success, 1 extraction failed or would overwrite, 2 usage error,
  3 bad input or destination, 4 missing dependency
`

var options = []cli.Option{
	{Name: "dest", Short: 'd', Long: "dest", Value: true},
	{Name: "force", Short: 'f', Long: "force"},
	{Name: "keep", Short: 'k', Long: "keep"},
	{Name: "quiet", Short: 'q', Long: "quiet"},
	{Name: "verbose", Short: 'v', Long: "verbose"},
	{Name: "help", Short: 'h', Long: "help"},
	{Name: "version", Long: "version"},
}

// job is one validated archive.
type job struct {
	label   string // as given on the command line
	path    string // absolute, symlinks resolved
	format  Format
	stem    string // file name without the format suffix
	size    int64
	backend string // bsdtar, 7z, gzip, ...
	program string // executable that implements backend
}

type extractor struct {
	log       *cli.Logger
	dest      string // absolute, symlinks resolved
	destLabel string // prefix for showing results: "" or "DIR/"
	force     bool
	dirMode   fs.FileMode // mode for directories x creates (0777 minus umask)
	progress  bool        // show a live progress display
}

// Run is x's main function.
func Run(ctx context.Context, stdout io.Writer, log *cli.Logger, args []string) error {
	parsed, operands, err := cli.Parse(options, args)
	if err != nil {
		return err
	}
	x := &extractor{log: log}
	dest, destGiven := ".", false
	for _, a := range parsed {
		switch a.Name {
		case "dest":
			dest, destGiven = a.Value, true
		case "force":
			x.force = true
		case "keep": // sources are always kept
		case "quiet":
			log.Level = cli.Quiet
		case "verbose":
			log.Level = cli.Verbose
		case "help":
			_, err := io.WriteString(stdout, usage)
			return err
		case "version":
			_, err := fmt.Fprintln(stdout, "x", cli.Version)
			return err
		}
	}
	if len(operands) == 0 {
		return cli.UsageErrorf("missing archive operand")
	}
	// The display replaces nothing in quiet mode and would hide the entry
	// listing in verbose mode, so it is shown only at normal verbosity.
	x.progress = log.Level == cli.Normal && progress.Enabled(os.Stderr)
	if dest == "" {
		return cli.UsageErrorf("destination must not be empty")
	}

	// Validate everything before extracting anything.
	problems := cli.NewProblems(log)
	var jobs []*job
	for _, op := range operands {
		if j := check(op, problems); j != nil {
			jobs = append(jobs, j)
		}
	}
	if info, err := os.Stat(dest); err == nil && !info.IsDir() {
		problems.Add(cli.ExitInput, "destination '%s' is not a directory", dest)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		problems.Add(cli.ExitInput, "destination '%s': %v", dest, unwrapPath(err))
	}
	if err := problems.Err(); err != nil {
		return err
	}
	if err := x.prepareDest(dest, destGiven); err != nil {
		return err
	}

	status := 0
	for i, j := range jobs {
		label := j.label
		if len(jobs) > 1 {
			label = fmt.Sprintf("%s (%d/%d)", j.label, i+1, len(jobs))
		}
		err := x.extractOne(ctx, j, label)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			log.Error("%v", err)
			status = cli.ExitFailure
		}
	}
	if status != 0 {
		return &cli.Error{Code: status}
	}
	return nil
}

// check validates one operand and returns its job, or nil after reporting
// the problem.
func check(label string, p *cli.Problems) *job {
	info, err := os.Stat(label)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.Add(cli.ExitInput, "'%s': no such file", label)
		return nil
	case err != nil:
		p.Add(cli.ExitInput, "'%s': %v", label, unwrapPath(err))
		return nil
	case !info.Mode().IsRegular():
		p.Add(cli.ExitInput, "'%s': not a regular file", label)
		return nil
	case unix.Access(label, unix.R_OK) != nil:
		p.Add(cli.ExitInput, "'%s': permission denied", label)
		return nil
	}

	format, stem, ok := Detect(filepath.Base(label))
	if !ok {
		p.Add(cli.ExitInput, "'%s': unsupported format (unrecognized extension)", label)
		return nil
	}
	if stem == "." || stem == ".." {
		p.Add(cli.ExitInput, "'%s': cannot derive an output name from this file name", label)
		return nil
	}
	path, err := resolve(label)
	if err != nil {
		p.Add(cli.ExitInput, "'%s': %v", label, unwrapPath(err))
		return nil
	}
	backend, err := backendFor(format, path)
	if err != nil {
		p.Add(cli.ExitInput, "'%s': %v", label, unwrapPath(err))
		return nil
	}
	program, found := backend, proc.Have(backend)
	if backend == sevenZip {
		program, found = proc.SevenZip()
	}
	if !found {
		p.Add(cli.ExitDependency, "'%s': requires '%s', which is not installed", label, backend)
		return nil
	}
	return &job{label: label, path: path, format: format, stem: stem, size: info.Size(), backend: backend, program: program}
}

// prepareDest creates the destination if needed and checks that it is usable.
func (x *extractor) prepareDest(dest string, given bool) error {
	if _, err := os.Stat(dest); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dest, 0o777); err != nil {
			return cli.Errorf(cli.ExitInput, "cannot create destination '%s': %v", dest, unwrapPath(err))
		}
		x.log.Detail("created directory '%s'", dest)
	}
	if unix.Access(dest, unix.W_OK|unix.X_OK) != nil {
		return cli.Errorf(cli.ExitInput, "destination '%s' is not writable", dest)
	}
	abs, err := resolve(dest)
	if err != nil {
		return cli.Errorf(cli.ExitInput, "destination '%s': %v", dest, unwrapPath(err))
	}
	x.dest = abs
	if given {
		x.destLabel = strings.TrimSuffix(dest, "/") + "/"
	}
	x.dirMode = 0o777 &^ fs.FileMode(currentUmask())
	return nil
}

// extractOne extracts j into a staging directory and moves the result into
// place. Whatever happens, the staging directory does not survive. shown is
// how the progress display names the archive.
func (x *extractor) extractOne(ctx context.Context, j *job, shown string) error {
	stage, err := os.MkdirTemp(x.dest, ".x-")
	if err != nil {
		return fmt.Errorf("'%s': cannot create a staging directory: %v", j.label, unwrapPath(err))
	}
	// Removes the stage unless it was renamed into place (then it is gone).
	defer fsx.RemoveAll(stage)

	x.log.Detail("extracting '%s' (%s, using %s)", j.label, j.format, j.backend)
	var mon *progress.Monitor
	if x.progress {
		mon = progress.Start(os.Stderr, "extract", shown, j.size, x.log.Color())
	}
	err = j.run(ctx, stage, x.log.Level >= cli.Verbose, mon)
	mon.Stop()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("'%s': extraction failed: %v; nothing was written", j.label, err)
	}
	return x.place(j, stage)
}

// place applies the placement rule to the staged result.
func (x *extractor) place(j *job, stage string) error {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	var src, name string
	switch len(entries) {
	case 0:
		x.log.Warn("'%s' is empty; nothing extracted", j.label)
		return nil
	case 1:
		name = entries[0].Name()
		src = filepath.Join(stage, name)
	default:
		src, name = stage, j.stem
		if err := os.Chmod(stage, x.dirMode); err != nil {
			return err
		}
	}

	target := filepath.Join(x.dest, name)
	shown := x.destLabel + name
	if info, err := os.Lstat(src); err == nil && info.IsDir() {
		shown += "/"
	}

	err = fsx.Move(src, target)
	switch {
	case err == nil:
		x.log.Info("%s -> %s", j.label, shown)
		return nil
	case !errors.Is(err, fs.ErrExist):
		return fmt.Errorf("'%s': cannot move the result to '%s': %v", j.label, shown, unwrapPath(err))
	case !x.force:
		return fmt.Errorf("'%s': '%s' already exists (use --force to overwrite)", j.label, shown)
	case contains(target, j.path):
		return fmt.Errorf("'%s': refusing to overwrite '%s': it contains the source archive", j.label, shown)
	}
	if err := fsx.Merge(src, target); err != nil {
		return fmt.Errorf("'%s': %v", j.label, unwrapPath(err))
	}
	x.log.Info("%s -> %s (merged)", j.label, shown)
	return nil
}

// contains reports whether path is target itself or lies inside it.
func contains(target, path string) bool {
	if path == target || strings.HasPrefix(path, target+"/") {
		return true
	}
	ti, err1 := os.Stat(target)
	pi, err2 := os.Stat(path)
	return err1 == nil && err2 == nil && os.SameFile(ti, pi)
}

// resolve returns path made absolute with symlinks resolved, like realpath.
func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// currentUmask reads the process umask. Setting it briefly is the only
// portable way to read it; x does this once, before it creates files.
func currentUmask() int {
	mask := syscall.Umask(0)
	syscall.Umask(mask)
	return mask
}

// unwrapPath drops the operation and path from *fs.PathError, whose text
// would repeat the file name that messages already show.
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}

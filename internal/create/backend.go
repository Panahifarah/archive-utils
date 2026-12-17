package create

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Panahifarah/archive-utils/internal/proc"
	"github.com/Panahifarah/archive-utils/internal/progress"
)

// input is one validated input.
type input struct {
	label  string // as given on the command line
	parent string // resolved parent directory
	name   string // name stored in the archive
}

// tarArgs writes a tar stream of inputs to stdout. GNU tar is required:
// -C sets the directory for each input, and --add-file accepts names that
// start with "-". --exclude patterns match names at any depth. The verbose
// listing goes to stderr because the archive goes to stdout.
func tarArgs(inputs []input, excludes []string, verbose bool) []string {
	args := []string{"tar", "--create", "--file=-"}
	for _, e := range excludes {
		args = append(args, "--exclude="+e)
	}
	if verbose {
		args = append(args, "--verbose")
	}
	for _, in := range inputs {
		args = append(args, "-C", in.parent, "--add-file="+in.name)
	}
	return args
}

// zipArgs adds one input (relative to the working directory) to out.
// Info-ZIP zip has no per-input directory option, so it runs once per input
// from that input's parent directory. -y stores symlinks as links. Exclude
// patterns come from a file (-x@), because zip would parse a pattern that
// starts with "-" as an option.
func zipArgs(level string, verbose bool, out, name, patternFile string) []string {
	args := []string{"zip", "-r", "-y", level}
	if !verbose {
		args = append(args, "-q")
	}
	return append(args, out, "./"+name, "-x@"+patternFile)
}

// zipPatterns translates name patterns into Info-ZIP path patterns, whose
// "*" also matches "/": the name itself, at any depth, and everything below.
func zipPatterns(excludes []string) []string {
	var patterns []string
	for _, e := range excludes {
		patterns = append(patterns, e, "*/"+e, e+"/*", "*/"+e+"/*")
	}
	return patterns
}

// sevenZipArgs creates out from inputs. Given an absolute path, 7-Zip stores
// its last component. -snl stores symlinks as links; -xr! excludes names at
// any depth.
func sevenZipArgs(program, level string, verbose bool, excludes []string, out string, inputs []input) []string {
	args := []string{program, "a", "-t7z", level, "-snl", "-bsp0"}
	if verbose {
		args = append(args, "-ba", "-bb1")
	} else {
		args = append(args, "-bso0")
	}
	for _, e := range excludes {
		args = append(args, "-xr!"+e)
	}
	args = append(args, "--", out)
	for _, in := range inputs {
		args = append(args, filepath.Join(in.parent, in.name))
	}
	return args
}

// zipNothingToDo is Info-ZIP's exit status when no file was selected.
const zipNothingToDo = 12

// build writes the archive to out, which must not exist yet. mon, which may
// be nil, shows progress. For tar it watches the compressor: the slow stage,
// which consumes the tar stream at the pace the archive is really made.
func (c *creator) build(ctx context.Context, out string, mon *progress.Monitor) error {
	switch {
	case c.typ.isTar():
		f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		cmds := []proc.Cmd{{Args: tarArgs(c.inputs, c.excludes, c.verbose)}}
		if comp := compressorArgs(c.typ, c.profile); comp != nil {
			cmds = append(cmds, proc.Cmd{Args: comp})
		}
		err = proc.PipelineIO(ctx, mon.Streams(nil, f, progress.LastStage), cmds...)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err

	case c.typ == Zip:
		patternFile := filepath.Join(filepath.Dir(out), "exclude.lst")
		patterns := strings.Join(zipPatterns(c.excludes), "\n")
		if err := os.WriteFile(patternFile, []byte(patterns+"\n"), 0o600); err != nil {
			return err
		}
		for _, in := range c.inputs {
			cmd := proc.Cmd{Args: zipArgs(level(Zip, c.profile), c.verbose, out, in.name, patternFile), Dir: in.parent}
			err := proc.PipelineIO(ctx, mon.Streams(nil, os.Stderr, progress.FirstStage), cmd)
			var ee *proc.ExitError
			if errors.As(err, &ee) && ee.Status == zipNothingToDo {
				return fmt.Errorf("nothing to archive in '%s' (everything excluded?)", in.label)
			}
			if err != nil {
				return err
			}
		}
		return nil

	default:
		args := sevenZipArgs(c.sevenZip, level(SevenZ, c.profile), c.verbose, c.excludes, out, c.inputs)
		return proc.PipelineIO(ctx, mon.Streams(nil, os.Stderr, progress.FirstStage), proc.Cmd{Args: args})
	}
}

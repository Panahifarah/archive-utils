// Package proc runs external programs. A command is an argument vector that
// is executed directly, never through a shell.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Have reports whether name is an executable on PATH.
func Have(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// SevenZip returns the 7-Zip executable: upstream's "7zz" or the "7z" that
// distributions ship. If neither exists it returns "7z" and false.
func SevenZip() (string, bool) {
	for _, name := range []string{"7zz", "7z"} {
		if Have(name) {
			return name, true
		}
	}
	return "7z", false
}

// Cmd is one program invocation.
type Cmd struct {
	Args []string // program and arguments
	Dir  string   // working directory; "" for the current one
}

// ExitError reports a program that did not succeed.
type ExitError struct {
	Program string
	Status  int // exit status, or -1 if it was killed by a signal
	Err     error
}

func (e *ExitError) Error() string {
	if e.Status >= 0 {
		return fmt.Sprintf("%s exited with status %d", e.Program, e.Status)
	}
	return fmt.Sprintf("%s: %v", e.Program, e.Err)
}

func (e *ExitError) Unwrap() error { return e.Err }

// terminateDelay is how long a cancelled program gets to exit after SIGTERM
// before it is killed.
const terminateDelay = 5 * time.Second

// IO connects a pipeline to its surroundings.
type IO struct {
	Stdin   io.Reader // read by the first command; nil means /dev/null
	Stdout  io.Writer // written by the last command; nil means /dev/null
	Stderr  io.Writer // diagnostics of every command; nil means os.Stderr
	Started func(pids []int)
}

// Pipeline runs cmds with each command's stdout connected to the next one's
// stdin. The first command reads stdin (nil means /dev/null), the last writes
// to stdout, and every command writes diagnostics to os.Stderr.
//
// Like a shell with pipefail, Pipeline fails if any command fails and reports
// the rightmost failure. Cancelling ctx sends SIGTERM to every command.
func Pipeline(ctx context.Context, stdin io.Reader, stdout io.Writer, cmds ...Cmd) error {
	return PipelineIO(ctx, IO{Stdin: stdin, Stdout: stdout}, cmds...)
}

// PipelineIO is Pipeline with explicit streams. If s.Started is set, it is
// called with the process IDs once every command has started.
func PipelineIO(ctx context.Context, s IO, cmds ...Cmd) error {
	if len(cmds) == 0 {
		return errors.New("empty pipeline")
	}
	stderr := s.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	procs := make([]*exec.Cmd, len(cmds))
	for i, c := range cmds {
		p := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
		p.Dir = c.Dir
		p.Stderr = stderr
		p.Cancel = func() error { return p.Process.Signal(syscall.SIGTERM) }
		p.WaitDelay = terminateDelay
		procs[i] = p
	}
	procs[0].Stdin = s.Stdin
	procs[len(procs)-1].Stdout = s.Stdout

	// The parent's copies of the pipe ends are closed once every command has
	// started, so that each reader sees EOF when its writer exits.
	var ends []*os.File
	defer func() {
		for _, f := range ends {
			f.Close()
		}
	}()
	for i := 0; i < len(procs)-1; i++ {
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		ends = append(ends, r, w)
		procs[i].Stdout = w
		procs[i+1].Stdin = r
	}

	started := 0
	var startErr error
	for _, p := range procs {
		if startErr = p.Start(); startErr != nil {
			break
		}
		started++
	}
	for _, f := range ends {
		f.Close()
	}
	ends = nil
	if startErr == nil && s.Started != nil {
		pids := make([]int, len(procs))
		for i, p := range procs {
			pids[i] = p.Process.Pid
		}
		s.Started(pids)
	}

	var failure error
	for i := 0; i < started; i++ {
		if err := procs[i].Wait(); err != nil {
			failure = exitError(cmds[i], err)
		}
	}
	if startErr != nil {
		return fmt.Errorf("cannot run %s: %w", filepath.Base(cmds[started].Args[0]), startErr)
	}
	return failure
}

// Run runs a single command; see Pipeline.
func Run(ctx context.Context, stdin io.Reader, stdout io.Writer, cmd Cmd) error {
	return Pipeline(ctx, stdin, stdout, cmd)
}

func exitError(c Cmd, err error) error {
	e := &ExitError{Program: filepath.Base(c.Args[0]), Status: -1, Err: err}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		e.Status = ee.ExitCode()
	}
	return e
}

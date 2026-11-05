package proc

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sh(script string) Cmd { return Cmd{Args: []string{"sh", "-c", script}} }

func TestPipelineConnectsCommands(t *testing.T) {
	var out bytes.Buffer
	err := Pipeline(context.Background(), strings.NewReader("b\na\n"), &out,
		Cmd{Args: []string{"sort"}}, Cmd{Args: []string{"tr", "a-z", "A-Z"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "A\nB\n" {
		t.Errorf("output = %q", out.String())
	}
}

func TestPipelineReportsRightmostFailure(t *testing.T) {
	var out bytes.Buffer
	err := Pipeline(context.Background(), nil, &out, sh("exit 3"), sh("cat >/dev/null; exit 0"))
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Status != 3 || ee.Program != "sh" {
		t.Fatalf("err = %v, want sh exited with status 3", err)
	}
	err = Pipeline(context.Background(), nil, &out, sh("exit 3"), sh("exit 4"))
	if !errors.As(err, &ee) || ee.Status != 4 {
		t.Fatalf("err = %v, want status 4 (rightmost)", err)
	}
	if want := "sh exited with status 4"; err.Error() != want {
		t.Errorf("message = %q, want %q", err.Error(), want)
	}
}

func TestPipelineMissingProgram(t *testing.T) {
	err := Run(context.Background(), nil, nil, Cmd{Args: []string{"no-such-program-xyz"}})
	if err == nil || !strings.Contains(err.Error(), "cannot run no-such-program-xyz") {
		t.Fatalf("err = %v", err)
	}
}

func TestPipelineDir(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := Run(context.Background(), nil, &out, Cmd{Args: []string{"pwd", "-P"}, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != want {
		t.Errorf("pwd = %q, want %q", got, want)
	}
}

func TestPipelineCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	start := time.Now()
	err := Pipeline(ctx, nil, nil, Cmd{Args: []string{"sleep", "30"}}, sh("cat"))
	if err == nil {
		t.Fatal("cancelled pipeline succeeded")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("cancellation took %v", time.Since(start))
	}
}

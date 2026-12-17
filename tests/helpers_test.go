// Package tests holds end-to-end tests: they build x and c and run them
// against real archives in temporary directories. Real user files are never
// touched: every test works in its own directory and HOME points elsewhere.
package tests

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Panahifarah/archive-utils/internal/fsx"
)

var xBin, cBin string

func TestMain(m *testing.M) {
	os.Exit(func() int {
		dir, err := os.MkdirTemp("", "archive-utils-e2e-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer fsx.RemoveAll(dir)
		for _, name := range []string{"x", "c"} {
			build := exec.Command("go", "build", "-o", filepath.Join(dir, name), "github.com/Panahifarah/archive-utils/cmd/"+name)
			build.Stdout, build.Stderr = os.Stderr, os.Stderr
			if err := build.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "building", name+":", err)
				return 1
			}
		}
		xBin, cBin = filepath.Join(dir, "x"), filepath.Join(dir, "c")
		os.Setenv("HOME", filepath.Join(dir, "home"))
		os.Setenv("LC_ALL", "C.UTF-8")
		os.Unsetenv("NO_COLOR")
		return m.Run()
	}())
}

// work is a test's private working directory.
type work struct {
	t   *testing.T
	dir string
	env []string // extra environment for the commands under test
}

func newWork(t *testing.T) *work {
	t.Helper()
	dir := t.TempDir()
	// Archives may extract read-only directories; make them removable before
	// TempDir's own cleanup (cleanups run last-in, first-out).
	t.Cleanup(func() { _ = fsx.RemoveAll(dir) })
	return &work{t: t, dir: dir}
}

func (w *work) path(rel string) string { return filepath.Join(w.dir, rel) }

// result is the outcome of running x or c.
type result struct {
	t      *testing.T
	status int
	stdout string
	stderr string
}

func (w *work) run(bin string, args ...string) *result {
	w.t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = w.dir
	cmd.Env = append(os.Environ(), w.env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := &result{t: w.t, stdout: stdout.String(), stderr: stderr.String()}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		r.status = ee.ExitCode()
	case err != nil:
		w.t.Fatalf("running %s: %v", bin, err)
	}
	w.t.Logf("$ %s %q -> %d\nstdout: %s\nstderr: %s", filepath.Base(bin), args, r.status, r.stdout, r.stderr)
	return r
}

func (w *work) x(args ...string) *result { w.t.Helper(); return w.run(xBin, args...) }
func (w *work) c(args ...string) *result { w.t.Helper(); return w.run(cBin, args...) }

// sh runs a setup command in the work directory; it must succeed.
func (w *work) sh(name string, args ...string) {
	w.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = w.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("setup %s %q: %v\n%s", name, args, err, out)
	}
}

// shTo runs a setup command and writes its stdout to the file rel.
func (w *work) shTo(rel, name string, args ...string) {
	w.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = w.dir
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatalf("setup %s %q: %v", name, args, err)
	}
	w.write(rel, string(out))
}

func (w *work) write(rel, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(w.path(rel)), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(w.path(rel), []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *work) mkdir(rels ...string) {
	w.t.Helper()
	for _, rel := range rels {
		if err := os.MkdirAll(w.path(rel), 0o755); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *work) symlink(target, rel string) {
	w.t.Helper()
	if err := os.Symlink(target, w.path(rel)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *work) read(rel string) string {
	w.t.Helper()
	b, err := os.ReadFile(w.path(rel))
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

// makeTree creates a tree that exercises awkward names, nesting, empty
// directories, dotfiles and symlinks.
func (w *work) makeTree(rel string) {
	w.t.Helper()
	w.mkdir(rel+"/sub/deeper", rel+"/empty dir", rel+"/-dash dir")
	w.write(rel+"/top.txt", "top\n")
	w.write(rel+"/sub/file with spaces.txt", "spaces\n")
	w.write(rel+"/sub/deeper/deep.txt", "deep\n")
	w.write(rel+"/sub/ünïcødé €.txt", "unicode\n")
	w.write(rel+"/sub/it's \"quoted\" & [glob]*?.txt", "quotes\n")
	w.write(rel+"/-dash dir/-leading-dash", "dash\n")
	w.write(rel+"/.hidden", "hidden\n")
	w.symlink("sub/deeper/deep.txt", rel+"/relative link")
}

// withPathWithout makes the commands under test run with a PATH that has
// every program of the current PATH except the named ones.
func (w *work) withPathWithout(programs ...string) {
	w.t.Helper()
	bin := filepath.Join(w.t.TempDir(), "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		w.t.Fatal(err)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if slices.Contains(programs, e.Name()) {
				continue
			}
			_ = os.Symlink(filepath.Join(dir, e.Name()), filepath.Join(bin, e.Name())) // first one wins
		}
	}
	w.env = append(w.env, "PATH="+bin)
}

// require skips the test unless every program is installed.
func require(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("requires %s", p)
		}
	}
}

// --- assertions ----------------------------------------------------------------

func (r *result) wantStatus(want int) *result {
	r.t.Helper()
	if r.status != want {
		r.t.Fatalf("exit status %d, want %d\nstderr: %s", r.status, want, r.stderr)
	}
	return r
}

func (r *result) wantErr(substr string) *result {
	r.t.Helper()
	if !strings.Contains(r.stderr, substr) {
		r.t.Fatalf("stderr does not contain %q:\n%s", substr, r.stderr)
	}
	return r
}

func (r *result) wantNoStdout() *result {
	r.t.Helper()
	if r.stdout != "" {
		r.t.Fatalf("unexpected stdout: %q", r.stdout)
	}
	return r
}

func (r *result) wantNoStderr() *result {
	r.t.Helper()
	if r.stderr != "" {
		r.t.Fatalf("unexpected stderr: %q", r.stderr)
	}
	return r
}

func (w *work) wantFile(rel, content string) {
	w.t.Helper()
	info, err := os.Lstat(w.path(rel))
	if err != nil || !info.Mode().IsRegular() {
		w.t.Fatalf("missing file %s", rel)
	}
	if got := w.read(rel); got != content {
		w.t.Fatalf("%s = %q, want %q", rel, got, content)
	}
}

func (w *work) wantDir(rel string) {
	w.t.Helper()
	if info, err := os.Lstat(w.path(rel)); err != nil || !info.IsDir() {
		w.t.Fatalf("missing directory %s", rel)
	}
}

func (w *work) wantAbsent(rel string) {
	w.t.Helper()
	if _, err := os.Lstat(w.path(rel)); err == nil {
		w.t.Fatalf("%s should not exist", rel)
	}
}

// wantListing checks that directory rel contains exactly names.
func (w *work) wantListing(rel string, names ...string) {
	w.t.Helper()
	entries, err := os.ReadDir(w.path(rel))
	if err != nil {
		w.t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(got)
	want := slices.Sorted(slices.Values(names))
	if !slices.Equal(got, want) {
		w.t.Fatalf("%s contains %q, want %q", rel, got, want)
	}
}

// wantNoTemporaries checks that no staging or temporary directory is left.
func (w *work) wantNoTemporaries(rel string) {
	w.t.Helper()
	entries, _ := os.ReadDir(w.path(rel))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".x-") || strings.HasPrefix(e.Name(), ".c-") {
			w.t.Fatalf("temporary directory left behind: %s", e.Name())
		}
	}
}

// wantSameTree compares two trees: names, types, file contents and symlink
// targets (not modes or times).
func (w *work) wantSameTree(a, b string) {
	w.t.Helper()
	ta, tb := w.snapshot(a), w.snapshot(b)
	for name, ea := range ta {
		if eb, ok := tb[name]; !ok {
			w.t.Errorf("%s: missing in %s", name, b)
		} else if ea != eb {
			w.t.Errorf("%s differs: %s has %q, %s has %q", name, a, ea, b, eb)
		}
	}
	for name := range tb {
		if _, ok := ta[name]; !ok {
			w.t.Errorf("%s: unexpected in %s", name, b)
		}
	}
	if w.t.Failed() {
		w.t.FailNow()
	}
}

func (w *work) snapshot(rel string) map[string]string {
	w.t.Helper()
	root := w.path(rel)
	tree := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, p)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			tree[name] = "link:" + target
			return err
		case d.IsDir():
			tree[name] = "dir"
		default:
			b, err := os.ReadFile(p)
			tree[name] = "file:" + string(b)
			return err
		}
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return tree
}

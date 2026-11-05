package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tempDir returns a temporary directory that is removable even if a test
// leaves read-only directories in it.
func tempDir(t *testing.T) string {
	dir := t.TempDir()
	t.Cleanup(func() { _ = RemoveAll(dir) })
	return dir
}

func TestRenameNoReplace(t *testing.T) {
	dir := tempDir(t)
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "A")
	write(t, b, "B")
	if err := RenameNoReplace(a, b); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v, want ErrExist", err)
	}
	if read(t, b) != "B" || read(t, a) != "A" {
		t.Fatal("files changed")
	}
	c := filepath.Join(dir, "c")
	if err := RenameNoReplace(a, c); err != nil {
		t.Fatal(err)
	}
	if read(t, c) != "A" {
		t.Fatal("content lost")
	}
}

func TestRenameNoReplaceEmptyDirectoryTarget(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	os.Mkdir(src, 0o755)
	os.Mkdir(dst, 0o755) // plain rename(2) would replace an empty directory
	if err := RenameNoReplace(src, dst); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("err = %v, want ErrExist", err)
	}
}

func TestMoveReadOnlyDirectory(t *testing.T) {
	dir := tempDir(t)
	src := filepath.Join(dir, "stage", "ro")
	write(t, filepath.Join(src, "f"), "x")
	os.Chmod(src, 0o555)
	dst := filepath.Join(dir, "ro")
	if err := Move(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o555 {
		t.Errorf("mode = %v, want 0555 restored", info.Mode().Perm())
	}
}

func TestMergeSemantics(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, filepath.Join(src, "same.txt"), "new")
	write(t, filepath.Join(src, "sub", "added.txt"), "added")
	write(t, filepath.Join(dst, "same.txt"), "old")
	write(t, filepath.Join(dst, "mine.txt"), "mine")
	write(t, filepath.Join(dst, "sub", "keep.txt"), "keep")

	if err := Merge(src, dst); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"same.txt": "new", "mine.txt": "mine", "sub/added.txt": "added", "sub/keep.txt": "keep",
	} {
		if got := read(t, filepath.Join(dst, path)); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
}

func TestMergeRefusesTypeChanges(t *testing.T) {
	dir := tempDir(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, filepath.Join(src, "a", "f"), "dir in archive")
	write(t, filepath.Join(dst, "a"), "file on disk")
	if err := Merge(src, dst); err == nil || !strings.Contains(err.Error(), "cannot replace non-directory") {
		t.Fatalf("err = %v", err)
	}

	write(t, filepath.Join(src, "b"), "file in archive")
	write(t, filepath.Join(dst, "b", "f"), "dir on disk")
	os.RemoveAll(filepath.Join(src, "a"))
	if err := Merge(src, dst); err == nil || !strings.Contains(err.Error(), "cannot replace directory") {
		t.Fatalf("err = %v", err)
	}
}

func TestMergeDoesNotFollowSymlinksInDestination(t *testing.T) {
	dir := tempDir(t)
	src, dst, outside := filepath.Join(dir, "src"), filepath.Join(dir, "dst"), filepath.Join(dir, "outside")
	write(t, filepath.Join(src, "link", "f"), "x")
	os.MkdirAll(dst, 0o755)
	os.MkdirAll(outside, 0o755)
	os.Symlink(outside, filepath.Join(dst, "link"))
	if err := Merge(src, dst); err == nil {
		t.Fatal("merge through a symlink succeeded")
	}
	if _, err := os.Lstat(filepath.Join(outside, "f")); err == nil {
		t.Fatal("wrote through the symlink")
	}
}

func TestRemoveAllReadOnlyTreeWithoutFollowingSymlinks(t *testing.T) {
	dir := tempDir(t)
	protected := filepath.Join(dir, "protected")
	write(t, filepath.Join(protected, "f"), "x")
	os.Chmod(protected, 0o500)
	defer os.Chmod(protected, 0o700)

	tree := filepath.Join(dir, "tree")
	write(t, filepath.Join(tree, "a", "b", "f"), "x")
	os.Symlink(protected, filepath.Join(tree, "a", "link"))
	os.Chmod(filepath.Join(tree, "a", "b"), 0o500)
	os.Chmod(filepath.Join(tree, "a"), 0o000)

	if err := RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(tree); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("tree not removed")
	}
	info, _ := os.Stat(protected)
	if info.Mode().Perm() != 0o500 {
		t.Errorf("symlink target mode changed to %v", info.Mode().Perm())
	}
}

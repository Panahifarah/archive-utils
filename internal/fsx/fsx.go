// Package fsx provides the filesystem operations x and c need beyond the
// standard library: renaming without replacing, moving and merging trees that
// may contain read-only directories, and removing such trees.
package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// RenameNoReplace renames oldpath to newpath and fails with an error matching
// fs.ErrExist if newpath already exists. The check is atomic
// (renameat2 RENAME_NOREPLACE); on filesystems that do not support that flag
// it falls back to checking before renaming.
func RenameNoReplace(oldpath, newpath string) error {
	err := unix.Renameat2(unix.AT_FDCWD, oldpath, unix.AT_FDCWD, newpath, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		if _, lerr := os.Lstat(newpath); lerr == nil {
			err = unix.EEXIST
		} else if !errors.Is(lerr, fs.ErrNotExist) {
			return lerr
		} else {
			return os.Rename(oldpath, newpath)
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
	}
	return nil
}

// Move renames src to dst like RenameNoReplace. Renaming a directory to a new
// parent requires write permission on that directory (its ".." entry
// changes), so a read-only directory, as found in ISO images, is made
// writable for the move and gets its mode back afterwards.
func Move(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o200 != 0 {
		return RenameNoReplace(src, dst)
	}
	mode := chmodBits(info)
	if err := os.Chmod(src, mode|0o200); err != nil {
		return err
	}
	if err := RenameNoReplace(src, dst); err != nil {
		_ = os.Chmod(src, mode)
		return err
	}
	return os.Chmod(dst, mode)
}

// Merge moves the tree src into the existing path dst:
//
//   - directories are merged recursively;
//   - a file or symlink replaces the file or symlink at the same path;
//   - anything in dst that src does not contain is left alone;
//   - a directory never replaces a non-directory, nor the other way round;
//   - symlinks in dst are never followed.
//
// src is consumed: its directories are made writable so entries can be moved
// out. Merge is not atomic; on error, entries already moved stay moved.
func Merge(src, dst string) error {
	si, err := os.Lstat(src)
	if err != nil {
		return err
	}
	di, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return Move(src, dst)
	}
	if err != nil {
		return err
	}

	switch {
	case si.IsDir() && di.IsDir():
		if si.Mode().Perm()&0o200 == 0 {
			if err := os.Chmod(src, chmodBits(si)|0o200); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := Merge(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	case si.IsDir():
		return fmt.Errorf("cannot replace non-directory '%s' with a directory", dst)
	case di.IsDir():
		return fmt.Errorf("cannot replace directory '%s' with a file", dst)
	default:
		return os.Rename(src, dst)
	}
}

// RemoveAll removes path like os.RemoveAll, after making every directory in
// it accessible so that read-only directories extracted from archives can be
// emptied. Symlinks are never followed.
func RemoveAll(path string) error {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		// d comes from lstat, so a symlink to a directory is not a directory.
		// The callback runs before the directory is read, so fixing its mode
		// here lets the walk descend into it.
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

// chmodBits returns the bits of info's mode that os.Chmod can set.
func chmodBits(info fs.FileInfo) fs.FileMode {
	return info.Mode() & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
}

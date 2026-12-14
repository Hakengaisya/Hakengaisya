package installer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

type change struct {
	path          string
	prior, next   []byte
	before, after fs.FileMode
	existed       bool
}

type updates []change

func (u *updates) plan(path string, mode fs.FileMode, edit func([]byte) ([]byte, error)) error {
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c := change{path: path, after: mode, existed: info != nil}
	if info != nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected an ordinary file at %s", path)
		}
		c.before = info.Mode().Perm()
		c.prior, err = os.ReadFile(path)
		if err != nil {
			return err
		}
		c.after &= c.before
	}
	c.next, err = edit(c.prior)
	if err != nil {
		return fmt.Errorf("prepare %s: %w", path, err)
	}
	if !c.existed || !bytes.Equal(c.prior, c.next) {
		*u = append(*u, c)
	}
	return nil
}
func (u *updates) put(path string, data []byte, mode fs.FileMode) error {
	return u.plan(path, mode, func([]byte) ([]byte, error) { return data, nil })
}

func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".hakengaisya-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (c change) check(undo bool) error {
	content, err := os.ReadFile(c.path)
	if !undo && !c.existed {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
	} else {
		expected := c.prior
		if undo {
			expected = c.next
		}
		if err == nil && bytes.Equal(content, expected) {
			return nil
		}
	}
	return fmt.Errorf("%s changed during installation", c.path)
}

func (c change) revert() error {
	if err := c.check(true); err != nil {
		return err
	}
	if !c.existed {
		return os.Remove(c.path)
	}
	return writeAtomic(c.path, c.prior, c.before)
}

func (u updates) revert() error {
	var err error
	for _, c := range slices.Backward(u) {
		err = errors.Join(err, c.revert())
	}
	return err
}

func (u updates) commit() error {
	for i, c := range u {
		err := c.check(false)
		if err == nil {
			err = writeAtomic(c.path, c.next, c.after)
		}
		if err != nil {
			return errors.Join(err, u[:i].revert())
		}
	}
	return nil
}

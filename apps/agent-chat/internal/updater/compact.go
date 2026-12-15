package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Verify the active installation at check time and hash again while copying
// into a private staging directory. Neither step uses a system Node runtime.
func reuseFiles(ctx context.Context, active, stage string, files []fileEntry) error {
	if active == "" {
		return errors.New("no installed runtime")
	}
	info, err := os.Lstat(filepath.Join(active, "runtime"))
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("runtime folder unavailable")
	}
	if stage != "" {
		if err := os.MkdirAll(filepath.Join(stage, "runtime"), 0700); err != nil {
			return err
		}
	}
	for _, name := range bundleFiles[1:] {
		found := false
		for _, f := range files {
			if f.Name == name {
				if err := copyRuntimeFile(ctx, active, stage, f); err != nil {
					return err
				}
				found = true
				break
			}
		}
		if !found {
			return errors.New("incomplete runtime manifest")
		}
	}
	return nil
}

func copyRuntimeFile(ctx context.Context, active, stage string, want fileEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name := filepath.FromSlash(want.Name)
	src := filepath.Join(active, name)
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() || info.Size() != want.Size {
		return errors.New("installed runtime size or type differs")
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	actual, err := in.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return errors.New("installed runtime changed")
	}
	h := sha256.New()
	var out *os.File
	var dst io.Writer = h
	if stage != "" {
		out, err = os.OpenFile(filepath.Join(stage, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			return err
		}
		dst = io.MultiWriter(h, out)
	}
	n, err := io.Copy(dst, io.LimitReader(in, want.Size+1))
	if out != nil {
		err = errors.Join(err, out.Close())
	}
	if err != nil {
		return err
	}
	if n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return errors.New("installed runtime digest differs")
	}
	return ctx.Err()
}

func (m *Manager) prepare(ctx context.Context, release Release, tmp string) (string, error) {
	if release.ReuseRuntime {
		compact := filepath.Join(tmp, "compact")
		if err := m.prepareCompact(ctx, release, compact, tmp); err == nil {
			return compact, nil
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// Never combine a failed compact transfer with a full update.
		release.ReuseRuntime = false
		release.Size = release.manifest.Archive.Size
		m.mu.Lock()
		m.state = "downloading"
		m.progress = &Progress{Total: release.Size}
		m.latest = &release
		m.mu.Unlock()
	}
	archive := filepath.Join(tmp, "bundle.zip")
	if err := m.download(ctx, release, archive); err != nil {
		return "", err
	}
	m.set("verifying")
	bundle := filepath.Join(tmp, "bundle")
	if err := extract(archive, bundle, release.manifest.Files); err != nil {
		return "", err
	}
	return bundle, nil
}

func (m *Manager) prepareCompact(ctx context.Context, release Release, stage, tmp string) error {
	if err := reuseFiles(ctx, m.installedDir, stage, release.manifest.Files); err != nil {
		return err
	}
	archive := filepath.Join(tmp, "app.zip")
	if err := m.downloadAsset(ctx, release.appURL, release.appZip, archive); err != nil {
		return err
	}
	m.set("verifying")
	for _, f := range release.manifest.Files {
		if f.Name == bundleFiles[0] {
			return extract(archive, stage, []fileEntry{f})
		}
	}
	return errors.New("missing application digest")
}

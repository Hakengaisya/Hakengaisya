package installer

import (
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	app "github.com/agent-chat/agent-chat"
	"github.com/agent-chat/agent-chat/internal/profile"
)

const activeFile = "active-version"
const previousFile = "previous-version"
const privateNode = "node.exe"
const privateNodeTimeout = 20 * time.Second

func installRoot(home string) (string, error) {
	if runtime.GOOS != "windows" {
		return filepath.Join(home, ".local", "bin"), nil
	}
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) {
		return "", errors.New("LOCALAPPDATA must be an absolute directory")
	}
	return filepath.Join(base, "Programs", profile.Current.DataDirName), nil
}

// StableEntry gives clients the permanent launcher even when the server runs from versions/.
func StableEntry(exe string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return exe
	}
	root, err := installRoot(home)
	if err != nil {
		return exe
	}
	dir := filepath.Dir(exe)
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Dir(dir), filepath.Join(root, "versions")) {
		return filepath.Join(root, programName())
	}
	return exe
}

func hasIcon(path string) bool {
	f, err := pe.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	section := f.Section(".rsrc")
	if section == nil {
		return false
	}
	data, err := section.Data()
	if err != nil || len(data) < 16 {
		return false
	}
	named := int(binary.LittleEndian.Uint16(data[12:14]))
	ids := int(binary.LittleEndian.Uint16(data[14:16]))
	if 16+(named+ids)*8 > len(data) {
		return false
	}
	for i := named; i < named+ids; i++ {
		if binary.LittleEndian.Uint32(data[16+i*8:]) == 14 {
			return true
		}
	}
	return false
}

func programName() string {
	if runtime.GOOS == "windows" {
		return profile.Current.CLIName + ".exe"
	}
	return profile.Current.CLIName
}

func versionDir(root, version string) (string, error) {
	if b, err := hex.DecodeString(version); err != nil || len(b) != sha256.Size {
		return "", errors.New("invalid installed version pointer")
	}
	return filepath.Join(root, "versions", version), nil
}

// The fixed entry point never needs to be overwritten while a client is using it.
func DispatchInstalled() (bool, error) {
	if runtime.GOOS != "windows" {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	root, err := installRoot(home)
	if err != nil || !strings.EqualFold(exe, filepath.Join(root, programName())) {
		return false, nil
	}
	b, err := os.ReadFile(filepath.Join(root, activeFile))
	if err != nil {
		return true, fmt.Errorf("repair the installation: %w", err)
	}
	dir, err := versionDir(root, strings.TrimSpace(string(b)))
	if err != nil {
		return true, err
	}
	cmd := exec.Command(filepath.Join(dir, programName()), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return true, cmd.Run()
}

func (u *updates) activate(root, id string) error {
	path := filepath.Join(root, activeFile)
	current, err := os.ReadFile(path)
	if err == nil {
		old := strings.TrimSpace(string(current))
		if old == id {
			return nil
		}
		if previous, valid := versionDir(root, old); valid == nil && checkVersion(previous, old) == nil {
			if err = u.put(filepath.Join(root, previousFile), current, 0600); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return u.put(path, []byte(id+"\n"), 0600)
}

// Selected reads the active and previous version pointers; a missing pointer is empty.
func Selected() (active, previous string) {
	root, err := InstallRoot()
	if err != nil {
		return "", ""
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(root, name))
		return strings.TrimSpace(string(b))
	}
	return read(activeFile), read(previousFile)
}

// Restore selects active again after a failed update and keeps previous as the build before
// it, so a later rollback never selects the build that failed. Without a usable previous
// build, rollback stays on active.
func Restore(active, previous string) error {
	root, err := InstallRoot()
	if err != nil {
		return err
	}
	dir, err := versionDir(root, active)
	if err != nil {
		return err
	}
	if err = checkVersion(dir, active); err != nil {
		return err
	}
	if dir, err := versionDir(root, previous); err != nil || checkVersion(dir, previous) != nil {
		previous = active
	}
	var u updates
	if err = u.put(filepath.Join(root, activeFile), []byte(active+"\n"), 0600); err != nil {
		return err
	}
	if err = u.put(filepath.Join(root, previousFile), []byte(previous+"\n"), 0600); err != nil {
		return err
	}
	return u.commit()
}

func Rollback() (InstallResult, error) {
	var res InstallResult
	if runtime.GOOS != "windows" {
		return res, errors.New("version rollback is available on Windows only")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	root, err := installRoot(home)
	if err != nil {
		return res, err
	}
	b, err := os.ReadFile(filepath.Join(root, previousFile))
	if err != nil {
		return res, fmt.Errorf("no earlier installation available: %w", err)
	}
	id := strings.TrimSpace(string(b))
	dir, err := versionDir(root, id)
	if err != nil {
		return res, err
	}
	if err = checkVersion(dir, id); err != nil {
		return res, err
	}
	var u updates
	if err = u.activate(root, id); err != nil {
		return res, err
	}
	res.VersionID = id
	res.BinaryPath = filepath.Join(root, programName())
	return res, u.commit()
}

func policyRuntime(exe string) (string, error) {
	dir := filepath.Dir(exe)
	node := filepath.Join(dir, "runtime", privateNode)
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(node); err == nil {
			return node, nil
		}
		if filepath.Base(filepath.Dir(dir)) == "versions" {
			return "", errors.New("private Node runtime is missing. Repair Hakengaisya")
		}
	}
	return exec.LookPath("node")
}

func PolicyRuntime() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return policyRuntime(exe)
}

type asset struct {
	name, source string
	data         []byte
}

func (a asset) copyTo(w io.Writer) error {
	if a.source == "" {
		_, err := w.Write(a.data)
		return err
	}
	f, err := os.Open(a.source)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func buildID(files []asset) (string, error) {
	h := sha256.New()
	for _, a := range files {
		part := sha256.New()
		if err := a.copyTo(part); err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s:%x\n", a.name, part.Sum(nil))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyRuntime(dir string) error {
	node := filepath.Join(dir, "runtime", privateNode)
	if err := verifyPrivateNode(func(ctx context.Context) ([]byte, error) {
		cmd := exec.CommandContext(ctx, node, "-p", "process.versions.node")
		cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + os.TempDir()}
		return cmd.Output()
	}, privateNodeTimeout); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(dir, programName()), "version").Output()
	if ctx.Err() != nil {
		return errors.New("installed program version check timed out")
	}
	if err != nil {
		return fmt.Errorf("installed program version check failed: %w", err)
	}
	if !strings.HasPrefix(string(out), profile.Current.CLIName+" ") {
		return errors.New("installed program returned an unexpected version response")
	}
	return nil
}

// A freshly repaired executable can be briefly unavailable on Windows.
// Only retry a process failure, never an invalid response or a timeout.
func verifyPrivateNode(probe func(context.Context) ([]byte, error), timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return errors.New("private runtime version check timed out")
		}
		out, err := probe(ctx)
		if ctx.Err() != nil {
			return errors.New("private runtime version check timed out")
		}
		if err == nil {
			parts := strings.Split(strings.TrimSpace(string(out)), ".")
			if len(parts) != 3 {
				return errors.New("private runtime returned an invalid Node version")
			}
			var version [3]uint64
			for i, part := range parts {
				n, parseErr := strconv.ParseUint(part, 10, 32)
				if parseErr != nil || strconv.FormatUint(n, 10) != part {
					return errors.New("private runtime returned an invalid Node version")
				}
				version[i] = n
			}
			if version[0] != 24 || version[1] < 13 {
				return fmt.Errorf("private runtime needs Node 24.13 or newer in the 24.x series (found %d.%d.%d)", version[0], version[1], version[2])
			}
			return nil
		}
		if attempt > 0 || errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("private runtime version check failed: %w", err)
		}
		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
			return errors.New("private runtime version check timed out")
		}
	}
}

func bundleAssets(current string) []asset {
	base := filepath.Dir(current)
	return []asset{
		{name: programName(), source: current},
		{name: "runtime/node.exe", source: filepath.Join(base, "runtime", "node.exe")},
		{name: "runtime/LICENSE", source: filepath.Join(base, "runtime", "LICENSE")},
		{name: "LICENSE", data: []byte(app.LicenseText)},
		{name: "NOTICE", data: []byte(app.NoticeText)},
	}
}

// Nothing points at the new directory until the entire payload passes verification.
func stageVersion(root, current string) (string, error) {
	files := bundleAssets(current)
	id, err := buildID(files)
	if err != nil {
		return "", fmt.Errorf("use the complete Windows bundle with its runtime directory: %w", err)
	}
	dest, err := versionDir(root, id)
	if err != nil {
		return "", err
	}
	versions := filepath.Dir(dest)
	if err = os.MkdirAll(versions, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dest)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if info != nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("unexpected installation directory type")
		}
		if checkVersion(dest, id) == nil {
			return id, nil
		}
	}
	dir, err := os.MkdirTemp(versions, ".install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err = os.Mkdir(filepath.Join(dir, "runtime"), 0700); err != nil {
		return "", err
	}
	for _, a := range files {
		path := filepath.Join(dir, a.name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			return "", err
		}
		if err = errors.Join(a.copyTo(f), f.Close()); err != nil {
			return "", err
		}
	}
	if err = checkVersion(dir, id); err != nil {
		return "", fmt.Errorf("verify staged bundle: %w", err)
	}
	if info == nil {
		if err = publishVersion(dir, dest, id); err != nil {
			return "", fmt.Errorf("publish verified installation: %w", err)
		}
	} else {
		// Repair only damaged files. Keep unrelated files and running binaries in place.
		var repair updates
		for _, a := range files {
			data, err := os.ReadFile(filepath.Join(dir, a.name))
			if err != nil {
				return "", err
			}
			if err = repair.put(filepath.Join(dest, a.name), data, 0700); err != nil {
				return "", err
			}
		}
		if err = repair.commit(); err != nil {
			return "", err
		}
		if err = checkVersion(dest, id); err != nil {
			return "", fmt.Errorf("verify repaired installation: %w", err)
		}
	}
	return id, nil
}

// VerifyInstalled checks the files on disk without executing an existing installation.
func VerifyInstalled(root, id string) error {
	dir, err := versionDir(root, id)
	if err != nil {
		return err
	}
	return verifyPayload(dir, id)
}

func checkVersion(dir, id string) error {
	if err := verifyPayload(dir, id); err != nil {
		return err
	}
	return verifyRuntime(dir)
}

func verifyPayload(dir, id string) error {
	files := []asset{}
	for _, name := range []string{programName(), "runtime/node.exe", "runtime/LICENSE", "LICENSE", "NOTICE"} {
		files = append(files, asset{name: name, source: filepath.Join(dir, name)})
	}
	installed, err := buildID(files)
	if err != nil || installed != id {
		return errors.New("installation payload failed verification")
	}
	return nil
}

package updater

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/installer"
)

// restartCommand is the hidden subcommand the Hub starts before it exits for an update.
const restartCommand = "__update-restart"

// RestartCommand is matched by main to run the restart helper.
const RestartCommand = restartCommand

const startTimeout = 45 * time.Second

// RunRestart waits for the old Hub to exit, starts the new build and confirms it answers.
// If it does not, the previous build is selected and started again.
func RunRestart(args []string) error {
	fs := flag.NewFlagSet(restartCommand, flag.ContinueOnError)
	pid := fs.Int("pid", 0, "")
	addr := fs.String("addr", "", "")
	root := fs.String("root", "", "")
	from := fs.String("from", "", "")
	to := fs.String("to", "", "")
	previous := fs.String("previous", "", "")
	result := fs.String("result", "", "")
	console := fs.Bool("console", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *pid <= 0 || *addr == "" || *root == "" || *result == "" || !hex64(*from) || !hex64(*to) {
		return errors.New("incomplete restart request")
	}
	serve := fs.Args()
	record := func(status string, err error) error {
		r := Result{Status: status, From: *from, To: *to, FinishedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		if err != nil {
			r.Error = err.Error()
		}
		b, _ := json.Marshal(r)
		tmp := *result + ".tmp"
		if werr := os.WriteFile(tmp, b, 0600); werr != nil {
			return werr
		}
		return os.Rename(tmp, *result)
	}

	waitExit(*pid, 30*time.Second)
	if err := waitPortFree(*addr, 15*time.Second); err != nil {
		return record("failed", err)
	}
	startErr := launch(*root, *to, *addr, serve, *console)
	if startErr == nil {
		prune(*root, *to, *from)
		return record("updated", nil)
	}
	if err := installer.Restore(*from, *previous); err != nil {
		return record("failed", errors.Join(startErr, fmt.Errorf("select the previous build: %w", err)))
	}
	if err := waitPortFree(*addr, 15*time.Second); err != nil {
		return record("failed", errors.Join(startErr, err))
	}
	if err := launch(*root, *from, *addr, serve, *console); err != nil {
		return record("failed", errors.Join(startErr, fmt.Errorf("restart the previous build: %w", err)))
	}
	return record("rolled_back", startErr)
}

// keepVersions is the owner's limit: the running build, the previous one and one before it.
const keepVersions = 3

// prune removes older installed versions. Windows refuses to delete a running program, so a
// version still in use (an MCP bridge started before the update, for example) stays intact
// until a later update. A removed version is moved aside first so that a partly deleted
// folder never looks installed.
func prune(root string, keep ...string) {
	dir := filepath.Join(root, "versions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type version struct {
		name string
		mod  time.Time
	}
	var older []version
	for _, e := range entries {
		if rest, ok := strings.CutPrefix(e.Name(), ".remove-"); ok && e.IsDir() && hex64(rest) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			continue
		}
		if !e.IsDir() || !hex64(e.Name()) || slices.Contains(keep, e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			older = append(older, version{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(older, func(a, b version) int { return b.mod.Compare(a.mod) })
	for i, v := range older {
		if i < keepVersions-len(keep) {
			continue
		}
		program, err := installer.VersionProgram(root, v.name)
		if err != nil {
			continue
		}
		if err := os.Remove(program); err != nil && !os.IsNotExist(err) {
			continue
		}
		trash := filepath.Join(dir, ".remove-"+v.name)
		if os.Rename(filepath.Join(dir, v.name), trash) == nil {
			_ = os.RemoveAll(trash)
		}
	}
}

func waitPortFree(addr string, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln.Close()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s is still in use", addr)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// launch starts one installed build and waits until its health check reports that build.
func launch(root, id, addr string, serve []string, console bool) error {
	exe, err := installer.VersionProgram(root, id)
	if err != nil {
		return err
	}
	return startAndCheck(exe, serve, console, func(client *http.Client, pid int) bool {
		return healthy(client, addr, id, pid)
	})
}

// StartDesktop starts a verified setup payload and checks the child that actually acquired the port.
func StartDesktop(exe, addr, db string, check func(pid int) bool) error {
	if err := waitPortFree(addr, 10*time.Second); err != nil {
		return err
	}
	return startAndCheck(exe, []string{"serve", "--addr", addr, "--db", db}, false, func(_ *http.Client, pid int) bool { return check(pid) })
}

func PruneInstalled(root string) {
	active, previous := installer.Selected()
	if !hex64(active) {
		return
	}
	if !hex64(previous) || previous == active {
		prune(root, active)
		return
	}
	prune(root, active, previous)
}

func startAndCheck(exe string, serve []string, console bool, check func(*http.Client, int) bool) error {
	cmd := exec.Command(exe, serve...)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = server(console)
	cmd, err := startDetached(cmd)
	if err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.After(startTimeout)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-exited:
			if err == nil {
				err = errors.New("exit status 0")
			}
			return fmt.Errorf("the new build stopped during startup: %w", err)
		case <-deadline:
			_ = cmd.Process.Kill()
			return fmt.Errorf("the new build did not answer within %s", startTimeout)
		case <-tick.C:
			if check(client, cmd.Process.Pid) {
				return nil
			}
		}
	}
}

func healthy(client *http.Client, addr, id string, pid int) bool {
	res, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var h struct {
		PID     int    `json:"pid"`
		Status  string `json:"status"`
		BuildID string `json:"build_id"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&h) == nil && h.PID == pid && h.Status == "ok" && h.BuildID == id
}

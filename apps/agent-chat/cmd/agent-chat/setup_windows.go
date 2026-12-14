package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/agent-chat/agent-chat/internal/api"
	"github.com/agent-chat/agent-chat/internal/bridge"
	"github.com/agent-chat/agent-chat/internal/installer"
	"github.com/agent-chat/agent-chat/internal/profile"
	"github.com/agent-chat/agent-chat/internal/updater"
)

type desktopHub struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	PID       int    `json:"pid"`
	Addr      string `json:"addr"`
	Exe       string `json:"executable"`
	Build     string `json:"build_id"`
	Protected bool   `json:"token_required"`
	Handover  bool   `json:"setup_handover"`
}

type desktopSetup struct {
	root, addr, db string
	client         *http.Client
	start          func(exe, build string) error
}

func installDesktop(exe, selection string, keys map[string]string) (installer.InstallResult, error) {
	root, err := installer.InstallRoot()
	if err != nil {
		return installer.InstallResult{}, err
	}
	s := newDesktopSetup(root, bridge.DefaultAddr, bridge.DefaultDBPath())
	return s.install(exe, selection, keys)
}

func newDesktopSetup(root, addr, db string) *desktopSetup {
	s := &desktopSetup{root: root, addr: addr, db: db, client: &http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	s.start = s.launch
	return s
}

func (s *desktopSetup) request(method, path, session string, body any, out any) error {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	}
	origin := "http://" + s.addr
	req, err := http.NewRequest(method, origin+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path == "/desktop-session" {
		req.Header.Set("Origin", origin)
	}
	if session != "" {
		req.Header.Set("Authorization", "Bearer "+session)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("local Hub returned HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 32<<10)).Decode(out)
}

func (s *desktopSetup) probe() (*desktopHub, error) {
	var h desktopHub
	if err := s.request("GET", "/healthz", "", nil, &h); err != nil {
		if errors.Is(err, windows.WSAECONNREFUSED) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot verify the existing service at %s: %w", s.addr, err)
	}
	if h.Status != "ok" || h.Service != profile.Current.ServiceName || h.PID <= 0 || h.PID == os.Getpid() || h.Addr != s.addr || !h.Protected || !filepath.IsAbs(h.Exe) {
		return nil, fmt.Errorf("another service owns %s. Close it before installing", s.addr)
	}
	return &h, nil
}

// The old Hub must recognize the local desktop proof and agree on the database.
// Never send the owner key to the listener or place it on a command line.
func (s *desktopSetup) session(h *desktopHub) (string, error) {
	key := profile.Current.Getenv("TOKEN")
	if key == "" {
		raw, err := os.ReadFile(s.db + ".owner")
		if err != nil {
			return "", errors.New("cannot verify the current desktop workspace")
		}
		key = strings.TrimSpace(string(raw))
		clear(raw)
		if len(key) != 68 || !strings.HasPrefix(key, "hko_") {
			return "", errors.New("invalid desktop owner file")
		}
	}
	_, proof, _ := strings.Cut(api.DesktopURL("http://"+s.addr, key), "#launch=")
	var login struct {
		Token string `json:"token"`
	}
	if err := s.request("POST", "/desktop-session", "", map[string]string{"proof": proof}, &login); err != nil || !strings.HasPrefix(login.Token, "hkd_") {
		return "", errors.New("this Hub uses a different desktop login. Close that Hub before updating")
	}
	var meta struct {
		PID     int    `json:"pid"`
		DB      string `json:"db_path"`
		Address string `json:"addr"`
	}
	if err := s.request("GET", "/api/v1/meta", login.Token, nil, &meta); err != nil || meta.PID != h.PID || meta.Address != s.addr || !filepath.IsAbs(meta.DB) || !strings.EqualFold(filepath.Clean(meta.DB), filepath.Clean(s.db)) {
		return "", errors.New("the running Hub uses a different workspace. Setup left it running")
	}
	return login.Token, nil
}

func (s *desktopSetup) verifyTarget(h *desktopHub) error {
	if h == nil {
		return nil
	}
	id := filepath.Base(filepath.Dir(h.Exe))
	program, err := installer.VersionProgram(s.root, id)
	if err == nil && strings.EqualFold(program, filepath.Clean(h.Exe)) && (h.Build == "" || h.Build == id) {
		if err := installer.VerifyInstalled(s.root, id); err != nil {
			return err
		}
		h.Build = id
		return nil
	}
	home, err := os.UserHomeDir()
	if err == nil && h.Build == "" && strings.EqualFold(filepath.Clean(h.Exe), filepath.Join(home, ".local", "bin", profile.Current.CLIName+".exe")) {
		return nil
	}
	return errors.New("the running Hub is outside this installation. Close it before installing")
}

func (s *desktopSetup) launch(exe, build string) error {
	return updater.StartDesktop(exe, s.addr, s.db, func(pid int) bool {
		h, err := s.probe()
		if err != nil || h == nil || h.PID != pid || !strings.EqualFold(h.Exe, exe) || (h.Build != build && !(h.Build == "" && filepath.Base(filepath.Dir(exe)) == build)) {
			return false
		}
		_, err = s.session(h)
		return err == nil
	})
}

func (s *desktopSetup) install(exe, selection string, keys map[string]string) (installer.InstallResult, error) {
	var empty installer.InstallResult
	host, port, err := net.SplitHostPort(s.addr)
	if err != nil || host != "127.0.0.1" || !filepath.IsAbs(s.db) {
		return empty, errors.New("setup needs a local desktop address and an absolute database path")
	}
	release, err := bridge.LockHubStartup(filepath.Dir(s.db), port)
	if err != nil {
		return empty, err
	}
	defer release()
	old, err := s.probe()
	if err != nil {
		return empty, err
	}
	if err = s.verifyTarget(old); err != nil {
		return empty, err
	}
	var stop func(string) error
	if old != nil {
		handle, err := pinDesktopProcess(old)
		if err != nil {
			return empty, err
		}
		defer handle.close()
		session, err := s.session(old)
		if err != nil {
			return empty, err
		}
		stop = func(id string) error { return s.stop(handle, old, id, session) }
	}
	stopped := false
	res, err := installer.InstallWithActivation(exe, selection, false, keys, func(res installer.InstallResult) error {
		if err := installer.VerifyInstalled(s.root, res.VersionID); err != nil {
			return err
		}
		program, err := installer.VersionProgram(s.root, res.VersionID)
		if err != nil {
			return err
		}
		now, err := s.probe()
		if err != nil {
			return err
		}
		if now != nil && old != nil && now.PID == old.PID && now.Build == res.VersionID && strings.EqualFold(now.Exe, program) {
			_, err = s.session(now)
			return err
		}
		if old != nil {
			if now == nil || now.PID != old.PID || !strings.EqualFold(now.Exe, old.Exe) {
				return errors.New("Hub changed during setup. Retry the installation")
			}
			if err := stop(res.VersionID); err != nil {
				return err
			}
			stopped = true
		} else if now != nil {
			return errors.New("a Hub started during setup. Retry the installation")
		}
		return s.start(program, res.VersionID)
	})
	if err != nil {
		if stopped {
			if recoverErr := s.launch(old.Exe, old.Build); recoverErr != nil {
				return res, errors.Join(err, fmt.Errorf("the earlier Hub could not restart: %w", recoverErr))
			}
			return res, fmt.Errorf("the earlier Hub has been restarted: %w", err)
		}
		return res, err
	}
	updater.PruneInstalled(s.root)
	return res, nil
}

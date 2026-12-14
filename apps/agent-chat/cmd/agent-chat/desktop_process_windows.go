package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type desktopProcess struct{ handle windows.Handle }

func (p desktopProcess) close() { _ = windows.CloseHandle(p.handle) }

var readTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// Only the PID that Windows reports for the exact desktop listen socket may be replaced.
func ownsDesktopSocket(h *desktopHub) bool {
	host, port, err := net.SplitHostPort(h.Addr)
	n, err2 := strconv.ParseUint(port, 10, 16)
	if err != nil || err2 != nil || n == 0 || host != "127.0.0.1" {
		return false
	}
	const ownerPIDListener = 3
	var size uint32
	for range 3 {
		if size > 8<<20 {
			return false
		}
		buf := make([]byte, size)
		status, _, _ := readTCPTable.Call(uintptr(unsafe.Pointer(unsafe.SliceData(buf))), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, ownerPIDListener, 0)
		if status == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if status != 0 || len(buf) < 4 {
			return false
		}
		// MIB_TCPTABLE_OWNER_PID starts with a count followed by six-DWORD rows.
		count := int(binary.LittleEndian.Uint32(buf[:4]))
		if count > (len(buf)-4)/24 {
			return false
		}
		for i := 0; i < count; i++ {
			row := buf[4+i*24:][:24]
			if binary.LittleEndian.Uint32(row[4:8]) == 0x0100007f && binary.BigEndian.Uint16(row[8:10]) == uint16(n) {
				return int(binary.LittleEndian.Uint32(row[20:24])) == h.PID
			}
		}
		return false
	}
	return false
}

func pinDesktopProcess(h *desktopHub) (desktopProcess, error) {
	access := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
	if !h.Handover {
		access |= windows.PROCESS_TERMINATE
	}
	handle, err := windows.OpenProcess(access, false, uint32(h.PID))
	if err != nil {
		return desktopProcess{}, fmt.Errorf("cannot access the existing Hub: %w", err)
	}
	p := desktopProcess{handle}
	if !p.matches(h) {
		p.close()
		return desktopProcess{}, errors.New("the running Hub could not be matched to this Windows user and installation")
	}
	return p, nil
}

func (p desktopProcess) matches(h *desktopHub) bool {
	var token windows.Token
	if windows.OpenProcessToken(p.handle, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	owner, err := token.GetTokenUser()
	me, err2 := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || err2 != nil || !owner.User.Sid.Equals(me.User.Sid) {
		return false
	}
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(p.handle, 0, &buf[0], &size) != nil || !strings.EqualFold(windows.UTF16ToString(buf[:size]), filepath.Clean(h.Exe)) {
		return false
	}
	state, err := windows.WaitForSingleObject(p.handle, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT) && ownsDesktopSocket(h)
}

func (s *desktopSetup) stop(p desktopProcess, h *desktopHub, id, session string) error {
	if !p.matches(h) {
		return errors.New("the local service changed. Setup left it running")
	}
	if h.Handover {
		var reply struct {
			Status string `json:"status"`
		}
		err := s.request("POST", "/api/v1/updates/setup-handover", session, map[string]any{"pid": h.PID, "build_id": id}, &reply)
		if err != nil || reply.Status != "restarting" {
			return errors.New("the Hub did not accept the upgrade. Finish pending updates and retry")
		}
	} else {
		// Older hidden Windows builds have no shutdown endpoint. Keep the original process handle pinned.
		if err := windows.TerminateProcess(p.handle, 0); err != nil {
			return fmt.Errorf("could not close the previous Hub: %w", err)
		}
	}
	state, err := windows.WaitForSingleObject(p.handle, 12000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		return errors.New("the running Hub did not finish closing")
	}
	return nil
}

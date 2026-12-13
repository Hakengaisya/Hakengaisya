package installer

import (
	"bytes"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func blob(b []byte) windows.DataBlob {
	return windows.DataBlob{Size: uint32(len(b)), Data: unsafe.SliceData(b)}
}

func protect(data []byte, name string, open bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 65536 {
		return nil, errors.New("invalid member credential")
	}
	src, entropy := blob(data), blob([]byte("Hakengaisya/client/"+name))
	var dest windows.DataBlob
	var err error
	if open {
		err = windows.CryptUnprotectData(&src, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dest)
	} else {
		err = windows.CryptProtectData(&src, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &dest)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(dest.Data))))
	result := unsafe.Slice(dest.Data, dest.Size)
	defer clear(result)
	return bytes.Clone(result), nil
}

func privateInput(f *os.File) (func(), error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeCharDevice == 0 {
		return func() {}, nil
	}
	handle := windows.Handle(f.Fd())
	var mode uint32
	if err = windows.GetConsoleMode(handle, &mode); err != nil {
		return nil, err
	}
	if err = windows.SetConsoleMode(handle, mode&^windows.ENABLE_ECHO_INPUT); err != nil {
		return nil, err
	}
	return func() { _ = windows.SetConsoleMode(handle, mode) }, nil
}

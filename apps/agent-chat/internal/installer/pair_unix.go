//go:build !windows

package installer

import (
	"errors"
	"os"
)

// Other platforms use a private file and require a pipe for secret input.
func protect(data []byte, _ string, _ bool) ([]byte, error) { return data, nil }
func privateInput(f *os.File) (func(), error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeCharDevice != 0 {
		return nil, errors.New("supply the member key via private standard input")
	}
	return func() {}, nil
}

//go:build !windows

package coreutils

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// osProcessAlive reports whether the process with the given ID exists, as
// kill(pid, 0) does.
func osProcessAlive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// osUmask returns the file mode creation mask of the process. It's read from
// /proc when available, which doesn't change it.
func osUmask() fs.FileMode {
	if mask, ok := procUmask(); ok {
		return mask
	}
	return syscallUmask()
}

// procUmask reads the Umask line of /proc/self/status, reporting whether it
// was found.
func procUmask() (fs.FileMode, bool) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		value, ok := strings.CutPrefix(s.Text(), "Umask:")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(value), 8, 32)
		return fs.FileMode(n), err == nil
	}
	return 0, false
}

// syscallUmask reads the mask by setting it to zero and restoring it, which
// briefly affects the files other goroutines create, so it's done only once.
var syscallUmask = sync.OnceValue(func() fs.FileMode {
	mask := syscall.Umask(0)
	syscall.Umask(mask)
	return fs.FileMode(mask)
})

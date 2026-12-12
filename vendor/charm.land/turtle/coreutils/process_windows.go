//go:build windows

package coreutils

import "io/fs"

// osProcessAlive is nil on Windows, where watching processes isn't supported
// and the utilities which need it warn about that.
var osProcessAlive func(pid int) bool

// osUmask is zero on Windows, which has no file mode creation mask.
func osUmask() fs.FileMode {
	return 0
}

package cat

import (
	"io"
	"io/fs"
	"os"

	"charm.land/turtle/coreutils/internal/input"
	"charm.land/turtle/fsx"
)

// isOutputFile reports whether the input is the regular file the standard
// output writes to, with its read position behind the end of the file, as
// copying it would read back what is written, without end. The write position
// is always taken as the end, so, unlike GNU, a copy from the start of the
// file onto itself is refused too.
func (p *Prog) isOutputFile(in input.Input) bool {
	ws, ok := p.Stdout.(interface{ Stat() (fs.FileInfo, error) })
	if !ok {
		return false
	}
	wo, err := ws.Stat()
	if err != nil || !wo.Mode().IsRegular() {
		return false
	}
	ri, err := p.inputInfo(in)
	if err != nil || !ri.Mode().IsRegular() || !sameFile(ri, wo) {
		return false
	}
	var inPos int64
	if in.Stdin {
		s, ok := p.Stdin.(io.Seeker)
		if !ok {
			return false
		}
		if inPos, err = s.Seek(0, io.SeekCurrent); err != nil {
			return false
		}
	}
	return inPos < wo.Size()
}

// inputInfo returns the file information of the input.
func (p *Prog) inputInfo(in input.Input) (fs.FileInfo, error) {
	if in.Stdin {
		rs, ok := p.Stdin.(interface{ Stat() (fs.FileInfo, error) })
		if !ok {
			return nil, fs.ErrNotExist
		}
		return rs.Stat()
	}
	if p.FS == nil {
		return nil, fs.ErrNotExist
	}
	return fs.Stat(p.FS, p.FsName(in.Name))
}

// sameFile reports whether two file informations describe the same file. The
// memory file system shares entries between links, while the operating system
// one compares their device and inode numbers.
func sameFile(a, b fs.FileInfo) bool {
	if ma, ok := a.Sys().(*fsx.MemoryFile); ok {
		mb, ok := b.Sys().(*fsx.MemoryFile)
		return ok && ma == mb
	}
	return os.SameFile(a, b)
}

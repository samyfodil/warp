//go:build linux || darwin

package runtime

import (
	"path/filepath"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// openDirFlags are the flags opendir(3) adds: O_DIRECTORY, so anything else fails with ENOTDIR,
// and O_NONBLOCK, so a FIFO's open does not wait for a writer.
const openDirFlags = unix.O_DIRECTORY | unix.O_NONBLOCK

// openNoInherit is the flag os.open adds so the descriptor is not inherited: O_CLOEXEC.
const openNoInherit = unix.O_CLOEXEC

// defaultDirFd is DEFAULT_DIR_FD, AT_FDCWD: a dir_fd of the working directory.
const defaultDirFd = unix.AT_FDCWD

// at is the host path of p relative to directory descriptor dirFd, as an *at() call resolves
// it: an absolute path or defaultDirFd from the working directory, an empty path not found.
func (r *Runtime) at(p *pathT, dirFd int) (string, error) {
	name := p.narrow
	if !p.given {
		name = "."
	}
	if dirFd == defaultDirFd || filepath.IsAbs(name) {
		return r.resolve(name), nil
	}
	if name == "" {
		return "", syscall.ENOENT
	}
	h, ok := r.hostFdOf(dirFd)
	if !ok {
		return "", syscall.EBADF
	}
	if fi, err := r.fdStat(dirFd); err != nil {
		return "", err
	} else if !fi.IsDir() {
		return "", syscall.ENOTDIR
	}
	fp, ok := r.hostOS().Proc.(hostos.FdPather)
	if !ok {
		return "", syscall.ENOSYS
	}
	base, err := fp.FdPath(h)
	if err != nil {
		return "", err
	}
	return base + string(filepath.Separator) + name, nil
}

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// openDirFlags: Windows has neither FIFOs nor O_DIRECTORY.
const openDirFlags = 0

// openNoInherit is the flag os.open adds so the descriptor is not inherited: O_NOINHERIT.
const openNoInherit = 0x80

// defaultDirFd is DEFAULT_DIR_FD where there is no AT_FDCWD.
const defaultDirFd = -100

// haveFunctions is posix._have_functions: Windows has no *at() calls and no descriptor forms
// of the path functions.
var haveFunctions = []string{"MS_WINDOWS"}

// at is the host path of p: Windows has no *at() calls, so dirFd refuses every dir_fd but the
// default.
func (r *Runtime) at(p *pathT, dirFd int) (string, error) {
	if !p.given {
		return r.resolve("."), nil
	}
	return r.resolve(p.narrow), nil
}

// fdChmod and fdUtimes: chmod and utime take no descriptor on Windows (PATH_HAVE_FCHMOD and
// PATH_UTIME_HAVE_FD are 0), so convertPath never gives them one.
func (r *Runtime) fdChmod(int, uint32) error { return syscall.EBADF }

func (r *Runtime) fdUtimes(int, *[2]hostos.Timespec) error { return syscall.EBADF }

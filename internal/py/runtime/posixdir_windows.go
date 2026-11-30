package runtime

import "syscall"

// chdir takes no descriptor on Windows, which has no fchdir, so convertPath never gives it one.
const chdirTakesFd = false

func (r *Runtime) fdChdir(int, Value) error { return syscall.EBADF }

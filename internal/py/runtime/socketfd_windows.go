package runtime

import "syscall"

// Windows has no fcntl: a socket there is the host's handle (handleSockets), which these
// descriptor calls are never asked about.

func (r *Runtime) hostSetNonblock(int) error       { return syscall.ENOSYS }
func (r *Runtime) hostBlocking(int) bool           { return true }
func (r *Runtime) hostDupCloexec(int) (int, error) { return -1, syscall.ENOSYS }

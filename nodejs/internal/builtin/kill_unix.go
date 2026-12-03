//go:build unix

package builtin

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// Kill is uv_kill: kill(2) through the host (hostos.Killer).
func Kill(proc hostos.Process, pid, sig int) error {
	k, ok := proc.(hostos.Killer)
	if !ok {
		return syscall.EPERM
	}
	return k.Kill(pid, sig)
}

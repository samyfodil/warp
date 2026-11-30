package hostos

import "golang.org/x/sys/unix"

// Prlimit is prlimit(2).
func (realProc) Prlimit(pid, resource int, set bool, cur, max uint64) (uint64, uint64, error) {
	var old unix.Rlimit
	var nl *unix.Rlimit
	if set {
		nl = &unix.Rlimit{Cur: cur, Max: max}
	}
	err := unix.Prlimit(pid, resource, nl, &old)
	return old.Cur, old.Max, err
}

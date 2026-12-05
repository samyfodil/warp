package mem

import "golang.org/x/sys/unix"

// decommit gives r's pages back to the system and leaves r mapped, reading zero. MADV_DONTNEED keeps
// the mapping whatever happens, where a MAP_FIXED replacement that fails may already have unmapped
// it.
func decommit(r []byte) error {
	if len(r) == 0 {
		return nil
	}
	return unix.Madvise(r, unix.MADV_DONTNEED)
}

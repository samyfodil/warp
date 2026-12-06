package mem

import "golang.org/x/sys/unix"

// release gives pages b of a reservation back to the system, as Go's runtime gives back its own on
// darwin; they read as zero, or as they were, when next touched.
func release(b []byte) { unix.Madvise(b, unix.MADV_FREE_REUSABLE) }

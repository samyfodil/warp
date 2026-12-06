package mem

import "golang.org/x/sys/unix"

// release gives pages b of a reservation back to the system, which maps them to zero pages when next
// touched.
func release(b []byte) { unix.Madvise(b, unix.MADV_DONTNEED) }

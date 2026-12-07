package mem

// release gives pages b of a reservation back to the system, which maps them to zero pages when next
// touched.
func release(b []byte) { decommit(b) }

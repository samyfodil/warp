package execmem

// flushICache has nothing to do on amd64, whose instruction fetch sees what the other view wrote.
func flushICache(rw, rx *byte, n int) {}

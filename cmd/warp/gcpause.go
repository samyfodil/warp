package main

import (
	"runtime/debug"
	"sync"
)

// bootstrapGoMemory bounds the Go memory a paused bootstrap may reach before the collector runs
// anyway: node's allocates about 10 MiB.
const bootstrapGoMemory = 64 << 20

// pauseGC stops Go collections until the returned resume runs, for a bootstrap that allocates
// mostly what it keeps: node's runs four collections before the program's first line, a third of
// its instructions (docs/93 §1.1). A memory limit stays as the backstop. resume restores the
// collector's settings (GOGC, GOMEMLIMIT) and may run any number of times.
func pauseGC() (resume func()) {
	pct := debug.SetGCPercent(-1)
	lim := debug.SetMemoryLimit(-1)
	debug.SetMemoryLimit(min(lim, bootstrapGoMemory))
	return sync.OnceFunc(func() {
		debug.SetMemoryLimit(lim)
		debug.SetGCPercent(pct)
	})
}

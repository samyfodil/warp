package main

import (
	"runtime"
	"runtime/debug"
	"runtime/metrics"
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
		debug.SetGCPercent(firstGoal(pct))
	})
}

// firstGoal is the GOGC that puts the next collection where pct would put it had the heap now in
// use been marked live, and arranges for pct to return once that collection has run. pct itself
// would collect at once: its goal comes from the heap the last collection, before the bootstrap,
// found live.
func firstGoal(pct int) int {
	if pct <= 0 {
		return pct
	}
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	live, inUse := s[0].Value.Uint64(), s[1].Value.Uint64()
	if s[0].Value.Kind() != metrics.KindUint64 || s[1].Value.Kind() != metrics.KindUint64 || live == 0 || inUse <= live {
		return pct
	}
	sentinel := new([32]byte)
	runtime.AddCleanup(sentinel, func(pct int) { debug.SetGCPercent(pct) }, pct)
	return int(inUse*uint64(100+pct)/live) - 100
}

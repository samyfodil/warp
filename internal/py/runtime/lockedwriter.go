package runtime

import (
	"io"
	"sync"
)

// lockedWriter serializes writes to a writer that more than one goroutine writes.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

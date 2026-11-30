package hostos

import "os"

// PollerPipe is a pipe of the process's own, not one of a host's descriptors, whose ends Go's
// network poller watches: a goroutine blocked reading it holds no thread, and a write is a wake the
// kernel delivers to the poller's thread. The event loop's thread pool waits on these.
func PollerPipe() (r, w File, err error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	return pr, pw, nil
}

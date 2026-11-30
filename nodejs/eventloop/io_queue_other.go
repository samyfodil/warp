//go:build !linux && !darwin

package eventloop

import "github.com/samyfodil/warp/hostos"

// A host without epoll or kqueue waits through poll(2).
func newReadyQueue(hostos.Process, int) readyQueue { return nil }

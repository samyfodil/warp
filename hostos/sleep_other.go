//go:build !unix

package hostos

import "time"

// SleepThread blocks the calling goroutine for d.
func SleepThread(d time.Duration) { time.Sleep(d) }

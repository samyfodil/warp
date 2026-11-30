//go:build unix && !darwin

package net

import "golang.org/x/sys/unix"

// keepIdle is the idle time before the first keepalive probe.
const keepIdle = unix.TCP_KEEPIDLE

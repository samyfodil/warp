package net

import "golang.org/x/sys/unix"

// keepIdle is the idle time before the first keepalive probe, which macOS calls TCP_KEEPALIVE.
const keepIdle = unix.TCP_KEEPALIVE

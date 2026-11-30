//go:build !darwin

package net

// armBeforeConnect: Linux completes a loopback handshake inside connect(2), so the listener is ready
// before the client's socket is armed after it, as libuv arms it.
const armBeforeConnect = false

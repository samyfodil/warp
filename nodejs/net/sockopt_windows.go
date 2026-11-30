package net

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

// The host has no network on Windows yet (hostos.Real's Net is nil there), so tcp_wrap refuses to
// load before any of these runs; they refuse as the host does.
const (
	afInet     = syscall.AF_INET
	afInet6    = syscall.AF_INET6
	afUnspec   = syscall.AF_UNSPEC
	afUnix     = syscall.AF_UNIX
	sockStream = syscall.SOCK_STREAM
	sockDgram  = syscall.SOCK_DGRAM
)

func setReuseAddr(hostos.Net, int) error            { return syscall.ENOSYS }
func setReusePort(hostos.Net, int) error            { return syscall.ENOSYS }
func setV6Only(hostos.Net, int, bool) error         { return syscall.ENOSYS }
func setNoDelay(hostos.Net, int, bool) error        { return syscall.ENOSYS }
func setKeepAlive(hostos.Net, int, bool, int) error { return syscall.ENOSYS }
func setLingerZero(hostos.Net, int) error           { return syscall.ENOSYS }
func socketError(hostos.Net, int) error             { return syscall.ENOSYS }
func setNonblock(*js.Runtime, int) error            { return syscall.ENOSYS }

const (
	ipprotoIP         = 0
	ipprotoIPv6       = 41
	ipTTL             = 4
	ipMulticastTTL    = 10
	ipMulticastLoop   = 11
	ipMulticastIf     = 9
	ipv6UnicastHops   = 4
	ipv6MulticastHops = 10
	ipv6MulticastLoop = 11
	ipv6MulticastIf   = 9
)

func setBroadcast(hostos.Net, int, bool) error                     { return syscall.ENOSYS }
func bufferSize(hostos.Net, int, bool, int) (int, error)           { return 0, syscall.ENOSYS }
func setUDPReuseAddr(hostos.Net, int) error                        { return syscall.ENOSYS }
func setMembership4(hostos.Net, int, [4]byte, [4]byte, bool) error { return syscall.ENOSYS }
func setMembership6(hostos.Net, int, [16]byte, int, bool) error    { return syscall.ENOSYS }
func setSourceMembership4(hostos.Net, int, [4]byte, [4]byte, [4]byte, bool) error {
	return syscall.ENOSYS
}
func setSourceMembership6(hostos.Net, int, [16]byte, [16]byte, int, bool) error {
	return syscall.ENOSYS
}

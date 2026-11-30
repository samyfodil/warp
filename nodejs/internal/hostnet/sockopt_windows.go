package hostnet

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

const (
	afInet     = syscall.AF_INET
	afInet6    = syscall.AF_INET6
	afUnspec   = syscall.AF_UNSPEC
	sockStream = syscall.SOCK_STREAM
	shutWr     = syscall.SHUT_WR
)

func socketError(hostos.Net, int) error { return nil }
func setNoDelay(hostos.Net, int)        {}

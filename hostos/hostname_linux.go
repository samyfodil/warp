package hostos

import "golang.org/x/sys/unix"

// Sethostname is sethostname(2).
func (realNet) Sethostname(name []byte) error { return unix.Sethostname(name) }

//go:build linux || darwin

package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// os.openpty and os.ttyname over hostos.Pty. Both of openpty's descriptors are non-inheritable, as
// posixmodule.c sets them.

func (r *Runtime) ptyHost() (hostos.Pty, error) {
	if p, ok := r.hostOS().Proc.(hostos.Pty); ok {
		return p, nil
	}
	return nil, r.osErr(syscall.ENOSYS)
}

func lazyInit64() {
	posixFn("openpty", 0, 0, func(r *Runtime, args []Value) (Value, error) {
		p, err := r.ptyHost()
		if err != nil {
			return Value{}, err
		}
		m, s, err := p.OpenPty()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newTuple([]Value{Int(int64(r.newRawFD(m, true))), Int(int64(r.newRawFD(s, true)))})
	})
	posixFn("ttyname", 1, 1, func(r *Runtime, args []Value) (Value, error) {
		fd, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		p, err := r.ptyHost()
		if err != nil {
			return Value{}, err
		}
		h, ok := r.hostFdOf(fd)
		if !ok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		name, err := p.Ttyname(h)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.newStr(r.fsDecode(name))
	})
}

func init() { lazyInits = append(lazyInits, lazyInit64) }

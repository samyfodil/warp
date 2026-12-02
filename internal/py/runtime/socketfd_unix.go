//go:build linux || darwin

package runtime

import "golang.org/x/sys/unix"

// hostSetNonblock makes host descriptor h non-blocking (O_NONBLOCK), as warp keeps every host
// socket.
func (r *Runtime) hostSetNonblock(h int) error {
	fl, err := r.hostFcntl(h, unix.F_GETFL, 0)
	if err == nil {
		_, err = r.hostFcntl(h, unix.F_SETFL, fl|unix.O_NONBLOCK)
	}
	return err
}

// hostBlocking is whether host descriptor h lacks O_NONBLOCK; true where the host cannot say.
func (r *Runtime) hostBlocking(h int) bool {
	fl, err := r.hostFcntl(h, unix.F_GETFL, 0)
	return err != nil || fl&unix.O_NONBLOCK == 0
}

// hostDupCloexec is fcntl(h, F_DUPFD_CLOEXEC, 0).
func (r *Runtime) hostDupCloexec(h int) (int, error) { return r.hostFcntl(h, unix.F_DUPFD_CLOEXEC, 0) }

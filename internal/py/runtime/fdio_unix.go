//go:build linux || darwin

package runtime

import (
	"io"
	"io/fs"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// fdIO runs one read or write of descriptor d as the system call would on a descriptor with d's
// O_NONBLOCK. A blocking one that can wait (a pipe, socket, terminal or device; a regular file never
// does) waits for readiness with the GIL released, so other threads run, signal handlers run and an
// interrupt ends it (PEP 475); a non-blocking one fails with EAGAIN when it is not ready, and a write
// to it is cut to what readiness promises. fn gets the most it may transfer, -1 for all. Its
// io.EOF and EAGAIN come back as they are, for the caller to answer; its other errors as OSError.
func (r *Runtime) fdIO(d *pyFD, write bool, fn func(limit int) (int, error)) (int, error) {
	n, err := r.fdIOWait(d, write, fn)
	switch {
	case err == nil || err == io.EOF:
		return n, err
	case err == syscall.EAGAIN || err == syscall.EWOULDBLOCK:
		return n, syscall.EAGAIN
	}
	if _, ok := err.(fnErr); ok {
		return n, r.osErr(err.(fnErr).err)
	}
	return n, err
}

// fnErr marks an error of fdIO's fn, which the waits' own errors are not.
type fnErr struct{ err error }

func (e fnErr) Error() string { return e.err.Error() }

func (r *Runtime) fdIOWait(d *pyFD, write bool, fn func(limit int) (int, error)) (int, error) {
	h, ok := r.descHost(d)
	poller, pok := hostCap[hostos.Poller](r)
	// Without the host's poll, the host's own read or write is the wait.
	if !ok || !pok || !r.descWaits(d) {
		return r.fdCall(fn, -1)
	}
	ev := int16(unix.POLLIN)
	if write {
		ev = unix.POLLOUT
	}
	pfd := []hostos.PollFd{{Fd: h, Events: ev}}
	for {
		limit := -1
		if d.blocking() {
			if _, err := r.hostWaitSliced(-1, time.Time{}, func(w int) (int, error) { return poller.Poll(pfd, w) }); err != nil {
				return 0, err
			}
			// A write cut to what readiness promises never blocks in the kernel, where Go's
			// SA_RESTART handlers would restart it past a signal CPython's write returns at; the
			// caller writes the rest (writeAll).
			if write && pfd[0].Revents&unix.POLLOUT != 0 {
				limit = pipeBuf
			}
		} else {
			n, err := poller.Poll(pfd, 0)
			if err == unix.EINTR {
				// Nothing is known ready, and a read would block: the descriptor is non-blocking
				// only to the program. The handlers run, then the poll again (PEP 475).
				if err := r.sigDispatch(); err != nil {
					return 0, err
				}
				continue
			}
			if err != nil {
				return 0, r.osErr(err)
			}
			if n == 0 {
				return 0, syscall.EAGAIN
			}
			if write && pfd[0].Revents&unix.POLLOUT != 0 {
				limit = pipeBuf
			}
		}
		n, err := r.fdCall(fn, limit)
		if (err == syscall.EAGAIN || err == syscall.EWOULDBLOCK) && d.blocking() {
			continue
		}
		return n, err
	}
}

// fdCall runs fn with the GIL released, again after the signal handlers when it is interrupted.
func (r *Runtime) fdCall(fn func(limit int) (int, error), limit int) (int, error) {
	for {
		t := r.cur
		r.releaseGIL()
		n, err := fn(limit)
		if terr := r.takeGIL(t); terr != nil {
			return 0, terr
		}
		if err != syscall.EINTR {
			if err != nil && err != io.EOF && err != syscall.EAGAIN && err != syscall.EWOULDBLOCK {
				err = fnErr{err}
			}
			return n, err
		}
		if err := r.sigDispatch(); err != nil {
			return 0, err
		}
	}
}

// fdCallErr is an error of fdCall as the program sees it: the call's own, EAGAIN among them, as
// OSError; the waits' and signal handlers' as they are.
func (r *Runtime) fdCallErr(err error) error {
	switch e := err.(type) {
	case fnErr:
		return r.osErr(e.err)
	case syscall.Errno:
		return r.osErr(e)
	}
	return err
}

// descHost is the host descriptor under d, false for one that is not a host file.
func (r *Runtime) descHost(d *pyFD) (int, bool) {
	if d.f != nil {
		if f, ok := d.f.(hostos.Fder); ok {
			return int(f.Fd()), true
		}
		return 0, false
	}
	if f, ok := r.stdStream(d.std).(interface{ Fd() uintptr }); ok {
		return int(f.Fd()), true
	}
	return 0, false
}

// descWaits reports whether a read or write of d can block: anything but a regular file or a
// directory, found once by the host file's Stat. The system's stat says it exactly (an eventfd or
// another anonymous inode has no type bits, which a FileMode cannot tell from a regular file); a
// host that emulates files answers with the FileMode.
func (r *Runtime) descWaits(d *pyFD) bool {
	if d.waits == 0 {
		d.waits = 1
		var f interface{ Stat() (fs.FileInfo, error) } = d.f
		if d.f == nil {
			f, _ = r.stdStream(d.std).(interface{ Stat() (fs.FileInfo, error) })
		}
		if f != nil {
			if fi, err := f.Stat(); err == nil {
				waits := !fi.Mode().IsRegular() && !fi.IsDir()
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					m := st.Mode & syscall.S_IFMT
					waits = m != syscall.S_IFREG && m != syscall.S_IFDIR
				}
				if waits {
					d.waits = 2
				}
			}
		}
	}
	return d.waits == 2
}

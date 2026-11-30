package runtime

import (
	"io"
	"syscall"
)

// fdIO runs one read or write of descriptor d with the GIL released, so other threads run. Its
// io.EOF and EAGAIN come back as they are; its other errors as OSError.
func (r *Runtime) fdIO(d *pyFD, write bool, fn func(limit int) (int, error)) (int, error) {
	t := r.cur
	r.releaseGIL()
	n, err := fn(-1)
	if terr := r.takeGIL(t); terr != nil {
		return 0, terr
	}
	if err != nil && err != io.EOF && err != syscall.EAGAIN {
		err = r.osErr(err)
	}
	return n, err
}

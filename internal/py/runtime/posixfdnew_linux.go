package runtime

import (
	"encoding/binary"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"golang.org/x/sys/unix"
)

// os.eventfd, eventfd_read, eventfd_write, memfd_create and pidfd_open (Linux). As for pipe2, the
// host descriptors stay close-on-exec and blocking, and the CLOEXEC and NONBLOCK flags become the
// program descriptor's inheritable and nonblock state.

// hostFD is a new program descriptor over host file f.
func (r *Runtime) hostFD(f hostos.File, inheritable, nonblock bool) Value {
	refs, nb := 1, nonblock
	return Int(int64(r.newFD(&pyFD{f: f, std: -1, refs: &refs, nonblock: &nb, inheritable: inheritable})))
}

// kernelObjects is the host's eventfd, memfd and pidfd (hostos.KernelObjects); ENOSYS without.
func (r *Runtime) kernelObjects() (hostos.KernelObjects, error) {
	k, ok := hostCap[hostos.KernelObjects](r)
	if !ok {
		return nil, syscall.ENOSYS
	}
	return k, nil
}

// eventfdIO reads or writes an eventfd's eight-byte counter, waiting as a read or write does.
func (r *Runtime) eventfdIO(fdv Value, write bool, buf []byte) error {
	fd, err := r.clinicInt(fdv)
	if err != nil {
		return err
	}
	d, ok := r.fdTable()[fd]
	if !ok {
		return r.osErr(syscall.EBADF)
	}
	_, err = r.fdIO(d, write, func(int) (int, error) {
		if write {
			return r.fdWriter(d).Write(buf)
		}
		return r.fdReader(d).Read(buf)
	})
	if err == syscall.EAGAIN {
		return r.osErr(err)
	}
	return err
}

func lazyInit58() {
	posixKw("eventfd", []string{"initval", "flags"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		initval, err := r.clinicUnsigned(kwOr(kw, args, 0, "initval", Value{}), 32)
		if err != nil {
			return Value{}, err
		}
		flags := unix.EFD_CLOEXEC
		if fv := kwOr(kw, args, 1, "flags", Value{}); fv.Kind != 0 {
			if flags, err = r.clinicInt(fv); err != nil {
				return Value{}, err
			}
		}
		k, err := r.kernelObjects()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		f, err := k.Eventfd(uint(initval), flags&^unix.EFD_NONBLOCK|unix.EFD_CLOEXEC)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.hostFD(f, flags&unix.EFD_CLOEXEC == 0, flags&unix.EFD_NONBLOCK != 0), nil
	})
	posixKw("eventfd_read", []string{"fd"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		var buf [8]byte
		if err := r.eventfdIO(kwOr(kw, args, 0, "fd", Value{}), false, buf[:]); err != nil {
			return Value{}, err
		}
		return r.newUint64(binary.NativeEndian.Uint64(buf[:]))
	})
	posixKw("eventfd_write", []string{"fd", "value"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		fdv := kwOr(kw, args, 0, "fd", Value{})
		if _, err := r.clinicInt(fdv); err != nil {
			return Value{}, err
		}
		n, err := r.clinicUnsigned(kwOr(kw, args, 1, "value", Value{}), 64)
		if err != nil {
			return Value{}, err
		}
		var buf [8]byte
		binary.NativeEndian.PutUint64(buf[:], n)
		return None, r.eventfdIO(fdv, true, buf[:])
	})
	posixKw("memfd_create", []string{"name", "flags"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		name, err := r.fsConverter(kwOr(kw, args, 0, "name", Value{}))
		if err != nil {
			return Value{}, err
		}
		flags := uint64(unix.MFD_CLOEXEC)
		if fv := kwOr(kw, args, 1, "flags", Value{}); fv.Kind != 0 {
			if flags, err = r.clinicUnsigned(fv, 32); err != nil {
				return Value{}, err
			}
		}
		k, err := r.kernelObjects()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		f, err := k.MemfdCreate(name, int(flags)|unix.MFD_CLOEXEC)
		if err != nil {
			return Value{}, r.osErr(err)
		}
		return r.hostFD(f, flags&unix.MFD_CLOEXEC == 0, false), nil
	})
	posixKw("pidfd_open", []string{"pid", "flags"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		pid, err := r.parseInt(kwOr(kw, args, 0, "pid", Value{}))
		if err != nil {
			return Value{}, err
		}
		var flags uint64
		if fv := kwOr(kw, args, 1, "flags", Value{}); fv.Kind != 0 {
			if flags, err = r.clinicUnsigned(fv, 32); err != nil {
				return Value{}, err
			}
		}
		k, err := r.kernelObjects()
		if err != nil {
			return Value{}, r.osErr(err)
		}
		f, err := k.PidfdOpen(pid, int(flags))
		if err != nil {
			return Value{}, r.osErr(err)
		}
		// A pidfd is close-on-exec always.
		return r.hostFD(f, false, false), nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit58) }

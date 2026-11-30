package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// OSError as CPython's Objects/exceptions.c makes it (docs/56 §7.49): OSError(errno, strerror[,
// filename[, winerror[, filename2]]]) keeps errno, strerror, filename and filename2 (and a
// BlockingIOError characters_written) in a private entry, its args trimmed to (errno, strerror)
// when a file name is given; OSError itself becomes the subclass its errno names.

const pkOSError = "\x00PyOSError"

// osFields are what the private entry's tuple holds, in order.
var osFields = []string{"errno", "strerror", "filename", "filename2", "characters_written"}

// errnoClass is the OSError subclass each errno names.
var errnoClass = map[syscall.Errno]string{
	syscall.EAGAIN: "BlockingIOError", syscall.EALREADY: "BlockingIOError",
	syscall.EINPROGRESS: "BlockingIOError", syscall.ECHILD: "ChildProcessError", syscall.EPIPE: "BrokenPipeError",
	syscall.ESHUTDOWN: "BrokenPipeError", syscall.ECONNABORTED: "ConnectionAbortedError",
	syscall.ECONNREFUSED: "ConnectionRefusedError", syscall.ECONNRESET: "ConnectionResetError",
	syscall.EEXIST: "FileExistsError", syscall.ENOENT: "FileNotFoundError", syscall.EISDIR: "IsADirectoryError",
	syscall.ENOTDIR: "NotADirectoryError", syscall.EINTR: "InterruptedError", syscall.EACCES: "PermissionError",
	syscall.EPERM: "PermissionError", syscall.ESRCH: "ProcessLookupError", syscall.ETIMEDOUT: "TimeoutError",
}

func isOSErrorType(id int) bool { return excFamilyOf(id)&famOS != 0 }

// osErrorClass is the class OSError(args) makes: the subclass its errno names, when it is OSError.
// The errno is any int (PyLong_Check), its subclasses' and bool included.
func (r *Runtime) osErrorClass(id int, args []Value) int {
	if id != typeIDs["OSError"] || len(args) < 2 {
		return id
	}
	e := r.unwrap(args[0])
	if e[0] != model.KInt && e[0] != model.KBool {
		return id
	}
	if name, ok := errnoClass[syscall.Errno(int64(e[1]))]; ok {
		return typeIDs[name]
	}
	return id
}

// osInit sets an OSError's fields from its arguments.
func (r *Runtime) osInit(e Value, id int, args []Value) error {
	fields := []Value{None, None, None, None, {}}
	if n := len(args); n >= 2 && n <= 5 {
		fields[0], fields[1] = args[0], args[1]
		if n >= 3 {
			if id == typeIDs["BlockingIOError"] && n == 3 && isIntLike(args[2]) {
				fields[4] = args[2]
			} else {
				fields[2] = args[2]
			}
		}
		if n == 5 {
			fields[3] = args[4]
		}
		if n >= 3 && fields[4][0] == 0 {
			t, err := r.newTuple(args[:2])
			if err != nil {
				return err
			}
			r.setExcField(mem.Ref(e[1]), excArgsF, t)
		}
	}
	return r.setOSFields(e, fields)
}

func (r *Runtime) setOSFields(e Value, fields []Value) error {
	for i := range fields {
		if fields[i][0] == 0 {
			fields[i] = value.Hole.Pair()
		}
	}
	t, err := r.newTuple(fields)
	if err != nil {
		return err
	}
	ref := mem.Ref(e[1])
	if cell, off, ok := r.privateEntry(ref, pkOSError); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, value.FromPair(t))
		return nil
	}
	k, err := r.internKey(pkOSError)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, value.FromPair(t), value.PropPrivate|value.PropWritable)
}

// osFields is an OSError's fields, nil for an exception that has none.
func (r *Runtime) osFieldsOf(e Value) []Value {
	if cell, off, ok := r.privateEntry(mem.Ref(e[1]), pkOSError); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off).Pair())
	}
	return nil
}

// osAttr reads one of an OSError's fields.
func (r *Runtime) osAttr(e Value, name string) (Value, bool, error) {
	i := indexOf(osFields, name)
	if i < 0 || !isOSErrorType(r.excType(mem.Ref(e[1]))) {
		return Value{}, false, nil
	}
	v := None
	if fs := r.osFieldsOf(e); fs != nil {
		v = fs[i]
	}
	if value.FromPair(v).IsMissing() {
		if name == "characters_written" {
			return Value{}, true, raise("AttributeError", "characters_written")
		}
		v = None
	}
	return v, true, nil
}

// setOSAttr writes one of an OSError's fields.
func (r *Runtime) setOSAttr(e Value, name string, v Value) (bool, error) {
	i := indexOf(osFields, name)
	if i < 0 || !isOSErrorType(r.excType(mem.Ref(e[1]))) {
		return false, nil
	}
	fs := r.osFieldsOf(e)
	if fs == nil {
		fs = []Value{None, None, None, None, {}}
	}
	if name == "characters_written" {
		// PyNumber_AsSsize_t(v, ValueError), kept as the int.
		iv, err := r.toIndex(v)
		if err != nil {
			return true, err
		}
		if b := r.bigOf(iv); !b.IsInt64() {
			return true, raise("ValueError", "cannot fit 'int' into an index-sized integer")
		}
		v = iv
	}
	fs[i] = v
	return true, r.setOSFields(e, fs)
}

// osStr is str() of an OSError with its fields set, ok false for one without.
func (r *Runtime) osStr(e Value) (string, bool) {
	fs := r.osFieldsOf(e)
	if fs == nil {
		return "", false
	}
	errno, strerror, filename, filename2 := fs[0], fs[1], fs[2], fs[3]
	str := func(v Value) string {
		s, err := r.toStr(v)
		if err != nil {
			return r.repr(v)
		}
		return s
	}
	switch {
	case filename[0] != model.KNone && !value.FromPair(filename).IsMissing():
		s := "[Errno " + str(errno) + "] " + str(strerror) + ": " + r.repr(filename)
		if filename2[0] != model.KNone && !value.FromPair(filename2).IsMissing() {
			s += " -> " + r.repr(filename2)
		}
		return s, true
	case errno[0] != model.KNone && strerror[0] != model.KNone:
		return "[Errno " + str(errno) + "] " + str(strerror), true
	}
	return "", false
}

// osErr is the Python exception a host error raises: the OSError subclass its errno names, with
// the file names the operation was given.
func (r *Runtime) osErr(err error, names ...Value) error {
	no := hostos.Errno(err)
	msg, merr := r.newStr(strerror(no))
	if merr != nil {
		return merr
	}
	args := []Value{Int(int64(no)), msg}
	switch len(names) {
	case 1:
		args = append(args, names[0])
	case 2:
		args = append(args, names[0], None, names[1])
	}
	id := r.osErrorClass(typeIDs["OSError"], args)
	e, xerr := r.newExc(id, args)
	if xerr != nil {
		return xerr
	}
	return r.excError(e)
}

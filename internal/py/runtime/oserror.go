package runtime

import (
	"fmt"
	"strings"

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

// osFields are what the private entry's tuple holds, in order; winerror is a Windows platform's.
var osFields = []string{"errno", "strerror", "filename", "filename2", "characters_written", "winerror"}

const osWinerror = 5

func isOSErrorType(id int) bool { return excFamilyOf(id)&famOS != 0 }

// osErrorClass is the class OSError(args) makes: the subclass its errno names, when it is OSError.
// The errno is any int (PyLong_Check), its subclasses' and bool included; on Windows, a winerror
// argument's errno.
func (r *Runtime) osErrorClass(id int, args []Value) int {
	if id != typeIDs["OSError"] || len(args) < 2 || len(args) > 5 {
		return id
	}
	e := r.unwrap(args[0])
	if no, ok, err := r.winerrorArg(args); ok && err == nil {
		e = Int(no)
	}
	if e[0] != model.KInt && e[0] != model.KBool {
		return id
	}
	if name, ok := r.errnos().class[int64(e[1])]; ok {
		return typeIDs[name]
	}
	return id
}

// winerrorArg is the errno a Windows platform's OSError takes from an int winerror argument
// (oserror_parse_args), false where there is none; a winerror no C long holds is an OverflowError.
func (r *Runtime) winerrorArg(args []Value) (int64, bool, error) {
	if len(args) < 4 || r.platform() != "windows" {
		return 0, false, nil
	}
	w := r.unwrap(args[3])
	if w[0] != model.KInt && w[0] != model.KBool {
		return 0, false, nil
	}
	n, err := r.clinicLong(w)
	if err != nil {
		return 0, true, err
	}
	return winerrorToErrno(n), true, nil
}

// osInit sets an OSError's fields from its arguments (oserror_parse_args, oserror_init): the args
// keep only errno and strerror when a file name is given, and on Windows an int winerror
// replaces the errno with its own.
func (r *Runtime) osInit(e Value, id int, args []Value) error {
	fields := []Value{None, None, None, None, {}, {}}
	if n := len(args); n >= 2 && n <= 5 {
		fields[0], fields[1] = args[0], args[1]
		if n >= 4 && r.platform() == "windows" {
			fields[osWinerror] = args[3]
			no, ok, err := r.winerrorArg(args)
			if err != nil {
				return err
			}
			if ok {
				fields[0] = Int(no)
				t, err := r.newTuple(append([]Value{fields[0]}, args[1:]...))
				if err != nil {
					return err
				}
				r.setExcField(mem.Ref(e[1]), excArgsF, t)
			}
		}
		if n >= 3 && args[2][0] != model.KNone {
			if id == typeIDs["BlockingIOError"] && isIntLike(args[2]) {
				fields[4] = args[2]
			} else {
				fields[2] = args[2]
				if n == 5 && args[4][0] != model.KNone {
					fields[3] = args[4]
				}
				t, err := r.newTuple([]Value{fields[0], args[1]})
				if err != nil {
					return err
				}
				r.setExcField(mem.Ref(e[1]), excArgsF, t)
			}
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

// osField is the index of an OSError field name, -1 for a name that is none on this platform.
func (r *Runtime) osField(name string) int {
	i := indexOf(osFields, name)
	if i == osWinerror && r.platform() != "windows" {
		return -1
	}
	return i
}

// osAttr reads one of an OSError's fields.
func (r *Runtime) osAttr(e Value, name string) (Value, bool, error) {
	i := r.osField(name)
	if i < 0 || !isOSErrorType(r.excType(mem.Ref(e[1]))) {
		return Value{}, false, nil
	}
	v := None
	if fs := r.osFieldsOf(e); fs != nil && i < len(fs) {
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
	i := r.osField(name)
	if i < 0 || !isOSErrorType(r.excType(mem.Ref(e[1]))) {
		return false, nil
	}
	fs := r.osFieldsOf(e)
	if fs == nil {
		fs = []Value{None, None, None, None, {}, {}}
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
	given := func(v Value) bool { return v[0] != model.KNone && !value.FromPair(v).IsMissing() }
	if len(fs) > osWinerror && r.platform() == "windows" && !value.FromPair(fs[osWinerror]).IsMissing() {
		// winerror has the priority over errno.
		switch w := fs[osWinerror]; {
		case given(filename):
			s := "[WinError " + str(w) + "] " + str(strerror) + ": " + r.repr(filename)
			if given(filename2) {
				s += " -> " + r.repr(filename2)
			}
			return s, true
		case strerror[0] != 0 && !value.FromPair(strerror).IsMissing():
			return "[WinError " + str(w) + "] " + str(strerror), true
		}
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
// the file names the operation was given. On Windows a system error code raises as
// PyErr_SetFromWindowsErr does, with its winerror.
func (r *Runtime) osErr(err error, names ...Value) error {
	if code, ok := hostos.WinError(err); ok && r.platform() == "windows" {
		return r.winErr(code, names...)
	}
	return r.errnoErr(r.guestErrno(err), names...)
}

// osErrno is the exception a C runtime call's failure raises (PyErr_SetFromErrno): on Windows, the
// errno the C runtime makes of a system error code (_dosmaperr), without the code.
func (r *Runtime) osErrno(err error, names ...Value) error {
	return r.errnoErr(r.guestErrno(err), names...)
}

// guestErrno is the platform's errno for a host error: the number its name has on the platform, the
// C runtime's for a Windows system code, the host's own where the platform has no such name.
func (r *Runtime) guestErrno(err error) int64 {
	if code, ok := hostos.WinError(err); ok {
		no := winerrorToErrno(int64(int32(code)))
		if r.platform() == "windows" {
			return no
		}
		for _, e := range errnoTables["windows"].names {
			if e.no == no {
				if v, ok := r.errnoValue(e.name); ok {
					return v
				}
			}
		}
		return no
	}
	if no, ok := r.errnoValue(hostos.ErrnoName(err)); ok {
		return no
	}
	return int64(hostos.Errno(err))
}

// errnoErr raises OSError(errno, strerror(errno)[, filename[, None, filename2]]): "Error" for errno
// 0, as PyErr_SetFromErrno gives where errno was never set.
func (r *Runtime) errnoErr(no int64, names ...Value) error {
	r.crtLastErrno = no
	text := "Error"
	if no != 0 {
		text = r.strerror(no)
	}
	msg, merr := r.newStr(text)
	if merr != nil {
		return merr
	}
	args := []Value{Int(no), msg}
	switch len(names) {
	case 1:
		args = append(args, names[0])
	case 2:
		args = append(args, names[0], None, names[1])
	}
	return r.raiseOSError(args)
}

// winErr raises OSError(0, message, filename, code, filename2), PyErr_SetFromWindowsErr's: the
// system's message for the code without its trailing blanks and dots, "Windows Error 0x..." where
// it has none. The code is a C int, as the winerror attribute shows it.
func (r *Runtime) winErr(code uint32, names ...Value) error {
	return r.winErrAs(typeIDs["OSError"], code, names...)
}

// winErrAs is winErr raising class id (PyErr_SetExcFromWindowsErr): an OSError's subclass as the
// code's errno names it, another class as it is.
func (r *Runtime) winErrAs(id int, code uint32, names ...Value) error {
	text := ""
	if sm, ok := hostCap[hostos.SystemMessages](r); ok {
		text, _ = sm.SystemMessage(code)
	}
	text = strings.TrimRightFunc(text, func(c rune) bool { return c <= ' ' || c == '.' })
	if text == "" {
		text = fmt.Sprintf("Windows Error 0x%x", code)
	}
	msg, err := r.newStr(text)
	if err != nil {
		return err
	}
	args := []Value{Int(0), msg, None, Int(int64(int32(code))), None}
	switch len(names) {
	case 1:
		args[2] = names[0]
	case 2:
		args[2], args[4] = names[0], names[1]
	}
	e, xerr := r.newExc(r.osErrorClass(id, args), args)
	if xerr != nil {
		return xerr
	}
	return r.excError(e)
}

func (r *Runtime) raiseOSError(args []Value) error {
	id := r.osErrorClass(typeIDs["OSError"], args)
	e, xerr := r.newExc(id, args)
	if xerr != nil {
		return xerr
	}
	return r.excError(e)
}

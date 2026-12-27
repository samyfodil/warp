package runtime

import (
	"errors"
	"syscall"

	"github.com/samyfodil/warp/internal/py/model"
)

// stderrprinter is CPython's PyStdPrinter: sys.stderr and sys.__stderr__ from the sys module's
// making (_PySys_Create) until the io module makes the real streams, so that what the start-up
// prints, the import system's -v trace among it, reaches descriptor 2. Field 0 of its record is the
// descriptor.

const stdPrinterClass = "builtins.stderrprinter"

func lazyInit92() {
	ioDef(stdPrinterClass, "__repr__", func(r *Runtime, args []Value) (Value, error) {
		fd, err := stdPrinterFD(r, args, "__repr__")
		if err != nil {
			return Value{}, err
		}
		return r.newStr("<stdprinter(fd=" + itoa(fd) + ") object at " + idHex(args[0]) + ">")
	})
	for _, name := range []string{"close", "flush"} {
		ioDef(stdPrinterClass, name, func(r *Runtime, args []Value) (Value, error) {
			if _, err := stdPrinterFD(r, args, name); err != nil {
				return Value{}, err
			}
			return None, nil
		})
	}
	ioDef(stdPrinterClass, "fileno", func(r *Runtime, args []Value) (Value, error) {
		fd, err := stdPrinterFD(r, args, "fileno")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(fd)), nil
	})
	ioDef(stdPrinterClass, "isatty", func(r *Runtime, args []Value) (Value, error) {
		fd, err := stdPrinterFD(r, args, "isatty")
		if err != nil {
			return Value{}, err
		}
		d, ok := r.fdTable()[fd]
		if !ok {
			return Bool(false), nil
		}
		tty, _, _ := r.terminal(d)
		return Bool(tty), nil
	})
	ioDef(stdPrinterClass, "write", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "function takes exactly 1 argument (%d given)", max(len(args)-1, 0))
		}
		fd, err := stdPrinterFD(r, args[:1], "write")
		if err != nil {
			return Value{}, err
		}
		s, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "argument 1 must be str, not %s", r.typeName(args[1]))
		}
		b, err := r.encodeTo(s, "utf-8", "backslashreplace")
		if err != nil {
			return Value{}, err
		}
		d, ok := r.fdTable()[fd]
		if !ok {
			return Value{}, r.osErr(syscall.EBADF)
		}
		n, err := r.fdWrite(d, []byte(r.bytesOf(b)))
		switch {
		case errors.Is(err, syscall.EAGAIN):
			return None, nil
		case err != nil:
			return Value{}, r.osErr(err)
		}
		return Int(int64(n)), nil
	})
	ioProp(stdPrinterClass, "closed", func(r *Runtime, self Value) (Value, error) { return Bool(false), nil })
	ioProp(stdPrinterClass, "encoding", func(r *Runtime, self Value) (Value, error) { return None, nil })
	ioProp(stdPrinterClass, "mode", func(r *Runtime, self Value) (Value, error) { return r.newStr("w") })
}

// stdPrinterFD is the descriptor of the stderrprinter args[0], for a method that takes no more.
func stdPrinterFD(r *Runtime, args []Value, method string) (int, error) {
	if len(args) == 0 {
		return 0, raise("TypeError", "descriptor '%s' of 'stderrprinter' object needs an argument", method)
	}
	st, k, ok := r.ioKind(args[0])
	if !ok || k != ioStdPrinter {
		return 0, raise("TypeError", "descriptor '%s' requires a 'stderrprinter' object but received a '%s'", method, r.typeName(args[0]))
	}
	if len(args) > 1 {
		return 0, raise("TypeError", "stderrprinter.%s() takes no arguments (%d given)", method, len(args)-1)
	}
	fd := r.ioField(st, 0)
	if fd.Kind != model.KInt {
		return 0, raise("SystemError", "bad stderrprinter")
	}
	return int(int64(fd.Payload)), nil
}

// newStdPrinter is PyFile_NewStdPrinter(fd).
func (r *Runtime) newStdPrinter(fd int) (Value, error) {
	cls, ok := r.hostClasses[stdPrinterClass]
	if !ok {
		var err error
		if cls, err = r.goClass("builtins", "stderrprinter", typeValue(tyObject), ioMembers[stdPrinterClass]); err != nil {
			return Value{}, err
		}
		if err := r.addNativeAttrs(cls, ioPropIDs[stdPrinterClass]); err != nil {
			return Value{}, err
		}
		r.hold(cls)
		r.markFinal(cls, "stderrprinter")
		r.markNoNew(cls)
		if err := r.markNoDict(cls); err != nil {
			return Value{}, err
		}
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(cls)
		r.hostClasses[stdPrinterClass] = cls
	}
	return r.ioNew(cls, ioStdPrinter, Int(int64(fd)))
}

// preliminaryStderr sets sys.stderr and sys.__stderr__ to a stderrprinter over descriptor 2, as
// _PySys_Create does before the import system is up.
func (r *Runtime) preliminaryStderr() error {
	sys, err := r.importModule("sys")
	if err != nil {
		return err
	}
	p, err := r.newStdPrinter(2)
	if err != nil {
		return err
	}
	r.hold(p)
	for _, n := range []string{"stderr", "__stderr__"} {
		if err := r.dictSetStr(r.moduleDict(sys), n, p); err != nil {
			return err
		}
	}
	return nil
}

func init() { lazyInits = append(lazyInits, lazyInit92) }

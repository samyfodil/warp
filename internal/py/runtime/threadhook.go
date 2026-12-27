package runtime

import (
	"fmt"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// _thread's _excepthook and _ExceptHookArgs, _threadmodule.c's: threading.excepthook, the report of
// an exception Thread.run() lets out, and its argument's type.

func lazyInit98() {
	modFn("_thread", "_excepthook", func(r *Runtime, args []Value) (Value, error) {
		return r.threadExcepthook(args[0])
	})
}

func (r *Runtime) exceptHookArgsType() (Value, error) {
	return r.structSeqType("_thread", "_ExceptHookArgs", []string{"exc_type", "exc_value", "exc_traceback", "thread"})
}

// threadExcepthook reports args' exception on sys.stderr, or, where that is None, on the thread's
// _stderr; a SystemExit is not reported.
func (r *Runtime) threadExcepthook(args Value) (Value, error) {
	cls, err := r.exceptHookArgsType()
	if err != nil {
		return Value{}, err
	}
	if r.classOf(args) != cls {
		return Value{}, raise("TypeError", "_thread.excepthook argument type must be ExceptHookArgs")
	}
	xs, err := r.items(args)
	if err != nil {
		return Value{}, err
	}
	if xs[0] == typeValue(typeIDs["SystemExit"]) {
		return None, nil
	}
	value, tb, thread := xs[1], xs[2], xs[3]
	file, err := r.sysStream("stderr")
	if err != nil {
		return Value{}, err
	}
	if file.Kind == model.KNone {
		if thread.Kind == model.KNone {
			return None, nil
		}
		if file, err = r.getAttr(thread, "_stderr"); err != nil || file.Kind == model.KNone {
			return None, err
		}
	}
	if err := r.fileWrite(file, "Exception in thread "); err != nil {
		return Value{}, err
	}
	name, ok := Value{}, false
	if thread.Kind != model.KNone {
		if name, ok, err = r.lookupAttr(thread, "name"); err != nil {
			return Value{}, err
		}
	}
	var s string
	if ok {
		if s, err = r.toStr(name); err != nil {
			return Value{}, err
		}
	} else {
		s = fmt.Sprint(uint64(r.cur.ident))
	}
	if err := r.fileWrite(file, s+":\n"); err != nil {
		return Value{}, err
	}
	r.displayExc(file, value, tb)
	if _, err := r.callMethod(file, "flush"); err != nil {
		return Value{}, err
	}
	return None, nil
}

// fileWrite is PyFile_WriteString: file.write(s).
func (r *Runtime) fileWrite(file Value, s string) error {
	sv, err := r.newStr(s)
	if err != nil {
		return err
	}
	_, err = r.callMethod(file, "write", sv)
	return err
}

// displayExc is _PyErr_Display: value's report, with tb as its traceback when it has none, written
// to file, which is then flushed. A report that cannot be written is lost.
func (r *Runtime) displayExc(file, value, tb Value) {
	text := fmt.Sprintf("TypeError: print_exception(): Exception expected for value, %s found\n", r.typeName(value))
	if value.Kind == model.KExc {
		if c, err := r.tbClass(tbTraceback); err == nil && r.classOf(tb) == c && r.excField(mem.Ref(value.Payload), excTracebackF).Kind == model.KNone {
			r.setExcField(mem.Ref(value.Payload), excTracebackF, tb)
		}
		var sb strings.Builder
		r.formatExc(&sb, value, nil, map[Value]bool{})
		text = sb.String()
	}
	r.fileWrite(file, text)
	r.callMethod(file, "flush")
}

func init() { lazyInits = append(lazyInits, lazyInit98) }

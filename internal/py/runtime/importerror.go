package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// ImportError as CPython's Objects/exceptions.c makes it (docs/56 §7.55): ImportError(*args,
// name=None, path=None, name_from=None) keeps msg (its one argument), name, path and name_from in a
// private entry, and str() is msg when there is one.

const pkImportError = "\x00PyImportError"

var impFields = []string{"msg", "name", "path", "name_from"}

func isImportErrorType(id int) bool { return excFamilyOf(id)&famImport != 0 }

// impInit sets an ImportError's fields from its arguments and keywords, which come in call order.
// As ImportError_init's "|$OOO:ImportError" parse, more keywords than it takes is the error, then
// the first one it does not take, both naming ImportError whatever the subclass.
func (r *Runtime) impInit(e Value, id int, args []Value, kwn []string, kwv []Value) error {
	fields := []Value{None, None, None, None}
	if len(args) == 1 {
		fields[0] = args[0]
	}
	if err := checkKwOnly("ImportError", impFields[1:], kwn); err != nil {
		return err
	}
	for j, k := range kwn {
		fields[1+indexOf(impFields[1:], k)] = kwv[j]
	}
	return r.setImpFields(e, fields)
}

// checkKwOnly is the keyword half of PyArg_ParseTupleAndKeywords for a "|$O...:fn" format taking
// only the keywords names: the count first, then the first keyword in call order not among them.
func checkKwOnly(fn string, names, kwn []string) error {
	if len(kwn) > len(names) {
		s := "s"
		if len(names) == 1 {
			s = ""
		}
		return raise("TypeError", "%s() takes at most %d keyword argument%s (%d given)", fn, len(names), s, len(kwn))
	}
	for _, k := range kwn {
		if indexOf(names, k) < 0 {
			return raise("TypeError", "'%s' is an invalid keyword argument for %s()", k, fn)
		}
	}
	return nil
}

func (r *Runtime) setImpFields(e Value, fields []Value) error {
	t, err := r.newTuple(fields)
	if err != nil {
		return err
	}
	ref := mem.Ref(e[1])
	if cell, off, ok := r.privateEntry(ref, pkImportError); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, value.FromPair(t))
		return nil
	}
	k, err := r.internKey(pkImportError)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, value.FromPair(t), value.PropPrivate|value.PropWritable)
}

func (r *Runtime) impFieldsOf(e Value) []Value {
	if cell, off, ok := r.privateEntry(mem.Ref(e[1]), pkImportError); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off).Pair())
	}
	return nil
}

func (r *Runtime) impAttr(e Value, name string) (Value, bool) {
	i := indexOf(impFields, name)
	if i < 0 || !isImportErrorType(r.excType(mem.Ref(e[1]))) {
		return Value{}, false
	}
	if fs := r.impFieldsOf(e); fs != nil {
		return fs[i], true
	}
	return None, true
}

func (r *Runtime) setImpAttr(e Value, name string, v Value) (bool, error) {
	i := indexOf(impFields, name)
	if i < 0 || !isImportErrorType(r.excType(mem.Ref(e[1]))) {
		return false, nil
	}
	fs := r.impFieldsOf(e)
	if fs == nil {
		fs = []Value{None, None, None, None}
	}
	fs[i] = v
	return true, r.setImpFields(e, fs)
}

// impStr is str() of an ImportError with a msg, ok false otherwise.
func (r *Runtime) impStr(e Value) (string, bool) {
	fs := r.impFieldsOf(e)
	if fs == nil || fs[0][0] == model.KNone {
		return "", false
	}
	s, err := r.toStr(fs[0])
	if err != nil {
		return r.repr(fs[0]), true
	}
	return s, true
}

// importErr is ImportError (or a subclass) with its message and the module name it is about
// (None for "").
func (r *Runtime) importErr(typ, msg, module string) error {
	return r.importErrAt(typ, msg, module, "")
}

// importErrPath is ImportError about module whose file is path.
func (r *Runtime) importErrPath(msg, module, path string) error {
	return r.importErrAt("ImportError", msg, module, path)
}

// importErrAt is importErr with the path it is about (None for "").
func (r *Runtime) importErrAt(typ, msg, module, path string) error {
	m, err := r.newStr(msg)
	if err != nil {
		return err
	}
	n := None
	if module != "" {
		if n, err = r.newStr(module); err != nil {
			return err
		}
	}
	id := typeIDs[typ]
	e, err := r.newExc(id, []Value{m})
	if err != nil {
		return err
	}
	p := None
	if path != "" {
		if p, err = r.newStr(path); err != nil {
			return err
		}
	}
	if err := r.impInit(e, id, []Value{m}, []string{"name", "path"}, []Value{n, p}); err != nil {
		return err
	}
	return r.excError(e)
}

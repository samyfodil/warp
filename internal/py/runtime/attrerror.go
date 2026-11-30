package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// AttributeError and NameError as CPython 3.12 makes them: AttributeError(*args, name=None,
// obj=None) and NameError(*args, name=None) keep name (and obj) in a private entry. A failed
// attribute lookup or name sets them on the error it raises, for the suggestions a traceback
// offers (set_attribute_error_context, format_exc_check_arg).

const pkNameError = "\x00PyNameError"

// nameFields are exception type id's fields: name and obj for an AttributeError, name for a
// NameError; what the error message's function is called.
func nameFields(id int) ([]string, string) {
	switch {
	case isSubtype(id, typeIDs["AttributeError"]):
		return []string{"name", "obj"}, "AttributeError"
	case isSubtype(id, typeIDs["NameError"]):
		return []string{"name"}, "NameError"
	}
	return nil, ""
}

// nameInit is AttributeError_init's and NameError_init's keywords, in call order (checkKwOnly): the
// fields not given are unset.
func (r *Runtime) nameInit(e Value, id int, kwn []string, kwv []Value) error {
	fields, fn := nameFields(id)
	if err := checkKwOnly(fn, fields, kwn); err != nil {
		return err
	}
	vals := []Value{None, None}
	for j, k := range kwn {
		vals[indexOf(fields, k)] = kwv[j]
	}
	return r.setNameFields(e, vals)
}

func (r *Runtime) setNameFields(e Value, vals []Value) error {
	t, err := r.newTuple(vals)
	if err != nil {
		return err
	}
	ref := mem.Ref(e[1])
	if cell, off, ok := r.privateEntry(ref, pkNameError); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, value.FromPair(t))
		return nil
	}
	k, err := r.internKey(pkNameError)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, value.FromPair(t), value.PropPrivate|value.PropWritable)
}

func (r *Runtime) nameFieldsOf(e Value) []Value {
	if cell, off, ok := r.privateEntry(mem.Ref(e[1]), pkNameError); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off).Pair())
	}
	return []Value{None, None}
}

// nameAttr is an AttributeError's name or obj, a NameError's name; ok false for another attribute.
func (r *Runtime) nameAttr(e Value, name string) (Value, bool) {
	fields, _ := nameFields(r.excType(mem.Ref(e[1])))
	i := indexOf(fields, name)
	if i < 0 {
		return Value{}, false
	}
	return r.nameFieldsOf(e)[i], true
}

// setNameAttr assigns (or, with v None, deletes) one of nameAttr's fields.
func (r *Runtime) setNameAttr(e Value, name string, v Value) (bool, error) {
	fields, _ := nameFields(r.excType(mem.Ref(e[1])))
	i := indexOf(fields, name)
	if i < 0 {
		return false, nil
	}
	vals := append([]Value(nil), r.nameFieldsOf(e)...)
	vals[i] = v
	return true, r.setNameFields(e, vals)
}

// nameError is the NameError a name that is not bound raises, carrying the name.
func nameError(name, format string) error {
	return &PyError{Type: "NameError", Msg: format, attrName: name}
}

// attrErrorContext is set_attribute_error_context: an AttributeError from looking up name on obj
// gets them as its name and obj, unless it has either already.
func (r *Runtime) attrErrorContext(err error, obj Value, name string) {
	pe, ok := err.(*PyError)
	if !ok {
		return
	}
	if pe.Exc[0] != model.KExc {
		if id, ok := typeIDs[pe.Type]; ok && isSubtype(id, typeIDs["AttributeError"]) && pe.attrName == "" {
			pe.attrName, pe.attrObj = name, obj
		}
		return
	}
	id := r.excType(mem.Ref(pe.Exc[1]))
	if !isSubtype(id, typeIDs["AttributeError"]) {
		return
	}
	if fs := r.nameFieldsOf(pe.Exc); fs[0][0] != model.KNone || fs[1][0] != model.KNone {
		return
	}
	s, err := r.attrNameStr(name)
	if err != nil {
		return
	}
	r.setNameFields(pe.Exc, []Value{s, obj})
}

// nameFieldsOK reports whether exception type id has nameFields.
func nameFieldsOK(id int) bool {
	fields, _ := nameFields(id)
	return fields != nil
}

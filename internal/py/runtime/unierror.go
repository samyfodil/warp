package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// UnicodeEncodeError, UnicodeDecodeError and UnicodeTranslateError as CPython's
// Objects/exceptions.c makes them (docs/56 §7.51): the constructor checks its arguments and keeps
// encoding, object, start, end and reason in a private entry, which the attributes read and write
// and str() formats.

const pkUnicodeError = "\x00PyUnicodeError"

var uniFields = []string{"encoding", "object", "start", "end", "reason"}

// uniKind is "encode", "decode" or "translate" for a Unicode error type, "" for any other.
func uniKind(id int) string {
	switch f := excFamilyOf(id); {
	case f&famEncode != 0:
		return "encode"
	case f&famDecode != 0:
		return "decode"
	case f&famTranslate != 0:
		return "translate"
	}
	return ""
}

// uniInit checks a Unicode error's arguments and sets its fields from them.
func (r *Runtime) uniInit(e Value, id int, args []Value) error {
	kind := uniKind(id)
	want := 5
	if kind == "translate" {
		want = 4
	}
	if len(args) != want {
		return raise("TypeError", "function takes exactly %d arguments (%d given)", want, len(args))
	}
	fields := make([]Value, 5)
	at := 0
	fields[0] = None
	if kind != "translate" {
		if r.unwrap(args[0]).Kind != value.KindString {
			return raise("TypeError", "argument 1 must be str, not %s", r.typeName(args[0]))
		}
		fields[0], at = r.unwrap(args[0]), 1
	}
	obj := args[at]
	if kind == "decode" {
		if !isBytesLike(obj) && obj.Kind != model.KMemView && !r.isBuffer(obj) {
			return raise("TypeError", "a bytes-like object is required, not '%s'", r.typeName(obj))
		}
		if obj.Kind != model.KBytes {
			s, err := r.bytesArg(obj)
			if err != nil {
				return err
			}
			b, err := r.newBytes(s)
			if err != nil {
				return err
			}
			obj = b
		}
	} else if obj = r.unwrap(obj); obj.Kind != value.KindString {
		return raise("TypeError", "argument %d must be str, not %s", at+1, r.typeName(args[at]))
	}
	fields[1] = obj
	for k := 0; k < 2; k++ {
		n, err := r.clinicSsize(args[at+1+k])
		if err != nil {
			return err
		}
		if fields[2+k], err = r.newBigInt64(int64(n)); err != nil {
			return err
		}
	}
	if reason := args[at+3]; r.unwrap(reason).Kind != value.KindString {
		return raise("TypeError", "argument %d must be str, not %s", at+4, r.typeName(reason))
	}
	fields[4] = r.unwrap(args[at+3])
	return r.setUniFields(e, fields)
}

func (r *Runtime) setUniFields(e Value, fields []Value) error {
	t, err := r.newTuple(fields)
	if err != nil {
		return err
	}
	ref := mem.Ref(e.Payload)
	if cell, off, ok := r.privateEntry(ref, pkUnicodeError); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, t)
		return nil
	}
	k, err := r.internKey(pkUnicodeError)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, t, value.PropPrivate|value.PropWritable)
}

func (r *Runtime) uniFieldsOf(e Value) []Value {
	if cell, off, ok := r.privateEntry(mem.Ref(e.Payload), pkUnicodeError); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off))
	}
	return nil
}

// uniAttr reads one of a Unicode error's fields.
func (r *Runtime) uniAttr(e Value, name string) (Value, bool, error) {
	i := indexOf(uniFields, name)
	if i < 0 || uniKind(r.excType(mem.Ref(e.Payload))) == "" {
		return Value{}, false, nil
	}
	fs := r.uniFieldsOf(e)
	if fs == nil {
		return Value{}, true, raise("AttributeError", "%s attribute not set", name)
	}
	return fs[i], true, nil
}

// setUniAttr writes one of a Unicode error's fields.
func (r *Runtime) setUniAttr(e Value, name string, v Value) (bool, error) {
	i := indexOf(uniFields, name)
	if i < 0 || uniKind(r.excType(mem.Ref(e.Payload))) == "" {
		return false, nil
	}
	if (name == "start" || name == "end") && !isIntLike(v) {
		return true, raise("TypeError", "an integer is required")
	}
	fs := r.uniFieldsOf(e)
	if fs == nil {
		fs = []Value{None, None, Int(0), Int(0), None}
	}
	fs[i] = v
	return true, r.setUniFields(e, fs)
}

// uniStr is str() of a Unicode error with its fields set, ok false for one without.
func (r *Runtime) uniStr(e Value) (string, bool) {
	kind := uniKind(r.excType(mem.Ref(e.Payload)))
	fs := r.uniFieldsOf(e)
	if kind == "" {
		return "", false
	}
	if fs == nil {
		return "", true
	}
	str := func(v Value) string {
		s, err := r.toStr(v)
		if err != nil {
			return r.repr(v)
		}
		return s
	}
	obj, reason := fs[1], str(fs[4])
	start, end := int64(fs[2].Payload), int64(fs[3].Payload)
	prefix := "'" + str(fs[0]) + "' codec can't " + kind
	if kind == "translate" {
		prefix = "can't translate"
	}
	switch {
	case kind == "decode" && obj.Kind == model.KBytes && end == start+1 && start >= 0 && start < int64(len(r.bytesOf(obj))):
		return fmt.Sprintf("%s byte 0x%02x in position %d: %s", prefix, r.bytesOf(obj)[start], start, reason), true
	case kind != "decode" && obj.Kind == value.KindString && end == start+1 && start >= 0:
		if rs := runes(r.m.ReadString(mem.Ref(obj.Payload))); start < int64(len(rs)) {
			return fmt.Sprintf("%s character %s in position %d: %s", prefix, charRepr(rs[start]), start, reason), true
		}
	}
	noun := " characters"
	if kind == "decode" {
		noun = " bytes"
	}
	return fmt.Sprintf("%s%s in position %d-%d: %s", prefix, noun, start, end-1, reason), true
}

// codecError is an encode or decode failure the codec functions report before it is a Python
// exception: kind, encoding, the whole object, the range that failed and why.
type codecError struct {
	kind, encoding string
	object         string
	start, end     int
	reason         string
}

func (e *codecError) Error() string { return "codec error: " + e.reason }

// uniErr makes a codecError the Python exception it names.
func (r *Runtime) uniErr(err error) error {
	ce, ok := err.(*codecError)
	if !ok {
		return err
	}
	e, xerr := r.newUniExc(ce)
	if xerr != nil {
		return xerr
	}
	return r.excError(e)
}

func (r *Runtime) newUniExc(ce *codecError) (Value, error) {
	enc, err := r.newStr(ce.encoding)
	if err != nil {
		return Value{}, err
	}
	var obj Value
	if ce.kind == "decode" {
		obj, err = r.newBytes(ce.object)
	} else {
		obj, err = r.newStr(ce.object)
	}
	if err != nil {
		return Value{}, err
	}
	reason, err := r.newStr(ce.reason)
	if err != nil {
		return Value{}, err
	}
	args := []Value{enc, obj, Int(int64(ce.start)), Int(int64(ce.end)), reason}
	name := "UnicodeEncodeError"
	switch ce.kind {
	case "decode":
		name = "UnicodeDecodeError"
	case "translate":
		name, args = "UnicodeTranslateError", args[1:]
	}
	r.hold(args...)
	return r.newExc(typeIDs[name], args)
}

package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Struct sequences, CPython's structseq (sys.version_info, os.stat_result): a tuple subclass whose
// fields are read-only member descriptors over its items (a member whose index is -1-i reads item i
// of the tuple the instance carries), with CPython's constructor and repr. A sequence field may be
// unnamed (stat_result's integer times); fields past the sequence (stat_result's float times) are
// named only, kept in the instance's slot storage. A runtime makes each type once, with CPython's
// docs (structseq_data.go); none can be subclassed.

// structSeqInfo is what CPython says of a struct sequence type: its __doc__, its fields', and
// whether it has no tp_new.
type structSeqInfo struct {
	doc           string
	hasDoc, noNew bool
	fields        map[string]string
}

var structSeqNew, structSeqRepr int

func structSeqMethods() {
	structSeqNew = len(builtins)
	builtins = append(builtins, builtin{name: "__new__", owner: ownerType, fn: func(r *Runtime, args []Value) (Value, error) {
		if len(args) < 2 {
			return Value{}, raise("TypeError", "structseq() missing required argument 'sequence' (pos 1)")
		}
		cls := args[0]
		xs, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		d := r.clsDict(mem.Ref(cls.Payload))
		nseq, _ := r.dictGetStr(d, "n_sequence_fields")
		nall, _ := r.dictGetStr(d, "n_fields")
		ns, na := int(nseq.Payload), int(nall.Payload)
		switch {
		case ns == na && len(xs) != ns:
			return Value{}, raise("TypeError", "%s() takes a %d-sequence (%d-sequence given)", r.tpName(cls), ns, len(xs))
		case len(xs) < ns:
			return Value{}, raise("TypeError", "%s() takes an at least %d-sequence (%d-sequence given)", r.tpName(cls), ns, len(xs))
		case len(xs) > na:
			return Value{}, raise("TypeError", "%s() takes an at most %d-sequence (%d-sequence given)", r.tpName(cls), na, len(xs))
		}
		items := append([]Value(nil), xs...)
		extra := r.structSeqExtra[uint64(cls.Payload)]
		for i := len(items); i < na; i++ {
			v := None
			if len(args) > 2 && args[2].Kind == model.KDict {
				if x, ok := r.dictGetStr(mem.Ref(args[2].Payload), extra[i-ns]); ok {
					v = x
				}
			}
			items = append(items, v)
		}
		return r.newStructSeq(cls, items)
	}})
	structSeqRepr = len(builtins)
	builtins = append(builtins, builtin{name: "__repr__", owner: ownerType, fn: func(r *Runtime, args []Value) (Value, error) {
		obj := args[0]
		cls := r.classOf(obj)
		items := r.tupleItems(r.instBase(mem.Ref(obj.Payload)))
		var sb strings.Builder
		name := r.className(cls)
		if mod, ok := r.dictGetStr(r.clsDict(mem.Ref(cls.Payload)), "__module__"); ok && mod.Kind == value.KindString && r.m.ReadString(mem.Ref(mod.Payload)) != "builtins" {
			name = r.m.ReadString(mem.Ref(mod.Payload)) + "." + name
		}
		sb.WriteString(name + "(")
		for i, f := range r.structSeqNames[uint64(cls.Payload)] {
			if i > 0 {
				sb.WriteString(", ")
			}
			s, err := r.toRepr(items[i])
			if err != nil {
				return Value{}, err
			}
			sb.WriteString(f + "=" + s)
		}
		sb.WriteString(")")
		return r.newStr(sb.String())
	}})
}

// structSeqType is the struct sequence type module.name with the given fields, made at first use.
func (r *Runtime) structSeqType(module, name string, fields []string) (Value, error) {
	return r.structSeqTypeEx(module, name, fields, nil)
}

// structSeqTypeEx is structSeqType with unnamed sequence fields ("" in seq) and named-only fields
// past the sequence (extra).
func (r *Runtime) structSeqTypeEx(module, name string, seq, extra []string) (Value, error) {
	key := module + "." + name
	if t, ok := r.structSeqs[key]; ok {
		return t, nil
	}
	nameV, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	bases, err := r.newTuple([]Value{typeValue(tyTuple)})
	if err != nil {
		return Value{}, err
	}
	ns, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	cls, err := r.makeClass(nameV, bases, ns)
	if err != nil {
		return Value{}, err
	}
	if err := r.markNative(cls); err != nil {
		return Value{}, err
	}
	if r.structSeqs == nil {
		r.structSeqs, r.structSeqNames, r.structSeqExtra = map[string]Value{}, map[uint64][]string{}, map[uint64][]string{}
	}
	r.forever(cls)
	r.structSeqs[key] = cls
	d := r.clsDict(mem.Ref(cls.Payload))
	var match []Value
	var reprNames []string
	unnamed, next := 0, 0
	for i, f := range seq {
		if f == "" {
			// Its repr shows the name of the next named-only field, as CPython's does.
			reprNames = append(reprNames, extra[next])
			next++
			unnamed++
			continue
		}
		reprNames = append(reprNames, f)
		fv, err := r.newStr(f)
		if err != nil {
			return Value{}, err
		}
		match = append(match, fv)
		m, err := r.newDesc(descMember, fv, cls, rawInt(int64(-1-i)))
		if err != nil {
			return Value{}, err
		}
		if err := r.structSeqFieldDoc(key, f, m); err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(d, f, m); err != nil {
			return Value{}, err
		}
	}
	for j, f := range extra {
		fv, err := r.newStr(f)
		if err != nil {
			return Value{}, err
		}
		m, err := r.newDesc(descMember, fv, cls, rawInt(int64(j)))
		if err != nil {
			return Value{}, err
		}
		if err := r.structSeqFieldDoc(key, f, m); err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(d, f, m); err != nil {
			return Value{}, err
		}
	}
	if len(extra) > 0 {
		k, err := r.internKey(pkSlotCount)
		if err != nil {
			return Value{}, err
		}
		if err := r.heap.AppendProp(uint32(cls.Payload), k, rawInt(int64(len(extra))), value.PropPrivate|value.PropWritable); err != nil {
			return Value{}, err
		}
	}
	r.structSeqNames[uint64(cls.Payload)], r.structSeqExtra[uint64(cls.Payload)] = reprNames, extra
	mt, err := r.newTuple(match)
	if err != nil {
		return Value{}, err
	}
	mod, err := r.newStr(module)
	if err != nil {
		return Value{}, err
	}
	for _, kv := range []struct {
		k string
		v Value
	}{{"__module__", mod}, {"__match_args__", mt}, {"n_fields", Int(int64(len(seq) + len(extra)))},
		{"n_sequence_fields", Int(int64(len(seq)))}, {"n_unnamed_fields", Int(int64(unnamed))},
		{"__new__", Value{Kind: model.KBuiltin, Payload: uint64(structSeqNew)}}, {"__repr__", Value{Kind: model.KBuiltin, Payload: uint64(structSeqRepr)}}} {
		if err := r.dictSetStr(d, kv.k, kv.v); err != nil {
			return Value{}, err
		}
	}
	info := cpythonStructSeqs[key]
	if info.hasDoc {
		doc, err := r.newStr(info.doc)
		if err != nil {
			return Value{}, err
		}
		if err := r.dictSetStr(d, "__doc__", doc); err != nil {
			return Value{}, err
		}
	}
	if info.noNew {
		if err := r.structSeqNoNew(cls); err != nil {
			return Value{}, err
		}
	}
	r.markFinal(cls, r.tpName(cls))
	return cls, nil
}

// structSeqFieldDoc gives member m, field f of struct sequence type key, the doc CPython gives it.
func (r *Runtime) structSeqFieldDoc(key, f string, m Value) error {
	doc, ok := cpythonStructSeqs[key].fields[f]
	if !ok {
		return nil
	}
	dv, err := r.newStr(doc)
	if err != nil {
		return err
	}
	r.setField(mem.Ref(m.Payload), descDocF, dv)
	return nil
}

// structSeqNoNew makes struct sequence type cls one without a tp_new: no __new__ of its own, and
// calling it raises "cannot create".
func (r *Runtime) structSeqNoNew(cls Value) error {
	k, err := r.newStr("__new__")
	if err != nil {
		return err
	}
	if _, err := r.dictDelete(r.clsDict(mem.Ref(cls.Payload)), k); err != nil {
		return err
	}
	r.markNoNew(cls)
	return nil
}

// newStructSeq is an instance of struct sequence type cls holding items: its sequence, then its
// named-only fields.
func (r *Runtime) newStructSeq(cls Value, items []Value) (Value, error) {
	n := len(items) - len(r.structSeqExtra[uint64(cls.Payload)])
	t, err := r.newTuple(items[:n])
	if err != nil {
		return Value{}, err
	}
	inst, err := r.newInstance(cls, t)
	if err != nil || n == len(items) {
		return inst, err
	}
	e, err := r.slotsCell(inst, true)
	if err != nil {
		return Value{}, err
	}
	for i, v := range items[n:] {
		r.setElem(e, i, v)
	}
	return inst, nil
}

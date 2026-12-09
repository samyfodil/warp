package bytecode

import (
	"encoding/binary"
	"hash"
	"hash/fnv"
	"io"
	"reflect"

	"github.com/samyfodil/warp/internal/value"
)

// Fingerprint is a 64-bit hash of everything defined in this package, and in value, that gives a
// serialized Artifact its meaning, so that two builds with the same fingerprint read each other's
// bytecode the same way:
//
//   - the opcode set: every number, mnemonic and operand form;
//   - the encoding: the instruction size, how EncodeInto and TargetAt lay operands and a branch target
//     into the eight bytes, and the constants and well-known names the compiler and the VM share;
//   - the tables bytecode operands index: the builtin-fold rows, the method-guard rows, the array-method
//     ids, the push-table intrinsic ids, the import phases, the env roles and attribute bits;
//   - the value kinds, which constants carry and OpNullishTest masks;
//   - the Go shape of Artifact, which is also its wire layout, since warpfile encodes the fields by walking
//     the type (reflect.go there);
//   - generation, the compiler's hand-bumped counter for what no table shows (Generation, generation.go).
//
// A row's prose (the fp:"-" fields) is left out. The result does not depend on GOARCH, GOOS or the process.
func Fingerprint(generation uint64) uint64 {
	w := &fpWriter{h: fnv.New64a()}

	w.str("generation")
	w.num(generation)

	w.str("encoding")
	w.c("InstrSize", InstrSize)
	w.c("MaxTarget", MaxTarget)
	w.c("MaxFunc", MaxFunc)
	w.c("MaxArrayReserve", MaxArrayReserve)
	w.c("UnassignedOp", uint64(UnassignedOp))
	w.c("ArgUnmapped", uint64(ArgUnmapped))
	w.c("SetEnvVarEnv", uint64(SetEnvVarEnv))
	w.str(PrivateFieldInitKey)
	w.str(ImportNameSource)
	w.layout()

	w.str("ops")
	for n := range NumOps {
		if info, ok := ops[Op(n)]; ok {
			w.num(uint64(n))
			w.str(info.name)
			w.num(uint64(info.form))
			w.num(uint64(Op(n).Lang()))
		}
	}

	w.str("fold rows")
	w.value(reflect.ValueOf(foldRows))
	w.str("method guard rows")
	w.value(reflect.ValueOf(methodGuardRows))
	w.str("array methods")
	w.c("ArrayMethodForEach", uint64(ArrayMethodForEach))
	w.c("ArrayMethodReduce", uint64(ArrayMethodReduce))
	w.c("ArrayMethodMap", uint64(ArrayMethodMap))
	w.c("ArrayMethodFind", uint64(ArrayMethodFind))
	w.c("ArrayMethodFilter", uint64(ArrayMethodFilter))
	w.c("ArrayMethodSome", uint64(ArrayMethodSome))
	w.c("ArrayMethodEvery", uint64(ArrayMethodEvery))
	w.c("ArrayMethodFindIndex", uint64(ArrayMethodFindIndex))
	w.c("NumArrayMethods", uint64(NumArrayMethods))
	w.value(reflect.ValueOf(ArrayMethodNames))

	w.str("phases and envs")
	w.c("PhaseEvaluation", uint64(PhaseEvaluation))
	w.c("PhaseSource", uint64(PhaseSource))
	w.c("PhaseDefer", uint64(PhaseDefer))
	w.c("PhaseEvaluationTrigger", uint64(PhaseEvaluationTrigger))
	w.c("EnvNone", uint64(EnvNone))
	w.c("EnvResolved", uint64(EnvResolved))
	w.c("EnvExpose", uint64(EnvExpose))
	w.c("EnvAttrKindMask", uint64(EnvAttrKindMask))
	w.c("EnvAttrMutable", uint64(EnvAttrMutable))
	w.c("EnvAttrDeletable", uint64(EnvAttrDeletable))
	w.c("EnvAttrFnName", uint64(EnvAttrFnName))
	w.c("EnvDeclarative", uint64(value.EnvDeclarative))
	w.c("EnvFunction", uint64(value.EnvFunction))
	w.c("EnvObject", uint64(value.EnvObject))
	w.c("EnvGlobal", uint64(value.EnvGlobal))

	w.str("value kinds")
	w.c("KindNumber", value.KindNumber)
	w.c("KindBool", value.KindBool)
	w.c("KindString", value.KindString)
	w.c("KindUndefined", value.KindUndefined)
	w.c("KindNull", value.KindNull)
	w.c("KindStringConst", value.KindStringConst)
	w.c("KindObject", value.KindObject)
	w.c("KindFunction", value.KindFunction)
	w.c("KindMissing", value.KindMissing)
	w.c("KindSymbol", value.KindSymbol)
	w.c("KindBigInt", value.KindBigInt)
	w.c("KindBigIntConst", value.KindBigIntConst)
	w.c("KindBox", value.KindBox)
	w.c("KindElemDesc", value.KindElemDesc)
	w.c("KindEnv", value.KindEnv)
	w.c("KindSmi", value.KindSmi)
	// Sized to cover every kind, so a kind appended past KindSmi moves it.
	w.c("TypeofSlots", value.TypeofSlots)
	w.value(reflect.ValueOf(value.TypeNames()))

	w.str("intrinsic ids")
	w.c("PushMethodID", value.PushMethodID)
	w.c("PushArrayProtoID", value.PushArrayProtoID)
	w.c("PushObjectProtoID", value.PushObjectProtoID)
	w.c("CharCodeAtMethodID", value.CharCodeAtMethodID)
	w.c("ApplyMethodID", value.ApplyMethodID)
	w.c("ArrayCtorID", value.ArrayCtorID)
	w.c("PushTableSlots", value.PushTableSlots)

	w.str("artifact")
	w.shape(reflect.TypeFor[Artifact](), map[reflect.Type]bool{})

	return w.h.Sum64()
}

// fpWriter feeds Fingerprint's hash a self-delimiting stream: numbers are varints and strings carry
// their length, so no two different inputs write the same bytes.
type fpWriter struct {
	h   hash.Hash64
	buf [binary.MaxVarintLen64]byte
}

func (w *fpWriter) num(n uint64) { w.h.Write(w.buf[:binary.PutUvarint(w.buf[:], n)]) }

func (w *fpWriter) str(s string) {
	w.num(uint64(len(s)))
	io.WriteString(w.h, s)
}

// c writes a named constant, so a rename or a removal changes the hash as a new value does.
func (w *fpWriter) c(name string, v uint64) {
	w.str(name)
	w.num(v)
}

// layout writes what the encoding functions do with a probe instruction and a probe jump, so a change
// to where an operand sits in the eight bytes, or to how a target is split, moves the fingerprint
// although no table or type did.
func (w *fpWriter) layout() {
	var in [InstrSize]byte
	EncodeInto(in[:], Op(0x5a), 0x1234, 0x5678, 0x9abc)
	w.num(uint64(len(in)))
	w.h.Write(in[:])
	op, a, b, c := DecodeAt(in[:], 0)
	w.num(uint64(op))
	w.num(uint64(a))
	w.num(uint64(b))
	w.num(uint64(c))

	var e Emitter
	e.EmitJump(OpJump, 0x123456, 0x789a, 0xbcde)
	w.num(uint64(len(e.Code())))
	w.h.Write(e.Code())
	w.num(uint64(TargetAt(e.Code(), 0)))
}

// value writes v field by field. A struct field tagged fp:"-" is skipped.
func (w *fpWriter) value(v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			w.num(1)
		} else {
			w.num(0)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		w.num(uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		w.num(v.Uint())
	case reflect.String:
		w.str(v.String())
	case reflect.Slice, reflect.Array:
		w.num(uint64(v.Len()))
		for i := range v.Len() {
			w.value(v.Index(i))
		}
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if t.Field(i).Tag.Get("fp") == "-" {
				continue
			}
			w.str(t.Field(i).Name)
			w.value(v.Field(i))
		}
	default:
		panic("bytecode: cannot fingerprint " + v.Type().String())
	}
}

// shape writes the layout of t: kinds, field names and order, and element types. Names count because
// warpfile encodes a struct positionally, so two fields of one type swapping places changes what the
// bytes mean. A struct met a second time is written as a back-reference, which keeps a recursive type finite.
func (w *fpWriter) shape(t reflect.Type, seen map[reflect.Type]bool) {
	w.num(uint64(t.Kind()))
	switch t.Kind() {
	case reflect.Struct:
		if seen[t] {
			w.str("again")
			return
		}
		seen[t] = true
		w.num(uint64(t.NumField()))
		for i := range t.NumField() {
			w.str(t.Field(i).Name)
			w.shape(t.Field(i).Type, seen)
		}
	case reflect.Slice, reflect.Pointer:
		w.shape(t.Elem(), seen)
	case reflect.Array:
		w.num(uint64(t.Len()))
		w.shape(t.Elem(), seen)
	case reflect.Map:
		w.shape(t.Key(), seen)
		w.shape(t.Elem(), seen)
	}
}

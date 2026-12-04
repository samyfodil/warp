package bytecode

import (
	"encoding/binary"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// fuzzArtifact reads data as a language bit, a frame size and the instructions of a one-function
// artifact with small pools, so that most operands a fuzzer writes are out of range.
func fuzzArtifact(data []byte) *Artifact {
	if len(data) < 2+InstrSize {
		return nil
	}
	lang := LangJS
	if data[0]&1 != 0 {
		lang = LangPy
	}
	regs := 1 + int(data[1]%12)
	body := data[2:]
	body = body[:len(body)/InstrSize*InstrSize]
	a := &Artifact{Lang: lang, Code: append([]byte(nil), body...),
		Constants: []value.Value{value.Number(1), {Kind: value.KindStringConst}},
		Strings:   []string{"x", "y"},
		Funcs:     []FuncProto{{NumRegs: uint16(regs), Length: uint32(len(body))}}}
	if lang == LangPy {
		a.Constants = []value.Value{{Kind: value.KindNull}, {Kind: value.KindStringConst}}
		a.PyFuncs = []PyFunc{{}}
	}
	return a
}

// acceptedOperandsInRange is Verify's contract for the operands whose bound is a pool or the body,
// stated without Verify's tables: it reports the first operand of an accepted artifact outside its bound.
func acceptedOperandsInRange(a *Artifact) (string, bool) {
	fn := a.Funcs[0]
	for pc := int(fn.Entry); pc < int(fn.Entry+fn.Length); pc += InstrSize {
		op, x, y, z := DecodeAt(a.Code, pc)
		kinds, ok := OperandKinds(a.Lang, op)
		if !ok {
			return "op " + op.String() + " has no operand table entry", false
		}
		fields := [3]int{int(x), int(y), int(z)}
		if op.WideFunc() {
			fields[1] = FuncAt(a.Code, pc)
		}
		for i, k := range kinds {
			switch k {
			case OperandConst:
				if fields[i] >= len(a.Constants) {
					return "constant of " + op.String(), false
				}
			case OperandString:
				if fields[i] >= len(a.Strings) {
					return "string of " + op.String(), false
				}
			case OperandFunc:
				if fields[i] >= len(a.Funcs) {
					return "function of " + op.String(), false
				}
			case OperandUpval:
				return "upvalue of " + op.String(), false
			case OperandTarget:
				if TargetAt(a.Code, pc) >= int(fn.Length) {
					return "target of " + op.String(), false
				}
			}
		}
	}
	return "", true
}

// FuzzVerify checks that Verify never panics on an artifact built from arbitrary instruction bytes,
// and that one it accepts keeps its pool and branch operands in range.
func FuzzVerify(f *testing.F) {
	seed := func(lang byte, regs byte, ins ...[4]uint16) {
		buf := []byte{lang, regs}
		for _, in := range ins {
			var w [InstrSize]byte
			for i, v := range in {
				binary.LittleEndian.PutUint16(w[2*i:], v)
			}
			buf = append(buf, w[:]...)
		}
		f.Add(buf)
	}
	ret := [4]uint16{uint16(OpReturn), 0, 0, 0}
	for _, lang := range []byte{0, 1} {
		seed(lang, 3, ret)
		seed(lang, 3, [4]uint16{uint16(OpLoadConst), 0, 9, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpLoadConst), 20, 0, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpJump), 40, 0, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpMakeFunc), 0, 9, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpGetUpval), 0, 0, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpGetGlobal), 0, 9, 0}, ret)
		seed(lang, 3, [4]uint16{uint16(OpCall), 0, 1, 40}, ret)
		seed(lang, 3, [4]uint16{uint16(OpTypeofIs), 0, 0, 9}, ret)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		a := fuzzArtifact(data)
		if a == nil || Verify(a) != nil {
			return
		}
		if what, ok := acceptedOperandsInRange(a); !ok {
			t.Fatalf("Verify accepted an operand out of range: %s", what)
		}
	})
}

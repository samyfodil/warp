package bytecode_test

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/value"
)

// fuzzArtifact reads data as a language bit, a frame size and the instructions of a one-function
// artifact with small pools, so that most operands a fuzzer writes are out of range.
func fuzzArtifact(data []byte) *bytecode.Artifact {
	if len(data) < 2+bytecode.InstrSize {
		return nil
	}
	lang := bytecode.LangJS
	if data[0]&1 != 0 {
		lang = bytecode.LangPy
	}
	regs := 1 + int(data[1]%12)
	body := data[2:]
	body = body[:len(body)/bytecode.InstrSize*bytecode.InstrSize]
	a := &bytecode.Artifact{Lang: lang, Code: append([]byte(nil), body...),
		Constants: []value.Value{value.Number(1), {Kind: value.KindStringConst}},
		Strings:   []string{"x", "y"},
		Funcs:     []bytecode.FuncProto{{NumRegs: uint16(regs), Length: uint32(len(body))}}}
	if lang == bytecode.LangPy {
		a.Constants = []value.Value{{Kind: value.KindNull}, {Kind: value.KindStringConst}}
		a.PyFuncs = []bytecode.PyFunc{{}}
	}
	return a
}

// rowBounds is the table each row operand indexes.
var rowBounds = map[bytecode.Op]int{
	bytecode.OpArrayMethodGuard: int(bytecode.NumArrayMethods),
	bytecode.OpIntrinsicIs:      value.PushTableSlots,
	bytecode.OpMethodGuard:      bytecode.NumMethodGuards,
	bytecode.OpBuiltinFold:      bytecode.NumBuiltinFolds,
}

// acceptedOperandsInRange is Verify's contract for an accepted artifact, stated without Verify's
// tables: it reports the first operand outside its bound. Pool, site, shape and row operands are
// checked against the artifact and the tables they index; registers against the frame, as liveness
// models what each instruction reads and writes. A liveness panic on an accepted artifact is
// reported too: the tiers run liveness on what Verify lets through.
func acceptedOperandsInRange(a *bytecode.Artifact) (what string, ok bool) {
	fn := &a.Funcs[0]
	for pc := int(fn.Entry); pc < int(fn.Entry+fn.Length); pc += bytecode.InstrSize {
		op, x, y, z := bytecode.DecodeAt(a.Code, pc)
		kinds, known := bytecode.OperandKinds(a.Lang, op)
		if !known {
			return "op " + op.String() + " has no operand table entry", false
		}
		fields := [3]int{int(x), int(y), int(z)}
		if op.WideFunc() {
			fields[1] = bytecode.FuncAt(a.Code, pc)
		}
		for i, k := range kinds {
			v := fields[i]
			in := true
			switch k {
			case bytecode.OperandConst:
				in = v < len(a.Constants)
			case bytecode.OperandName:
				if a.Lang == bytecode.LangPy {
					in = v < len(a.Strings)
				} else {
					in = v < len(a.Constants) && a.Constants[v].Kind == value.KindStringConst
				}
			case bytecode.OperandString:
				in = v < len(a.Strings)
			case bytecode.OperandFunc:
				in = v < len(a.Funcs)
			case bytecode.OperandUpval:
				in = v < len(fn.Upvalues)
			case bytecode.OperandTarget:
				in = bytecode.TargetAt(a.Code, pc) < int(fn.Length)
			case bytecode.OperandTemplate:
				in = v < len(a.Templates)
			case bytecode.OperandConcat:
				in = v < len(a.Concats)
			case bytecode.OperandEnvShape:
				in = v < len(a.EnvShapes)
			case bytecode.OperandRow:
				bound, stated := rowBounds[op]
				if !stated {
					return "no table stated for the row of " + op.String(), false
				}
				in = v < bound
			}
			if !in {
				return fmt.Sprintf("%v operand %d of %v", k, v, op), false
			}
		}
		if what, ok := registersInFrame(a, fn, (pc-int(fn.Entry))/bytecode.InstrSize, op, x, y, z); !ok {
			return what, false
		}
	}
	return "", true
}

// registersInFrame checks the registers liveness says instruction ip touches are in fn's frame.
func registersInFrame(a *bytecode.Artifact, fn *bytecode.FuncProto, ip int, op bytecode.Op, x, y, z uint16) (what string, ok bool) {
	defer func() {
		if p := recover(); p != nil {
			what, ok = fmt.Sprintf("liveness panicked on %v %d %d %d: %v", op, x, y, z, p), false
		}
	}()
	out := -1
	check := func(r uint16) {
		if int(r) >= int(fn.NumRegs) && out < 0 {
			out = int(r)
		}
	}
	liveness.Effects(a, fn, ip, op, x, y, z, check, check)
	if out >= 0 {
		return fmt.Sprintf("register %d of %v %d %d %d outside the frame of %d", out, op, x, y, z, fn.NumRegs), false
	}
	return "", true
}

// FuzzVerify checks that Verify never panics on an artifact built from arbitrary instruction bytes,
// and that one it accepts keeps every operand in range.
func FuzzVerify(f *testing.F) {
	seed := func(lang byte, regs byte, ins ...[4]uint16) {
		buf := []byte{lang, regs}
		for _, in := range ins {
			var w [bytecode.InstrSize]byte
			for i, v := range in {
				binary.LittleEndian.PutUint16(w[2*i:], v)
			}
			buf = append(buf, w[:]...)
		}
		f.Add(buf)
	}
	op := func(o bytecode.Op, a, b, c uint16) [4]uint16 { return [4]uint16{uint16(o), a, b, c} }
	ret := op(bytecode.OpReturn, 0, 0, 0)
	for _, lang := range []byte{0, 1} {
		seed(lang, 3, ret)
		seed(lang, 3, op(bytecode.OpLoadConst, 0, 9, 0), ret)
		seed(lang, 3, op(bytecode.OpLoadConst, 20, 0, 0), ret)
		seed(lang, 3, op(bytecode.OpJump, 40, 0, 0), ret)
		seed(lang, 3, op(bytecode.OpMakeFunc, 0, 9, 0), ret)
		seed(lang, 3, op(bytecode.OpGetUpval, 0, 0, 0), ret)
		seed(lang, 3, op(bytecode.OpGetGlobal, 0, 9, 0), ret)
		seed(lang, 3, op(bytecode.OpCall, 0, 1, 40), ret)
		seed(lang, 3, op(bytecode.OpTypeofIs, 0, 0, 9), ret)
	}
	seed(0, 3, op(bytecode.OpGetProp, 0, 1, 0), ret)
	seed(0, 3, op(bytecode.OpTemplateObject, 0, 0, 0), ret)
	seed(0, 3, op(bytecode.OpConcatTemplate, 0, 0, 0), ret)
	seed(0, 3, op(bytecode.OpPushBlockEnv, 0, 0, 0), ret)
	seed(0, 5, op(bytecode.OpBuiltinFold, 0, 1, 40), ret)
	seed(0, 5, op(bytecode.OpMathMax, 0, 1, 0), ret)
	seed(0, 5, op(bytecode.OpNewArray, 0, 1, 9), ret)
	seed(1, 5, op(bytecode.OpPyCall, 0, 1, 9), ret)
	seed(1, 5, op(bytecode.OpPyBuildDict, 0, 1, 2), ret)
	seed(1, 5, op(bytecode.OpPyGetAttr, 0, 1, 7), ret)
	seed(1, 5, op(bytecode.OpPyUnpackEx, 0, 3, 3), ret)
	f.Fuzz(func(t *testing.T, data []byte) {
		a := fuzzArtifact(data)
		if a == nil || bytecode.Verify(a) != nil {
			return
		}
		if what, ok := acceptedOperandsInRange(a); !ok {
			t.Fatalf("Verify accepted an operand out of range: %s", what)
		}
	})
}

package bytecode

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestOperandTableCoversEveryOpcode(t *testing.T) {
	var perKind [numOperandKinds]int
	total, ranged, implicit := 0, 0, 0
	for op := range ops {
		if op == OpPySpecCheck || op == OpPyRebase || op == OpPySpecKind {
			continue
		}
		s := specs[op]
		if s == nil {
			t.Errorf("%v has no operand table entry", op)
			continue
		}
		total++
		seen := map[Operand]bool{}
		for _, k := range s.kinds {
			if k != OperandNone && !seen[k] {
				seen[k] = true
				perKind[k]++
			}
		}
		r, im := false, false
		for _, sp := range s.regs {
			r = r || sp.n0 != 1 || sp.nA|sp.nB|sp.nC != 0
			im = im || sp.off != 0
		}
		if r {
			ranged++
		}
		if im {
			implicit++
		}
	}
	var rows []string
	for k := OperandReg; k < numOperandKinds; k++ {
		rows = append(rows, fmt.Sprintf("%-9s %d", k, perKind[k]))
	}
	t.Logf("%d ops; ops with an operand of each kind:\n%s\nregister ranges: %d ops; registers past an operand: %d ops",
		total, strings.Join(rows, "\n"), ranged, implicit)
}

// TestVerifyRejectsBadOperands checks that one out-of-range operand or header field of each kind is
// refused.
func TestVerifyRejectsBadOperands(t *testing.T) {
	build := func(edit func(code []byte, art *Artifact)) *Artifact {
		code := make([]byte, 4*InstrSize)
		EncodeInto(code[0:], OpLoadConst, 0, 0, 0)
		EncodeInto(code[8:], OpAdd, 1, 0, 0)
		EncodeInto(code[16:], OpJumpIfTrue, 3, 1, 0)
		EncodeInto(code[24:], OpReturn, 1, 0, 0)
		art := &Artifact{Lang: LangJS, Code: code, Constants: []value.Value{value.Number(1)},
			Funcs: []FuncProto{{NumRegs: 2, Length: uint32(len(code))}}}
		if edit != nil {
			edit(code, art)
		}
		return art
	}
	if err := Verify(build(nil)); err != nil {
		t.Fatalf("the well-formed artifact: %v", err)
	}
	for name, edit := range map[string]func([]byte, *Artifact){
		"register":      func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpAdd, 2, 0, 0) },
		"constant":      func(c []byte, _ *Artifact) { EncodeInto(c[0:], OpLoadConst, 0, 1, 0) },
		"target":        func(c []byte, _ *Artifact) { EncodeInto(c[16:], OpJumpIfTrue, 4, 1, 0) },
		"call range":    func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpCall, 0, 0, 1) },
		"function":      func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpMakeFunc, 0, 1, 0) },
		"name":          func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpGetGlobal, 0, 0, 0) },
		"falls off":     func(c []byte, _ *Artifact) { EncodeInto(c[24:], OpMov, 1, 0, 0) },
		"body":          func(_ []byte, a *Artifact) { a.Funcs[0].Length += InstrSize },
		"upvalue":       func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpGetUpval, 0, 0, 0) },
		"python op":     func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpPyAdd, 0, 0, 0) },
		"string const":  func(_ []byte, a *Artifact) { a.Constants[0] = value.StringConst(0) },
		"arguments reg": func(_ []byte, a *Artifact) { a.Funcs[0].UsesArguments, a.Funcs[0].ArgumentsReg = true, 2 },
		"params":        func(_ []byte, a *Artifact) { a.Funcs[0].NumParams = 3 },
		"row":           func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpMethodGuard, 0, 0, NumMethodGuards) },
		"env shape":     func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpPushBlockEnv, 0, 0, 0) },
		"string":        func(c []byte, _ *Artifact) { EncodeInto(c[8:], OpTypeofIs, 0, 0, 0) },
	} {
		if err := Verify(build(edit)); err == nil {
			t.Errorf("%s: Verify accepted the mutant", name)
		}
	}
}

// TestVerifyRejectsBadPythonNames checks a Python name operand outside the string pool is refused:
// the pool a Python name indexes is the artifact's strings, not its constants.
func TestVerifyRejectsBadPythonNames(t *testing.T) {
	build := func(name uint16) *Artifact {
		code := make([]byte, 2*InstrSize)
		EncodeInto(code[0:], OpPyImport, 0, name, 0)
		EncodeInto(code[8:], OpReturn, 0, 0, 0)
		return &Artifact{Lang: LangPy, Code: code, Constants: []value.Value{value.Null, value.Null}, Strings: []string{"x"},
			Funcs:   []FuncProto{{NumRegs: 1, Length: uint32(len(code))}},
			PyFuncs: []PyFunc{{}}}
	}
	if err := Verify(build(0)); err != nil {
		t.Fatalf("a name in the pool: %v", err)
	}
	if err := Verify(build(1)); err == nil {
		t.Fatal("Verify accepted a name past the string pool")
	}
}

// TestVerifyKeepsTheClosureRegister checks that no instruction of a Python function with free
// variables may overwrite the register holding its cells.
func TestVerifyKeepsTheClosureRegister(t *testing.T) {
	build := func(dst uint16) *Artifact {
		code := make([]byte, 4*InstrSize)
		EncodeInto(code[0:], OpReturn, 0, 0, 0)
		EncodeInto(code[8:], OpLoadConst, dst, 0, 0)
		EncodeInto(code[16:], OpGetUpval, 0, 0, 0)
		EncodeInto(code[24:], OpReturn, 0, 0, 0)
		return &Artifact{Lang: LangPy, Code: code, Constants: []value.Value{value.Null}, Strings: []string{"x"},
			Funcs: []FuncProto{{NumRegs: 1, Length: InstrSize},
				{Entry: InstrSize, NumRegs: 2, Length: 3 * InstrSize, Upvalues: []UpvalSource{{Index: 0}}}},
			PyFuncs: []PyFunc{{}, {Frees: 1, ClosureReg: 1}}}
	}
	if err := Verify(build(0)); err != nil {
		t.Fatalf("a write to another register: %v", err)
	}
	if err := Verify(build(1)); err == nil {
		t.Fatal("Verify accepted a write to the closure register")
	}
}

// TestInstrFastMatchesFull holds instr's common-case path to instrFull: for every op of each
// language and operands at and past each pool's bound, both accept or both refuse.
func TestInstrFastMatchesFull(t *testing.T) {
	vals := []uint16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 15, 16, 17, 100, 65535}
	for _, lang := range []Lang{LangJS, LangPy} {
		art := &Artifact{
			Lang:      lang,
			Code:      make([]byte, 4*InstrSize),
			Constants: []value.Value{{Kind: value.KindStringConst}, {Kind: value.KindNumber}, {Kind: value.KindStringConst}},
			Strings:   []string{"a", "b", "c", "d"},
			Templates: []TemplateSite{{}},
			Concats:   []ConcatSite{{SegConsts: []uint16{0, 2}}},
			EnvShapes: []EnvShape{{}},
		}
		art.Funcs = []FuncProto{{Length: 4 * InstrSize, NumRegs: 8}, {}, {}}
		if lang == LangPy {
			art.PyFuncs = make([]PyFunc, len(art.Funcs))
		}
		checked := 0
		for op, s := range langSpecs[lang] {
			if s == nil {
				continue
			}
			for _, fixed := range []int{-1, 5} {
				v := &verifier{art: art, fn: &art.Funcs[0], upvals: 2, fixed: fixed}
				v.limits()
				for _, a := range vals {
					for _, b := range vals {
						for _, c := range vals {
							EncodeInto(art.Code, Op(op), a, b, c)
							f := [3]int{int(a), int(b), int(c)}
							fast := v.instr(s, Op(op), 0, f) == nil
							if full := v.instrFull(s, Op(op), 0, f) == nil; fast != full {
								t.Fatalf("%v %v(%d, %d, %d) fixed %d: fast path %v, full check %v", lang, Op(op), a, b, c, fixed, fast, full)
							}
							checked++
						}
					}
				}
			}
		}
		t.Logf("%v: %d instructions", lang, checked)
	}
}

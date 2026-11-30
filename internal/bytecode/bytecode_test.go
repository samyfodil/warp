package bytecode

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ── encode / decode ────────────────────────────────────────────────────────────

func TestWordsMatchDecode(t *testing.T) {
	code := make([]byte, 4*InstrSize)
	for i, target := range []int{0, 1, 70000, MaxTarget} {
		w := code[i*InstrSize : (i+1)*InstrSize]
		w[0], w[1] = byte(OpJump), byte(OpJump>>8)
		encodeTarget(w, target)
		w[4], w[5], w[6], w[7] = 0x34, 0x12, 0x78, 0x56
	}
	for i, w := range Words(code) {
		op, a, b, c := DecodeAt(code, i*InstrSize)
		if WordOp(w) != op || uint16(w>>16) != a || uint16(w>>32) != b || uint16(w>>48) != c {
			t.Errorf("instruction %d: word fields %v %x %x %x, DecodeAt %v %x %x %x", i, WordOp(w), uint16(w>>16), uint16(w>>32), uint16(w>>48), op, a, b, c)
		}
		if got, want := WordTarget(w), TargetAt(code, i*InstrSize)/InstrSize; got != want {
			t.Errorf("instruction %d: WordTarget %d, TargetAt %d", i, got, want)
		}
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	cases := []struct {
		op      Op
		a, b, c uint16
	}{
		{OpNop, 0, 0, 0},
		{OpLoadConst, 3, 7, 0},
		{OpAdd, 2, 0, 1},
		{OpNeg, 5, 5, 0},
		{OpReturn, 0, 0, 0},
		{OpMod, 0xABCD, 0x1234, 0x00FF},
		{OpReturn, 0xFFFF, 0xFFFF, 0xFFFF}, // max operands
	}
	for _, tc := range cases {
		var buf [InstrSize]byte
		EncodeInto(buf[:], tc.op, tc.a, tc.b, tc.c)
		op, a, b, c := DecodeAt(buf[:], 0)
		if op != tc.op || a != tc.a || b != tc.b || c != tc.c {
			t.Errorf("roundtrip %v(%d,%d,%d) -> %v(%d,%d,%d)",
				tc.op, tc.a, tc.b, tc.c, op, a, b, c)
		}
	}
}

func TestEncodingLayout(t *testing.T) {
	// LOADCONST r3, k7 must be the exact bytes [01 00 03 00 07 00 00 00].
	var buf [InstrSize]byte
	EncodeInto(buf[:], OpLoadConst, 3, 7, 0)
	want := [InstrSize]byte{0x01, 0x00, 0x03, 0x00, 0x07, 0x00, 0x00, 0x00}
	if buf != want {
		t.Fatalf("LOADCONST r3,k7 encoded as %v, want %v", buf, want)
	}
}

// ── Emitter ──────────────────────────────────────────────────────────────────

func TestEmitterIndicesAndLen(t *testing.T) {
	var e Emitter
	if e.Len() != 0 {
		t.Fatalf("fresh emitter Len = %d, want 0", e.Len())
	}
	i0 := e.Emit(OpLoadConst, 0, 0, 0)
	i1 := e.Emit(OpNeg, 0, 0, 0)
	i2 := e.Emit(OpReturn, 0, 0, 0)
	if i0 != 0 || i1 != 1 || i2 != 2 {
		t.Fatalf("emit indices = %d,%d,%d, want 0,1,2", i0, i1, i2)
	}
	if e.Len() != 3 || len(e.Code()) != 3*InstrSize {
		t.Fatalf("Len=%d codeLen=%d, want 3 and %d", e.Len(), len(e.Code()), 3*InstrSize)
	}
}

// TestJumpTargetEncoding pins the branch-target encoding a function larger than 64 KB depends on.
//
// A branch target counts instructions, with its high 8 bits in byte 1, which EncodeInto zeroes and
// only EmitJump/PatchTarget write; TargetAt returns it as a byte offset, the unit the VM's pc and
// the lowerer's basic blocks use.
func TestJumpTargetEncoding(t *testing.T) {
	cases := []struct {
		name   string
		target int // an instruction index
	}{
		{"zero", 0},
		{"small", 3},
		{"last that fits operand A", 0xFFFF},
		{"first needing byte 1", 0x10000},
		{"past the old byte-offset ceiling", 8192},
		{"max", MaxTarget},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Both writers must agree: EmitJump stamps a known target, PatchTarget backpatches one.
			var e Emitter
			e.EmitJump(OpJump, tc.target, 0, 0)
			j := e.Emit(OpJumpIfTrue, 0, 9, 0)
			e.PatchTarget(j, tc.target)
			want := tc.target * InstrSize
			for i, off := range []int{0, InstrSize} {
				if got := TargetAt(e.Code(), off); got != want {
					t.Errorf("instr %d: TargetAt = %d, want %d", i, got, want)
				}
			}
			// Operands B/C survive a backpatch, and PatchOp rewrites ONLY the opcode — a retracted
			// instruction that still carries a wide target must not lose its high byte.
			if op, _, b, c := DecodeAt(e.Code(), InstrSize); op != OpJumpIfTrue || b != 9 || c != 0 {
				t.Errorf("backpatch clobbered the instruction: %v(_, %d, %d)", op, b, c)
			}
			e.PatchOp(j, OpJumpIfFalse)
			if op, _, b, _ := DecodeAt(e.Code(), InstrSize); op != OpJumpIfFalse || b != 9 {
				t.Errorf("PatchOp changed more than the opcode: %v(_, %d, _)", op, b)
			}
			if got := TargetAt(e.Code(), InstrSize); got != want {
				t.Errorf("PatchOp lost the target: %d, want %d", got, want)
			}
		})
	}
	// An op that takes no target keeps the target bits clear, so nothing else can be read as a wide
	// target.
	var buf [InstrSize]byte
	EncodeInto(buf[:], OpAdd, 0xFFFF, 0xFFFF, 0xFFFF)
	if buf[1] != 0 {
		t.Errorf("EncodeInto left byte 1 = %d on a non-branch, want 0", buf[1])
	}

	// The opcode and the target's high bits share the first word: an opcode above 0xFF (the Python
	// range, docs/56) and the widest target must not bleed into each other in either order.
	var w Emitter
	j := w.Emit(OpJump, 0, 0, 0)
	w.PatchTarget(j, MaxTarget)
	w.PatchOp(j, Op(OpMask-1))
	if op, _, _, _ := DecodeAt(w.Code(), 0); op != Op(OpMask-1) {
		t.Errorf("PatchOp to %d decodes as %d", OpMask-1, op)
	}
	if got := TargetAt(w.Code(), 0); got != MaxTarget*InstrSize {
		t.Errorf("a wide opcode cost the target: %d, want %d", got, MaxTarget*InstrSize)
	}
	w.PatchTarget(j, 0)
	if op, _, _, _ := DecodeAt(w.Code(), 0); op != Op(OpMask-1) {
		t.Errorf("PatchTarget changed the opcode to %d", op)
	}

	// The disassembler renders a target as an instruction index, so `@N` names the line
	// numbered N in the same dump.
	var d Emitter
	d.Emit(OpJumpIfFalse, 0, 0, 0)
	d.Emit(OpJump, 0, 0, 0)
	d.Emit(OpReturn, 0, 0, 0)
	d.PatchTarget(0, 2)
	d.PatchTarget(1, 2)
	code := d.Code()
	want := "func <main>/0 (regs=1):\n" +
		"  0000  JUMPIFFALSE r0, @2\n" +
		"  0001  JUMP        @2\n" +
		"  0002  RETURN      r0\n"
	art := &Artifact{Code: code, Funcs: []FuncProto{{Name: "<main>", NumRegs: 1, Length: uint32(len(code))}}}
	if got := Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// ── Op.String ─────────────────────────────────────────────────────────────────

func TestOpString(t *testing.T) {
	if got := OpAdd.String(); got != "ADD" {
		t.Fatalf("OpAdd.String() = %q, want ADD", got)
	}
	// unassignedOp, not a literal: the assertion needs an id with no `ops` entry.
	if got := UnassignedOp.String(); got != "Op(1023)" {
		t.Fatalf("unknown opcode String() = %q, want Op(1023)", got)
	}
}

// ── Disassemble golden ─────────────────────────────────────────────────────────

func TestDisassembleGolden(t *testing.T) {
	// Hand-built body for `-5`: load const, negate in place, return.
	var e Emitter
	e.Emit(OpLoadConst, 0, 0, 0)
	e.Emit(OpNeg, 0, 0, 0)
	e.Emit(OpReturn, 0, 0, 0)
	code := e.Code()
	a := &Artifact{
		Code:      code,
		Constants: []value.Value{value.Number(5)},
		Funcs:     []FuncProto{{Name: "<main>", NumParams: 0, NumRegs: 1, Entry: 0, Length: uint32(len(code))}},
	}
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADCONST   r0, k0\n" +
		"  0001  NEG         r0, r0\n" +
		"  0002  RETURN      r0\n"
	if got := Disassemble(a); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// A LOADCONST of a string literal renders the bytes inline as a comment so the
// disassembly is legible despite the constant being an opaque placeholder.
func TestDisassembleStringConst(t *testing.T) {
	var e Emitter
	e.Emit(OpLoadConst, 0, 0, 0)
	e.Emit(OpReturn, 0, 0, 0)
	code := e.Code()
	a := &Artifact{
		Code:      code,
		Constants: []value.Value{value.StringConst(0)},
		Strings:   []string{"hi"},
		Funcs:     []FuncProto{{Name: "<main>", NumRegs: 1, Length: uint32(len(code))}},
	}
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADCONST   r0, k0  ; \"hi\"\n" +
		"  0001  RETURN      r0\n"
	if got := Disassemble(a); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestVerify pins which ops a decoded artifact may contain: core ops and its own language's ops.
func TestVerify(t *testing.T) {
	art := func(lang Lang, ops ...Op) *Artifact {
		var e Emitter
		for _, op := range ops {
			e.Emit(op, 0, 0, 0)
		}
		a := &Artifact{Lang: lang, Code: e.Code(), Constants: []value.Value{value.Number(0)},
			Funcs: []FuncProto{{NumRegs: 1, Length: uint32(len(e.Code()))}}}
		if lang == LangPy {
			a.PyFuncs = make([]PyFunc, 1)
		}
		return a
	}
	for _, c := range []struct {
		name string
		art  *Artifact
		ok   bool
	}{
		{"js", art(LangJS, OpLoadConst, OpAdd, OpReturn), true},
		{"core ops in py", art(LangPy, OpLoadConst, OpMov, OpJump, OpReturn), true},
		{"js op in py", art(LangPy, OpLoadConst, OpAdd, OpReturn), false},
		{"py op in js", art(LangJS, Op(PyBase), OpReturn), false},
		{"unknown op", art(LangJS, UnassignedOp), false},
		{"core language", art(LangCore, OpReturn), false},
	} {
		if err := Verify(c.art); (err == nil) != c.ok {
			t.Errorf("%s: Verify = %v, want ok=%v", c.name, err, c.ok)
		}
	}
	if OpAdd.Lang() != LangJS || OpMov.Lang() != LangCore || Op(PyBase).Lang() != LangPy {
		t.Errorf("Lang: add %v, mov %v, PyBase %v", OpAdd.Lang(), OpMov.Lang(), Op(PyBase).Lang())
	}
}

func TestMakeClosureContextOperand(t *testing.T) {
	for _, tc := range []struct {
		c    uint16
		want string
	}{{0, "r2, fn1"}, {6, "r2, fn1, ctx r5"}} {
		if got := operands(OpMakeClosure, 2, 1, tc.c, 0); got != tc.want {
			t.Errorf("MAKECLOSURE C=%d: %q, want %q", tc.c, got, tc.want)
		}
	}
}

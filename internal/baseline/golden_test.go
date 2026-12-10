//go:build arm64 || amd64

package baseline

import (
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// TestTemplateGolden: every op's template, a function birth of each capture shape and a rotated loop
// test encode as testdata/templates_<arch>.golden says: its code, its handoffs' exit-code offsets and
// its edges.
// ZZ_TEMPLATE_GOLDEN=1 rewrites the file.
func TestTemplateGolden(t *testing.T) {
	u := jitcore.Unit{NameIC: 300, GlobalCache: 301, FnMeta: 302}
	var b strings.Builder
	line := func(name string, tm template, ok bool) {
		if !ok {
			fmt.Fprintf(&b, "%s: none\n", name)
			return
		}
		fmt.Fprintf(&b, "%s: %s exits=%v edges=%v\n", name, hex.EncodeToString(tm.Code), tm.Exits, tm.Edges)
	}
	for op := range bytecode.Op(1024) {
		if strings.HasPrefix(op.String(), "Op(") {
			continue
		}
		tm, ok := emitTemplate(op, 1, 2, 3, 0, 10, u)
		line(op.String(), tm, ok)
	}
	far, farOK := emitTemplate(bytecode.OpGetProp, 1, 2, 600, 0, 10, u)
	line("OpGetProp far name", far, farOK)
	for _, c := range []struct {
		name string
		b    birth
	}{
		{"birth arrow", birth{Flat: 70000}},
		{"birth function", birth{Flat: 7, Lazy: true}},
		{"birth closure", birth{Flat: 8, FnObj: 12, Captures: []bytecode.UpvalSource{
			{FromParentLocal: true, Index: 4}, {Index: 1}, {ByValue: true, Index: 9}}}},
		{"birth closure even", birth{Flat: 9, FnObj: 12, Captures: []bytecode.UpvalSource{
			{FromParentLocal: true, Index: 4}, {FromParentLocal: true, Index: 5}}}},
		{"birth into a context", birth{Flat: 10, FnObj: 12, Context: 4}},
	} {
		tm, ok := emitBirth(1, c.b, u)
		line(c.name, tm, ok)
	}
	for _, c := range []struct {
		name string
		segs []uint16
	}{
		{"concat one", []uint16{4, 5}},
		{"concat seven", []uint16{4, 5, 6, 7, 8, 9, 10, 65535}},
		{"concat eight", []uint16{4, 5, 6, 7, 8, 9, 10, 11, 12}},
	} {
		tm, ok := emitConcat(1, 2, c.segs)
		line(c.name, tm, ok)
	}
	tm := handoffTemplate()
	line("handoff", tm, true)
	for _, op := range []bytecode.Op{bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotGte} {
		tm, ok := emitLoopTest([]loopLoad{{Op: bytecode.OpLoadSmallInt, A: 4, B: 1000}}, op, 2, 4, 10)
		line("loop test "+op.String(), tm, ok)
	}
	for _, c := range []struct {
		name   string
		values []int16
	}{
		{"switch one", []int16{7}},
		{"switch compares", []int16{1, -3, 4095, -4095, 5000, -5000}},
		{"switch table", []int16{0, 1, 2, 3, 5, 2}},
		{"switch table negative", []int16{-2, -1, 0, 1}},
	} {
		tm, ok := emitSwitch(1, 2, c.values)
		line(c.name, tm, ok)
	}
	var tb templateBuf
	tm, ok := tb.StrSwitch(1, 2, []uint16{4, 5, 2000})
	line("string switch", tm, ok)
	// Result forwarding: each consumer reading its operands from the forward registers, and the
	// producers' far forms.
	for op := range bytecode.Op(1024) {
		if strings.HasPrefix(op.String(), "Op(") {
			continue
		}
		var tb templateBuf
		if in := forwardIn(op); in != 0 {
			tm, ok := tb.ForwardTemplate(op, 1, 2, 3, 0, 10, u, in, false, false)
			line(fmt.Sprintf("%s forward in %d", op, in), tm, ok)
		}
		if in := forwardBoolIn(op); in != 0 {
			tm, ok := tb.ForwardTemplate(op, 1, 2, 3, 0, 10, u, in, true, false)
			line(fmt.Sprintf("%s forward Boolean in %d", op, in), tm, ok)
		}
		tm, ok := tb.ForwardTemplate(op, 40, 41, 3, 0, 50, u, 0, false, true)
		if value, boolean, reload := tb.Forwards(); ok && (value || boolean) {
			line(fmt.Sprintf("%s far forward out %v %v reload=%d", op, value, boolean, reload), tm, ok)
		}
	}
	for _, op := range []bytecode.Op{bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse} {
		tm, ok = tb.BoolBranch(op, 3)
		line("Boolean "+op.String(), tm, ok)
	}
	tm, ok = tb.ReturnUndef()
	line("return undefined", tm, ok)
	for _, c := range []struct {
		name string
		op   bytecode.Op
		kc   constOperand
	}{
		{"=== 1", bytecode.OpStrictEq, constOperand{Kind: value.KindNumber, Payload: math.Float64bits(1)}},
		{"!== 0", bytecode.OpJumpIfStrictNeq, constOperand{Kind: value.KindNumber}},
		{"=== NaN", bytecode.OpJumpIfStrictEq, constOperand{Kind: value.KindNumber, Payload: math.Float64bits(math.NaN())}},
		{"!== null", bytecode.OpStrictNeq, constOperand{Kind: value.KindNull}},
		{"=== true", bytecode.OpJumpIfStrictEq, constOperand{Kind: value.KindBool, Payload: 1}},
	} {
		tm, ok = tb.ConstEq(c.op, 1, 2, 3, 2, c.kc)
		line("constant "+c.name, tm, ok)
	}

	path := "testdata/templates_" + runtime.GOARCH + ".golden"
	if os.Getenv("ZZ_TEMPLATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(b.String(), "\n")
	for i, w := range strings.Split(string(want), "\n") {
		if i >= len(got) || got[i] != w {
			g := ""
			if i < len(got) {
				g = got[i]
			}
			t.Fatalf("%s line %d:\n got  %s\n want %s\n(ZZ_TEMPLATE_GOLDEN=1 rewrites it)", path, i+1, g, w)
		}
	}
	if len(got) != len(strings.Split(string(want), "\n")) {
		t.Fatalf("%s: %d lines, want %d", path, len(got), len(strings.Split(string(want), "\n")))
	}
}

// TestLinkEveryOp: a program using a spread of ops links in every function, with every handoff's
// resume the next instruction's code, or the reload at the end of its own, or of its cold part, when
// the next instruction reads its result in the forward registers, and every instruction's offset in
// order.
func TestLinkEveryOp(t *testing.T) {
	for _, src := range []string{
		`function f(a, b) { let s = 0; for (let i = 0; i < a; i++) { s += b[i] | 0; } return s; } f(3, [1, 2, 3])`,
		`class C { constructor(x) { this.x = x; } m() { return this.x; } } function* g() { yield 1; } async function h() { return await 1; } new C(1).m()`,
		`const o = { a: 1, get b() { return 2; } }; function t() { try { throw 1; } catch (e) { return typeof e; } finally { o.a++; } } t()`,
	} {
		art := compileForLink(t, src)
		for fi := range art.Funcs {
			l, err := Link(art, fi, fi)
			if err != nil {
				t.Fatalf("function %d: %v", fi, err)
			}
			for _, h := range l.Handoffs {
				next := l.Offsets[h.SourcePC+1]
				if h.NextOff != next && (h.NextOff <= l.Offsets[h.SourcePC] || h.NextOff >= next) && coldPC(l, h.NextOff) != int32(h.SourcePC) {
					t.Fatalf("function %d: the handoff of instruction %d resumes at %d, not %d", fi, h.SourcePC, h.NextOff, l.Offsets[h.SourcePC+1])
				}
			}
			for i := 1; i < len(l.Offsets); i++ {
				if l.Offsets[i] < l.Offsets[i-1] {
					t.Fatalf("function %d: instruction %d at %d, before %d", fi, i, l.Offsets[i], l.Offsets[i-1])
				}
			}
		}
	}
}

// coldPC is the instruction whose cold part holds offset off of l's code, -1 for none.
func coldPC(l *Linked, off int32) int32 {
	i, _ := slices.BinarySearch(l.ColdOffs, off+1)
	if i == 0 {
		return -1
	}
	return l.ColdPCs[i-1]
}

// TestLinkForwards: a property read whose result the next one reads in the forward registers ends
// with the reload its handoffs come back to, inside its own code.
func TestLinkForwards(t *testing.T) {
	art := compileForLink(t, `function f(o) { var p = o; return p.a.b } f({a: {b: 1}})`)
	l, err := Link(art, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range l.Handoffs {
		if h.NextOff != l.Offsets[h.SourcePC+1] {
			return
		}
	}
	t.Error("no handoff comes back to a reload")
}

// TestLinkSwitchChains: a switch's small-integer case tests link as one template at the chain's first
// instruction, leaving the instructions after it no code of their own; a lone === or !== test of a small
// integer, or a chain of one, keeps its two instructions; a test of a register's value ends a chain, one
// a branch enters past its first instruction (a case of || ?: or ??) is not one, and a chain stops at
// maxSwitchValues tests.
func TestLinkSwitchChains(t *testing.T) {
	art := compileForLink(t, `function f(x) { switch (x) { case 1: return "a"; case 2: return "b"; case 3: return "c"; case 4: return "d"; } return "e"; }
		function g(x) { if (x !== 5) return 1; return 2; }
		function h(x, y) { switch (x) { case 1: return 1; case y: return 2; case 3: return 3; } }
		function i(x) { for (let k = 0; k < 2; k++) { if (x === 1) x = 2; } return x; }
		function or(x, y) { switch (x) { case (y || 1): return "one"; case 2: return "two"; case 3: return "three"; } return "-"; }
		function tern(x, c) { switch (x) { case (c ? 1 : 2): return "c"; case 3: return "three"; case 4: return "four"; } return "-"; }
		function nullish(x, y) { switch (x) { case 1: return "a"; case (y ?? 2): return "b"; case 3: return "c"; } return "-"; }`)
	want := map[string]int{"f": 7, "g": 0, "h": 0, "i": 0, "or": 3, "tern": 3, "nullish": 0}
	for fi, fn := range art.Funcs {
		if w, ok := want[fn.Name]; ok {
			if empty := codeless(t, art, fi); empty != w {
				t.Errorf("%s: %d instructions without code, want %d:\n%s", fn.Name, empty, w, bytecode.Disassemble(art))
			}
		}
	}
	// big's 70001 tests are 18 chains of at most maxSwitchValues.
	art = compileForLink(t, `function big(x) { switch (x) { `+strings.Repeat("case 5000: ", 70000)+`return "hit"; case 7: return "seven"; } return "none"; }`)
	for fi, fn := range art.Funcs {
		if fn.Name == "big" {
			if empty, w := codeless(t, art, fi), 2*70001-18; empty != w {
				t.Errorf("big: %d instructions without code, want %d", empty, w)
			}
		}
	}
}

// TestSwitchChainEnteredInside: a branch to a later test of a chain's, here 6 to 2, ends the chain
// ahead of that test, which starts the next one.
func TestSwitchChainEnteredInside(t *testing.T) {
	ins := []struct {
		op      bytecode.Op
		a, b, c uint16
	}{
		{bytecode.OpLoadSmallInt, 2, 1, 0}, {bytecode.OpJumpIfStrictEq, 8, 1, 2},
		{bytecode.OpLoadSmallInt, 2, 2, 0}, {bytecode.OpJumpIfStrictEq, 8, 1, 2},
		{bytecode.OpLoadSmallInt, 2, 3, 0}, {bytecode.OpJumpIfStrictEq, 8, 1, 2},
		{bytecode.OpJump, 2, 0, 0}, {bytecode.OpReturn, 1, 0, 0}, {bytecode.OpReturn, 2, 0, 0},
	}
	body := make([]byte, len(ins)*bytecode.InstrSize)
	for i, in := range ins {
		bytecode.EncodeInto(body[i*bytecode.InstrSize:], in.op, in.a, in.b, in.c)
	}
	var k Linker
	if end, _, _, _ := k.switchChain(body, 0); end != 2 {
		t.Errorf("the chain at 0 ends at %d, want 2", end)
	}
	if end, _, _, _ := k.switchChain(body, 2); end != 6 || len(k.values) != 2 {
		t.Errorf("the chain at 2 ends at %d with %d values, want 6 and 2", end, len(k.values))
	}
}

// codeless is the number of instructions of art's function fi but NOPs that link to no code.
func codeless(t *testing.T, art *bytecode.Artifact, fi int) int {
	t.Helper()
	l, err := Link(art, fi, fi)
	if err != nil {
		t.Fatal(err)
	}
	fn := art.Funcs[fi]
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	empty := 0
	for i := range len(l.Offsets) - 1 {
		if op, _, _, _ := bytecode.DecodeAt(body, i*bytecode.InstrSize); l.Offsets[i+1] == l.Offsets[i] && op != bytecode.OpNop {
			empty++
		}
	}
	return empty
}

// compileForLink is src's bytecode.
func compileForLink(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	prog, err := parser.Parse("link.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	return art
}

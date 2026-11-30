package runtime

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// loadVM parses and compiles src onto a fresh VM over m, ready to Run. Lets a test seed
// globals via DefineGlobal before running.
func loadVM(t *testing.T, m *mem.Memory, src string) *VM {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	v := New(m)
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load(%q): %v", src, err)
	}
	return v
}

// runThrows compiles and runs src expecting an uncaught throw, returning the thrown value.
func runThrows(t *testing.T, src string) value.Value {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	vm := New(mem.New(1<<20, 1<<16))
	if err := vm.LoadByteCode(art); err != nil {
		t.Fatalf("load(%q): %v", src, err)
	}
	_, err = vm.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("run(%q): err = %v, want a *ThrownError", src, err)
	}
	return te.Value
}

// Named locals: declaration, hoisting to undefined, read, reassignment, and the
// completion value flowing through a var across statements.
func TestRunLocals(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"var x = 5; x", 5},
		{"var x = 2 + 3; x * 2", 10},
		{"var a = 1, b = 2; a + b", 3},
		{"var x = 1; x = x + 1; x", 2},
		{"var x = 1; var y = x + 10; y", 11},
		{";;; var x = 7; x", 7},
		{"var x = 10; { var x2 = x + 1; } x2 + 1", 12}, // function-scoped var visible after the block
		{"if (1 < 2) { var q = 3; } q", 3},             // function-scoped var hoisted out of an if-arm
		{"var a, b = 4; b", 4},                         // a has no initializer (stays undefined), b does
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			wantNumber(t, tc.src, runSrc(t, tc.src), tc.want)
		})
	}
}

// An uninitialized var reads as undefined (a zeroed slot would read as Number(0)).
func TestRunUninitializedVarIsUndefined(t *testing.T) {
	if got := runSrc(t, "var x; x"); got != value.Undefined {
		t.Fatalf(`run("var x; x") = %v, want undefined`, got)
	}
}

// if/else selects the taken arm; an untaken throw never fires.
func TestRunIf(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"var x = 0; if (1 < 2) { x = 5; } x", 5},
		{"var x = 0; if (1 > 2) { x = 5; } x", 0},
		{"var r; if (1 > 2) { r = 1; } else { r = 2; } r", 2},
		{"var r; if (1 < 2) { r = 1; } else { r = 2; } r", 1},
		{"var x = 1; if (x === 5) { throw x; } x", 1},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			wantNumber(t, tc.src, runSrc(t, tc.src), tc.want)
		})
	}
}

// throw unwinds to the runtime carrying the thrown value.
func TestRunThrow(t *testing.T) {
	if got := runThrows(t, "throw 42"); !got.IsNumber() || got.Number() != 42 {
		t.Fatalf(`throw 42: thrown = %v, want 42`, got)
	}
	if got := runThrows(t, "var x = 5; if (x === 5) { throw x + 1; } x"); !got.IsNumber() || got.Number() != 6 {
		t.Fatalf(`conditional throw: thrown = %v, want 6`, got)
	}
}

// The language globals undefined/NaN/Infinity resolve through the global environment.
func TestRunLanguageGlobals(t *testing.T) {
	if got := runSrc(t, "undefined"); got != value.Undefined {
		t.Fatalf(`undefined = %v, want undefined`, got)
	}
	if got := runSrc(t, "NaN"); !got.IsNumber() || !math.IsNaN(got.Number()) {
		t.Fatalf(`NaN = %v, want NaN`, got)
	}
	if got := runSrc(t, "Infinity"); !got.IsNumber() || !math.IsInf(got.Number(), 1) {
		t.Fatalf(`Infinity = %v, want +Inf`, got)
	}
	// Used in an expression, not just bare.
	wantNumber(t, "Infinity - 1", runSrc(t, "Infinity - 1"), math.Inf(1))
	if got := runSrc(t, "NaN === NaN"); got != value.False {
		t.Fatalf(`NaN === NaN = %v, want false`, got)
	}
}

// A host-injected global resolves by name; a string injection round-trips through mem.
func TestRunDefinedGlobal(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "answer + 1")
	if err := v.DefineGlobal("answer", value.Number(42)); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, "answer + 1", got, 43)

	// A string global concatenates (the injected ref must live in mem).
	m2 := mem.New(1<<20, 1<<16)
	ref, err := m2.AllocString(value.TagString, "hi", 2)
	if err != nil {
		t.Fatalf("alloc: %v", err)
	}
	v2 := loadVM(t, m2, `greeting + "!"`)
	if err := v2.DefineGlobal("greeting", value.NewString(ref)); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	got, err = v2.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !got.IsString() || m2.ReadString(got.Ref()) != "hi!" {
		t.Fatalf(`greeting + "!" = %v, want "hi!"`, got)
	}
}

// Sloppy-mode assignment to an undeclared name creates a global, readable thereafter.
func TestRunGlobalAssignRoundTrip(t *testing.T) {
	wantNumber(t, "g = 5; g + 1", runSrc(t, "g = 5; g + 1"), 6)
}

// Globals live in the global object and are indexed by the same property machinery as
// object literals — including the extension chain when there are more than DirectProps of
// them. Define enough to spill past the direct block, then read the last one.
func TestRunManyGlobals(t *testing.T) {
	n := value.DirectProps + 5 // forces an extension block on the global object
	m := mem.New(1<<20, 1<<16)
	src := fmt.Sprintf("g%d", n-1)
	v := loadVM(t, m, src)
	for i := range n {
		if err := v.DefineGlobal(fmt.Sprintf("g%d", i), value.Number(float64(i))); err != nil {
			t.Fatalf("DefineGlobal: %v", err)
		}
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	wantNumber(t, src, got, float64(n-1))
}

// Reading an unbound global throws a ReferenceError.
func TestRunUnboundGlobalThrows(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, "missing + 1")
	_, err := v.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("run: err = %v, want *ThrownError", err)
	}
	if !te.Value.IsString() {
		t.Fatalf("thrown = %v, want a string", te.Value)
	}
	if s := m.ReadString(te.Value.Ref()); s != "ReferenceError: missing is not defined" {
		t.Fatalf("thrown message = %q", s)
	}
}

// A GETGLOBAL whose name index is past the Strings pool is malformed bytecode (a crafted
// .warp), not a normal path: it is refused, not mis-resolved.
func TestRunGlobalNameIndexOutOfRange(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	_ = vm.LoadByteCode(oneInstrArtifact(bytecode.OpGetGlobal, 0, 5, 0)) // no Strings → g5 invalid
	if _, err := vm.Run(); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("out-of-range global name: err = %v, want ErrUnknownOpcode", err)
	}

	vm2 := New(mem.New(1<<20, 1<<16))
	_ = vm2.LoadByteCode(oneInstrArtifact(bytecode.OpSetGlobal, 5, 0, 0)) // name index g5 invalid
	if _, err := vm2.Run(); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("out-of-range setglobal name: err = %v, want ErrUnknownOpcode", err)
	}
}

// A thrown string survives the frame unwind: it lives in the heap region, not the popped
// stack frame, so the ref the caller reads is still valid.
func TestRunThrowStringSurvivesUnwind(t *testing.T) {
	prog, err := parser.Parse("test.js", `throw "boom" + "!"`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(1<<20, 1<<16)
	vm := New(m)
	if err := vm.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	_, err = vm.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("run: err = %v, want *ThrownError", err)
	}
	if !te.Value.IsString() {
		t.Fatalf("thrown = %v, want a string", te.Value)
	}
	if s := m.ReadString(te.Value.Ref()); s != "boom!" {
		t.Fatalf("thrown string = %q, want %q", s, "boom!")
	}
}

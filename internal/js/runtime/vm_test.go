package runtime

import (
	"errors"
	"math"
	"math/rand"
	"strconv"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// ── helpers ──────────────────────────────────────────────────────────────────

// runSrc drives the full cold path — parser → compiler → vm — and returns the
// program's result, failing the test on any error along the way.
func runSrc(t *testing.T, src string) value.Value {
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
	got, err := vm.Run()
	if err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	return got
}

// wantNumber asserts v is the number want.
func wantNumber(t *testing.T, src string, v value.Value, want float64) {
	t.Helper()
	if !v.IsNumber() {
		t.Fatalf("run(%q) = %v, want number %v", src, v, want)
	}
	if v.Number() != want {
		t.Fatalf("run(%q) = %v, want %v", src, v.Number(), want)
	}
}

// ── numeric results ──────────────────────────────────────────────────────────

func TestRunNumeric(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"1", 1},
		{"-5", -5},
		{"1 + 2 * 3", 7},  // precedence + register reuse
		{"10 - 4 / 2", 8}, // sub + div
		{"7 % 3", 1},      // modulo
		{"2 + 2", 4},      // constant dedup still computes correctly
		{"1; 2 + 3", 5},   // multi-statement: last expression is the result
	}
	for _, tc := range cases {
		wantNumber(t, tc.src, runSrc(t, tc.src), tc.want)
	}
}

// ── pure-value operators (bytecode dispatch) ─────────────────────────────────

func TestRunOperatorsNumbers(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"5 & 3", 1}, {"5 | 2", 7}, {"5 ^ 1", 4}, {"~5", -6},
		{"1 << 30", 1073741824}, {"-8 >> 1", -4}, {"-1 >>> 0", 4294967295},
		{"2 ** 10", 1024}, {"2 ** -1", 0.5},
		{`+"3"`, 3}, {"+true", 1}, {"+null", 0},
		{"1 + (2 < 3)", 2},             // a boolean coerces to a number under +
		{"3 & 1.9", 1},                 // ToInt32 truncates operands
		{"(1 << 31) | 0", -2147483648}, // overflow wraps signed
	}
	for _, c := range cases {
		wantNumber(t, c.src, runSrc(t, c.src), c.want)
	}
}

func TestRunOperatorsBooleans(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		{"1 < 2", true}, {"2 < 1", false}, {"2 <= 2", true}, {"3 > 1", true}, {"1 >= 2", false},
		{"1 == 1", true}, {"1 != 2", true}, {"1 === 1", true}, {"1 !== 2", true},
		{`1 === "1"`, false}, {`1 == "1"`, true}, {"0 == false", true}, {"1 == true", true},
		{"null == void 0", true}, {"null === void 0", false}, {"null == 0", false},
		{"0/0 === 0/0", false}, // NaN !== NaN
		{"!0", true}, {"!1", false}, {`!""`, true}, {`!"x"`, false}, {"!true", false},
		{"true === true", true}, {"true === false", false},
		{`"a" < "b"`, true}, {`"b" < "a"`, false}, {`"ab" <= "ab"`, true},
	}
	for _, c := range cases {
		got, want := runSrc(t, c.src), value.Bool(c.want)
		if got != want {
			t.Errorf("run(%q) = %v, want %v", c.src, got, want)
		}
	}
}

// TestRunOperatorsAcrossTiers requires each lowered program to give the bit-identical value on the bytecode VM, the emulator and native. `**` has no native encoder, so wantNative is false for it.
func TestRunOperatorsAcrossTiers(t *testing.T) {
	cases := []struct {
		src        string
		wantNative bool
	}{
		{"5 & 3", true}, {"5 | 2", true}, {"5 ^ 1", true}, {"~5", true},
		{"1 << 4", true}, {"-8 >> 1", true}, {"-1 >>> 0", true}, {"(1 << 31) | 0", true},
		{"100 << 30", true}, {"-2147483648 >> 0", true}, {"4294967296 & 7", true},
		{"+true", true},
		{"1 < 2", true}, {"2 < 1", true}, {"3 >= 2", true}, {"2 <= 2", true},
		{"1 == 1", true}, {"2 !== 3", true}, {"1.5 === 1.5", true}, {"5 > 5", true},
		{"0/0 < 1", true}, {"0/0 == 0/0", true}, {"0/0 !== 0/0", true}, // NaN comparisons
		{"(1 < 2) + 5", true}, // a boolean result flows into +
		{"3 & 1.9", true},     // ToInt32 truncation
		// equality across types — lowered (constant fold / coerce + feq), all native
		{"true === true", true}, {"true === false", true}, {"true !== false", true},
		{"1 === \"x\"", true}, {"1 !== \"x\"", true}, // strict, diff types → constant
		{"1 == true", true}, {"0 == false", true}, {"2 == true", true}, // abstract num/bool
		{"1 == \"1\"", true}, {"2 == \"3\"", true}, {"1 == \"abc\"", true}, // abstract num/string (ToNumber service)
		{"1 === \"1\"", true}, // strict diff types → false even though "1"→1
		// string content equality — lowered to OpStrEq (hand-rolled native loop)
		{"\"abc\" === \"abc\"", true}, {"\"abc\" === \"abd\"", true}, // same len, byte compare
		{"\"abc\" === \"ab\"", true}, {"\"\" === \"\"", true}, // length mismatch / empty
		{"\"abc\" !== \"abc\"", true}, {"\"abc\" !== \"abd\"", true}, // inverted
		{"\"x\" == \"x\"", true}, {"\"x\" != \"y\"", true}, // abstract over strings
		{"\"a\" + \"b\" === \"ab\"", true}, {"\"a\" + \"b\" === \"ac\"", true}, // distinct refs, same/diff content
		// logical not — number (incl NaN) / bool / string operands, all native
		{"!0", true}, {"!1", true}, {"!5", true}, {"!(0/0)", true},
		{"!true", true}, {"!false", true}, {"!(1 < 2)", true},
		{"!\"\"", true}, {"!\"x\"", true},
		// void → undefined (operand lowered then discarded)
		{"void 0", true}, {"void (1 + 2)", true}, {"void \"x\"", true},
		// string relational — OpStrCmp (lexicographic): byte diff, prefix tiebreak, empty
		{"\"a\" < \"b\"", true}, {"\"b\" < \"a\"", true}, {"\"z\" > \"a\"", true},
		{"\"a\" < \"a\"", true}, {"\"a\" <= \"a\"", true}, {"\"abc\" >= \"abc\"", true},
		{"\"abc\" < \"abd\"", true}, {"\"abd\" > \"abc\"", true},
		{"\"a\" < \"ab\"", true}, {"\"ab\" > \"a\"", true}, {"\"ab\" < \"a\"", true},
		{"\"\" < \"a\"", true}, {"\"a\" > \"\"", true}, {"\"\" <= \"\"", true},
		// pow: native (x87) and bit-exact for these exact powers; general pow is only
		// ULP-close to math.Pow (covered by the codegen tolerance test, not here)
		{"2 ** 10", true}, {"2 ** -1", true}, {"(-2) ** 3", true}, {"10 ** 2", true},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				vm := New(mem.New(1<<20, 1<<16), opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, vm
			}
			bc, _ := run()
			nat, vnat := run(WithNative())

			if vnat.lastRanNative != tc.wantNative {
				t.Fatalf("%q ranNative=%v, want %v", tc.src, vnat.lastRanNative, tc.wantNative)
			}
			if bc != nat {
				t.Fatalf("%q: bytecode=%v native=%v", tc.src, bc, nat)
			}
		})
	}
}

// TestRunControlFlowAcrossTiers checks && || ?? ?: give bit-identical values on all three tiers, including the truthiness edges (NaN and -0 are falsy).
func TestRunControlFlowAcrossTiers(t *testing.T) {
	cases := []struct {
		src        string
		wantNative bool
	}{
		// && / || — number operands (result is the selected operand value)
		{"1 && 2", true}, {"0 && 2", true}, {"5 && 7", true}, {"5 && 0", true},
		{"1 || 2", true}, {"0 || 5", true}, {"0 || 0", true}, {"7 || 9", true},
		// chained (nested diamonds)
		{"1 && 2 && 3", true}, {"0 || 0 || 7", true}, {"1 && 0 && 9", true},
		// boolean conditions (the && / || operands are comparisons)
		{"(1 < 2) && (3 < 4)", true}, {"(2 < 1) && (3 < 4)", true},
		{"(2 < 1) || (3 < 4)", true}, {"(1 < 2) || (4 < 3)", true},
		{"(1 < 2) && (3 < 4) && (5 < 6)", true},
		// ternary
		{"1 < 2 ? 10 : 20", true}, {"2 < 1 ? 10 : 20", true},
		{"1 ? 10 : 20", true}, {"0 ? 10 : 20", true},
		{"(1 < 2) ? 3 + 4 : 5 * 6", true}, {"(2 < 1) ? 3 + 4 : 5 * 6", true},
		// nested ternary in each arm
		{"1 < 2 ? (3 < 4 ? 1 : 2) : 3", true}, {"2 < 1 ? 1 : (3 < 4 ? 2 : 3)", true},
		// ?? — statically folds (a number/boolean is never nullish; void's undefined always is)
		{"1 ?? 5", true}, {"0 ?? 5", true}, {"(1 < 2) ?? 9", true}, {"void 0 ?? 5", true},
		// truthiness edges — NaN and -0 are falsy on every tier
		{"0/0 ? 10 : 20", true}, {"0/0 || 5", true}, {"0/0 && 5", true},
		{"-0 && 5", true}, {"-0 || 5", true}, {"-0 ? 1 : 2", true},
		// longer arm (exercises the rel32 branch distance past rel8)
		{"5 < 6 ? 2 ** 10 : 0", true}, {"3 < 4 ? 1 + 2 * 3 - 4 / 2 : 9", true},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				vm := New(mem.New(1<<20, 1<<16), opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, vm
			}
			bc, _ := run()
			nat, vnat := run(WithNative())

			if vnat.lastRanNative != tc.wantNative {
				t.Fatalf("%q ranNative=%v, want %v", tc.src, vnat.lastRanNative, tc.wantNative)
			}
			if bc != nat {
				t.Fatalf("%q: bytecode=%v native=%v", tc.src, bc, nat)
			}
		})
	}
}

// TestControlFlowLoweringLimits pins the type-merge calibration: diamonds joining number/string or boolean arms must give the identical value on every tier.
func TestControlFlowLoweringLimits(t *testing.T) {
	// number vs string join: lowers via canonicalization.
	t.Run("canonicalized/number-string join", func(t *testing.T) {
		src := "1 < 2 ? 1 : \"s\""
		p := compileProgram(t, src)
		for _, opts := range [][]Option{nil, {WithNative()}} {
			vm := New(mem.New(1<<20, 1<<16), opts...)
			if err := vm.LoadProgram(p); err != nil {
				t.Fatalf("LoadProgram: %v", err)
			}
			got, err := vm.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != value.Number(1) {
				t.Fatalf("%q = %v, want 1", src, got)
			}
		}
	})

	// Boolean-involving joins: a boolean canonicalizes into an rtVal merge from any predecessor; the f64 0.0/1.0 to integer 0/1 payload rewrite is emitted before a sole-successor terminator, or on a trampoline block on each wanting edge of a branch.
	for _, tc := range []struct {
		src  string
		want value.Value
	}{
		{"2 < 1 ? 1 : 2 < 3", value.True},          // number vs boolean, sole-successor arms
		{"(1 < 2) && (2 ** 8)", value.Number(256)}, // boolean live out of the short-circuit test
	} {
		t.Run("booljoin/"+tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				vm := New(mem.New(1<<20, 1<<16), opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("%q = %v, want %v", tc.src, got, tc.want)
				}
			}
		})
	}

	// A string-concat arm puts an alloc host call in one arm of the diamond; it runs native (== VM == emulator).
	t.Run("service-in-arm runs native", func(t *testing.T) {
		src := `1 < 2 ? "a" + "b" : "c"`
		p := compileProgram(t, src)
		readStr := func(opts ...Option) (string, *VM) {
			m := mem.New(1<<20, 1<<16)
			vm := New(m, opts...)
			if err := vm.LoadProgram(p); err != nil {
				t.Fatalf("LoadProgram: %v", err)
			}
			got, err := vm.Run()
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsString() {
				t.Fatalf("%q result is not a string: %v", src, got)
			}
			return m.ReadString(got.Ref()), vm
		}
		bc, _ := readStr()
		natStr, natVM := readStr(WithNative())
		if !natVM.lastRanNative {
			t.Fatalf("%q did not run native (a host call in a branch arm should now lower)", src)
		}
		if bc != "ab" || natStr != "ab" {
			t.Fatalf("%q: bytecode=%q native=%q, want both \"ab\"", src, bc, natStr)
		}
	})
}

// TestLowerLoopCarriedVal pins the typing fixpoint over loop back-edges: an accumulator seeded static whose back-edge carries rtVal (`s = s + o.x`) merges the header to rtVal and re-lowers. It must lower and tri-run identical.
func TestLowerLoopCarriedVal(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"number seed", `
var o = {x: 3};
var s = 0;
var i = 0;
while (i < 4) { s = s + o.x; i = i + 1; }
s`, value.Number(12)},
		// Nested loops: the inner header grows first, then the outer — the fixpoint takes
		// more than one extra typing pass.
		{"nested", `
var o = {x: 1};
var s = 0;
var i = 0;
while (i < 3) { var j = 0; while (j < 3) { s = s + o.x; j = j + 1; } i = i + 1; }
s`, value.Number(9)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				vm := New(mem.New(1<<20, 1<<16), opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("loop accumulator = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// TestLowerSetMemberICStale pins the write-site inline cache's only NEW hazard class vs the
// plain scan it fronts: a STALE cached index. The loop's `o.n =` site warms to n's slot;
// mid-run n is deleted (a tombstone at the cached index) and re-added at a different slot
// behind a fresh property. The probe's name/tombstone guards must miss to the scan (which
// finds the moved slot and recaches) — a wrong store would corrupt r on the lowered tiers.
func TestLowerSetMemberICStale(t *testing.T) {
	src := `(function(){
var o = {a: 1, n: 0};
var r = 0;
var i = 0;
while (i < 6) {
  o.n = i;
  if (i == 2) { delete o.n; o.b = 7; o.n = 100; }
  r = r + o.n;
  i = i + 1;
}
return r })()`
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		vm := New(mem.New(1<<20, 1<<16), opts...)
		if err := vm.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := vm.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if got != value.Number(113) {
			t.Fatalf("stale-IC loop = %v, want 113", got)
		}
	}
}

// TestRunTypeofAcrossTiers checks `typeof` (a constant string fold) produces the same
// type-name content on the bytecode VM, the emulator, and native. The result is a
// string, and each tier sources its ref differently (the VM's intern cache vs the
// lowered const-pool name), so this compares content, not ref bits.
func TestRunTypeofAcrossTiers(t *testing.T) {
	cases := []struct{ src, want string }{
		{"typeof 1", "number"}, {"typeof (1 + 2)", "number"},
		{`typeof "x"`, "string"}, {`typeof ("a" + "b")`, "string"},
		{"typeof true", "boolean"}, {"typeof (1 < 2)", "boolean"},
		{"typeof void 0", "undefined"},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			readStr := func(opts ...Option) string {
				m := mem.New(1<<20, 1<<16)
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if !got.IsString() {
					t.Fatalf("%q = %v, want a string", tc.src, got)
				}
				if opts != nil && vm.useNative && !vm.lastRanNative {
					t.Fatalf("%q did not run native", tc.src)
				}
				return m.ReadString(got.Ref())
			}
			bc, nat := readStr(), readStr(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("%q: bc=%q nat=%q, want %q", tc.src, bc, nat, tc.want)
			}
		})
	}
}

func TestRunOperatorsTypeofAndVoid(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"typeof 1", "number"}, {`typeof "x"`, "string"}, {"typeof true", "boolean"},
		{"typeof void 0", "undefined"}, {"typeof null", "object"},
	} {
		if got, _ := runSrcStr(t, c.src); got != c.want {
			t.Errorf("run(%q) = %q, want %q", c.src, got, c.want)
		}
	}
	if got := runSrc(t, "void 0"); got != value.Undefined {
		t.Errorf("void 0 = %v, want undefined", got)
	}
	if got := runSrc(t, "void (1 + 2)"); got != value.Undefined {
		t.Errorf("void (1+2) = %v, want undefined", got)
	}
}

// ── strings ──────────────────────────────────────────────────────────────────

// runSrcStr drives parser → compiler → vm and returns the result decoded as a
// string, asserting it is a heap string. It keeps the Memory so the result Ref can
// be read back.
func runSrcStr(t *testing.T, src string) (string, *mem.Memory) {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	m := mem.New(1<<20, 1<<16)
	vm := New(m)
	if err := vm.LoadByteCode(art); err != nil {
		t.Fatalf("load(%q): %v", src, err)
	}
	got, err := vm.Run()
	if err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	if !got.IsString() {
		t.Fatalf("run(%q) = %v, want string", src, got)
	}
	return m.ReadString(got.Ref()), m
}

func TestRunStringConcat(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{`"foo" + "bar"`, "foobar"},
		{`"x" + 1`, "x1"}, // number coerces to string via toString
		{`1 + "x"`, "1x"}, // either side string ⇒ concat
		{`"a" + "b" + "c"`, "abc"},
		{`"" + "z"`, "z"}, // empty-string operand
	}
	for _, tc := range cases {
		if got, _ := runSrcStr(t, tc.src); got != tc.want {
			t.Errorf("run(%q) = %q, want %q", tc.src, got, tc.want)
		}
	}
}

// A small concatenation result is allocated with tight capacity (cap == len): it is an immutable one-shot, since a builder grows into a cons node past ConsThreshold.
func TestRunStringConcatTightCapacity(t *testing.T) {
	prog, _ := parser.Parse("test.js", `"a" + "b"`)
	art, _ := compiler.Compile(prog)
	m := mem.New(1<<20, 1<<16)
	vm := New(m)
	if err := vm.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	got, err := vm.Run()
	if err != nil || !got.IsString() {
		t.Fatalf("run = %v, %v", got, err)
	}
	body := m.Body(got.Ref())
	gotLen := uint32(body[0]) | uint32(body[1])<<8 | uint32(body[2])<<16 | uint32(body[3])<<24
	gotCap := uint32(body[4]) | uint32(body[5])<<8 | uint32(body[6])<<16 | uint32(body[7])<<24
	if gotLen != 2 || gotCap != gotLen {
		t.Fatalf(`"a"+"b": len=%d cap=%d, want len=2 cap==len`, gotLen, gotCap)
	}
}

// Strings flow through the arithmetic ops with JS ToNumber coercion (these run on
// the bytecode path; a string operand never reaches the lowered tiers).
func TestRunStringNumericCoercion(t *testing.T) {
	wantNumber(t, `"5" - 1`, runSrc(t, `"5" - 1`), 4)
	wantNumber(t, `"2" * "3"`, runSrc(t, `"2" * "3"`), 6)
	wantNumber(t, `"  10  " / "2"`, runSrc(t, `"  10  " / "2"`), 5) // surrounding space trimmed
	wantNumber(t, `"" - 0`, runSrc(t, `"" - 0`), 0)                 // empty string ToNumber → 0
	wantNumber(t, `-"5"`, runSrc(t, `-"5"`), -5)                    // unary minus coerces the string
	got := runSrc(t, `"x" - 1`)
	if !got.IsNumber() || !math.IsNaN(got.Number()) {
		t.Fatalf(`run("x" - 1) = %v, want NaN`, got)
	}
}

// String ToNumber recognizes the ±Infinity words (and trims them).
func TestRunStringInfinityCoercion(t *testing.T) {
	if got := runSrc(t, `"Infinity" - 0`).Number(); !math.IsInf(got, 1) {
		t.Fatalf(`run("Infinity" - 0) = %v, want +Inf`, got)
	}
	if got := runSrc(t, `"  -Infinity  " - 0`).Number(); !math.IsInf(got, -1) {
		t.Fatalf(`run("-Infinity" - 0) = %v, want -Inf`, got)
	}
}

// A string-const placeholder whose pool index is out of range is a clean load
// error, not a panic or a bad read.
func TestLoadStringConstOutOfRange(t *testing.T) {
	var e bytecode.Emitter
	e.Emit(bytecode.OpLoadConst, 0, 0, 0) // r0 = k0 (a StringConst for Strings[5])
	e.Emit(bytecode.OpReturn, 0, 0, 0)
	code := e.Code()
	art := &bytecode.Artifact{
		Code:      code,
		Constants: []value.Value{value.StringConst(5)}, // index 5, but no Strings
		Strings:   []string{"only-one"},
		Funcs:     []bytecode.FuncProto{{Name: "<main>", NumRegs: 1, Length: uint32(len(code))}},
	}
	vm := New(mem.New(1<<20, 1<<16))
	if err := vm.LoadByteCode(art); err == nil {
		t.Fatalf("LoadByteCode with out-of-range string const: want error, got nil")
	}
}

// ToNumber of a string operand lowers via a service exit, so the emulator agrees with the bytecode VM and the native fallback bit-for-bit.
func TestRunCoercionAcrossTiers(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{`"5" - 1`, 4},
		{`-"5"`, -5},
		{`"2" * "3"`, 6},
		{`"10" / "2"`, 5},
		{`"  7  " - 0`, 7}, // trimmed
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				t.Helper()
				vm := New(mem.New(1<<20, 1<<16), opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			if bc != nat {
				t.Fatalf("tiers disagree: bytecode=%v native=%v", bc, nat)
			}
			if !nat.IsNumber() || nat.Number() != tc.want {
				t.Fatalf("run(%q) = %v, want %v", tc.src, nat, tc.want)
			}
		})
	}
}

// String concat produces the same string content on both tiers. Refs are per-mem offsets so the
// comparison is on content. Chained `+`, and empty / multibyte operands exercise the copies.
func TestRunStringConcatAcrossTiers(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"foo" + "bar"`, "foobar"},
		{`"a" + "b" + "c"`, "abc"}, // chained: lowering emits two concat sequences
		{`"" + "z"`, "z"},          // empty left operand (zero-length memcopy)
		{`"hé" + "llo"`, "héllo"},  // multibyte content
		{`"x" + 1`, "x1"},          // mixed: number ToString'd via a service, then concat
		{`1 + "x"`, "1x"},
		{`"n=" + 42`, "n=42"},
	}
	run := func(t *testing.T, p *bytecode.Artifact, opts ...Option) string {
		t.Helper()
		m := mem.New(1<<20, 1<<16)
		vm := New(m, opts...)
		if err := vm.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := vm.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if !got.IsString() {
			t.Fatalf("run = %v, want a string", got)
		}
		return m.ReadString(got.Ref())
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			bytecodeStr := run(t, p)
			nativeStr := run(t, p, WithNative())
			if bytecodeStr != tc.want || nativeStr != tc.want {
				t.Fatalf("tiers disagree: bytecode=%q native=%q, want %q", bytecodeStr, nativeStr, tc.want)
			}
		})
	}
}

// ── special float values ─────────────────────────────────────────────────────

func TestRunDivByZero(t *testing.T) {
	if got := runSrc(t, "1 / 0").Number(); !math.IsInf(got, 1) {
		t.Fatalf(`run("1 / 0") = %v, want +Inf`, got)
	}
	if got := runSrc(t, "-1 / 0").Number(); !math.IsInf(got, -1) {
		t.Fatalf(`run("-1 / 0") = %v, want -Inf`, got)
	}
}

func TestRunNaN(t *testing.T) {
	for _, src := range []string{"0 / 0", "5 % 0"} {
		got := runSrc(t, src)
		if !got.IsNumber() || !math.IsNaN(got.Number()) {
			t.Fatalf("run(%q) = %v, want NaN", src, got)
		}
	}
}

func TestRunEmptyProgramIsUndefined(t *testing.T) {
	if got := runSrc(t, ""); got != value.Undefined {
		t.Fatalf(`run("") = %v, want undefined`, got)
	}
}

// ── error paths ──────────────────────────────────────────────────────────────

func TestRunBeforeLoad(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	if _, err := vm.Run(); !errors.Is(err, ErrNoProgram) {
		t.Fatalf("Run before load: err = %v, want ErrNoProgram", err)
	}
}

// oneInstrArtifact builds a single-function artifact whose body is one encoded
// instruction, for exercising the dispatch error paths directly.
func oneInstrArtifact(op bytecode.Op, a, b, c uint16) *bytecode.Artifact {
	code := make([]byte, bytecode.InstrSize)
	bytecode.EncodeInto(code, op, a, b, c)
	return &bytecode.Artifact{
		Code:  code,
		Funcs: []bytecode.FuncProto{{Name: "<main>", NumRegs: 1, Entry: 0, Length: bytecode.InstrSize}},
	}
}

func TestRunUnknownOpcode(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	_ = vm.LoadByteCode(oneInstrArtifact(bytecode.UnassignedOp, 0, 0, 0))
	if _, err := vm.Run(); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("unknown opcode: err = %v, want ErrUnknownOpcode", err)
	}
}

func TestRunNoReturn(t *testing.T) {
	vm := New(mem.New(1<<20, 1<<16))
	_ = vm.LoadByteCode(oneInstrArtifact(bytecode.OpNop, 0, 0, 0))
	if _, err := vm.Run(); !errors.Is(err, ErrNoReturn) {
		t.Fatalf("no return: err = %v, want ErrNoReturn", err)
	}
}

func TestRunStackOverflowPropagates(t *testing.T) {
	// A frame needs frameHeader(8) + NumRegs*8 bytes; a 16-byte stack cannot fit
	// a window of 8 registers, so PushFrame must report mem.ErrStackOverflow.
	vm := New(mem.New(1<<20, 16))
	_ = vm.LoadByteCode(oneInstrArtifact(bytecode.OpReturn, 0, 0, 0))
	vm.art.Funcs[0].NumRegs = 8
	if _, err := vm.Run(); !errors.Is(err, mem.ErrStackOverflow) {
		t.Fatalf("stack overflow: err = %v, want mem.ErrStackOverflow", err)
	}
}

// ── emulator tier ────────────────────────────────────────────────────────────

// compileProgram drives parser → compiler and returns the bytecode, failing on any error.
func compileProgram(t *testing.T, src string) *bytecode.Artifact {
	t.Helper()
	ast, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse(%q): %v", src, err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatalf("compile(%q): %v", src, err)
	}
	return art
}

// ── differential fuzz: VM == emulator == native on random control flow ──────────

// cfGen builds random, type-consistent control-flow expressions for the differential
// oracle. num() always produces a number-typed expression and boolean() a boolean-
// typed one, so every generated program lowers (a type-consistent join) and runs
// native — letting the emulator and native tiers actually execute the visa rather
// than fall back. `**` is excluded (native x87 pow is ULP-approximate, a documented
// tri-diff relaxation); every other operator is bit-exact across the three tiers.
type cfGen struct{ r *rand.Rand }

// bin wraps a binary form, always spacing the operator so adjacent tokens never
// merge (e.g. `-9 - -6`, not `-9--6` which is a decrement).
func bin(a, op, b string) string { return "(" + a + " " + op + " " + b + ")" }

func (g *cfGen) num(d int) string {
	if d <= 0 || g.r.Intn(3) == 0 {
		return strconv.Itoa(g.r.Intn(19) - 9) // a small int literal in [-9, 9]
	}
	switch g.r.Intn(5) {
	case 0:
		ops := []string{"+", "-", "*", "/", "%"}
		return bin(g.num(d-1), ops[g.r.Intn(len(ops))], g.num(d-1))
	case 1:
		return "(" + g.boolean(d-1) + " ? " + g.num(d-1) + " : " + g.num(d-1) + ")"
	case 2:
		return bin(g.num(d-1), "&&", g.num(d-1))
	case 3:
		return bin(g.num(d-1), "||", g.num(d-1))
	default:
		return bin(g.num(d-1), "??", g.num(d-1)) // number is never nullish → folds left
	}
}

func (g *cfGen) boolean(d int) string {
	if d <= 0 || g.r.Intn(2) == 0 {
		cmps := []string{"<", "<=", ">", ">=", "==", "!=", "===", "!=="}
		return bin(g.num(0), cmps[g.r.Intn(len(cmps))], g.num(0))
	}
	switch g.r.Intn(3) {
	case 0:
		return bin(g.boolean(d-1), "&&", g.boolean(d-1))
	case 1:
		return bin(g.boolean(d-1), "||", g.boolean(d-1))
	default:
		return "(" + g.boolean(d-1) + " ? " + g.boolean(d-1) + " : " + g.boolean(d-1) + ")"
	}
}

// TestControlFlowDifferentialFuzz generates many random control-flow expressions and
// asserts the bytecode VM, the emulator, and native amd64 all produce the bit-
// identical value.Value. The seed is fixed so a failure reprints the exact program.
// It also asserts every case actually lowered and ran native (no silent fallback) —
// otherwise the emulator/native columns would be the bytecode path in disguise.
func TestControlFlowDifferentialFuzz(t *testing.T) {
	g := &cfGen{r: rand.New(rand.NewSource(0x5eed_c0de))}
	const N = 400
	for i := range N {
		src := g.num(4)
		if i%2 == 1 {
			src = g.boolean(4)
		}
		p := compileProgram(t, src)
		run := func(opts ...Option) (value.Value, *VM) {
			vm := New(mem.New(1<<20, 1<<16), opts...)
			if err := vm.LoadProgram(p); err != nil {
				t.Fatalf("case %d %q LoadProgram: %v", i, src, err)
			}
			got, err := vm.Run()
			if err != nil {
				t.Fatalf("case %d %q run: %v", i, src, err)
			}
			return got, vm
		}
		bc, _ := run()
		nat, vnat := run(WithNative())

		if !vnat.lastRanNative {
			t.Fatalf("case %d %q did not run native (a lowering/native gap)", i, src)
		}
		if bc != nat {
			t.Fatalf("case %d %q diverged: bytecode=%v native=%v", i, src, bc, nat)
		}
	}
}

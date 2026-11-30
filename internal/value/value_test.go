package value

import (
	"math"
	"testing"
)

// ── Number round-trip ─────────────────────────────────────────────────────────

func TestNumberRoundTrip(t *testing.T) {
	cases := []float64{0, 1, -1, 1.5, -42, 1e308, -1e-308, math.MaxFloat64, math.SmallestNonzeroFloat64}
	for _, f := range cases {
		v := Number(f)
		if !v.IsNumber() {
			t.Fatalf("Number(%v): IsNumber = false", f)
		}
		if got := v.Number(); got != f {
			t.Fatalf("Number(%v).Number() = %v", f, got)
		}
	}
}

func TestNumberInfinities(t *testing.T) {
	for _, f := range []float64{math.Inf(1), math.Inf(-1)} {
		v := Number(f)
		if !v.IsNumber() {
			t.Fatalf("Number(%v): IsNumber = false", f)
		}
		if got := v.Number(); got != f {
			t.Fatalf("Number(%v).Number() = %v", f, got)
		}
	}
}

func TestNumberNegativeZero(t *testing.T) {
	v := Number(math.Copysign(0, -1))
	if !v.IsNumber() {
		t.Fatal("Number(-0): IsNumber = false")
	}
	if got := v.Number(); !math.Signbit(got) || got != 0 {
		t.Fatalf("Number(-0).Number() = %v (signbit %v), want -0", got, math.Signbit(got))
	}
}

// ── Canonical NaN: a stored NaN is still a number and a single bit pattern ──────

func TestNaNCanonicalized(t *testing.T) {
	// Two different NaN bit patterns must both canonicalize to the same Value, still IsNumber.
	a := Number(math.NaN())
	b := Number(math.Float64frombits(0x7ff8000000000001)) // a different NaN payload
	if !a.IsNumber() || !b.IsNumber() {
		t.Fatalf("canonical NaN not classified as number: a=%v b=%v", a.IsNumber(), b.IsNumber())
	}
	if a != b {
		t.Fatalf("NaNs not canonicalized to one bit pattern: a=%#x b=%#x", a.Payload, b.Payload)
	}
	if !math.IsNaN(a.Number()) {
		t.Fatal("canonical NaN does not read back as NaN")
	}
}

// ── Value is usable as a map key (constant-pool dedup precondition) ─────────────

func TestValueAsMapKey(t *testing.T) {
	m := map[Value]int{}
	m[Number(2)] = 10
	if got, ok := m[Number(2)]; !ok || got != 10 {
		t.Fatalf("equal numbers do not share a map key: got=%v ok=%v", got, ok)
	}
	if _, ok := m[Number(3)]; ok {
		t.Fatal("distinct numbers collided on a map key")
	}
}

// ── A boolean is distinct from the number with the same payload ─────────────────

// The whole point of the tagged (kind, payload) representation: a boolean 0/1 is a
// different Value than the number 0/1, which NaN-boxing's True/False singletons also
// guaranteed but a raw 0/1 payload would not. The kind word keeps them apart.
func TestBoolDistinctFromNumber(t *testing.T) {
	if True == Number(1) {
		t.Fatal("True equals Number(1) — kind tag not distinguishing bool from number")
	}
	if False == Number(0) {
		t.Fatal("False equals Number(0) — kind tag not distinguishing bool from number")
	}
	if True.Payload != 1 || False.Payload != 0 {
		t.Fatalf("bool payload not 0/1: True=%d False=%d", True.Payload, False.Payload)
	}
	if True.IsNumber() || False.IsNumber() {
		t.Fatal("a boolean misclassified as a number")
	}
}

// ── Singletons are distinct and not numbers ────────────────────────────────────

func TestSingletonsDistinct(t *testing.T) {
	all := []Value{Undefined, Null, True, False}
	for i := range all {
		if all[i].IsNumber() {
			t.Fatalf("singleton %d misclassified as number", i)
		}
		for j := i + 1; j < len(all); j++ {
			if all[i] == all[j] {
				t.Fatalf("singletons %d and %d are equal", i, j)
			}
		}
	}
}

// ── String ─────────────────────────────────────────────────────────────────────

func TestString(t *testing.T) {
	cases := map[Value]string{
		Number(1):   "1",
		Number(1.5): "1.5",
		Number(-42): "-42",
		Number(0):   "0",
		Undefined:   "undefined",
		Null:        "null",
		True:        "true",
		False:       "false",
	}
	for v, want := range cases {
		if got := v.String(); got != want {
			t.Fatalf("Value{%d,%#x}.String() = %q, want %q", v.Kind, v.Payload, got, want)
		}
	}
}

// ── strings & string-const markers ───────────────────────────────────────────

func TestNewStringRoundTrip(t *testing.T) {
	for _, ref := range []uint32{0, 1, 8, 0x1234, 0xffffffff} {
		v := NewString(ref)
		if v.IsNumber() {
			t.Fatalf("NewString(%d): misclassified as number", ref)
		}
		if !v.IsString() {
			t.Fatalf("NewString(%d): IsString = false", ref)
		}
		if v.IsStringConst() {
			t.Fatalf("NewString(%d): misclassified as string-const", ref)
		}
		if got := v.Ref(); got != ref {
			t.Fatalf("NewString(%d).Ref() = %d", ref, got)
		}
	}
}

func TestStringConstRoundTrip(t *testing.T) {
	for _, idx := range []uint32{0, 1, 5, 0xffff, 0xfffff} {
		v := StringConst(idx)
		if v.IsNumber() {
			t.Fatalf("StringConst(%d): misclassified as number", idx)
		}
		if !v.IsStringConst() {
			t.Fatalf("StringConst(%d): IsStringConst = false", idx)
		}
		if v.IsString() {
			t.Fatalf("StringConst(%d): misclassified as heap string", idx)
		}
		if got := v.StringConstIndex(); got != idx {
			t.Fatalf("StringConst(%d).StringConstIndex() = %d", idx, got)
		}
	}
}

// A string-const marker must be distinct from every existing singleton and from a
// heap string at the same low bits.
func TestStringConstDistinctFromSingletons(t *testing.T) {
	for _, s := range []Value{Undefined, Null, True, False} {
		if s.IsStringConst() {
			t.Fatalf("singleton %v misclassified as string-const", s)
		}
		if s.IsString() {
			t.Fatalf("singleton %v misclassified as heap string", s)
		}
	}
}

func TestToNumber(t *testing.T) {
	cases := []struct {
		v    Value
		want float64
	}{
		{Number(42), 42},
		{Number(-1.5), -1.5},
		{True, 1},
		{False, 0},
		{Null, 0},
	}
	for _, c := range cases {
		if got := ToNumber(c.v); got != c.want {
			t.Fatalf("ToNumber(%v) = %v, want %v", c.v, got, c.want)
		}
	}
	if got := ToNumber(Undefined); !math.IsNaN(got) {
		t.Fatalf("ToNumber(undefined) = %v, want NaN", got)
	}
}

func TestToBoolean(t *testing.T) {
	truthy := []Value{Number(1), Number(-1), Number(1e-300), True}
	falsy := []Value{Number(0), Number(math.Copysign(0, -1)), Number(math.NaN()), False, Null, Undefined}
	for _, v := range truthy {
		if !ToBoolean(v) {
			t.Errorf("ToBoolean(%v) = false, want true", v)
		}
	}
	for _, v := range falsy {
		if ToBoolean(v) {
			t.Errorf("ToBoolean(%v) = true, want false", v)
		}
	}
}

func TestToInt32(t *testing.T) {
	cases := []struct {
		f    float64
		want int32
	}{
		{0, 0}, {1, 1}, {-1, -1}, {1.9, 1}, {-1.9, -1},
		{2147483647, 2147483647}, {2147483648, -2147483648}, // 2^31 wraps to negative
		{4294967296, 0}, {4294967297, 1}, // 2^32, 2^32+1
		{-2147483648, -2147483648}, {-2147483649, 2147483647},
		{math.NaN(), 0}, {math.Inf(1), 0}, {math.Inf(-1), 0},
	}
	for _, c := range cases {
		if got := ToInt32(c.f); got != c.want {
			t.Errorf("ToInt32(%v) = %d, want %d", c.f, got, c.want)
		}
	}
}

func TestToUint32(t *testing.T) {
	cases := []struct {
		f    float64
		want uint32
	}{
		{0, 0}, {1, 1}, {-1, 4294967295}, {2147483648, 2147483648},
		{4294967296, 0}, {4294967297, 1}, {math.NaN(), 0}, {math.Inf(1), 0},
	}
	for _, c := range cases {
		if got := ToUint32(c.f); got != c.want {
			t.Errorf("ToUint32(%v) = %d, want %d", c.f, got, c.want)
		}
	}
}

func TestParseNumber(t *testing.T) {
	cases := []struct {
		s    string
		want float64
	}{
		{"5", 5},
		{"-42", -42},
		{"1.5", 1.5},
		{"  10  ", 10}, // trimmed
		{"", 0},        // empty/whitespace → 0
		{"   ", 0},
		{"1e3", 1000},
	}
	for _, c := range cases {
		if got := ParseNumber(c.s); got != c.want {
			t.Errorf("ParseNumber(%q) = %v, want %v", c.s, got, c.want)
		}
	}
	if got := ParseNumber("Infinity"); !math.IsInf(got, 1) {
		t.Errorf("ParseNumber(Infinity) = %v, want +Inf", got)
	}
	if got := ParseNumber("-Infinity"); !math.IsInf(got, -1) {
		t.Errorf("ParseNumber(-Infinity) = %v, want -Inf", got)
	}
	if got := ParseNumber("nope"); !math.IsNaN(got) {
		t.Errorf("ParseNumber(nope) = %v, want NaN", got)
	}
}

// String renders the heap-string and string-const kinds legibly (a ref/index, not
// "object"), so a stray value stays readable in disassembly and diagnostics.
func TestStringKindsRender(t *testing.T) {
	if got := NewString(42).String(); got != "string@42" {
		t.Errorf("NewString(42).String() = %q, want %q", got, "string@42")
	}
	if got := StringConst(3).String(); got != "strconst#3" {
		t.Errorf("StringConst(3).String() = %q, want %q", got, "strconst#3")
	}
}

// ToUint32's int64 path agrees with the Mod reduction on every value it takes, and the values past it
// still reduce by Mod: the boundaries of int32, uint32, the safe integers and int64, fractions, and
// a sweep of magnitudes and signs.
func TestToUint32FastPathMatchesMod(t *testing.T) {
	ref := func(f float64) uint32 {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		return uint32(int64(math.Mod(math.Trunc(f), 4294967296)))
	}
	vals := []float64{0, math.Copysign(0, -1), 0.5, -0.5, 1.5, -1.5, 1, -1, math.NaN(), math.Inf(1), math.Inf(-1),
		1<<31 - 1, 1 << 31, -1 << 31, -1<<31 - 1, 1<<32 - 1, 1 << 32, 1<<32 + 1, -1 << 32, -1<<32 - 1,
		1<<53 - 1, 1 << 53, -1 << 53, 1 << 62, -1 << 62, 1 << 63, -1 << 63, 9.2233720368547748e18, -9.2233720368547748e18,
		1e19, -1e19, 1e300, -1e300, math.MaxFloat64, -math.MaxFloat64, math.SmallestNonzeroFloat64}
	for e := 0; e < 70; e++ {
		for _, m := range []float64{1, 1.25, 1.999, 3, 7.5} {
			x := math.Ldexp(m, e)
			vals = append(vals, x, -x, x+0.5, -x-0.5)
		}
	}
	for _, f := range vals {
		if got, want := ToUint32(f), ref(f); got != want {
			t.Errorf("ToUint32(%v) = %d, want %d", f, got, want)
		}
		if got, want := ToInt32(f), int32(ref(f)); got != want {
			t.Errorf("ToInt32(%v) = %d, want %d", f, got, want)
		}
	}
}

//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

func coreEval(t *testing.T, vm *VM, src string) value.Value {
	t.Helper()
	v, err := vm.EvalScript(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return v
}

func coreThrown(t *testing.T, vm *VM, err error) string {
	t.Helper()
	te, ok := err.(*ThrownError)
	if !ok {
		t.Fatalf("not a thrown error: %v", err)
	}
	name, _ := vm.getMember(te.Value.Ref(), "name")
	msg, _ := vm.getMember(te.Value.Ref(), "message")
	return vm.toString(name) + ": " + vm.toString(msg)
}

// TestJSCoreCoerce runs Math.abs, Math.imul and String.prototype.charAt's host functions, whose machine
// code (docs/80) asks Go for each conversion it needs: an object's valueOf runs once, in argument
// order, a receiver that is no string is converted and a nullish one is a TypeError naming the method.
func TestJSCoreCoerce(t *testing.T) {
	vm := kbuildVM(t)
	coreEval(t, vm, "var log = []; var a = {valueOf() { log.push('a'); return -3.5 }}, b = {valueOf() { log.push('b'); return 6 }}")
	get := func(name string) value.Value {
		v, err := vm.getMember(vm.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v, err := mathAbsFn(vm, value.Undefined, []value.Value{get("a")}); err != nil || v.Number() != 3.5 {
		t.Fatalf("abs(a): %v, %v", v, err)
	}
	if v, err := mathImulFn(vm, value.Undefined, []value.Value{get("a"), get("b")}); err != nil || v.Number() != -18 {
		t.Fatalf("imul(a, b): %v, %v", v, err)
	}
	if got := vm.toString(coreEval(t, vm, "log.join('')")); got != "aab" {
		t.Fatalf("conversions ran %q, want aab", got)
	}
	n := value.Number(1234)
	if v, err := stringPrototypeCharAtFn(vm, n, []value.Value{value.Number(2)}); err != nil || vm.toString(v) != "3" {
		t.Fatalf("charAt on a number: %v, %v", v, err)
	}
	_, err := stringPrototypeCharAtFn(vm, value.Null, nil)
	if got, want := coreThrown(t, vm, err), "TypeError: String.prototype.charAt called on null or undefined"; got != want {
		t.Fatalf("charAt on null threw %q, want %q", got, want)
	}
	poison := coreEval(t, vm, "({valueOf() { throw new RangeError('boom') }})")
	_, err = mathAbsFn(vm, value.Undefined, []value.Value{poison})
	if got := coreThrown(t, vm, err); got != "RangeError: boom" {
		t.Fatalf("a throwing valueOf: %q", got)
	}
}

// TestJSCoreWindow folds Math.min and Math.max over more arguments than a run of the machine code reads
// (Def.Window): the last argument of 300 decides, a NaN at 130 wins, and every valueOf runs once.
func TestJSCoreWindow(t *testing.T) {
	vm := kbuildVM(t)
	args := make([]value.Value, 300)
	for i := range args {
		args[i] = value.Number(float64(i % 100))
	}
	args[299] = value.Number(-7)
	if v, err := mathMinFn(vm, value.Undefined, args); err != nil || v.Number() != -7 {
		t.Fatalf("min of 300: %v, %v", v, err)
	}
	args[299] = value.Number(250)
	if v, err := mathMaxFn(vm, value.Undefined, args); err != nil || v.Number() != 250 {
		t.Fatalf("max of 300: %v, %v", v, err)
	}
	args[130] = value.Number(math.NaN())
	if v, err := mathMaxFn(vm, value.Undefined, args); err != nil || !math.IsNaN(v.Number()) {
		t.Fatalf("max with a NaN at 130: %v, %v", v, err)
	}
	coreEval(t, vm, "var log = 0; var xs = []; for (var i = 0; i < 200; i++) xs.push({valueOf() { log++; return i }})")
	xs, err := vm.getMember(vm.globalObj, "xs")
	if err != nil {
		t.Fatal(err)
	}
	objs := make([]value.Value, 200)
	for i := range objs {
		objs[i], _ = vm.getMember(xs.Ref(), fmt.Sprint(i))
	}
	if v, err := mathMaxFn(vm, value.Undefined, objs); err != nil || v.Number() != 200 {
		t.Fatalf("max of 200 objects: %v, %v", v, err)
	}
	if got := vm.toString(coreEval(t, vm, "String(log)")); got != "200" {
		t.Fatalf("valueOf ran %s times, want 200", got)
	}
}

// TestJSCoreRoom makes thousands of strings through String.prototype.slice's machine code: each
// allocation that finds the buffer full asks Go for room, and every string stays intact, cut through
// the pair of the emoji at both ends.
func TestJSCoreRoom(t *testing.T) {
	vm := kbuildVM(t)
	const text = "héllo, wörld, with 😀 inside, and some more text to cut"
	units := utf16.Encode([]rune(text))
	s, err := vm.AllocString(text)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 60_000 {
		from := i % 30
		v, err := stringPrototypeSliceFn(vm, s, []value.Value{value.Number(float64(from)), value.Number(float64(from + 12))})
		if err != nil {
			t.Fatal(err)
		}
		if i%97 == 0 {
			if got, want := vm.toString(v), wtf8.Encode(units[from:from+12]); got != want {
				t.Fatalf("slice(%d, %d) = %q, want %q", from, from+12, got, want)
			}
		}
	}
}

// TestJSCoreRootsConverted converts a receiver to a fresh string, then runs an argument's valueOf that
// collects and allocates strings of the receiver's size: the converted receiver must outlive the
// collection, so the slice is still cut from it.
func TestJSCoreRootsConverted(t *testing.T) {
	vm := kbuildVM(t)
	if err := vm.defineMethods(value.NewObject(vm.globalObj), map[string]HostFunc{
		"__gc": func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
			vm.collect()
			return value.Undefined, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	coreEval(t, vm, `var self = {toString() { return 'abcdefgh'.repeat(8) + 'é' }};
		var junk = [];
		var pos = {valueOf() {
			__gc();
			for (var i = 0; i < 2000; i++) junk.push(('Z'.repeat(64) + 'é').toLowerCase());
			return 2;
		}}`)
	get := func(name string) value.Value {
		v, err := vm.getMember(vm.globalObj, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	want := "cdefgh" + strings.Repeat("abcdefgh", 7) + "é"
	v, err := stringPrototypeSliceFn(vm, get("self"), []value.Value{get("pos")})
	if err != nil {
		t.Fatal(err)
	}
	if got := vm.toString(v); got != want {
		t.Fatalf("slice after a collection = %q, want %q", got, want)
	}
}

// TestJSCoreWindowDeclines runs Math.max's machine code as compiled code does, on more arguments than
// a window: it declines, so the Go entry folds the call, instead of answering from the first window.
func TestJSCoreWindowDeclines(t *testing.T) {
	vm := kbuildVM(t)
	region := []value.Value{value.Undefined, value.Undefined}
	for i := range 70 {
		region = append(region, value.Number(float64(i)))
	}
	declined := jitcore.Call(jitcore.GenMathMax, vm.mem.Bytes(), region, len(region)-2)
	vm.mem.WriteUint64(mem.HdrCoreOut, 0)
	vm.mem.CloseRoom()
	if !declined {
		t.Fatalf("Math.max of 70 arguments answered %v from its first window", value.FromPair(vm.mem.ReadSlot(vm.mem.OutSlot(0))).Number())
	}
}

// TestJSCoreSmi passes small integers as compiled code holds them (value.KindSmi): each is the Number
// it stands for, to the predicates that do not convert as to the functions that do. A NaN compiled code
// read from a typed array keeps its payload, and is still SameValue to any NaN.
func TestJSCoreSmi(t *testing.T) {
	vm := kbuildVM(t)
	abc, err := vm.AllocString("abc")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		fn   HostFunc
		this value.Value
		args []value.Value
		want string
	}{
		{"Number.isNaN", numberIsNaNFn, value.Undefined, []value.Value{value.Smi(5)}, "false"},
		{"Number.isFinite", numberIsFiniteFn, value.Undefined, []value.Value{value.Smi(-5)}, "true"},
		{"Number.isInteger", numberIsIntegerFn, value.Undefined, []value.Value{value.Smi(0)}, "true"},
		{"Number.isSafeInteger", numberIsSafeIntegerFn, value.Undefined, []value.Value{value.Smi(1 << 30)}, "true"},
		{"Math.abs", mathAbsFn, value.Undefined, []value.Value{value.Smi(-4)}, "4"},
		{"Math.max", mathMaxFn, value.Undefined, []value.Value{value.Smi(3), value.Number(2.5)}, "3"},
		{"Math.imul", mathImulFn, value.Undefined, []value.Value{value.Smi(-3), value.Smi(7)}, "-21"},
		{"String.prototype.charAt", stringPrototypeCharAtFn, abc, []value.Value{value.Smi(1)}, "b"},
		{"String.prototype.repeat", stringPrototypeRepeatFn, abc, []value.Value{value.Smi(2)}, "abcabc"},
		{"String.prototype.charAt of a number", stringPrototypeCharAtFn, value.Smi(1234), []value.Value{value.Smi(2)}, "3"},
		{"Object.prototype.toString of a Smi", objectPrototypeToStringFn, value.Smi(7), nil, "[object Number]"},
		{"Object.is of a Smi and its Number", objectIsFn, value.Undefined, []value.Value{value.Smi(-3), value.Number(-3)}, "true"},
		{"Object.is of a Smi 0 and -0", objectIsFn, value.Undefined, []value.Value{value.Smi(0), value.Number(math.Copysign(0, -1))}, "false"},
		{"Object.is of NaNs with payloads", objectIsFn, value.Undefined, []value.Value{{Kind: value.KindNumber, Payload: 0x7ff0000000000001}, value.Number(math.NaN())}, "true"},
		{"Object.is of a NaN and a Number", objectIsFn, value.Undefined, []value.Value{{Kind: value.KindNumber, Payload: 0xfff8000000000005}, value.Number(1)}, "false"},
	} {
		v, err := c.fn(vm, c.this, c.args)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := vm.toString(v); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
}

// TestJSCoreLongLoopDeclinesFromMachineCode runs typed array kernels that write as they go as
// compiled code does, with an interrupt requested: one past a poll's chunk declines before it writes,
// as only the Go entry's run is made again where it stopped.
func TestJSCoreLongLoopDeclinesFromMachineCode(t *testing.T) {
	vm := kbuildVM(t)
	if _, err := vm.EvalScript(`var n = (1 << 17) + 5, a = new Uint8Array(n), b = new Uint8Array(n)
for (var i = 0; i < n; i++) b[i] = i & 255`); err != nil {
		t.Fatal(err)
	}
	a, err := vm.EvalScript("a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := vm.EvalScript("b")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		k      jitcore.HandKernel
		region []value.Value
		check  string
	}{
		{"reverse", jitcore.GenTypedArrayReverse, []value.Value{b, value.Undefined}, `b.every((v, i) => v === (i & 255))`},
		{"set", jitcore.GenTypedArraySet, []value.Value{a, value.Undefined, b}, `a.every(v => v === 0)`},
		{"sort", jitcore.GenTypedArraySort, []value.Value{b, value.Undefined}, `b.every((v, i) => v === (i & 255))`},
	} {
		vm.mem.WriteUint32(mem.HdrInterrupt, 1)
		declined := jitcore.Call(c.k, vm.mem.Bytes(), c.region, len(c.region)-2)
		out := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.WriteUint32(mem.HdrInterrupt, 0)
		vm.mem.CloseRoom()
		if !declined || out != uint64(coreout.OutNone) {
			t.Errorf("%s: declined %v with outcome %#x, want a plain decline", c.name, declined, out)
		}
		if ok, err := vm.EvalScript(c.check); err != nil || ok != value.True {
			t.Errorf("%s: wrote before it declined (%v, %v)", c.name, ok, err)
		}
	}
}

// TestJSArrayReverseFromMachineCode runs Array.prototype.reverse's kernel as compiled code does. A
// swap made twice undoes itself, and compiled code runs a declined call again from the Go entry's
// start: an array the kernel needs a callback for (a hole, test262's S15.4.4.8_A1_T2), or one past
// a poll's chunk with an interrupt requested, declines before it swaps; a dense one of plain
// elements short of a chunk is answered, reversed, interrupt or not.
//
// Ablate: the kernel's swaps in place for any pair of plain elements in a run from machine code
// (holey fails: h[0] is "-1", the first pair swapped before the decline).
func TestJSArrayReverseFromMachineCode(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<16))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.EvalScript(`var h = []; h[0] = true; h[2] = Infinity; h[4] = undefined; h[5] = undefined; h[8] = "NaN"; h[9] = "-1"
var long = []; for (var i = 0; i < (1 << 16) + 5; i++) long.push(i)
var short = [1, "b", 3.5, {}, null]`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, array, check  string
		interrupt, declines bool
	}{
		{"holey", "h", `h[0] === true && h[2] === Infinity && h[8] === "NaN" && h[9] === "-1" && !(1 in h) && h.length === 10`, false, true},
		{"long", "long", `long.every((v, i) => v === i)`, true, true},
		{"short", "short", `short[0] === null && short[2] === 3.5 && short[4] === 1 && short.length === 5`, true, false},
	} {
		a, err := vm.EvalScript(c.array)
		if err != nil {
			t.Fatal(err)
		}
		if c.interrupt {
			vm.mem.WriteUint32(mem.HdrInterrupt, 1)
		}
		region := []value.Value{a, value.Undefined}
		declined := jitcore.Call(jitcore.GenArrayReverse, vm.mem.Bytes(), region, 0)
		out := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.WriteUint32(mem.HdrInterrupt, 0)
		vm.mem.CloseRoom()
		if declined != c.declines || declined && out != uint64(coreout.OutNone) {
			t.Errorf("%s: declined %v with outcome %#x, want %v", c.name, declined, out, c.declines)
		}
		if ok, err := vm.EvalScript(c.check); err != nil || ok != value.True {
			t.Errorf("%s: wrong elements after the run (%v, %v)", c.name, ok, err)
		}
	}
}

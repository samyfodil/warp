//go:build arm64 || amd64

package runtime

import (
	"bytes"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
)

const chainSrc = `import sys
def c(x):
    if x is None:
        raise ValueError("boom")
    f = sys._getframe()
    return (f.f_code.co_name, f.f_back.f_code.co_name, f.f_back.f_back.f_code.co_name, f.f_back.f_lineno, f.f_back.f_back.f_lineno, len(x))
def b(x):
    return c(x)
def a(x):
    return b(x)
`

// chainRuntime runs chainSrc's module body and gives its functions a, b and c.
func chainRuntime(t *testing.T) (*Runtime, [3]Value) {
	t.Helper()
	art, err := compiler.Compile(chainSrc, "chain.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.startUp(); err != nil {
		t.Fatal(err)
	}
	main, err := r.newFunction(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.call(main, nil); err != nil {
		t.Fatal(err)
	}
	var fns [3]Value
	for k, name := range []string{"a", "b", "c"} {
		for i, s := range r.art.Strings {
			if s == name {
				fns[k] = r.globalAt(i)
			}
		}
		if fns[k][0] == 0 {
			t.Fatalf("no function %s", name)
		}
	}
	return r, fns
}

// callPC is function fi's first call instruction.
func callPC(t *testing.T, r *Runtime, fi int) int {
	t.Helper()
	for pc, w := range r.execOf(r.unitOf(fi), fi).words {
		if bytecode.WordOp(w) == bytecode.OpPyCall {
			return pc
		}
	}
	t.Fatalf("function %d makes no call", fi)
	return 0
}

// nativeCall does what a call template does at call instruction pc of function fi running in
// caller, whose registers hold the callee and its arguments: pushes the callee's frame with its call
// record (mem.PyRec*), moving the arguments.
func nativeCall(t *testing.T, r *Runtime, caller mem.Ref, fi, pc int) (mem.Ref, int) {
	t.Helper()
	w := r.execOf(r.unitOf(fi), fi).words[pc]
	b, c := int(uint16(w>>32)), int(uint16(w>>48))
	cfi := r.funcIndex(r.get(caller, b))
	slots := r.callOf(cfi).slots
	frame, err := r.m.PushFrameNoZero(uint32(slots + mem.PyRecSlots))
	if err != nil {
		t.Fatal(err)
	}
	clear(r.m.WindowSlots(frame, slots))
	for i := range c {
		from := r.m.SlotPtr(slotOff(caller, b+1+i))
		*r.m.SlotPtr(slotOff(frame, i)) = *from
		*from = Value{}
	}
	// The record starts as whatever the stack held, as a template finds it; the template writes each
	// field Go reads, a plain call's function word 0.
	rec := r.recordAt(frame, cfi)
	for off := mem.Ref(0); off < mem.PyRecSlots*mem.SlotSize; off += 8 {
		r.m.WriteUint64(rec+off, 0xfff0fff0fff0fff0)
	}
	r.m.WriteUint64(rec+mem.PyRecCallerOff, uint64(uint32(caller))|uint64(fi)<<32)
	r.m.WriteUint64(rec+mem.PyRecPCOff, uint64(pc))
	r.m.WriteUint64(rec+mem.PyRecFuncOff, 0)
	return frame, cfi
}

// nativeChain pushes a's frame as Go does, then b's and c's as call templates do, a calling b
// calling c with x, and returns a's frame, a's activation, its call and c's frame and function.
func nativeChain(t *testing.T, r *Runtime, fns [3]Value, x Value) (mem.Ref, int, int, mem.Ref, int) {
	t.Helper()
	fa, frameA, err := r.pushFuncFrame(fns[0])
	if err != nil {
		t.Fatal(err)
	}
	r.set(frameA, 0, x)
	root := len(r.frames) - 1
	caller, fi := frameA, fa
	pcA := callPC(t, r, fa)
	for k := 1; k < 3; k++ {
		pc := callPC(t, r, fi)
		w := r.execOf(r.unitOf(fi), fi).words[pc]
		b := int(uint16(w >> 32))
		r.set(caller, b, fns[k])
		r.set(caller, b+1, r.get(caller, 0))
		caller, fi = nativeCall(t, r, caller, fi, pc)
	}
	return frameA, root, pcA, caller, fi
}

// TestNativeChainMaterializes: an exit in a frame two call templates deep gives both pushed frames
// records (sys._getframe walks them, f_lineno is each call's line), runs them in Go and leaves the
// root after its call with the result, every count as the interpreter leaves it.
func TestNativeChainMaterializes(t *testing.T) {
	r, fns := chainRuntime(t)
	x, err := r.newList([]Value{Int(1), Int(2)})
	if err != nil {
		t.Fatal(err)
	}
	// The interpreter's call, for the counts: each frame object sys._getframe made keeps x.
	before := countOf(r, x)
	w, err := r.call(fns[0], []Value{x})
	if err != nil {
		t.Fatal(r.FormatException(err))
	}
	want := r.repr(w)
	delta := countOf(r, x) - before
	before = countOf(r, x)
	frames := len(r.frames)
	frameA, root, pcA, frameC, fc := nativeChain(t, r, fns, x)
	r.materializeFrames(frameA, frameC, fc)
	if len(r.frames) != frames+3 {
		t.Fatalf("%d frames after materializing, want %d", len(r.frames), frames+3)
	}
	for _, f := range r.frames[root+1:] {
		if f.globals != r.frames[root].globals || f.builtins != r.frames[root].builtins {
			t.Fatalf("a materialized frame runs with globals %x builtins %x, want its function's %x %x", f.globals, f.builtins,
				r.frames[root].globals, r.frames[root].builtins)
		}
	}
	next, err := r.runChain(root, 0, nil)
	if err != nil {
		t.Fatal(r.FormatException(err))
	}
	if next != pcA+1 || len(r.frames) != frames+1 {
		t.Fatalf("chain left a at %d with %d frames, want %d with %d", next, len(r.frames), pcA+1, frames+1)
	}
	fa := r.frames[root].fi
	var hs []handler
	v, err := r.resumeFrom(fa, frameA, next, &hs, nil)
	if err != nil {
		t.Fatal(r.FormatException(err))
	}
	if got := r.repr(v); got != want || want != "('c', 'b', 'a', 8, 10, 2)" {
		t.Errorf("a returned %s, want %s", got, want)
	}
	r.popFrame(frameA)
	if len(r.frames) != frames {
		t.Errorf("%d frames left, want %d", len(r.frames), frames)
	}
	if got := countOf(r, x); got != before+delta {
		t.Errorf("x's count %d after the chain, want %d", got, before+delta)
	}
}

// TestNativeChainUnwinds: an error raised in the top frame of a native chain unwinds through the
// pushed frames, each adding its traceback entry at its call, to the root's call.
func TestNativeChainUnwinds(t *testing.T) {
	r, fns := chainRuntime(t)
	frames := len(r.frames)
	frameA, root, pcA, frameC, fc := nativeChain(t, r, fns, None)
	r.materializeFrames(frameA, frameC, fc)
	_, err := r.runChain(root, 0, nil)
	if err == nil {
		t.Fatal("c's error was lost")
	}
	if len(r.frames) != frames+1 || r.frames[root].pc != pcA {
		t.Fatalf("unwound to %d frames, root at %d; want %d at %d", len(r.frames), r.frames[root].pc, frames+1, pcA)
	}
	var hs []handler
	_, err = r.resumeFrom(r.frames[root].fi, frameA, pcA, &hs, err)
	r.popFrame(frameA)
	tb := r.FormatException(err)
	for _, want := range []string{"line 10, in a", "line 8, in b", "line 4, in c", "ValueError: boom"} {
		if !strings.Contains(tb, want) {
			t.Errorf("traceback lacks %q:\n%s", want, tb)
		}
	}
	if i, j := strings.Index(tb, "in a"), strings.Index(tb, "in c"); i < 0 || j < i {
		t.Errorf("traceback out of order:\n%s", tb)
	}
}

// TestNativeYieldAfterReturn: a loop's yield in a callee whose frame took the place of another
// callee's, which returned natively after a yield of its own, resumes the code of the function that
// yielded. Go preempts the loops (sysmon, every 10ms), so the run is long enough for many yields in
// each callee.
func TestNativeYieldAfterReturn(t *testing.T) {
	const src = `def f(n):
    t = 0
    i = 0
    while i < n:
        t = t + i
        i = i + 1
    return t

def g(n):
    s = 0
    i = 0
    while i < n:
        s = s + 2
        i = i + 1
    return s

def run(k, n):
    ff = f
    gg = g
    a = 0
    b = 0
    for i in range(k):
        a = a + ff(n)
        b = b + gg(n)
    return a, b

print(run(150, 200000))
`
	if noNativeTier {
		t.Skip("the native tier is off")
	}
	art, err := compiler.Compile(src, "yields.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NativeEager: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "(2999985000000, 60000000)\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

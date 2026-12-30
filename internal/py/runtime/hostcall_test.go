package runtime

import (
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// Machine code makes a host function's call in place (jitcore's handGoCall, which enters GoCall),
// whether the callee is a global or a local, not through the call's exit or the interpreter.
func TestHostCallInPlace(t *testing.T) {
	if !load.Supported {
		t.Skip("no baseline tier on this platform")
	}
	defer SetNoNativeForTest(false)()
	defer SetNativeThresholdForTest(0)()
	art, err := compiler.CompileWith("", "<site>", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	calls, inPlace := 0, 0
	f, err := r.NewHostFunc("f", None, func(args []Value, _ []string, _ []Value) (Value, error) {
		calls++
		var pcs [32]uintptr
		for frames := goruntime.CallersFrames(pcs[:goruntime.Callers(1, pcs[:])]); ; {
			frame, more := frames.Next()
			if strings.HasSuffix(frame.Function, ".(*Runtime).GoCall") {
				inPlace++
			}
			if !more {
				return args[0], nil
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetAttr(main, "f", f); err != nil {
		t.Fatal(err)
	}
	src := `def loops(n):
    g = f
    for i in range(n):
        assert f(i) == i
        assert g(i) == i

loops(1000)
`
	if err := r.Exec("<site>", src); err != nil {
		t.Fatal(err)
	}
	// A call Go has something to see to first (a collection, an interrupt) is not made in place.
	if calls != 2000 || inPlace < 1900 {
		t.Fatalf("%d of %d host calls made in place", inPlace, calls)
	}
}

// A host function's call that machine code makes in place (jitcore's handGoCall) names its call site
// as the interpreter's does (the site GoCall reads from the exit's code, jitcore.HandoffCode): a
// traceback through a call that raised gives the call's line, and so does the caller's frame seen
// from a function the host function calls back.
func TestHostCallSite(t *testing.T) {
	art, err := compiler.CompileWith("", "<site>", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	fail, err := r.NewHostFunc("fail", None, func(args []Value, _ []string, _ []Value) (Value, error) {
		if args[0].Payload%3 == 1 {
			return Value{}, RaiseNew("ValueError", "odd")
		}
		return args[0], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	back, err := r.NewHostFunc("back", None, func(args []Value, _ []string, _ []Value) (Value, error) {
		return r.Call(args[0], nil, nil, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]Value{"fail": fail, "back": back} {
		if err := r.SetAttr(main, name, f); err != nil {
			t.Fatal(err)
		}
	}
	src := `import sys

def raised(n):
    seen, s = set(), 0
    for i in range(n):
        try:
            s += fail(i)
        except ValueError as e:
            seen.add(e.__traceback__.tb_lineno)
    assert seen == {7}, seen
    assert s == sum(i for i in range(n) if i % 3 != 1), s

def where():
    return sys._getframe(1).f_lineno

def called(n):
    seen = set()
    for i in range(n):
        seen.add(back(where))
    assert seen == {19}, seen

raised(3000)
called(3000)
`
	if err := r.Exec("<site>", src); err != nil {
		t.Fatal(err)
	}
}

package runtime

import (
	"bytes"
	"os"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestNativeBuiltinKernels: calls of the builtins with kernels (nativebuiltins.go) from machine code
// are answered there, each kernel answering some, and print what the interpreter prints, the calls
// the kernels decline and the reference counts included.
func TestNativeBuiltinKernels(t *testing.T) {
	src, err := os.ReadFile("testdata/nativekernels.py")
	if err != nil {
		t.Fatal(err)
	}
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(string(src), "nativekernels.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	want, _ := run(false)
	got, r := run(true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	core := map[string]bool{}
	for _, g := range jitcore.GenBuiltins {
		for _, b := range g.Py {
			core[b.Holder+"."+b.Name] = g.Core
		}
	}
	for _, h := range r.NativeBuiltinHits() {
		if !strings.HasPrefix(h.Name, "str.") {
			continue
		}
		if h.Hits == 0 || h.Declines == 0 && !core[h.Name] {
			t.Errorf("%s: %d calls answered by its kernel, %d declined", h.Name, h.Hits, h.Declines)
		}
	}
	if r.Stats.CallHandoffs[CallKernel] == 0 {
		t.Errorf("no call a kernel declined handed off: %v", r.Stats.CallHandoffs)
	}
}

// TestNativeBuiltinCounts: a kernel's answer lets go of the call's counted arguments and of the
// destination's old value as the interpreter does, and one that would free its object leaves the
// call done to Go. callable and the type bool are bound, for the test, to the kernel of
// Array.isArray, which answers false for any Python value but a function (bool of an empty
// container).
func TestNativeBuiltinCounts(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	old := pyKernels
	pyKernels = func() []pyKernel {
		return append(old(), pyKernel{"builtins", "callable", jitcore.HandIsArray, 1, false},
			pyKernel{"builtins", "bool", jitcore.HandIsArray, 1, false})
	}
	defer func() { pyKernels = old }()
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
import sys

class C:
    pass

def loop(xs, n):
    got = 0
    r = None
    for _ in range(n):
        for x in xs:
            r = callable(x)
            got += callable([x, x])
            got += callable((x,)) + callable({1: x})
            got += callable(C())
            got += bool([]) + bool({}) + bool(set())
    return got, r

xs = [[1, 2], {"a": 1}, (3, 4), C(), [], 5, 2.5, None, "s"]
before = [sys.getrefcount(x) for x in xs]
print(loop(xs, 40))
print([sys.getrefcount(x) - b for x, b in zip(xs, before)])
`
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(src, "counts.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r
	}
	want, _ := run(false)
	got, r := run(true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
	for _, h := range r.NativeBuiltinHits() {
		if (h.Name == "builtins.callable" || h.Name == "builtins.bool") && h.Hits == 0 {
			t.Errorf("no call of %s answered by its kernel", h.Name)
		}
	}
	if r.Stats.CallsDone == 0 {
		t.Error("no answered call left a release that would free to Go")
	}
}

//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A kernel that mutates a container, run from machine code, declines one in the sealed prefix, whose
// stores go through the write barrier in Go, and answers for a young one.
func TestSealedKernelDeclines(t *testing.T) {
	r, sealed := sealedRuntime(t)
	young, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	callee := Value{Kind: model.KBuiltin, Payload: uint64(methods[methodKey{model.KList, "append"}])}
	declines := func(l Value) bool {
		r.m.WriteUint64(mem.HdrCoreOut, 0)
		region := []value.Value{{}, callee, l, None}
		return jitcore.Call(jitcore.GenPyListAppend, r.m.Bytes(), region, 2)
	}
	if !declines(Value{Kind: model.KList, Payload: uint64(sealed)}) {
		t.Fatal("list.append answered for a sealed list")
	}
	if declines(young) {
		t.Fatal("list.append declined a young list")
	}
}

// With generations, a kernel that mutates a container declines every one from machine code, old or
// young, which leaves the write barrier to the Go entry (rememberRun).
func TestYoungKernelDeclines(t *testing.T) {
	r, old := youngRuntime(t)
	young, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	callee := Value{Kind: model.KBuiltin, Payload: uint64(methods[methodKey{model.KList, "append"}])}
	declines := func(l Value) bool {
		r.m.WriteUint64(mem.HdrCoreOut, 0)
		region := []value.Value{{}, callee, l, None}
		return jitcore.Call(jitcore.GenPyListAppend, r.m.Bytes(), region, 2)
	}
	if !declines(Value{Kind: model.KList, Payload: uint64(old)}) || !declines(young) {
		t.Fatal("list.append answered from machine code with generations")
	}
}

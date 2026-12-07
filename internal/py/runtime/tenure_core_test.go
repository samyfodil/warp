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

// With generations, a kernel that mutates a container declines an old one from machine code until the
// remembered set holds it, which leaves the write barrier to the Go entry (rememberRun), and answers
// for a young one.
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
	oldList := Value{Kind: model.KList, Payload: uint64(old)}
	if !declines(oldList) {
		t.Fatal("list.append answered for an old list the remembered set does not hold")
	}
	if declines(young) {
		t.Fatal("list.append declined a young list")
	}
	r.m.Barrier(old)
	if declines(oldList) {
		t.Fatal("list.append declined an old list the remembered set holds")
	}
}

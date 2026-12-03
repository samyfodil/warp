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
	callee := Value{model.KBuiltin, uint64(methods[methodKey{model.KList, "append"}])}
	declines := func(l Value) bool {
		r.m.WriteUint64(mem.HdrCoreOut, 0)
		region := []value.Value{{}, value.FromPair(callee), value.FromPair(l), value.FromPair(None)}
		return jitcore.Call(jitcore.GenPyListAppend, r.m.Bytes(), region, 2)
	}
	if !declines(Value{model.KList, uint64(sealed)}) {
		t.Fatal("list.append answered for a sealed list")
	}
	if declines(young) {
		t.Fatal("list.append declined a young list")
	}
}

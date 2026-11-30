//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreCallFromGo runs str.lower's machine code from Go (jitcore.Call) on strings and wants the
// Go builtin's answer for each one it answers, and some answered.
func TestCoreCallFromGo(t *testing.T) {
	r, list := kernelRuntime(t)
	callee := Value{model.KBuiltin, uint64(methods[methodKey{value.KindString, "lower"}])}
	answered := 0
	for _, s := range list("strs") {
		if s[0] != value.KindString {
			continue
		}
		region := []value.Value{{}, value.FromPair(callee), value.FromPair(s)}
		if jitcore.Call(jitcore.GenPyStrLower, r.m.Bytes(), region, 1) {
			continue
		}
		sp := mem.Ref(r.m.ReadUint64(mem.HdrStackSP))
		got := Value(r.m.ReadSlot(sp + mem.FrameHeaderSize))
		in, _ := r.strValue(s)
		if g, ok := r.strValue(got); !ok || g != strings.ToLower(in) {
			t.Errorf("lower(%q) = %q (%v)", in, g, got)
		}
		answered++
	}
	t.Logf("answered %d", answered)
	if answered == 0 {
		t.Fatal("the machine code answered none")
	}
}

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestPythonArtifactRefused pins that a Python artifact never reaches the JavaScript VM (docs/56): its
// ops would mean nothing to the JS handlers.
func TestPythonArtifactRefused(t *testing.T) {
	var e bytecode.Emitter
	e.Emit(bytecode.OpLoadConst, 0, 0, 0)
	e.Emit(bytecode.OpReturn, 0, 0, 0)
	art := &bytecode.Artifact{Lang: bytecode.LangPy, Code: e.Code(), Constants: []value.Value{value.Undefined},
		Funcs: []bytecode.FuncProto{{Name: "<module>", NumRegs: 1, Length: uint32(len(e.Code()))}}}
	v := New(mem.New(1<<20, 1<<16))
	if err := v.LoadByteCode(art); err == nil || !strings.Contains(err.Error(), "not JavaScript") {
		t.Fatalf("LoadByteCode(py) = %v, want a refusal", err)
	}
}

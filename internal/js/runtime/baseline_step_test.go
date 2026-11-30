//go:build arm64 || amd64

package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestBaselineStepStackLimit: a handoff step with no room left on the stack for its mark throws the
// RangeError a JS catch sees, not the arena's stack-limit error.
func TestBaselineStepStackLimit(t *testing.T) {
	v := New(mem.New(1<<24, 1<<16), WithNative())
	if err := v.LoadProgram(compileProgram(t, "0")); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := v.mem.PushFrame(0); err != nil {
			break
		}
	}
	_, _, err := v.baselineStep(0, 0, 0)
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("step at the stack limit: %v (%T), want a thrown RangeError", err, err)
	}
}

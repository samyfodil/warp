//go:build amd64 || arm64

package runtime

import (
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// spreadKernel is CopyDataProperties(dst, src) run by the machine code a literal's spread runs
// (handObjSpread); false where it hands off, for opSpread to do.
func (vm *VM) spreadKernel(dst, src value.Value) bool {
	region := [2]value.Value{dst, src}
	return !jitcore.CallSlots(jitcore.HandObjSpread, vm.mem.Bytes(), region[:], jitcore.Ops(0, 1, 0, 0))
}

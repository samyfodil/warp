//go:build amd64

package baseline

import (
	"errors"

	"github.com/samyfodil/warp/internal/codegen/amd64"
	"github.com/samyfodil/warp/internal/load"
)

// newCode makes l's code executable in a frame of l.FrameSlots, its jumps to kernels resolved.
func newCode(l *Linked, kernels []kernelRef) (*load.CompiledFn, error) {
	return amd64.NewBaselineFn(l.Code, kernels, l.Yields, l.FrameSlots, int(l.CallEntry))
}

// placedFar reports whether newCode's err is code placed past its kernel jumps' reach.
func placedFar(err error) bool { return errors.Is(err, amd64.ErrFar) }

// KernelsNear reports whether baseline code is placed in a direct jump's reach of the kernels: a
// Linker for code that is not enters them through the kernel table (SetIndirect).
func KernelsNear() bool { return amd64.KernelsNear() }

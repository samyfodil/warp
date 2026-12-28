package runtime

import (
	"errors"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/codegen/amd64"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
)

// newBaselineFn makes linked baseline code executable, its kernel jumps set where it is placed.
func newBaselineFn(l *baseline.Linked, kernels []amd64.KernelRef) (*load.CompiledFn, error) {
	c, err := amd64.NewBaselineFn(l.Code, kernels, l.Yields, l.FrameSlots, int(l.CallEntry))
	if err == nil {
		c.SetSiteEntry(int(l.SiteEntry))
	}
	return c, err
}

// placedFar reports whether newBaselineFn's err is code placed past its kernel jumps' reach.
func placedFar(err error) bool { return errors.Is(err, amd64.ErrFar) }

// kernelsNear reports whether baseline code is placed in a direct jump's reach of the kernels.
func kernelsNear() bool { return amd64.KernelsNear() }

// newKernelContFn makes the code of the function a kernel's continuation frame is a frame of
// (jitcore.KernelContCode) executable, in a frame of frameSlots.
func newKernelContFn(frameSlots uint32) (*load.CompiledFn, error) {
	return amd64.NewBaselineFn(jitcore.KernelContCode(), nil, nil, frameSlots, 0)
}

// newTier2Fn makes a compiled hot function's code executable (newBaselineFn), in a frame of frameSlots.
func newTier2Fn(c *baseline.Tier2Code, frameSlots uint32) (*load.CompiledFn, error) {
	f, err := amd64.NewBaselineFn(c.Code, c.Kernels, c.Yields, frameSlots, int(c.CallEntry))
	if err == nil {
		f.SetSiteEntry(int(c.SiteEntry))
	}
	return f, err
}

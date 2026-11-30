//go:build arm64 && (linux || darwin)

package arm64

import (
	"errors"
	"unsafe"

	"github.com/samyfodil/warp/internal/execmem"
	"github.com/samyfodil/warp/internal/jitcore"
)

// mapExec places code where it can run (execmem: packed with other functions, never writable and
// executable through the same view), place told where first (execmem.MapAt). It returns the code
// there and its entry pointer.
func mapExec(code []byte, place func(at, carried uintptr) bool) ([]byte, *byte, error) {
	if len(code) == 0 {
		return nil, nil, ErrEmptyCode
	}
	page, err := execmem.MapAt(code, place)
	if errors.Is(err, execmem.ErrFar) {
		return nil, nil, ErrFar
	}
	if err != nil {
		return nil, nil, err
	}
	return page, &page[0], nil
}

// KernelsNear reports whether code is placed where its jumps reach the kernels, near them
// (execmem.SetNear) or near its chunk's copy of them (execmem.Carry): templates enter kernels
// through the kernel table where it is not (baseline.Linker.SetIndirect).
func KernelsNear() bool { return execmem.NearPlacement || execmem.Carrying() }

// The chunks go where their kernel jumps reach every kernel, or, where the platform does not place
// them (macOS), carry a copy of the kernels' code that their jumps reach.
func init() {
	lo, hi := ^uintptr(0), uintptr(0)
	for k := range jitcore.NumHand {
		lo, hi = min(lo, jitcore.Addr(k)), max(hi, jitcore.Addr(k))
	}
	execmem.SetNear(lo, hi, KernelReach)
	text := jitcore.Text()
	kernelText = uintptr(unsafe.Pointer(unsafe.SliceData(text)))
	if !execmem.NearPlacement && lo >= kernelText && hi < kernelText+uintptr(len(text)) && jitcore.SelfContained(text) {
		execmem.Carry(text)
	}
}

// munmap releases code mapExec placed.
func munmap(page []byte) error {
	execmem.Unmap(page)
	return nil
}

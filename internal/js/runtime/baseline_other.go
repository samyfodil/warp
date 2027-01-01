//go:build !arm64 && !amd64

package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// There is no baseline tier on this architecture (docs/71): every function runs on the bytecode tier.
type baselineState struct{}

const baselineOn = false

// SetBaselineForTest is a no-op where there is no baseline tier.
func SetBaselineForTest(bool) (restore func()) { return func() {} }

func (vm *VM) baselineLink(int) *shared.Fn { return nil }

func (vm *VM) siteTables(*bytecode.Artifact) ([]uint32, error) { return nil, nil }

func (vm *VM) callSiteTables(*bytecode.Artifact) ([]uint32, error) { return nil, nil }

func siteMiss() uint64 { return 0 }

func (vm *VM) baselineOwns(int) bool { return false }

func (vm *VM) baselineFn(int) bool { return false }

func (vm *VM) baselineGenSlots(int) uint32 { return 0 }

func (vm *VM) genRunBaseline(mem.Ref, int, int) (value.Value, bool, error) {
	return value.Undefined, false, nil
}

// There is no second tier either.
type tier2State struct{}

// Tier2Stats counts a VM's second-tier events.
type Tier2Stats struct {
	Recording, Queued, Installed, Declined, Entries, OSR, Panics, Reverted, Reoptimized uint64
	Inlined, FrameExits, Overflows, Bails                                               uint64
	Births, Virtual, Materialized                                                       uint64
	Declines, Reverts, Deopts, Refused                                                  map[string]uint64
}

func (vm *VM) tier2Birth(mem.Ref, int, int) int { return 0 }

func (vm *VM) markBirthSpill() {}

func (vm *VM) countBail(int, int) {}

func (vm *VM) initTier2() {}

// Tier2Stats reports no second tier.
func (vm *VM) Tier2Stats() (Tier2Stats, bool) { return Tier2Stats{}, false }

func (vm *VM) tier2Counters(*bytecode.Artifact) (value.Value, error) { return value.Undefined, nil }

func (vm *VM) tier2Yield(int, *shared.Fn, int) (*shared.Fn, int, bool) { return nil, 0, false }

func (vm *VM) tier2Deopt(mem.Ref, int, int) (mem.Ref, int, int, int, error) { return 0, 0, 0, 0, nil }

func (vm *VM) releaseFnCode(idx int) {
	if idx < len(vm.nat.Fns) {
		vm.nat.Fns[idx] = nil
	}
}

type profiledUnit struct{}

func (vm *VM) noteProfiled(*bytecode.Artifact, UnitCache, evalCacheKey) {}

func (vm *VM) saveProfiles() {}

func (vm *VM) tier2RecordSetter(mem.Ref, int, uint32) {}

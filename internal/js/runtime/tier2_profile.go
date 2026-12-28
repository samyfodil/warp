//go:build arm64 || amd64

package runtime

import (
	"math"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/unitcache"
)

// Persisted feedback (docs/93 §3.2): a unit from the unit cache keeps a profile record beside it, one
// byte per function, of what the second tier did with the function in earlier runs. A function that
// went hot starts its next run one call from warm, so it reaches its tier-2 code without the warm-up;
// one the tier declined (or reverted) never ticks again. Every speculation tier-2 code makes is still
// a guard, so a stale record costs time, never results.
//
// A byte's low two bits are its function's outcome, the next two how many runs since one confirmed
// it: a record no run confirms for profileMaxAge runs is dropped, so a changed workload moves it.
const (
	profHot      = 1
	profDeclined = 2

	profileMaxAge = 3
)

// A profiledUnit is a cached unit the VM keeps a profile record for: the store and key it came
// under, and the record its run started with.
type profiledUnit struct {
	st  UnitCache
	key unitcache.Key
	rec []byte
}

// noteProfiled has art, the unit st keeps under the spec of k, take and give its profile record.
func (vm *VM) noteProfiled(art *bytecode.Artifact, st UnitCache, k evalCacheKey) {
	if vm.t2 == nil {
		return
	}
	if _, ok := vm.profiled[art]; ok {
		return
	}
	if vm.profiled == nil {
		vm.profiled = map[*bytecode.Artifact]*profiledUnit{}
	}
	vm.profiled[art] = &profiledUnit{st: st, key: unitSpec(k).Key()}
}

// profiledCounter is the first counter function i of art starts with, from its profile record, and
// whether the record names one.
func (vm *VM) profiledCounter(art *bytecode.Artifact, i int) (uint32, bool) {
	p := vm.profiled[art]
	if p == nil {
		return 0, false
	}
	if p.rec == nil {
		if p.rec = unitcache.LoadProfile(p.st, p.key); len(p.rec) != len(art.Funcs) {
			p.rec = []byte{}
		}
	}
	if i >= len(p.rec) {
		return 0, false
	}
	switch p.rec[i] & 3 {
	case profHot:
		return 0, true
	case profDeclined:
		return math.MaxInt32, true
	}
	return 0, false
}

// saveProfiles gives each profiled unit's store the record of this run merged with the one it
// started with, when the two differ.
func (vm *VM) saveProfiles() {
	if vm.t2 == nil || len(vm.profiled) == 0 {
		return
	}
	for _, m := range vm.modules {
		p := vm.profiled[m.art]
		if p == nil || m.dead {
			continue
		}
		delete(vm.profiled, m.art)
		rec := make([]byte, len(m.art.Funcs))
		changed := len(p.rec) != len(rec)
		for i := range rec {
			var old byte
			if i < len(p.rec) {
				old = p.rec[i]
			}
			idx := int(m.fnBase) + i
			var now byte
			if idx < len(vm.t2.state) {
				switch vm.t2.state[idx] {
				case t2Queued, t2Done:
					now = profHot
				case t2Declined:
					now = profDeclined
				}
				if now == 0 && vm.t2.wentHot[idx] {
					now = profHot
				}
			}
			switch {
			case now != 0:
				rec[i] = now
			case old&3 != 0 && old>>2+1 < profileMaxAge:
				rec[i] = old&3 | (old>>2+1)<<2
			}
			changed = changed || rec[i] != old
		}
		if changed && (len(p.rec) > 0 || slices.ContainsFunc(rec, func(b byte) bool { return b != 0 })) {
			unitcache.SaveProfile(p.st, p.key, rec)
		}
	}
}

package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/unitcache"
)

// UnitCache is the embedder's store of compiled units (unitcache.Store). A unit read back is
// checked against the source it is for and this build, so a stale or damaged one is recompiled,
// never run.
type UnitCache = unitcache.Store

// SetUnitCache has the units of CompileFunction and of named scripts (not eval code) read from and
// written to c (nil: none), unless their ScriptOrigin names a store of its own.
func (vm *VM) SetUnitCache(c UnitCache) { vm.unitCache = c }

// unitSpec is what the unit of k is compiled from.
func unitSpec(k evalCacheKey) unitcache.Spec {
	var o unitcache.Options
	o.Str(k.params).Num(uint64(k.lineOffset)).Num(uint64(k.columnOffset)).Num(uint64(k.extensions)).Num(uint64(k.disabled)).
		Bool(k.deletable).Bool(k.wrapped).Bool(k.eager)
	return unitcache.Spec{Lang: bytecode.LangJS, Name: k.name, Source: k.src, Options: o.Bytes()}
}

// cachedUnit is the unit st holds for k, nil when it holds none this build can run.
func cachedUnit(st UnitCache, k evalCacheKey) *bytecode.Artifact {
	return unitcache.Load(st, unitSpec(k))
}

// storeUnit gives st the unit just compiled for k.
func storeUnit(st UnitCache, k evalCacheKey, a *bytecode.Artifact) {
	unitcache.Save(st, unitSpec(k), a)
}

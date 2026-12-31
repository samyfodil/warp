//go:build arm64 || amd64

package runtime

import (
	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// baselineOn runs the functions a native VM (WithNative) calls on baseline code (docs/67, docs/71),
// linked from templates at their first call. Off, they run on the bytecode tier.
var baselineOn = true

// SetBaselineForTest turns the baseline tier on or off, returning the func that restores it.
func SetBaselineForTest(v bool) (restore func()) {
	old := baselineOn
	baselineOn = v
	return func() { baselineOn = old }
}

// baselineState is a VM's baseline tier: the functions it could not link, and its linker.
type baselineState struct {
	refused map[int]bool
	linker  baseline.Linker
}

// siteTables counts the property sites of art's functions (baseline.Linker.SetSites): per function
// its count of sites, 0 for one with none, whose table siteTable makes when the function first links,
// as V8 makes a function's feedback vector only once it runs. Nil for a VM whose functions never run
// baseline code.
func (vm *VM) siteTables(art *bytecode.Artifact) ([]uint32, error) {
	if !baselineOn || !vm.useNative {
		return nil, nil
	}
	counts := make([]uint32, len(art.Funcs))
	for i := range art.Funcs {
		fn := &art.Funcs[i]
		counts[i] = uint32(baseline.PropSites(art.Code[fn.Entry : fn.Entry+fn.Length]))
	}
	for _, c := range counts {
		if c != 0 {
			return counts, nil
		}
	}
	return nil, nil
}

// siteTable is the property-site table of function fi of module m: its sites' own inline cache
// entries, born cold, in a pinned, untraced cell of its own, made at its first link and kept for
// every relink and its tier-2 code, which address it; 0 for a function with no property site.
func (vm *VM) siteTable(m *module, fi int) (uint32, error) {
	if m.sites == nil || m.sites[fi] == 0 {
		return 0, nil
	}
	if m.siteCells == nil {
		m.siteCells = make([]uint32, len(m.sites))
	}
	if t := m.siteCells[fi]; t != 0 {
		return t, nil
	}
	n := m.sites[fi]
	cell, err := vm.newICCell(n*value.ICEntrySize, n)
	if err != nil {
		return 0, err
	}
	vm.mem.Pin(cell)
	m.pins = append(m.pins, uint32(cell))
	m.siteCells[fi] = uint32(cell)
	return uint32(cell), nil
}

// callSiteTables makes the call-site tables of art's functions (baseline.Linker.SetCallSites), each
// CALL's cache of its callee, all ones until it learns one, in one pinned, untraced cell the unit's
// functions share: per function the offset of its first cache, 0 for one with no CALL. Nil for a VM
// whose functions never run baseline code.
func (vm *VM) callSiteTables(art *bytecode.Artifact) ([]uint32, error) {
	if !baselineOn || !vm.useNative {
		return nil, nil
	}
	tables := make([]uint32, len(art.Funcs)) // each function's count of sites, then its table
	n := uint32(0)
	for i := range art.Funcs {
		fn := &art.Funcs[i]
		tables[i] = uint32(baseline.CallSites(art.Code[fn.Entry : fn.Entry+fn.Length]))
		n += tables[i]
	}
	if n == 0 {
		return nil, nil
	}
	cell, err := vm.mem.Alloc(value.TagInlineCache, 4*n)
	if err != nil {
		return nil, err
	}
	vm.pinOwned(cell)
	at := uint32(cell) + mem.CellHeaderSize
	for i := range n {
		vm.mem.WriteUint32(mem.Ref(at+4*i), 0xFFFFFFFF)
	}
	for i, c := range tables {
		if c != 0 {
			tables[i], at = at, at+4*c
		}
	}
	return tables, nil
}

// siteMiss is the site entry of a function whose own is not entered (jitcore.HandSiteMiss).
func siteMiss() uint64 { return uint64(jitcore.Addr(jitcore.HandSiteMiss)) }

// baselineOwns reports whether flat function idx runs baseline code, when the tier is on: a
// JavaScript function but an env-mode one (direct eval, with), which gets its activation environment
// from the bytecode tier's calls alone (installFrameEnv). The main program's body is a script's
// without a top-level direct eval (Run enters it; a module's main publishes its bindings to the
// module environment record as it starts).
func (vm *VM) baselineOwns(idx int) bool {
	if !baselineOn || !vm.useNative {
		return false
	}
	m := vm.modules[vm.fnMid[idx]]
	fn := m.art.Funcs[idx-int(m.fnBase)]
	if idx == 0 && (m.art.ModuleRecord != nil || fn.TopLevelEval) {
		return false
	}
	return m.art.Lang == bytecode.LangJS && fn.EnvRole == bytecode.EnvNone
}

// baselineFn reports whether flat function idx runs baseline code.
func (vm *VM) baselineFn(idx int) bool { return vm.nativeFn(idx) != nil }

// baselineGenSlots links generator or async function idx's baseline code when the tier owns it and
// returns the frame its code takes, which the heap frame of each generator born from now on must
// hold (docs/68); 0 when it has none.
func (vm *VM) baselineGenSlots(idx int) uint32 {
	cf, ok := vm.callCf(idx)
	if !ok {
		return 0
	}
	return cf.FrameSlots()
}

// genRunBaseline runs the parked heap frame of generator or async function idx on its baseline code
// from instruction pc until it parks, returns or throws, as dispatch would on the bytecode tier
// (docs/68): the code enters at that instruction's offset, a park is the step that ends the
// activation (driveNativeExits), and the frame's sentinel call record makes a return the Go-entered
// one. It reports false, running nothing, when the function has no baseline code or the frame was
// born too small for it (before the function linked).
func (vm *VM) genRunBaseline(frame mem.Ref, idx, pc int) (value.Value, bool, error) {
	f := vm.nativeFn(idx)
	if f == nil || (vm.mem.Cell(frame).Size-uint32(mem.CellHeaderSize))/uint32(mem.SlotSize) < f.Code.FrameSlots() {
		return value.Undefined, false, nil
	}
	off := int(f.Offsets[(pc-int(vm.protoRef(uint32(idx)).Entry))/bytecode.InstrSize])
	savedCurrent := vm.mem.ReadUint64(mem.HdrCurrent)
	defer vm.mem.WriteUint64(mem.HdrCurrent, savedCurrent)
	vm.writeNativeSentinelRecord(frame, f.NumRegs)
	// The record's low word, which a sentinel leaves free, names the generator running the frame for
	// its code (OpGenStart's and OpYield's templates).
	vm.mem.WriteUint32(frame+regBase+mem.Ref(f.NumRegs)*mem.SlotSize, vm.curGen)
	vm.lastRanNative = true
	vm.genBaselineRuns++
	v, err := vm.driveNativeFrom(frame, frame, idx, 0, off)
	return v, true, err
}

// baselineLink links flat function idx's baseline code and installs it; nil when the tier does not
// own the function (baselineOwns), it has code, or it cannot be linked.
func (vm *VM) baselineLink(idx int) *shared.Fn {
	if !vm.baselineOwns(idx) || vm.nativeFn(idx) != nil {
		return nil
	}
	b := vm.base
	if b == nil {
		b = &baselineState{refused: map[int]bool{}}
		b.linker.SetIndirect(!kernelsNear())
		b.linker.SetCounting(vm.t2 != nil)
		b.linker.SetShapes(vm.shapes)
		vm.base = b
	}
	if b.refused[idx] {
		return nil
	}
	m := vm.modules[vm.fnMid[idx]]
	sites, err := vm.siteTable(m, idx-int(m.fnBase))
	if err != nil {
		b.refused[idx] = true
		return nil
	}
	b.linker.SetSites(sites)
	var calls uint32
	if m.callSites != nil {
		calls = m.callSites[idx-int(m.fnBase)]
	}
	b.linker.SetCallSites(calls)
	l, err := b.linker.Link(m.art, idx-int(m.fnBase), idx)
	if err != nil {
		b.refused[idx] = true
		return nil
	}
	cf, err := newBaselineFn(l, b.linker.Kernels())
	if placedFar(err) {
		// Code placed out of a direct jump's reach of the kernels: this function and every one after
		// enter them through the kernel table.
		b.linker.SetIndirect(true)
		if l, err = b.linker.Link(m.art, idx-int(m.fnBase), idx); err == nil {
			cf, err = newBaselineFn(l, b.linker.Kernels())
		}
	}
	b.linker.Trim()
	if err != nil {
		b.refused[idx] = true
		return nil
	}
	p := &m.art.Funcs[idx-int(m.fnBase)]
	f := &shared.Fn{Code: cf, NumRegs: l.NumRegs, Metas: uint16(l.FrameSlots) - l.NumRegs,
		NeedsNewTarget: l.NeedsNewTarget, Offsets: l.Offsets, ColdOffs: l.ColdOffs, ColdPCs: l.ColdPCs, Slots: frameSlots(p),
		Sites: sites, CallSites: calls,
		Plain:  !p.IsClassCtor && !p.IsGenerator && !p.IsAsync && !p.UsesArguments && !p.HasRest,
		Strict: p.Strict, Legacy: hasLegacyAccessors(p), Params: p.NumParams}
	vm.nat.Install(idx, f)
	// A unit registered since the table was last published left it short of this function: a return
	// into one resolves through its entry there.
	if vm.nat.Tab == 0 || idx >= vm.nat.TabEntries() {
		if vm.installNativeTable() != nil {
			vm.nat.Fns[idx] = nil
			b.refused[idx] = true
			return nil
		}
	}
	vm.fillNativeTabEntry(idx)
	if vm.t2 != nil {
		vm.t2.linked(idx, l)
	}
	if vm.perfMapHost != nil {
		vm.perfMapNote(idx, f, cf.EntryAddr(), cf.MappedBytes(), "b")
	}
	return f
}

// releaseFnCode drops flat function idx's machine code, which the code's finalizer then unmaps, its
// native table entry and its second-tier state: idx's module died, so nothing calls it again.
func (vm *VM) releaseFnCode(idx int) {
	if idx < len(vm.nat.Fns) {
		vm.nat.Fns[idx] = nil
	}
	if vm.nat.Tab != 0 && idx < vm.nat.TabEntries() {
		e := int(vm.nat.Tab) + mem.CellHeaderSize + idx*mem.FnTabEntrySize
		clear(vm.mem.Bytes()[e : e+mem.FnTabEntrySize])
	}
	if vm.base != nil {
		delete(vm.base.refused, idx)
	}
	if t := vm.t2; t != nil {
		if c, ok := t.cells[idx]; ok {
			vm.heap.UnregisterShapeRefs(uint32(c))
			vm.mem.Unpin(c)
			delete(t.cells, idx)
		}
		for _, c := range t.snaps[idx] {
			vm.heap.UnregisterShapeRefs(uint32(c))
			vm.mem.Unpin(c)
		}
		delete(t.snaps, idx)
		if c, ok := t.deopts[idx]; ok {
			vm.mem.Unpin(c)
			delete(t.deopts, idx)
		}
		delete(t.returns, idx)
		delete(t.links, idx)
		delete(t.exits, idx)
		delete(t.births, idx)
		for _, c := range t.birthCells[idx] {
			vm.mem.Unpin(c)
		}
		delete(t.birthCells, idx)
		if idx < len(t.state) {
			t.state[idx] = t2Declined
		}
	}
}

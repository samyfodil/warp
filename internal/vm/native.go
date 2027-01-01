package vm

import (
	"cmp"
	"slices"

	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Native is one runtime's baseline code (docs/71), index-parallel by flat function id: each
// function's code and frame (nil: bytecode only), and the arena's native function table the call
// kernel and the return stubs dispatch through. It also owns the parked-exit registry the collector
// walks.
type Native struct {
	M   *mem.Memory
	Fns []*Fn

	// Tab is the native function table cell (pinned; 0 = none), TabCap its entry capacity.
	Tab    mem.Ref
	TabCap uint32

	// ExitStack is the parked-exit registry cell (exitstack.go), 0 until first used.
	ExitStack uint32

	// SiteMiss is the address of the site entry an entry has when its function's own is not to be
	// entered (mem.FnTabSiteOff).
	SiteMiss uint64
}

// An Fn is a function's baseline code and frame: a window of NumRegs slots, then Metas metadata
// slots (the call record, this, the function object and, with NeedsNewTarget, new.target), and
// each instruction's code offset (Offsets).
type Fn struct {
	Code           *load.CompiledFn
	NumRegs        uint16
	Metas          uint16
	NeedsNewTarget bool
	Offsets        []int32
	// ColdOffs and ColdPCs are the cold parts of the instructions' code, in islands apart from the rest
	// (baseline.Linked): where each starts, ascending, and its instruction, -1 where an island ends.
	ColdOffs, ColdPCs []int32
	// Slots is the frame as the bytecode tier lays it out, the window and metadata the collector walks
	// while a step runs in the frame.
	Slots uint32
	// Tier2 is the second tier's body after the baseline code (docs/74), nil for baseline code alone.
	Tier2 *Tier2Body
	// Sites is the function's property-site table, its sites' own inline cache entries
	// (baseline.Linker.SetSites), 0 for none.
	Sites uint32
	// CallSites is the function's call-site table, its calls' caches of their callee
	// (baseline.Linker.SetCallSites), 0 for none.
	CallSites uint32
	// Plain marks a function a call from Go may enter straight into its code: no class constructor,
	// generator, async body, arguments object or rest parameter. Strict and Params are what that entry
	// binds this and the arguments by, and Legacy, a sloppy ordinary function, that it records the
	// arguments for the function's legacy arguments to read.
	Plain, Strict, Legacy bool
	Params                uint16
}

// A Tier2Body is where a function's newest body is in its code, which starts with its baseline code at
// the baseline offsets (Offsets) and its earlier bodies after it (docs/74): Start, where the first
// body starts; Entry, where calls run the newest (-1: none, the function went back to its baseline
// code); OSR, per instruction, where an activation stopped there continues in it (-1: none); and
// every body's instructions, PCOffs ascending with PCs index-parallel, for a resume offset at or
// past Start. Src is what the code was placed from, the base of the next body.
type Tier2Body struct {
	Start, Entry int
	OSR          []int32
	PCOffs       []int32
	PCs          []int32
	Src          any
	// Inlined is the code of inlined bodies, ascending, each from a PCOffs offset to the next: what
	// the perf map names it by.
	Inlined []InlinedPC
	// Frames is the code of inlined bodies' templates run on pushed frames, ascending.
	Frames []InlineFrame
}

// InlineFrame is a baseline.InlineFrame.
type InlineFrame struct {
	Lo, Hi, Fn, Redo, Next, Resume, PC int32
}

// InlineAt is the template run on pushed frames whose code offset off is in: past its start, up to
// its end, where a handoff or a call in it resumes.
func (t *Tier2Body) InlineAt(off int) (InlineFrame, bool) {
	i, _ := slices.BinarySearchFunc(t.Frames, off, func(f InlineFrame, off int) int { return cmp.Compare(int(f.Hi), off) })
	if i == len(t.Frames) || off <= int(t.Frames[i].Lo) {
		return InlineFrame{}, false
	}
	return t.Frames[i], true
}

// InlinedPC is the code at Off of instruction PC, named Op, of flat function Fn's body inlined.
type InlinedPC struct {
	Off, Fn, PC int32
	Op          string
}

// CodeBytes is the machine code this runtime has installed, in mapped bytes.
func (n *Native) CodeBytes() int {
	total := 0
	for _, f := range n.Fns {
		if f != nil {
			total += f.Code.MappedBytes()
		}
	}
	return total
}

// Install makes f function idx's code.
func (n *Native) Install(idx int, f *Fn) {
	n.GrowTo(idx + 1)
	n.Fns[idx] = f
}

// Release frees every function's code.
func (n *Native) Release() {
	for _, f := range n.Fns {
		if f != nil {
			f.Code.Free()
		}
	}
	n.Fns = nil
}

// GrowTo extends the per-function slice to cnt functions.
func (n *Native) GrowTo(cnt int) {
	for len(n.Fns) < cnt {
		n.Fns = append(n.Fns, nil)
	}
}

// TabEntries is the number of entries the published table covers.
// TabRealm is flat function idx's realm number in the native table (mem.FnTabRealmShift); ok is
// false when it has no entry.
func (n *Native) TabRealm(idx int) (rid uint8, ok bool) {
	if n.Tab == 0 || idx >= n.TabEntries() {
		return 0, false
	}
	e := n.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
	return n.M.ReadUint8(e + mem.FnTabFlagsOff + 1), true
}

func (n *Native) TabEntries() int { return int(uint32(n.M.ReadUint64(mem.HdrFnTable) >> 32)) }

// InstallTable publishes a native function table covering every function: grown (doubling, the
// old entries copied) when the function count passed its capacity.
func (n *Native) InstallTable() error {
	m := n.M
	cnt := uint32(len(n.Fns))
	old, oldEntries := n.Tab, uint32(m.ReadUint64(mem.HdrFnTable)>>32)
	if cnt == 0 {
		m.WriteUint64(mem.HdrFnTable, 0)
		n.Tab, n.TabCap = 0, 0
		if old != 0 {
			m.Unpin(old)
		}
		return nil
	}
	if old != 0 && cnt <= n.TabCap {
		m.WriteUint64(mem.HdrFnTable, uint64(old+mem.CellHeaderSize)|uint64(cnt)<<32)
		return nil
	}
	m.WriteUint64(mem.HdrFnTable, 0)
	n.Tab = 0
	newCap := max(cnt, 2*n.TabCap, 64)
	cell, err := m.Alloc(value.TagNativeFnTable, newCap*mem.FnTabEntrySize)
	if err != nil {
		n.Tab = old // the old table is still the live one; leave it published
		if old != 0 {
			m.WriteUint64(mem.HdrFnTable, uint64(old+mem.CellHeaderSize)|uint64(oldEntries)<<32)
		}
		return err
	}
	m.Pin(cell)
	if old != 0 {
		if size := mem.Ref(oldEntries) * mem.FnTabEntrySize; size > 0 {
			src := old + mem.Ref(mem.CellHeaderSize)
			dst := cell + mem.Ref(mem.CellHeaderSize)
			for off := mem.Ref(0); off < size; off += 8 {
				m.WriteUint64(dst+off, m.ReadUint64(src+off))
			}
		}
		m.Unpin(old) // the previous table: reclaimed by the next sweep
	}
	n.Tab, n.TabCap = cell, newCap
	m.WriteUint64(mem.HdrFnTable, uint64(cell+mem.CellHeaderSize)|uint64(cnt)<<32)
	return nil
}

// A TabEntry is what a function's table entry holds besides its code: its parameter count, its
// flags (mem.FnTabFlag*), its constant pool and how many window bytes a call zeroes (0: all).
type TabEntry struct {
	NumParams uint16
	Flags     uint32
	Consts    mem.Ref
	ZeroBytes uint32
}

// Fill writes function idx's table entry.
func (n *Native) Fill(idx int, te TabEntry) {
	if n.Tab == 0 || idx >= n.TabEntries() || idx >= len(n.Fns) || n.Fns[idx] == nil {
		return
	}
	m, f := n.M, n.Fns[idx]
	e := n.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
	m.WriteUint64(e+mem.FnTabAddrOff, f.Code.EntryAddr())
	frameBytes := uint32(mem.FrameHeaderSize) + f.Code.FrameSlots()*uint32(mem.SlotSize)
	m.WriteUint64(e+mem.FnTabFrameOff, uint64(frameBytes)|uint64(uint32(f.NumRegs)*uint32(mem.SlotSize))<<32)
	m.WriteUint64(e+mem.FnTabParamsOff, uint64(te.NumParams)|uint64(te.Flags)<<32)
	zero := frameBytes - uint32(mem.FrameHeaderSize)
	if te.ZeroBytes > 0 && te.ZeroBytes < zero {
		zero = te.ZeroBytes
	}
	m.WriteUint64(e+mem.FnTabConstsOff, uint64(te.Consts)+uint64(mem.CellHeaderSize)|uint64(zero)<<32)
	m.WriteUint64(e+mem.FnTabCallOff, f.Code.CallEntryAddr())
	site := f.Code.SiteEntryAddr()
	if site == 0 || te.Flags&siteless != 0 {
		site = n.SiteMiss
	}
	m.WriteUint64(e+mem.FnTabSiteOff, site)
}

// siteless are the flags of a function whose site entry is not entered: one the call kernel does not
// enter directly, or whose frame it writes more of than the parameters.
const siteless = mem.FnTabFlagNoDirect | mem.FnTabFlagPy | mem.FnTabFlagArgc | mem.FnTabFlagRest | mem.FnTabFlagAsync

// Unfill clears function idx's table entry: nothing calls it in machine code.
func (n *Native) Unfill(idx int) {
	if n.Tab == 0 || idx >= n.TabEntries() {
		return
	}
	e := n.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
	for off := mem.Ref(0); off < mem.FnTabEntrySize; off += 8 {
		n.M.WriteUint64(e+off, 0)
	}
	n.M.WriteUint64(e+mem.FnTabSiteOff, n.SiteMiss)
}

// StopDirect makes function idx's calls take the bytecode tier's call path (FnTabFlagNoDirect).
func (n *Native) StopDirect(idx int) {
	if n.Tab == 0 || idx >= n.TabEntries() {
		return
	}
	e := n.Tab + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.FnTabEntrySize
	w := n.M.ReadUint64(e + mem.FnTabParamsOff)
	w &^= uint64(mem.FnTabFlagAsync|mem.FnTabFlagAsyncTry) << 32
	n.M.WriteUint64(e+mem.FnTabParamsOff, w|uint64(mem.FnTabFlagNoDirect)<<32)
	n.M.WriteUint64(e+mem.FnTabSiteOff, n.SiteMiss)
}

// StopAllDirect is StopDirect of every function.
func (n *Native) StopAllDirect() {
	if n.Tab == 0 {
		return
	}
	for i := range n.TabEntries() {
		n.StopDirect(i)
	}
}

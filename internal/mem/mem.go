// Package mem implements the flat memory substrate for a single VM instance.
//
// One []byte backing holds two non-overlapping regions:
//
//	[0, nullZone)              reserved  — offset 0 is the null Ref; never allocated
//	[nullZone, heapBase)       STACK     — LIFO call frames and register windows; no GC
//	[heapBase, frontier)       HEAP      — bump buffer + best-fit free-list; non-moving mark-sweep
//	[frontier, cap)            unused
//
// Allocation strategy:
//   - Alloc bumps the ALLOCATION BUFFER [HdrHeapNext, HdrHeapLimit), which the lowered tiers'
//     inline allocators bump too. The buffer is either the tail [frontier, len(mem)) or a free
//     block of at least labMin bytes taken off the free-list (an interior buffer).
//   - When the buffer cannot fit a request, Alloc refills it from such a block; failing that it
//     reuses a free cell (exact size, else best-fit and split); failing that it bumps the frontier.
//     Every block it takes is the smallest that fits (best fit; above 4 KB to within its size
//     class, an eighth of a power of two), the buffer's included.
//   - Sweep coalesces consecutive free/dead cells into a single larger block, rebuilds
//     the free-list from scratch, shrinks the frontier when the trailing region is all free,
//     and makes the smallest reclaimed block of at least labMin bytes the buffer.
//
// Together these two ensure the backing does not grow unboundedly: memory freed by the
// collector is coalesced and reused for future allocations of any size.
//
// The package is deliberately JS-agnostic: Tag is an opaque caller-defined byte; the GC mark and the pin
// live in side bitmaps (markBits, pinBits). All JS semantics live above.
package mem

import (
	"fmt"
	"math/bits"
	"os"
	"runtime"
	"sync/atomic"
	"unsafe"
)

// Ref is a 32-bit offset into the Memory backing. 0 is the null Ref.
type Ref = uint32

// MaxCap is the largest memory cap: the bytes a Ref reaches.
const MaxCap = 1 << 32

// CellHeader is the 8-byte prefix of every heap cell.
//
//	Tag     — caller-defined type byte; TagFree (0) means the cell is on the free-list
//	GCFlags — FlagOld, FlagPinned, FlagRemembered; the mark and pin bits are in side bitmaps
//	Aux     — 16 caller-defined bits in the alignment padding (zero extra memory)
//	Size    — total cell size including this header; keeps the heap walkable by size
type CellHeader struct {
	Tag     uint8
	GCFlags uint8
	// 16 free bits in alignment padding (Size is 4-byte aligned), zero extra memory. Caller-defined
	// per-cell scratch: the layer above owns the meaning (e.g. the string layer's lazy tri-state
	// ASCII flag, value.StrAscii*, or the elements-format code, value.ElemFmt*). alloc ALWAYS zeroes
	// this at every birth site (via a single-store header write), so a free-list-reused cell never
	// inherits a previous occupant's Aux bits.
	//
	// Aux shares the 32-bit word at cell offset 0 with Tag and GCFlags, which is what lets a consumer
	// validate a cell's TAG and its caller-defined state in ONE load and ONE compare. A caller doing
	// that must mask GCFlags (byte 1) out: those bits MUTATE at runtime and cannot take part in an
	// equality test. Aux itself never mutates behind the caller's back.
	Aux  uint16
	Size uint32
}

// TagFree marks a cell as recycled. Cells with Tag == TagFree are on the free-list
// and their body bytes may be stale. Alloc zeroes the body before handing a cell back.
const TagFree = uint8(0)

// TagPrefix is the low byte of a cell's prefix word (SetCellPrefix): a walk reaching a block reads
// it where a free block has its header, and so tells a prefixed cell from a free block.
const TagPrefix = uint8(0xFF)

// TagRemSet is the tag of the remembered set's buffer (remset.go), a pinned cell of the memory's own
// that no reference names: no runtime defines the tag.
const TagRemSet = uint8(0xFE)

// CellPrefixSize is the bytes SetCellPrefix puts in front of each cell.
const CellPrefixSize = 8

// GC flag bits stored in CellHeader.GCFlags. The mark and the pin live in the side bitmaps markBits
// and pinBits (see Mark, Pin), so a sweep finds every live cell from the bitmaps alone; FlagPinned
// repeats the pin for inline code, which reads no bitmap.
//
// FlagOld repeats a cell's being old for the write barrier, which tests the header of the cell it
// stores into instead of a bitmap or a boundary: outside a collection a live cell has it when it is
// in the sealed prefix (Tenure) or, in generational mode, marked. A collection sets it on the young
// cells it keeps (promoteYoung, sweepYoung), Unmark clears it, and a full collection marks every
// cell it keeps by its pin alone (markPinned), so such a cell is old as any survivor and the
// barrier remembers what is stored into it.
const (
	FlagOld        uint8 = 1 << 0 // the cell is old: a store of a young ref into it takes Barrier
	FlagPinned     uint8 = 1 << 1 // the cell is pinned (Pin); inline code frees no such cell
	FlagRemembered uint8 = 1 << 2 // old cell already in the remembered set (Barrier dedup)
	// FlagDemoted marks an old cell Unmark made young in generational mode until it is old again: it
	// lies outside the young memory, so inline code does not free it and Go frees it onto its own
	// lists (young.go).
	FlagDemoted uint8 = 1 << 3
)

// Free-block flags, in a TagFree cell's GCFlags. flagSwept marks a block a sweep made, or the part of
// one that nothing has written since, a buffer's remainder or a split's: free since that sweep.
// flagReleased marks such a block whose pages are given back (releasePages).
const (
	flagSwept    uint8 = 1 << 3
	flagReleased uint8 = 1 << 4
	freeFlags          = flagSwept | flagReleased
)

const (
	cellHeaderSize = 8          // == unsafe.Sizeof(CellHeader{})
	smallGranules  = 512        // free-list size classes 1..512 granules (8..4096 B) are direct-indexed; larger use freeLarge
	largeClasses   = 20 * 8     // freeLarge's classes: eight per power of two from 4 KB to 4 GB (largeClass)
	nullZone       = HeaderSize // reserved at the start: null Ref = 0, then the machine-visible header (see header.go)
	pageSize       = 64 << 10   // initial backing and grow granularity: 64 KiB
)

// largeBlock is one free block in the >4 KB tail (freeLarge), whose classes are stacks: append to push,
// swap-remove to take.
type largeBlock struct {
	size uint32
	ref  Ref
}

// largeClass is the freeLarge class of a block of sz > 4 KB bytes: its power of two, then which eighth
// of it. Every block of a class is smaller than every block of the next, so a best fit is the smallest
// fitting block of the first class that has one. A Next.js server's heap keeps thousands of 4 to 64 KB
// free blocks, which one flat slice made every allocation-buffer refill scan; the smallest of a class
// still made it scan the class, 180 blocks a refill and 22,600 a request in generational mode, so a
// class above the request's own gives any of its blocks, at most an eighth more than the best.
func largeClass(sz uint32) int {
	p := bits.Len32(sz) - 1
	return (p-12)<<3 | int(sz>>(p-3))&7
}

// Memory is the single flat backing for one VM. Not safe for concurrent use.
type Memory struct {
	// intrReq and intrPtr implement RequestInterrupt: the request flag, and the HdrInterrupt word of the
	// current backing (republished by grow when the backing moves).
	// Plain fields under sync/atomic's functions, not atomic types: the sweep oracle copies a Memory.
	intrReq uint32
	intrPtr unsafe.Pointer // *uint32
	// attnReq holds the attention bits (attention.go); its header word is HdrAttention, intrPtr+4 in the
	// same backing.
	attnReq uint32
	// requesting counts the RequestInterrupt and SetAttention calls between their two stores, which a
	// withdrawal waits out (settle).
	requesting int32
	// birthMark is the births length at which AttnYoung is raised; negative: never.
	birthMark int
	// sweepGen counts Sweep cycles. A layer above that caches a raw cell ref (e.g. the VM's
	// append-tail memo) tags it with the generation and treats a mismatch as stale — a swept
	// heap may have freed or reused the cell, so refs must not be trusted across a Sweep.
	sweepGen uint64

	mem []byte  // current backing; len(mem) grows on demand up to cap
	cap uintptr // hard ceiling: len(mem) never exceeds cap

	// oomReserve is the bytes under cap no allocation takes while the reserve is closed: the first
	// allocation that fails opens it, so the run unwinding from ErrOutOfMemory and the embedder's next
	// call still find room at the frontier. A live set that fills the arena otherwise leaves its free
	// memory in small blocks, which refuse even a small program's cells. A sweep that leaves the
	// frontier below it closes it again (closeReserve). 0 for an arena too small to spare it.
	oomReserve  uintptr
	reserveOpen bool

	// HEAP region [heapBase, heapNext) — bump + size-classed free-list. The bump pointer itself
	// is NOT a field: it lives in the backing at HdrHeapNext (see header.go) so lowered code can
	// bump-allocate cells without exiting to Go; read/write it via heapNext()/setHeapNext().
	heapBase uintptr
	// heapNextAtSweep snapshots the bump pointer at the end of each Sweep: lowered-tier inline
	// bumps don't tick allocsSinceSweep, so AllocsSinceSweep also reports the pointer having moved.
	heapNextAtSweep uintptr
	obs             allocObserver // ObserveAllocations'
	limBase         uintptr       // the inline allocators' ceiling below no observer's step (setHeapLimit)
	// The ALLOCATION BUFFER (LAB): the bump region [HdrHeapNext, HdrHeapLimit) that Go's alloc and the
	// lowered tiers' inline bumps share. Two states:
	//   - TAIL (labEnd() == 0): the buffer is [heapNext, len(mem)) and heapNext IS the heap frontier.
	//   - INTERIOR (labEnd() != 0): the buffer is a free block taken off the free-list, [heapNext,
	//     labEnd), somewhere below the frontier `top`. Its unallocated bytes are not a cell yet, so
	//     every heap walk (Sweep, Walk, Tenure) first retires it (retireLAB), which writes the
	//     remainder back as one TagFree cell.
	// Without the interior state the inline bump allocators stop hitting after the first collection
	// that leaves a live cell near the frontier: every freed byte is on the free-list, which only Go
	// can reach, so every inline allocation misses into its service and splits a free block there.
	// The buffer's end and its block's flags are arena words (HdrLabEnd), as the cursor is: the inline
	// allocators move an interior buffer to the next block of the refill batch themselves.
	top uintptr // the heap frontier while the LAB is interior (else heapNext() is)
	// batchFrom is the end of the buffer the refill batch was taken behind (fillLABBatch): where the
	// remainder the buffer left when it moved on to the batch's first block ends.
	batchFrom uintptr
	// releaseQ is the page spans a sweep gives back once the collection is timed (flushReleases).
	releaseQ []span
	// Free-list, size-classed by 8-byte granule. Cell sizes are align8'd, so a size maps to a granule
	// count (size>>3). Sizes up to smallGranules granules (4 KB) are direct-indexed in `free` (no hash on
	// the hot Alloc path); the larger tail lives in `freeLarge`. Each bucket is a LIFO stack of
	// recycled Refs. Sweep resets the small buckets with [:0] (retaining capacity), so steady state does
	// no per-cycle bucket re-allocation.
	free       [][]Ref                          // free[size>>3] for size>>3 in [1, smallGranules]; free[0] unused
	freeBits   [smallGranules/64 + 1]uint64     // bit g set ⇒ free[g] may be non-empty (bestFit skips empty classes in O(1))
	freeLarge  [largeClasses][]largeBlock       // free blocks > smallGranules*8 (e.g. coalesced runs) by largeClass
	largeBits  [(largeClasses + 63) / 64]uint64 // bit c set ⇒ freeLarge[c] is non-empty
	freeBytes  uintptr                          // sum of all sizes on the free-list (for Used())
	goFree     uintptr                          // the part of freeBytes on Go's lists (free, freeLarge), not the arena's
	freedSince uintptr                          // bytes Free returned since the last BeginCollection (the heap controller's)

	// STACK region [stackBase=nullZone, stackBase+stackMax) — LIFO, no GC. The stack
	// pointer itself is NOT a field: it lives in the backing at HdrStackSP (see header.go)
	// so generated native code can push/pop frames without exiting to Go. SwitchStack can make a
	// heap cell the active region instead; arenaSP then holds the arena region's stack pointer.
	stackBase uintptr
	stackMax  uintptr
	arenaSP   uintptr

	gcHiWater uintptr // precomputed heap-used watermark (cap - cap/4) that triggers a collect; see HeapPressure
	gcNextAt  uintptr // the ACTUAL trigger level: gcHiWater, raised by Sweep to buy headroom (see Sweep's pacing note)
	// In generational mode, fullAt is the trigger the last full collection set, and fullDue says a
	// minor collection since left more live than that (FullDue). fullLive is what that full
	// collection left live, and oldShift how far the old cells' allowance past it is doubled
	// (oldAllowance).
	fullAt   uintptr
	fullDue  bool
	fullLive uintptr
	oldShift uint8
	// youngGrown is the young budget adaptYoung grew to (0 until it does; youngRoom), and minorShare
	// the time the last minor collections took against the time since the collection before each.
	youngGrown uintptr
	minorShare speedRing
	// The heap controller's measurements (heapcontrol.go): when the collection under way began, when
	// the last one ended and the heap it left the program (what it left live and, after a lazy sweep,
	// what the program allocated during it), and the collector's and the mutator's speeds.
	// markSpeed is a full collection's marking alone, what it left live over the time to its sweep
	// (sweepBegan), the steps' included: the units an incremental mark's steps scan in.
	gcBegan, gcEnded  int64
	gcLiveLast        uintptr
	gcSpeed, mutSpeed speedRing
	markSpeed         speedRing
	sweepBegan        int64
	gcStress          bool
	collectRequested  bool    // RequestCollection: HeapPressure reports true until a collection begins
	unpaced           bool    // no collection is coming at the next miss: the inline ceiling is the buffer's end (DeferPacing)
	sweepPoison       bool    // test knob: a sweep fills what it frees with a pattern (SetSweepPoison)
	reduceMemory      bool    // a sweep gives back the whole pages of every free run (SetReduceMemory)
	reducer           reducer // the memory reducer's state (reducer.go)
	markHi            uintptr // the frontier when the current Sweep began: the bound of the marks it clears
	noShrink          bool    // Sweep must not reclaim the bump region (a parked lowered activation owns cells above it)    // test knob: when set, HeapPressure always reports true (collect at every safe point)
	allocsSinceSweep  uint64  // heap cells allocated since the last Sweep; 0 ⇒ a collect has nothing new to trace
	allocBlack        bool    // every cell born is marked (SetAllocBlack)
	birthLog          bool    // the inline allocators log their births at HdrBirthLog (SetBirthLog)
	freeArena         uintptr // the arena offset of the free lists' heads (FreeArenaMin), 0 = none
	birthTag          [256]bool
	births            []Ref // the cells of a tracked tag born since ResetBirths (SetBirthTags)

	// external is the memory the cells hold outside the arena, externalBase what of it the last full
	// collection left (external.go).
	external, externalBase uintptr

	// roomBlack is a Room opened while allocation is black (CloseRoom): the inline allocators bump
	// from roomStart, the free lists' heads kept in roomHeads.
	roomBlack bool
	// roomLifted is a Room whose ceiling CloseRoom paces again.
	roomLifted bool
	roomStart  uintptr
	roomHeads  [FreeArenaMax - FreeArenaMin + 1]uint32

	// TENURED prefix [heapBase, tenureBase): cells sealed as immortal by Tenure — never swept (Sweep's
	// walk starts at tenureBase) and never traced (the runtime's marker skips them; see IsTenured).
	// tenureBase == heapBase until Tenure runs. The remembered set (remset.go, in the arena at
	// HdrRemSet) holds every tenured cell mutated since (recorded by Barrier, deduped via
	// FlagRemembered): the runtime re-traces exactly those each mark, so a young cell stored into a
	// tenured one stays reachable. remSpill holds what Barrier remembered while the arena had no
	// room to grow the set's buffer, remJoin the two joined for Remembered.
	tenureBase        uintptr
	remSpill, remJoin []Ref

	// Generational mode (young.go): marks outlive a collection and a marked cell is old. young holds
	// the blocks Go handed out since the last collection (packSpan) and frontierAtGC the frontier it
	// left; minor
	// is set between BeginMinor and SweepMinor. demoted holds the old cells Unmark made young since:
	// they lie outside the young spans, so a collection that marks one again makes it old by this list.
	generational bool
	minor        bool
	young        []uint64
	youngTmp     []uint64                               // sortSpans' buffer
	youngOut     []span                                 // youngSpans' answer, good for one collection
	keepBuf      []span                                 // a collection's young cells that live unmarked, until endCycle takes them
	listed       [FreeArenaMax - FreeArenaMin + 1]uint8 // the runs a minor sweep put on each arena list (freeRun)
	youngGo      []uint64                               // the young memory's blocks Go's lists took since the last collection (pushYoung), packed as spans of no size
	youngGoOut   []span                                 // youngGoBlocks' answer, good for one collection
	demoted      []Ref
	frontierAtGC uintptr
	whole        [1]span // collectedSpans' answer outside a minor collection

	// Incremental marking (docs/83): marking is on from BeginMarking to the Sweep that ends the cycle,
	// markNs is what its steps took (BeginStep, EndStep), and stepBegan is when the current one began.
	// With incremental set (SetIncremental), markEndAt is the trigger the mark must end by, which the
	// last sweep set; 0 when the next full collection is one pause. markWork is what the mark has to
	// scan, the heap that sweep left live (the heap the mark began on when no sweep paced it);
	// markScanned what its steps had the budget to scan (StepBudget), and stepBudget the current
	// step's.
	marking     bool
	markNs      int64
	stepBegan   int64
	incremental bool
	markEndAt   uintptr
	markWork    uintptr
	markScanned uintptr
	stepBudget  uintptr
	// lazySweep makes full sweeps lazy (lazysweep.go), sw is the one under way, and sweepSpeed the
	// heap they cover over their chunks' time.
	lazySweep  bool
	sw         sweepState
	sweepSpeed speedRing
	// In generational mode markBits says which cells are old, which the program reads between
	// collections, so a mark keeps its own marks in a second bitmap, spareBits (docs/83 §4): the two
	// trade places for each step (BeginStep, EndStep) and at the final pause (BeginCollection), from
	// which on the mark's are markBits, the old generation's the sweep leaves. markIn says the mark's
	// marks are markBits now; swapped that the two are in each other's place in the side reservation
	// (fitBitmaps). spareOn says the spare bitmap is in use (MarkDue).
	spareBits, spareSum []uint64
	markIn              bool
	swapped             bool
	spareOn             bool
	// markBegan is the live heap when the incremental mark the next full collection ends began, 0
	// without one: what the program allocated after it, born marked, that collection cannot free.
	markBegan uintptr

	// prefix is the word in front of every cell's header (SetCellPrefix): 0, or CellPrefixSize. A
	// cell's ref still points at its header; the block a cell occupies is [ref-prefix, ref+Size).
	prefix uintptr

	// markBits is the GC mark bitmap: one bit per 8-byte heap granule from heapBase, sized to cover the
	// current backing. The collector marks off-cell (a bit set here, no write to the cell header), so
	// marking doesn't dirty object cache lines, and a cycle's marks clear with one memset (end of Sweep)
	// instead of a write to every survivor's header.
	markBits []uint64
	// pinBits is markBits' twin for pins (see Pin): one bit per granule, set at a pinned cell's start and
	// cleared by Unpin or Free. Sweep ORs it into the live set. Unlike markBits it persists across sweeps.
	pinBits []uint64
	// markSum and pinSum summarize the two bitmaps one bit per WORD: bit w set ⇒ markBits[w] (pinBits[w])
	// may be non-zero. Sweep's scan and the end-of-cycle reset skip every word whose summary bit is
	// clear. markSum is reset with the marks; pinSum only ever gains bits.
	markSum, pinSum []uint64
	released        bool // Release gave the backing back

	// reserve is the full-cap address-space reservation `mem` is a prefix of (nil where the platform
	// could not make one — then mem is an ordinary Go slice and grow copies). See reserve().
	reserve []byte
	// advisedHuge is whether the reservation asks for huge pages yet: only once the heap has grown
	// past hugeAfter, since every first touch of a 2 MiB range then commits all of it, and a small
	// heap (a hello world uses 2.5 MB) would pay 12 MB for it (docs/93 §4 item 2).
	advisedHuge bool
	// side is the reservation markBits, pinBits, spareBits and their summaries are prefixes of, each
	// sized for the whole cap, so that a grow lengthens them in place as it does mem, and only the
	// words a collection writes take memory, none of it the Go heap's (nil where reserve is, or the
	// platform could not make it: then they are Go slices and grow copies them). V8 keeps its marking
	// bitmaps outside the heap it collects in the same way.
	side []byte
}

// markWords is the number of uint64 words the bitmap needs to cover heap granules in [heapBase, backingLen).
func (m *Memory) markWords(backingLen uintptr) int {
	if backingLen <= m.heapBase {
		return 0
	}
	granules := (backingLen - m.heapBase + 7) / 8
	return int((granules + 63) / 64)
}

// markBit returns the bitmap word index and bit mask for the heap cell at off (off >= heapBase).
func (m *Memory) markBit(off uintptr) (word int, mask uint64) {
	g := (off - m.heapBase) >> 3
	return int(g >> 6), 1 << (g & 63)
}

// CheckSizes reports why New would refuse capBytes and maxStack, or nil.
func CheckSizes(capBytes, maxStack int) error {
	switch {
	case capBytes <= 0:
		return fmt.Errorf("memory cap %d must be positive", capBytes)
	case uint64(capBytes) > MaxCap:
		return fmt.Errorf("memory cap %d is past the %d bytes a Ref reaches", capBytes, uint64(MaxCap))
	case maxStack < 0:
		return fmt.Errorf("stack size %d must be non-negative", maxStack)
	case uintptr(nullZone)+uintptr(maxStack) > uintptr(capBytes):
		return fmt.Errorf("a %d-byte memory cap cannot hold a %d-byte stack", capBytes, maxStack)
	}
	return nil
}

// New creates a Memory with the given hard cap and stack sub-limit.
// The backing starts at one page (or enough to cover the full stack region) and grows
// lazily up to capBytes.
//
// Panics on sizes CheckSizes refuses; a caller taking sizes from outside checks first.
func New(capBytes, maxStack int) *Memory { return newMemory("mem.New", capBytes, maxStack, true) }

// NewUnreserved is New with no address-space reservation, as on a system that cannot make one
// (reserve_other.go): the backing grows by make+copy, so a grow moves the arena.
func NewUnreserved(capBytes, maxStack int) *Memory {
	return newMemory("mem.NewUnreserved", capBytes, maxStack, false)
}

func newMemory(name string, capBytes, maxStack int, reserved bool) *Memory {
	if err := CheckSizes(capBytes, maxStack); err != nil {
		panic(name + ": " + err.Error())
	}

	heapBase := uintptr(nullZone) + uintptr(maxStack)

	// Initial backing must cover the entire stack region plus at least one heap page.
	initial := min(heapBase+uintptr(pageSize), uintptr(capBytes))

	// The backing is a prefix of a full-cap reservation when the platform can make one, so grow()
	// is a reslice of memory that never moves. See reserve().
	var res []byte
	if reserved {
		res = reserve(uintptr(capBytes))
	}
	if res != nil && !commit(res, initial) {
		unreserve(res)
		res = nil
	}
	var backing []byte
	if res != nil {
		backing = res[:initial:initial]
	} else {
		backing = make([]byte, initial)
	}

	m := &Memory{
		mem:             backing,
		reserve:         res,
		cap:             uintptr(capBytes),
		heapBase:        heapBase,
		heapNextAtSweep: heapBase,
		free:            make([][]Ref, smallGranules+1),
		gcHiWater:       uintptr(capBytes) - uintptr(capBytes)/4,
		birthMark:       -1,
		gcNextAt:        min(uintptr(capBytes)-uintptr(capBytes)/4, youngBudget),
		fullAt:          min(uintptr(capBytes)-uintptr(capBytes)/4, youngBudget),
		stackBase:       uintptr(nullZone),
		stackMax:        uintptr(maxStack),
		tenureBase:      heapBase, // nothing tenured until Tenure seals the prefix
	}
	if r := min(oomReserveMax, uintptr(capBytes)/32) &^ 7; initial+r <= uintptr(capBytes) {
		m.oomReserve = r
	}
	if res != nil {
		cw := m.markWords(m.cap)
		m.side = reserve(uintptr(3*cw+3*((cw+63)>>6)) * 8)
	}
	if !m.fitBitmaps(m.markWords(initial)) {
		unreserve(m.side)
		m.side = nil
		m.fitBitmaps(m.markWords(initial))
	}
	releaseWith(m, m.side)
	m.setSP(m.stackBase)
	*m.hdrU64(HdrStackLimit) = uint64(stackLimit(m.stackBase, m.stackMax))
	m.setHeapNext(heapBase)
	m.publishLimit(initial)
	releaseWith(m, res)
	m.publishInterruptWord()
	return m
}

// Release gives the arena's memory back to the system now, as V8's Isolate::Dispose frees its heap,
// rather than once m is unreachable, when the address space goes back as before. m must not be used
// afterwards. The header's page stays, since another goroutine's interrupt may still write it, but it
// names no runner to preempt any more. Where the system refuses, the memory goes back as before.
func (m *Memory) Release() {
	if m.released {
		return
	}
	m.ForgetRunner()
	ps := uintptr(os.Getpagesize())
	keep := min((HeaderSize+ps-1)&^(ps-1), uintptr(len(m.mem)))
	if m.reserve != nil {
		if decommit(m.reserve[keep:]) != nil {
			return
		}
		m.mem = m.mem[:keep:keep]
	} else {
		m.mem = make([]byte, keep)
		m.publishInterruptWord()
	}
	if m.side != nil {
		decommit(m.side)
	}
	m.markBits, m.pinBits, m.markSum, m.pinSum, m.spareBits, m.spareSum = nil, nil, nil, nil, nil, nil
	m.spareOn, m.swapped, m.markIn, m.markBegan = false, false, false, 0
	m.free = nil
	clear(m.freeLarge[:])
	m.goFree = 0
	m.births, m.remSpill, m.remJoin, m.young, m.youngGo, m.youngGoOut = nil, nil, nil, nil, nil, nil
	m.dropRemSet()
	m.released = true
}

// trimTail gives back the backing past the frontier, less a slack the heap may grow into again,
// after a full sweep whose heap shrank: a peak no longer holds its memory. The backing grows into
// the reservation again on demand (grow). Not under noShrink, while a black Room's inline
// allocators may bump to the backing's end, or when the tail is small.
func (m *Memory) trimTail() {
	if m.reserve == nil || m.noShrink || m.roomBlack {
		return
	}
	old := uintptr(len(m.mem))
	front := max(m.frontier(), m.heapBase)
	ps := uintptr(os.Getpagesize())
	keep := (front + max(trimSlack, (front-m.heapBase)/4) + ps - 1) &^ (ps - 1)
	if keep >= old || old-keep < trimMin || keep > old/2 {
		return
	}
	if decommit(m.reserve[keep:old]) != nil {
		return
	}
	m.mem = m.mem[:keep:keep]
	if m.labEnd() == 0 {
		m.publishLimit(keep)
	}
}

// trimSlack is the least backing trimTail leaves past the frontier, trimMin the least it gives back.
const (
	trimSlack = 8 << 20
	trimMin   = 32 << 20
)

// Alloc allocates a heap cell with the given tag and bodyBytes of body.
//
// It first searches the free-list for the smallest available block >= requested size
// (best-fit). If a fitting block is found and large enough to split, the remainder is
// returned to the free-list. Only when no free block fits does Alloc bump heapNext.
//
// Returns ErrOutOfMemory if the hard cap would be exceeded; Memory is unchanged on
// error. The body of every returned cell is zeroed.
//
// Raw Go pointers or slices into the backing (from Cell, Body, Bytes, Window) are
// invalidated by an Alloc that triggers a grow. Ref values are always stable.
func (m *Memory) Alloc(tag uint8, bodyBytes uint32) (Ref, error) {
	return m.alloc(tag, bodyBytes, true)
}

// AllocStorage is Alloc of a cell that is no object of its own but storage a cell owns (a list's
// items): Births does not list it, whatever its tag.
func (m *Memory) AllocStorage(tag uint8, bodyBytes uint32) (Ref, error) {
	ref, err := m.alloc(tag, bodyBytes, true)
	if n := len(m.births); err == nil && n > 0 && m.births[n-1] == ref {
		m.births = m.births[:n-1]
	}
	return ref, err
}

// AllocRaw is Alloc WITHOUT the body zeroing — for a caller that immediately overwrites every byte
// it will ever read (string/byte content it is about to memcopy into). The body holds stale heap
// data until written: the cell's tag must be one the collector treats as ref-free (it never traces
// the body), and no reader may rely on zeroed spare. Everything else — freelist reuse, splitting,
// bump growth, OOM behavior — is identical to Alloc.
func (m *Memory) AllocRaw(tag uint8, bodyBytes uint32) (Ref, error) {
	return m.alloc(tag, bodyBytes, false)
}

// AllocCells allocates len(totals) cells as ONE block, adjacent and in order: cell k has tag tags[k]
// and occupies totals[k] bytes, header included (CellTotal of its body), starting at the returned ref
// plus totals[0]+...+totals[k-1]. A builtin that births several cells at once (a match result: the
// array object, its elements and its substrings) then pays the allocator's path once instead of once
// per cell. Bodies are NOT zeroed (AllocRaw's contract): the caller writes every byte a reader or the
// collector will read before the next allocation. From then on each cell is an ordinary cell -- marked,
// swept, freed and reused on its own -- exactly as if it had been allocated alone: the collector walks
// cells by their headers and never sees the block. Returns ErrOutOfMemory with Memory unchanged. In a
// memory with a cell prefix each cell has its own, so cell k starts CellPrefix() further per cell.
func (m *Memory) AllocCells(tags []uint8, totals []uint32) (Ref, error) {
	var sum uintptr
	for _, t := range totals {
		if t < cellHeaderSize || t%8 != 0 {
			panic("mem.AllocCells: a cell total must be a multiple of 8 holding its header")
		}
		sum += uintptr(t)
	}
	sum += m.prefix * uintptr(len(totals)-1) // the first cell's prefix is alloc's
	if len(totals) == 0 || len(tags) != len(totals) || sum > 1<<31 {
		panic("mem.AllocCells: bad cell list")
	}
	ref, err := m.alloc(tags[0], uint32(sum)-cellHeaderSize, false)
	if err != nil {
		return 0, err
	}
	// alloc hands back exactly sum bytes: every path rounds to 8, and a free block's remainder below a
	// header (the only one it absorbs) is a multiple of 8 below 8, i.e. none.
	off := uintptr(ref)
	for k, t := range totals {
		if k > 0 && m.prefix != 0 {
			*m.hdrU64(off - m.prefix) = uint64(TagPrefix)
		}
		*m.cellAt(off) = CellHeader{Tag: tags[k], Size: t} // one header store; GCFlags and Aux zero
		if k > 0 && m.allocBlack {
			m.Mark(Ref(off))
		}
		if k > 0 && m.birthTag[tags[k]] {
			m.births = append(m.births, Ref(off))
			if len(m.births) == m.birthMark {
				m.SetAttention(AttnYoung)
			}
		}
		off += uintptr(t) + m.prefix
	}
	m.allocsSinceSweep += uint64(len(totals) - 1)
	return ref, nil
}

// CellTotal is the bytes a cell with bodyBytes of body occupies (header included, rounded to 8): what
// Alloc takes for it, and what AllocCells wants per cell.
func CellTotal(bodyBytes uint32) uint32 {
	return uint32(align8(uintptr(cellHeaderSize) + uintptr(bodyBytes)))
}

func (m *Memory) alloc(tag uint8, bodyBytes uint32, zero bool) (Ref, error) {
	if m.obs.o != nil {
		return m.allocObserved(tag, bodyBytes, zero)
	}
	return m.allocCell(tag, bodyBytes, zero)
}

func (m *Memory) allocCell(tag uint8, bodyBytes uint32, zero bool) (Ref, error) {
	m.syncFree()
	total := align8(uintptr(cellHeaderSize)+uintptr(bodyBytes)) + m.prefix
	m.allocsSinceSweep++ // counted even on the OOM path below — harmless (it only un-skips a collect)

	// With cell prefixes the safe points see a collection is due by AttnGC, so a paced ceiling this
	// allocation does not fit under, the trigger reached, is lifted: it would only turn every later
	// inline allocation into an exit. Without them the miss is what collects, and the ceiling stays
	// until a safe point cannot (DeferPacing): an instruction of two cells crossed the trigger with
	// its first and lifted the ceiling with its second, and the native code ran on to the buffer's end.
	if m.prefix != 0 {
		if lim := m.inlineLimit(); lim < m.heapNext()+total && lim < m.bufferEnd() && m.HeapPressure() {
			m.setHeapLimit(m.bufferEnd())
		}
	}
	// With cell prefixes a cell of exactly this size, the one Free gave back last, comes first, before
	// the allocation buffer: it is warm in the cache. The inline allocators take the same order.
	tot32 := uint32(total)
	if m.prefix != 0 {
		if ref, ok := m.freePopExact(tot32); ok {
			m.freeBytes -= uintptr(tot32)
			return m.birth(uintptr(ref), tag, tot32, zero), nil
		}
	}
	// An interior allocation buffer bumps first: it is freed memory, and the inline allocators share it.
	if end := m.labEnd(); end != 0 {
		if next := m.heapNext(); next+total <= end || m.advanceLAB(total) {
			next = m.heapNext()
			m.setHeapNext(next + total)
			return m.birth(next, tag, uint32(total), zero), nil
		}
	}
	// A lazy sweep under way frees more blocks before the frontier serves the cell: a chunk at a time,
	// allocSweepChunks of them, then the whole sweep when the frontier has no room for it.
	for chunks := 0; ; chunks++ {
		if m.freeBytes != 0 {
			if ref, ok := m.allocFree(tag, total, zero); ok {
				return ref, nil
			}
		}
		switch {
		case !m.sw.on:
			return m.bumpTail(tag, total, zero)
		case chunks < allocSweepChunks:
			if m.sweepLazy(m.sw.at + sweepChunk) {
				m.endLazySweep()
			}
		case m.frontier()+total <= m.limit():
			return m.bumpTail(tag, total, zero)
		default:
			m.FinishSweep()
		}
	}
}

// allocFree allocates the cell of total bytes from the free blocks.
func (m *Memory) allocFree(tag uint8, total uintptr, zero bool) (Ref, bool) {
	tot32 := uint32(total)
	// The buffer is exhausted (or is the tail): refill it from a free block of at least labMin bytes
	// BEFORE reusing a single cell, so the inline allocators, which only bump, hit again. A heap
	// fragmented into small free cells still reuses them one by one below.
	if sz, ref, ok := m.takeLABBlock(tot32); ok {
		m.installLAB(ref, sz)
		next := m.heapNext()
		m.setHeapNext(next + total)
		m.fillLABBatch()
		return m.birth(next, tag, uint32(total), zero), true
	}
	// With no block of labMin bytes, the smallest block that holds the cell is the buffer and more of
	// them its batch, so the inline allocators, which only bump, reuse the small blocks too, without a
	// Go call a cell: under warp node, chaos (n=1000000) made 46,000 objects in Go here, one cell each.
	// Not with cell prefixes, where the inline allocators pop a cell of the exact size first, as above.
	if labRefill && m.prefix == 0 && tot32 < labMin {
		if sz, ref, ok := m.bestFitTake(tot32); ok {
			m.installLAB(ref, sz)
			next := m.heapNext()
			m.setHeapNext(next + total)
			m.fillLABBatchOf(tot32)
			return m.birth(next, tag, uint32(total), zero), true
		}
	}

	// Exact-size fast path: a block of exactly `total` needs no best-fit search and no split.
	if ref, ok := m.freePopExact(tot32); ok {
		m.freeBytes -= uintptr(tot32)
		return m.birth(uintptr(ref), tag, tot32, zero), true
	}

	// Best-fit (small classes) / first-fit (large tail): take a free block >= total and split it.
	if bestSz, ref, ok := m.bestFitTake(uint32(total)); ok {
		m.freeBytes -= uintptr(bestSz)
		m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(bestSz))

		allocSz := uint32(total)
		remSz := bestSz - allocSz
		if remSz >= cellHeaderSize {
			// Split: return the remainder to the free-list.
			remRef := Ref(uintptr(ref) + total)
			remH := m.cellAt(uintptr(remRef))
			*remH = CellHeader{Tag: TagFree, Size: remSz, GCFlags: m.cellAt(uintptr(ref)).GCFlags & freeFlags}
			m.pushYoung(remSz, remRef)
			m.freeBytes += uintptr(remSz)
		} else {
			// Remainder too small to split; absorb into this cell.
			allocSz = bestSz
		}

		return m.birth(uintptr(ref), tag, allocSz, zero), true
	}
	return 0, false
}

// bumpTail allocates at the heap frontier, growing the backing when it must. An interior allocation
// buffer is retired first, so the tail becomes the buffer again and heapNext is the frontier.
func (m *Memory) bumpTail(tag uint8, total uintptr, zero bool) (Ref, error) {
	if m.labEnd() != 0 {
		if m.top+total > m.limit() {
			m.reserveOpen = true
			return 0, ErrOutOfMemory // checked before retiring: Memory is unchanged on error but the reserve
		}
		m.retireLAB()
	}
	next := m.heapNext()
	if next+total > m.limit() {
		m.reserveOpen = true
		return 0, ErrOutOfMemory
	}
	if next+total > uintptr(len(m.mem)) && !m.grow(next+total) {
		m.reserveOpen = true
		return 0, ErrOutOfMemory
	}
	m.setHeapNext(next + total)
	// An inline allocator asks for room for the largest cell it may make, and one that missed on the
	// backing's end hands off again for every smaller cell Go makes below it: Go grows the backing while
	// less than labMin is left past its cell, not only once a cell crosses the end.
	if room := next + total + labMin; room > uintptr(len(m.mem)) && room <= m.limit() {
		m.grow(room)
	}
	return m.birth(next, tag, uint32(total), zero), nil
}

// birth writes a fresh cell into the total bytes at off: the prefix word when the memory has one, then
// the header — tag, size, GCFlags and Aux zero: exactly what the inline allocators' one header-word
// store writes — and zeroes its body when asked. The bytes may be stale (a bump region Sweep shrank
// back over, or a free block), so the zeroing is load-bearing.
func (m *Memory) birth(off uintptr, tag uint8, total uint32, zero bool) Ref {
	if m.prefix != 0 {
		*m.hdrU64(off) = uint64(TagPrefix)
		off += m.prefix
		total -= uint32(m.prefix)
	}
	*m.cellAt(off) = CellHeader{Tag: tag, Size: total} // one header store; zeroes GCFlags AND Aux (stale-reuse safe)
	if zero {
		clear(m.mem[int(off)+cellHeaderSize : int(off)+int(total)])
	}
	if m.allocBlack {
		m.Mark(Ref(off))
	}
	if m.birthTag[tag] {
		m.flushBirthLog()
		m.births = append(m.births, Ref(off))
		if len(m.births) == m.birthMark {
			m.SetAttention(AttnYoung)
		}
	}
	if m.prefix != 0 && atomic.LoadUint32(&m.attnReq)&AttnGC == 0 && m.liveHeap() >= m.gcNextAt {
		m.SetAttention(AttnGC)
	}
	return Ref(off)
}

// labMin is the smallest free block worth making the allocation buffer. Each refill costs the inline
// allocators one service exit, so a block must hold several cells to pay for it. Smaller free cells
// are reused one allocation at a time by alloc's exact-fit and best-fit paths, but only once no block
// of labMin is left, which the next collection mostly comes before: at 1 KiB the blocks below it
// stayed free from one collection to the next.
const labMin = 512

// labRefill gates making a free block the allocation buffer (alloc's refill and Sweep's install).
// Off, the buffer is only ever the tail.
var labRefill = true

// SetLABRefillForTest is the ablation knob for interior allocation buffers.
func SetLABRefillForTest(v bool) (restore func()) {
	old := labRefill
	labRefill = v
	return func() { labRefill = old }
}

// takeLABBlock removes the smallest free block of at least max(total, labMin) bytes from the free-list
// for the allocation buffer (best fit to within a size class, as every block alloc takes). The small
// cells the buffer serves then use up the small blocks first and leave the large ones to the cells
// that need them. Taking the first block that fit chopped the large blocks into small cells within
// each collection cycle, so the cells bigger than what was left went to the frontier and the frontier
// crept: ~2 MB per 1,000 requests in a Next.js server whose live set was flat at 35 MB, with 40 MB
// free in thousands of blocks of 4 to 64 KB.
func (m *Memory) takeLABBlock(total uint32) (size uint32, ref Ref, ok bool) {
	if !labRefill {
		return 0, 0, false
	}
	return m.bestFitTake(max(total, labMin))
}

// installLAB makes the free block [ref, ref+size), already off the free-list, the allocation buffer:
// the old interior buffer's remainder goes back on the free-list, or — from the tail state — the
// frontier is remembered in top.
func (m *Memory) installLAB(ref Ref, size uint32) {
	m.settleLAB()
	flags := m.cellAt(uintptr(ref)).GCFlags & freeFlags
	if m.labEnd() != 0 {
		m.sealLAB()
	} else {
		m.top = m.heapNext()
	}
	m.freeBytes -= uintptr(size)
	end := uintptr(ref) + uintptr(size)
	m.setLAB(end, flags)
	m.recordYoung(uintptr(ref), end)
	m.moveHeapNext(uintptr(ref))
	m.publishLimit(end)
}

// sealLAB writes an interior buffer's unallocated remainder [heapNext, labEnd) as one TagFree cell on
// the free-list, so the heap is walkable again. Bumping never wrote the remainder, so it keeps the
// free-block flags of the block the buffer was made from.
func (m *Memory) sealLAB() {
	if rem := m.sealRemainder(); rem > 0 {
		m.pushYoung(uint32(rem), Ref(m.heapNext()))
		m.freeBytes += rem
	}
}

// sealRemainder writes an interior buffer's unallocated remainder as one TagFree cell, and returns
// its size.
func (m *Memory) sealRemainder() uintptr {
	next := m.heapNext()
	rem := m.labEnd() - next
	if rem > 0 {
		*m.cellAt(next) = CellHeader{Tag: TagFree, Size: uint32(rem), GCFlags: m.labFlags()}
	}
	return rem
}

// labBatch gates the refill batch (fillLABBatch). Off, an interior buffer that runs out makes the
// inline allocators exit to Go.
var labBatch = true

// SetLABBatchForTest flips labBatch; it returns the restore func.
func SetLABBatchForTest(on bool) (restore func()) {
	old := labBatch
	labBatch = on
	return func() { labBatch = old }
}

// batch is the refill batch's next entry and the end of its entries (HdrLabBatch).
func (m *Memory) batch() (next, end uintptr) {
	return uintptr(*m.u32At(HdrLabBatch)), uintptr(*m.u32At(HdrLabBatch + 4))
}

// fillLABBatch takes the blocks an interior buffer moves on to when it runs out (HdrLabBatch), so
// that the inline allocators, which only bump, continue there without exiting to Go: up to
// LabBatchMax free blocks of at least labMin bytes, the smallest first as takeLABBlock takes them.
// They count as allocated from the moment they are taken, so moving on to one changes no count, and
// the ceiling the buffer's end leaves the inline allocators at stays below the collection trigger:
// the batch takes only what the trigger leaves past the buffer. Counted so, a batch brings the
// collection on up to its unused bytes early, and the Next.js server of the A/Bs ran 1.3% fewer
// instructions a request than with them counted as free as the buffer's remainder is: the cycle
// ends before it allocates from the smallest holes. A memory with cell prefixes but no births log
// has no inline allocation to keep going.
func (m *Memory) fillLABBatch() { m.fillLABBatchOf(labMin) }

// fillLABBatchOf is fillLABBatch of free blocks of at least the given bytes.
func (m *Memory) fillLABBatchOf(least uint32) {
	end := m.labEnd()
	if !labBatch || !labRefill || end == 0 || m.prefix != 0 && !m.birthLog || m.gcStress || m.allocBlack || m.obs.o != nil {
		return
	}
	if _, last := m.batch(); last != 0 {
		return
	}
	held := m.liveHeap() + end - m.heapNext()
	if held >= m.gcNextAt {
		return
	}
	room := m.gcNextAt - held
	e := uintptr(HdrLabEntries)
	for ; e < HdrLabEntries+LabBatchMax*LabEntrySize && room >= uintptr(least); e += LabEntrySize {
		size, ref, ok := m.bestFitTake(least)
		if !ok {
			break
		}
		if uintptr(size) > room {
			m.untake(size, ref)
			break
		}
		room -= uintptr(size)
		m.freeBytes -= uintptr(size)
		*m.u32At(e) = uint32(ref)
		*m.u32At(e + 4) = size
		*m.u32At(e + 8) = 0
		m.mem[e+12] = m.cellAt(uintptr(ref)).GCFlags & freeFlags
	}
	if e == HdrLabEntries {
		return
	}
	m.batchFrom = end
	*m.u32At(HdrLabBatch) = HdrLabEntries
	*m.u32At(HdrLabBatch + 4) = uint32(e)
	ceiling := uint16(HdrHeapLimit)
	if m.prefix != 0 {
		ceiling = HdrPrefixLimit
	}
	*(*uint16)(unsafe.Pointer(&m.mem[HdrLabFlags+2])) = ceiling
}

// advanceLAB moves an interior buffer that cannot hold total more bytes on to the refill batch's
// next block, as the inline allocators do (jitcore labRefill): the buffer's remainder becomes a free
// block, which the block's entry notes for settleLAB. It reports whether the buffer moved, false
// with no next block or one too small.
func (m *Memory) advanceLAB(total uintptr) bool {
	next, last := m.batch()
	if next >= last || uintptr(*m.u32At(next + 4)) < total {
		return false
	}
	*m.u32At(next + 8) = uint32(m.sealRemainder())
	start, size := uintptr(*m.u32At(next)), uintptr(*m.u32At(next + 4))
	m.moveHeapNext(start)
	m.setLAB(start+size, m.mem[next+12])
	*m.u32At(HdrLabBatch) = uint32(next + LabEntrySize)
	m.publishLimit(start + size)
	return true
}

// settleLAB takes back the refill batch: the remainder the buffer left in each block it moved on
// from goes on the free lists, each block it moved on to is young, and the blocks it did not reach
// go back on the free lists. Every change Go makes to the buffer, and so every walk of the heap,
// comes after it.
func (m *Memory) settleLAB() {
	next, last := m.batch()
	if last == 0 {
		return
	}
	prev := m.batchFrom
	for e := uintptr(HdrLabEntries); e < last; e += LabEntrySize {
		start, size := uintptr(*m.u32At(e)), *m.u32At(e + 4)
		if e >= next {
			m.untake(size, Ref(start))
			m.freeBytes += uintptr(size)
			continue
		}
		if rem := *m.u32At(e + 8); rem != 0 {
			m.pushYoung(rem, Ref(prev-uintptr(rem)))
			m.freeBytes += uintptr(rem)
		}
		prev = start + uintptr(size)
		m.recordYoung(start, prev)
	}
	*m.hdrU64(HdrLabBatch) = 0
}

// untake puts back on the free lists a block the batch took off them and made nothing in. In
// generational mode it may lie outside the young memory, and the arena's lists, which the inline
// allocators take from unrecorded, hold only young memory, so a block of their classes becomes young
// memory first, as one Free lists there does.
func (m *Memory) untake(sz uint32, ref Ref) {
	if m.generational && m.arenaHead(int(sz>>3)) != 0 {
		m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(sz))
	}
	m.freePush(sz, ref)
}

// retireLAB returns an interior allocation buffer to the free-list and makes the tail the buffer
// again (heapNext = the frontier, HdrHeapLimit = len(mem)). Every heap walk calls it first. A no-op
// in the tail state.
func (m *Memory) retireLAB() {
	if m.labEnd() == 0 {
		return
	}
	m.settleLAB()
	m.sealLAB()
	m.moveHeapNext(m.top)
	m.setLAB(0, 0)
	m.top = 0
	m.publishLimit(uintptr(len(m.mem)))
}

// frontier is the end of the walkable heap: top while the buffer is interior, heapNext otherwise.
func (m *Memory) frontier() uintptr {
	if m.labEnd() != 0 {
		return m.top
	}
	return m.heapNext()
}

// room is what a cell bigger than the small classes can still be allocated from: the large free
// blocks, the allocation buffer's remainder and the frontier's distance to the cap.
func (m *Memory) room() uintptr {
	r := m.limit() - min(m.frontier(), m.limit())
	if end := m.labEnd(); end != 0 {
		r += end - m.heapNext()
	}
	for _, lst := range m.freeLarge {
		for _, b := range lst {
			r += uintptr(b.size)
		}
	}
	return r
}

// liveHeap is the heap bytes neither on the free-list nor in the allocation buffer's unallocated part.
func (m *Memory) liveHeap() uintptr {
	m.syncFree()
	return m.heldHeap()
}

// heldHeap is liveHeap without the frees machine code logged since the last sync, which only lower it.
func (m *Memory) heldHeap() uintptr {
	if end := m.labEnd(); end != 0 {
		return m.top - m.heapBase - m.freeBytes - (end - m.heapNext())
	}
	return m.heapNext() - m.heapBase - m.freeBytes
}

// bestFitTake finds a free block >= minSize, REMOVES it from the free-list, and returns its size and
// Ref (ok=false if none fits). Find-and-remove is one step so the caller can't take a different block
// than it inspected. Small classes are best-fit (the smallest fitting size class, via the freeBits
// bitset — O(words), so an empty/sparse free-list is cheap, critical on the cold-bump path); the >4 KB
// tail takes from the first class with a fitting block (largeClass), so its larger blocks stay whole
// for larger cells: the best fit in minSize's own class, whose blocks may be too small, and the last
// block of a class above it, whose blocks all fit and are within an eighth of each other's size.
func (m *Memory) bestFitTake(minSize uint32) (size uint32, ref Ref, ok bool) {
	for g0 := int(minSize >> 3); g0 <= smallGranules; {
		w := g0 >> 6
		word := m.freeBits[w] &^ (uint64(1)<<(uint(g0)&63) - 1) // mask off classes below g0 in this word
		if word == 0 {
			g0 = (w + 1) << 6 // no candidate in this word; jump to the next
			continue
		}
		g := w<<6 + bits.TrailingZeros64(word)
		if g > smallGranules {
			break
		}
		if ref, ok := m.popSmall(g); ok {
			return uint32(g) << 3, ref, true
		}
		m.freeBits[w] &^= uint64(1) << (uint(g) & 63) // stale bit (bucket drained): clear and keep scanning
		g0 = g + 1
	}
	c0, own := 0, -1
	if minSize > smallGranules<<3 {
		own = largeClass(minSize)
		c0 = own
	}
	for c0 < largeClasses {
		w := c0 >> 6
		word := m.largeBits[w] &^ (uint64(1)<<(uint(c0)&63) - 1)
		if word == 0 {
			c0 = (w + 1) << 6
			continue
		}
		c := w<<6 + bits.TrailingZeros64(word)
		i := len(m.freeLarge[c]) - 1
		if c == own {
			i = -1
			for j, b := range m.freeLarge[c] {
				if b.size >= minSize && (i < 0 || b.size < m.freeLarge[c][i].size) {
					i = j
				}
			}
		}
		if i >= 0 {
			blk := m.takeLarge(c, i)
			return blk.size, blk.ref, true
		}
		c0 = c + 1
	}
	return 0, 0, false
}

// takeLarge removes block i of freeLarge class c.
func (m *Memory) takeLarge(c, i int) largeBlock {
	lst := m.freeLarge[c]
	blk, last := lst[i], len(lst)-1
	lst[i] = lst[last]
	m.freeLarge[c] = lst[:last]
	if last == 0 {
		m.largeBits[c>>6] &^= uint64(1) << (uint(c) & 63)
	}
	m.goFree -= uintptr(blk.size)
	return blk
}

// freePush returns a free cell of size sz (8-aligned) to its size-class bucket.
func (m *Memory) freePush(sz uint32, ref Ref) {
	if g := sz >> 3; g <= smallGranules {
		if h := m.arenaHead(int(g)); h != 0 {
			*m.u32At(uintptr(ref) + FreeLinkOff) = *m.u32At(h)
			*m.u32At(h) = uint32(ref)
		} else {
			m.free[g] = append(m.free[g], ref)
			m.goFree += uintptr(sz)
		}
		m.freeBits[g>>6] |= uint64(1) << (uint(g) & 63)
	} else {
		c := largeClass(sz)
		m.freeLarge[c] = append(m.freeLarge[c], largeBlock{sz, ref})
		m.largeBits[c>>6] |= uint64(1) << (uint(c) & 63)
		m.goFree += uintptr(sz)
	}
}

// freePushGo is freePush onto Go's lists, never the arena's: in generational mode, a block outside
// the young memory, which the inline allocators must not take.
func (m *Memory) freePushGo(sz uint32, ref Ref) {
	if g := sz >> 3; g <= smallGranules {
		m.free[g] = append(m.free[g], ref)
		m.freeBits[g>>6] |= uint64(1) << (uint(g) & 63)
		m.goFree += uintptr(sz)
		return
	}
	m.freePush(sz, ref)
}

// pushYoung is freePush of a block that may be of the young memory. In generational mode one of a
// class the arena keeps no list of goes on Go's lists, and stays there through a minor sweep, which
// must not join it to the dead cells around it: youngGo notes it for that sweep (sweepYoung).
func (m *Memory) pushYoung(sz uint32, ref Ref) {
	m.freePush(sz, ref)
	if m.generational && m.arenaHead(int(sz>>3)) == 0 {
		m.youngGo = append(m.youngGo, packSpan(uintptr(ref), uintptr(ref)))
	}
}

// freePopExact pops a recycled cell of exactly sz bytes, or (0, false) if none. Small sizes are an
// array index; a large one scans its class. In generational mode the block is young memory from then
// on (recordYoung), as one off the arena's lists already is.
func (m *Memory) freePopExact(sz uint32) (Ref, bool) {
	if g := int(sz >> 3); g <= smallGranules {
		if h := m.arenaHead(g); h != 0 && *m.u32At(h) != 0 {
			return m.popSmall(g)
		}
		ref, ok := m.popSmall(g)
		if ok && m.generational {
			m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(sz))
			m.refillArena(g)
		}
		return ref, ok
	}
	c := largeClass(sz)
	for i, b := range m.freeLarge[c] {
		if b.size == sz {
			ref := m.takeLarge(c, i).ref
			m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(sz))
			return ref, true
		}
	}
	return 0, false
}

// refillBlocks is the most blocks refillArena moves at a time, and a minor sweep lists of a class.
const refillBlocks = 64

// refillArena moves blocks of class g from Go's list to the arena's when that is empty, in
// generational mode, where Go's lists hold what lies outside the young memory (freePushGo): the
// inline allocators, which pop the arena's lists, would otherwise miss each time Go's list has a
// block they could take. Each becomes young memory, as the inline allocators take it unrecorded.
func (m *Memory) refillArena(g int) {
	h := m.arenaHead(g)
	if h == 0 || *m.u32At(h) != 0 {
		return
	}
	lst := m.free[g]
	n := max(len(lst)-refillBlocks, 0)
	for _, ref := range lst[n:] {
		m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(g)<<3)
		*m.u32At(uintptr(ref) + FreeLinkOff) = *m.u32At(h)
		*m.u32At(h) = uint32(ref)
	}
	m.goFree -= uintptr(len(lst)-n) * uintptr(g) << 3
	m.free[g] = lst[:n]
}

// popSmall pops a block of small class g (granules), or (0, false) if none: from the arena's list
// when it keeps the class, and in generational mode then from Go's (freePushGo).
func (m *Memory) popSmall(g int) (Ref, bool) {
	if h := m.arenaHead(g); h != 0 {
		if ref := *m.u32At(h); ref != 0 {
			*m.u32At(h) = *m.u32At(uintptr(ref) + FreeLinkOff)
			return Ref(ref), true
		}
		if !m.generational {
			return 0, false
		}
	}
	lst := m.free[g]
	if n := len(lst); n > 0 {
		m.free[g] = lst[:n-1]
		m.goFree -= uintptr(g) << 3
		return lst[n-1], true
	}
	return 0, false
}

// arenaHead is the arena offset of class g's free list's head when the arena keeps that list, else 0.
func (m *Memory) arenaHead(g int) uintptr {
	if m.freeArena == 0 || g < FreeArenaMin || g > FreeArenaMax {
		return 0
	}
	return m.freeArena + 4*uintptr(g-FreeArenaMin)
}

// u32At is the u32 at arena offset off.
func (m *Memory) u32At(off uintptr) *uint32 { return (*uint32)(unsafe.Pointer(&m.mem[off])) }

// syncFree brings freeBytes up to the arena's free lists: the bytes inline code put on them, which
// count as Free's do, and those the inline allocators took off them. Without a births log there are
// none, and the check inlines.
func (m *Memory) syncFree() {
	if m.freeArena != 0 {
		m.syncFreeLog()
	}
}

func (m *Memory) syncFreeLog() {
	if p := m.birthLogWord(BirthLogFreePushed); *p != 0 {
		m.freeBytes += uintptr(*p)
		m.freedSince += uintptr(*p)
		*p = 0
		for w := 0; w < freeDirtyBytes; w += 8 {
			d := m.birthLogWord(BirthLogFreeDirty + uintptr(w))
			if *d == 0 {
				continue
			}
			for g := w; g < w+8; g++ {
				if *d>>(8*(g-w))&0xff != 0 && *m.u32At(m.arenaHead(g)) != 0 {
					m.freeBits[g>>6] |= uint64(1) << (uint(g) & 63)
				}
			}
			*d = 0
		}
	}
	if p := m.birthLogWord(BirthLogFreePopped); *p != 0 {
		m.freeBytes -= uintptr(*p)
		*p = 0
	}
}

// birthLogWord is the u64 at offset off of the births log's body.
func (m *Memory) birthLogWord(off uintptr) *uint64 {
	return (*uint64)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(m.mem)), m.freeArena-BirthLogFreeHeads+off))
}

// SetInlineFree lets inline code free cells, or stops it: while on, it may free a young cell (one
// at or past freeFloor) whose block is of an arena free list's class and whose header has no flag
// (not old, pinned or demoted), as Free does, putting it on that list. Without a births log it does
// nothing.
func (m *Memory) SetInlineFree(on bool) {
	if m.freeArena == 0 {
		return
	}
	floor := ^uint64(0)
	if on {
		floor = uint64(m.freeFloor())
	}
	*m.birthLogWord(BirthLogFreeFloor) = floor
}

// freeFloor is the lowest cell inline code may free: the tenure base, or while a lazy sweep is under
// way its end, as a cell below may be one the sweep has yet to reach (Free).
func (m *Memory) freeFloor() uintptr {
	if m.sw.on {
		return max(m.tenureBase, m.sw.hi)
	}
	return m.tenureBase
}

// publishFreeFloor moves the inline frees' floor to freeFloor while they are on.
func (m *Memory) publishFreeFloor() {
	if m.freeArena == 0 {
		return
	}
	if p := m.birthLogWord(BirthLogFreeFloor); *p != ^uint64(0) {
		*p = uint64(m.freeFloor())
	}
}

// TakeInlineFreed is the cells inline code freed since the last call.
func (m *Memory) TakeInlineFreed() int {
	if m.freeArena == 0 {
		return 0
	}
	p := m.birthLogWord(BirthLogFreed)
	n := int(*p)
	*p = 0
	return n
}

// clearArenaFree empties the arena's free lists, the free-list being reset.
func (m *Memory) clearArenaFree() {
	if m.freeArena == 0 {
		return
	}
	m.syncFree()
	clear(m.mem[m.freeArena : m.freeArena+4*(FreeArenaMax-FreeArenaMin+1)])
}

// Free returns the cell at ref to the size-classed free-list. A subsequent Alloc of
// the same total size may reuse it (body zeroed on reuse). A pin on it is dropped: a pin bit may only
// ever mark a live cell's start, since Sweep reads a header there.
func (m *Memory) Free(ref Ref) {
	if c := m.StrCursor(); uint32(c[0]) == uint32(ref) {
		*c = [3]uint64{}
	}
	h := m.cellAt(uintptr(ref))
	if uintptr(ref) < m.tenureBase {
		// The sealed prefix is never reallocated: a cell freed there only stops being a cell.
		if h.GCFlags&FlagRemembered != 0 {
			m.forget(ref)
		}
		h.Tag = TagFree
		h.GCFlags = 0
		m.Unpin(ref)
		return
	}
	if m.unswept(ref) {
		m.freeUnswept(ref, h)
		return
	}
	outside := false
	if m.generational || m.marking {
		// A marked cell freed while marking must not leave its mark to the cell born there next.
		if h.GCFlags&FlagRemembered != 0 {
			m.forget(ref)
		}
		m.clearMark(ref)
		outside = m.generational && h.GCFlags&(FlagOld|FlagDemoted) != 0
	}
	sz := h.Size
	h.Tag = TagFree
	h.GCFlags = 0
	m.Unpin(ref)
	if m.prefix != 0 {
		// The free block starts at the prefix; the cell's own header keeps TagFree for a stale mark.
		ref -= Ref(m.prefix)
		sz += uint32(m.prefix)
		*m.cellAt(uintptr(ref)) = CellHeader{Tag: TagFree, Size: sz}
	}
	// An old or demoted cell may lie outside the young memory, the only memory the arena's lists hold:
	// a block of their classes becomes young memory. A block of Go's lists is noted as young either
	// way: a young cell MakeOld made old lies inside it, and the minor sweep must leave the block
	// listed, not free it again. The sweep ignores the note of a block outside it.
	if outside && m.arenaHead(int(sz>>3)) != 0 {
		m.recordYoung(uintptr(ref), uintptr(ref)+uintptr(sz))
	}
	m.pushYoung(sz, ref)
	m.freeBytes += uintptr(sz)
	m.freedSince += uintptr(sz)
	if atomic.LoadUint32(&m.attnReq)&AttnGC != 0 {
		m.syncGCAttention() // freeing can take the heap back under its trigger
	}
}

// Cell returns a pointer to the CellHeader of the cell at ref.
// The pointer is only valid until the next Alloc that triggers a backing grow.
func (m *Memory) Cell(ref Ref) *CellHeader { return m.cellAt(uintptr(ref)) }

// Body returns the body bytes (after the header) of the cell at ref.
// The slice is only valid until the next Alloc that triggers a backing grow.
func (m *Memory) Body(ref Ref) []byte {
	h := m.cellAt(uintptr(ref))
	start := int(ref) + cellHeaderSize
	end := int(ref) + int(h.Size)
	return m.mem[start:end]
}

// Walk visits every heap cell in bump order, including TagFree holes.
// visit returns false to stop early.
//
// Alloc must not be called during a Walk (a grow would invalidate cell pointers).
// Free may be called during a Walk; it does not change cell Size or walk order. A lazy sweep under
// way ends first, as the walks below do.
func (m *Memory) Walk(visit func(ref Ref, h *CellHeader) bool) {
	m.FinishSweep()
	m.retireLAB() // an interior buffer's unallocated bytes are not a cell until sealed
	for off := m.heapBase; off < m.heapNext(); {
		ref, h, next := m.blockAt(off)
		if !visit(ref, h) {
			return
		}
		off = next
	}
}

// WalkYoung is Walk over the collected heap alone, above the sealed prefix Tenure made.
func (m *Memory) WalkYoung(visit func(ref Ref, h *CellHeader) bool) {
	m.FinishSweep()
	m.retireLAB()
	for off := m.tenureBase; off < m.heapNext(); {
		ref, h, next := m.blockAt(off)
		if !visit(ref, h) {
			return
		}
		off = next
	}
}

// WalkTenured is Walk over the sealed prefix alone.
func (m *Memory) WalkTenured(visit func(ref Ref, h *CellHeader) bool) {
	m.retireLAB()
	for off := m.heapBase; off < m.tenureBase; {
		ref, h, next := m.blockAt(off)
		if !visit(ref, h) {
			return
		}
		off = next
	}
}

// CountPrefixed walks the collected heap (WalkCollected) as Walk does, without a call per cell: it counts each cell whose prefix
// word w has no bit of none and is at least least or has a bit of some, and of those it appends each
// unmarked one to pinned when it is pinned and to u otherwise. The cells must have a prefix word
// (SetCellPrefix).
func (m *Memory) CountPrefixed(none, some, least uint64, u, pinned []Ref) ([]Ref, []Ref, int) {
	total := 0
	for _, s := range m.collectedSpans() {
		for off := s.lo; off < s.hi; {
			ref, h, next := m.blockAt(off)
			off = next
			if h.Tag == TagFree {
				continue
			}
			if w := *m.CellPrefixWord(ref); w&none != 0 || w < least && w&some == 0 {
				continue
			}
			total++
			if !m.IsMarked(ref) {
				if m.IsPinned(ref) {
					pinned = append(pinned, ref)
				} else {
					u = append(u, ref)
				}
			}
		}
	}
	return u, pinned, total
}

// blockAt reads the block at heap offset off: the cell's ref and header (a free block's own), and
// the offset of the next block.
func (m *Memory) blockAt(off uintptr) (Ref, *CellHeader, uintptr) {
	h := m.cellAt(off)
	if m.prefix != 0 && h.Tag == TagPrefix {
		off += m.prefix
		h = m.cellAt(off)
	}
	return Ref(off), h, off + uintptr(h.Size)
}

// SetCellPrefix gives every cell allocated from now on a word in front of its header, at ref -
// CellPrefixSize: its low byte is TagPrefix, the rest is the owner's (CellPrefixWord). It must run
// before the first allocation. The inline allocators get no room: they write no prefix, so every
// inline bump misses into Alloc.
func (m *Memory) SetCellPrefix() {
	if m.heapNext() != m.heapBase {
		panic("mem: SetCellPrefix after the first allocation")
	}
	m.prefix = CellPrefixSize
	m.setHeapLimit(0)
}

// CellPrefix is the bytes in front of each cell: 0, or CellPrefixSize after SetCellPrefix.
func (m *Memory) CellPrefix() uintptr { return m.prefix }

// CellPrefixWord is the prefix word of the cell at ref, in a memory with SetCellPrefix. The pointer is
// only valid until the next Alloc that triggers a backing grow.
func (m *Memory) CellPrefixWord(ref Ref) *uint64 { return m.hdrU64(uintptr(ref) - m.prefix) }

// Used returns live heap bytes (bumped minus freed) plus current stack bytes.
func (m *Memory) Used() uintptr {
	sp := m.sp()
	if m.stackBase != nullZone {
		sp = m.arenaSP // the active stack is a heap cell, counted as heap
	}
	return m.liveHeap() + (sp - nullZone)
}

// HeapSize is the extent of the heap region (up to its frontier) plus the stack: what the arena has
// laid out, live or free, V8's total heap size.
func (m *Memory) HeapSize() uintptr {
	sp := m.sp()
	if m.stackBase != nullZone {
		sp = m.arenaSP
	}
	return m.frontier() - m.heapBase + (sp - nullZone)
}

// Space is one region of the arena, as V8 reports a heap space: what it has laid out, what of that
// is live, and what it can still take.
type Space struct {
	Name                  string
	Size, Used, Available uintptr
}

// Spaces are the arena's regions: the sealed immortal prefix Tenure made, the collected heap above
// it, and the stack.
func (m *Memory) Spaces() []Space {
	var tenured uintptr // all of it in use: the free bytes Tenure sealed in are never handed out again
	if m.Tenured() {
		tenured = m.tenureBase - m.heapBase
	}
	heapSize := m.frontier() - m.heapBase - tenured
	heapUsed := m.liveHeap() - tenured
	sp := m.sp()
	if m.stackBase != nullZone {
		sp = m.arenaSP
	}
	stack := sp - nullZone
	return []Space{
		{Name: "tenured_space", Size: tenured, Used: tenured},
		{Name: "heap_space", Size: heapSize, Used: heapUsed, Available: heapSize - heapUsed},
		{Name: "stack_space", Size: stack, Used: stack, Available: m.stackMax - (m.sp() - m.stackBase)},
	}
}

// Cap returns the hard memory cap in bytes.
func (m *Memory) Cap() uintptr { return m.cap }

// HeapPressure reports whether the runtime should collect garbage at its next safe point: usage has
// reached the trigger, the memory held outside the arena asks for a full collection (ExternalDue),
// or stress mode forces it. The VM polls this between bytecode instructions —
// collection must not run mid-instruction, where a freshly-allocated cell may live only in a Go local.
// It is checked at every op, so it is one heap-used compare against a precomputed watermark.
func (m *Memory) HeapPressure() bool {
	return m.gcStress || m.collectRequested || m.ExternalDue() || m.heldHeap() >= m.gcNextAt && m.livePressure()
}

// RequestCollection makes HeapPressure report true until the next collection begins, so the next
// safe point collects: a collection the program asked for where it could not run at once.
func (m *Memory) RequestCollection() {
	m.collectRequested = true
	m.syncGCAttention()
}

func (m *Memory) livePressure() bool { return m.liveHeap() >= m.gcNextAt }

// SetGCStress makes HeapPressure always report true, so the VM collects at every safe point. A test-only
// knob for shaking out missed GC roots (an over-eager sweep of a still-live cell surfaces immediately).
func (m *Memory) SetGCStress(on bool) {
	m.gcStress = on
	m.syncGCAttention()
}

// GCStress reports whether SetGCStress is on.
func (m *Memory) GCStress() bool { return m.gcStress }

// SetSweepPoison makes every sweep fill the memory it frees with a pattern, so a reference the
// marking missed reads garbage rather than the dead cell's old contents (a test knob).
func (m *Memory) SetSweepPoison(on bool) { m.sweepPoison = on }

// SetReduceMemory makes every sweep give back to the system the whole pages of every free run, not
// only those of runs of releaseMin and up a whole cycle left free, as V8's sweeper discards the unused pages of free memory
// when its heap reduces memory: a sweep that runs while the program is idle, and is not soon to
// allocate into the runs again.
func (m *Memory) SetReduceMemory(on bool) { m.reduceMemory = on }

// SetNoShrink suppresses Sweep's reclaim-the-bump-region step for one collection.
//
// The lowered tiers' INLINE bump allocator is bump-ONLY: it reads HdrHeapNext/HdrHeapLimit, checks
// the fit and stores, and it caches nothing across an exit EXCEPT the bump region itself. A lowered
// activation parked at a service exit therefore still owns cells above the current heapNext, and
// moving heapNext DOWN hands that memory to the next inline bump — the parked activation's cell is
// then written twice. (This is the assumption stated at internal/compile/lower_object.go's inline
// path: "GC cannot run under a lowered activation ... never cached across an exit". Collecting at a
// lowered exit is exactly what makes the bump region the exception.)
//
// Nothing leaks: a free run that abuts heapNext simply becomes a free-list block instead, which is
// already what a non-abutting run does. The cost is that the inline path (which never probes the
// free list) cannot reuse that space until a later sweep coalesces it — bounded one-cycle waste.
func (m *Memory) SetNoShrink(on bool) { m.noShrink = on }

// AllocsSinceSweep returns the number of heap-cell allocations since the last Sweep. Zero means the
// heap graph gained no cells: a mark-sweep now would trace the same live set the last one did, so a
// pressure-free collect may skip entirely (dropped refs are reclaimed on the next post-alloc cycle).
// Lowered-tier inline bump allocations don't tick the Go counter — a moved bump pointer betrays
// them, so they can't make a collect wrongly skip.
func (m *Memory) AllocsSinceSweep() uint64 {
	if n := m.allocsSinceSweep; n != 0 {
		return n
	}
	if m.heapNext() != m.heapNextAtSweep {
		return 1
	}
	return 0
}

// Tenure seals the current heap prefix [heapBase, heapNext) as immortal: those cells are never
// swept (Sweep walks from tenureBase) and never traced (the runtime's marker skips tenured refs),
// so a collect's cost is proportional to post-tenure data, not the sealed set. The caller must
// (a) be at a GC safe point and have JUST collected, so the prefix is exactly the live set plus
// coalesced free blocks, and (b) route every subsequent ref store into a tenured cell through
// Barrier. The free list is dropped: free space below the boundary is one-time waste (install-era
// fragmentation), never reallocated — which is what makes "ref < tenureBase" equivalent to
// "allocated before Tenure" forever. Tenure may run at most once — a second call would seal
// arbitrary user data mid-run, and the lowered tiers' inline ref stores into young cells are
// barrier-exempt precisely because everything allocated after the one Tenure stays young — so a
// re-tenure PANICS rather than silently invalidating that invariant.
func (m *Memory) Tenure() {
	if m.Tenured() {
		panic("mem: Tenure called twice — re-tenuring would seal live user data and break the young-target barrier exemption")
	}
	m.FinishSweep()
	m.retireLAB() // the sealed prefix ends at the frontier, and no buffer may straddle it
	for g := range m.free {
		m.free[g] = m.free[g][:0]
	}
	m.clearArenaFree()
	clear(m.freeBits[:])
	m.resetLarge()
	m.freeBytes, m.goFree = 0, 0
	m.youngGo = m.youngGo[:0]
	m.tenureBase = m.heapNext()
	m.setRemLen(0)
	m.remSpill = m.remSpill[:0]
	for off := m.heapBase; off < m.tenureBase; {
		_, h, next := m.blockAt(off)
		if h.Tag != TagFree {
			h.GCFlags |= FlagOld
		}
		off = next
	}
	if m.generational {
		// The prefix is old by its place, not its mark, and nothing above it is allocated yet.
		m.ClearMarks()
		m.young = m.young[:0]
		m.demoted = m.demoted[:0]
		m.frontierAtGC = m.frontier()
	}
	m.syncGCAttention() // the free-list's bytes became live
}

// Tenured reports whether Tenure has run.
func (m *Memory) Tenured() bool { return m.tenureBase > m.heapBase }

// TenureBase is the end of the sealed prefix: every ref at or above it is young (the heap base until
// Tenure runs, when nothing is sealed).
func (m *Memory) TenureBase() Ref { return Ref(m.tenureBase) }

// TenuredBytes is the size of the sealed prefix, which no marking walks.
func (m *Memory) TenuredBytes() uintptr { return m.tenureBase - m.heapBase }

// IsTenured reports whether ref lies in the sealed immortal prefix (always false before Tenure).
// The null ref (0) reports true, which every caller treats as "nothing to do" — the same answer.
func (m *Memory) IsTenured(ref Ref) bool { return uintptr(ref) < m.tenureBase }

// Barrier is the write barrier: call it with the CELL ref about to receive (or that just received)
// a possibly-ref-bearing store. An old target (FlagOld) enters the remembered set once
// (FlagRemembered dedups), and the next collection traces it as a root. Callers only pass heap cell
// refs — never stack/frame offsets. A barrier that grows the set's buffer allocates in the arena,
// with what that means for raw slices into it (Alloc).
func (m *Memory) Barrier(ref Ref) {
	if m.cellAt(uintptr(ref)).GCFlags&(FlagOld|FlagRemembered) == FlagOld {
		m.remember(ref)
	}
}

// NeedsBarrier reports whether Barrier remembers the cell at ref: it is old and not yet remembered.
func (m *Memory) NeedsBarrier(ref Ref) bool {
	return m.cellAt(uintptr(ref)).GCFlags&(FlagOld|FlagRemembered) == FlagOld
}

// oomReserveMax bounds the OOM reserve (oomReserve), which is otherwise a 32nd of the cap.
const oomReserveMax = 64 << 10

// limit is how far the heap may extend: cap, less the OOM reserve while it is closed.
func (m *Memory) limit() uintptr {
	if m.reserveOpen {
		return m.cap
	}
	return m.cap - m.oomReserve
}

// closeReserve closes an open OOM reserve when the frontier lies below it, giving back the backing past
// it so the inline allocators, which bump to len(mem), cannot reach it either. Sweep calls it; not under
// noShrink, when a parked lowered activation may own cells above the frontier.
func (m *Memory) closeReserve() {
	if !m.reserveOpen || m.labEnd() != 0 || m.noShrink {
		return
	}
	lim := m.cap - m.oomReserve
	if m.heapNext() > lim {
		return
	}
	m.reserveOpen = false
	if uintptr(len(m.mem)) > lim {
		m.mem = m.mem[:lim:lim]
	}
}

// grow reallocates the backing so len(mem) >= need, doubling from the current size
// (pageSize granular) and clamping to the limit. The caller must have verified need <= limit. False
// where the system has no memory to commit even need bytes of the reservation.
func (m *Memory) grow(need uintptr) bool {
	n := uintptr(len(m.mem))
	for n < need {
		n *= 2
	}
	if lim := m.limit(); n > lim {
		n = lim
	}
	if m.reserve != nil {
		if !commit(m.reserve, n) {
			if n = min((need+pageSize-1)&^(pageSize-1), m.limit()); !commit(m.reserve, n) {
				return false
			}
		}
		if !m.fitBitmaps(m.markWords(n)) {
			return false
		}
		m.mem = m.reserve[:n:n] // same memory, so no copy and no relocation
		if !m.advisedHuge && n >= m.heapBase+hugeAfter {
			m.advisedHuge = true
			adviseHuge(m.reserve)
			adviseHuge(m.side)
		}
	} else {
		nm := make([]byte, n)
		copy(nm[:HdrInterrupt], m.mem[:HdrInterrupt])
		copy(nm[HdrGPreempt+8:], m.mem[HdrGPreempt+8:])
		atomic.StoreUint64((*uint64)(unsafe.Pointer(&nm[HdrInterrupt])), atomic.LoadUint64((*uint64)(unsafe.Pointer(&m.mem[HdrInterrupt]))))
		atomic.StorePointer((*unsafe.Pointer)(unsafe.Pointer(&nm[HdrGPreempt])), atomic.LoadPointer((*unsafe.Pointer)(unsafe.Pointer(&m.mem[HdrGPreempt]))))
		m.mem = nm
		m.publishInterruptWord()
		m.fitBitmaps(m.markWords(n))
	}
	// The header words moved with the copy; only the limit changes value on a grow — and only while
	// the tail is the allocation buffer (an interior buffer's limit is its block's end).
	if m.labEnd() == 0 {
		m.publishLimit(n)
	}
	return true
}

// fitBitmaps lengthens the mark and pin bitmaps, the spare one when it is on, and their summaries to
// cover w bitmap words, within the side reservation where there is one, false where the system has
// no memory to commit for them.
func (m *Memory) fitBitmaps(w int) bool {
	if w <= len(m.markBits) && (!m.spareOn || w <= len(m.spareBits)) {
		return true
	}
	if m.swapped {
		m.swapBitmaps()
		defer m.swapBitmaps()
	}
	s := (w + 63) >> 6
	if m.side == nil {
		m.markBits = lengthen(m.markBits, w)
		m.pinBits = lengthen(m.pinBits, w)
		m.markSum = lengthen(m.markSum, s)
		m.pinSum = lengthen(m.pinSum, s)
		if m.spareOn {
			m.spareBits = lengthen(m.spareBits, w)
			m.spareSum = lengthen(m.spareSum, s)
		}
		return true
	}
	cw := m.markWords(m.cap)
	cs := (cw + 63) >> 6
	n := 2
	if m.spareOn {
		n = 3
	}
	for i := range n {
		if !commit(m.side[i*cw*8:], uintptr(w)*8) || !commit(m.side[(3*cw+i*cs)*8:], uintptr(s)*8) {
			return false
		}
	}
	all := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(m.side))), 3*cw+3*cs)
	m.markBits = all[:w:cw]
	m.pinBits = all[cw : cw+w : 2*cw]
	m.markSum = all[3*cw : 3*cw+s : 3*cw+cs]
	m.pinSum = all[3*cw+cs : 3*cw+cs+s : 3*cw+2*cs]
	if m.spareOn {
		m.spareBits = all[2*cw : 2*cw+w : 3*cw]
		m.spareSum = all[3*cw+2*cs : 3*cw+2*cs+s]
	}
	return true
}

// swapBitmaps trades the mark bitmap and the spare one.
func (m *Memory) swapBitmaps() {
	m.markBits, m.spareBits = m.spareBits, m.markBits
	m.markSum, m.spareSum = m.spareSum, m.markSum
	m.swapped = !m.swapped
}

func lengthen(b []uint64, n int) []uint64 {
	nb := make([]uint64, n)
	copy(nb, b)
	return nb
}

func (m *Memory) cellAt(off uintptr) *CellHeader {
	return (*CellHeader)(unsafe.Pointer(&m.mem[off]))
}

func align8(n uintptr) uintptr { return (n + 7) &^ 7 }

// Compile-time layout check: CellHeader must be exactly cellHeaderSize bytes.
// A negative array size (from a mismatch) causes a compile error.
var (
	_ [cellHeaderSize - unsafe.Sizeof(CellHeader{})]struct{}
	_ [unsafe.Sizeof(CellHeader{}) - cellHeaderSize]struct{}
)

// SweepGen returns the number of Sweep cycles run — a validity token for cached cell refs.
func (m *Memory) SweepGen() uint64 { return m.sweepGen }

// RequestInterrupt sets the HdrInterrupt word, which generated code and the VM poll (docs/08). Safe
// from any goroutine: the request is recorded before the word is written, and a grow that moves the
// backing republishes the word's address before re-reading the request, so a racing write to the
// old backing is never the only record of it.
func (m *Memory) RequestInterrupt() {
	atomic.AddInt32(&m.requesting, 1)
	atomic.StoreUint32(&m.intrReq, 1)
	if requestMidway != nil {
		requestMidway()
	}
	w := atomic.LoadPointer(&m.intrPtr)
	atomic.StoreUint32((*uint32)(w), 1)
	preemptRunner(w)
	atomic.AddInt32(&m.requesting, -1)
}

// requestMidway, when set, runs between a request's two stores.
var requestMidway func()

// settle waits for the requests between their two stores. A withdrawal that has cleared a request's
// flag settles before it clears the word, so the request's late store to the word cannot leave it set
// with no request behind it: code that polls the word would stop for nothing, forever.
func (m *Memory) settle() {
	for atomic.LoadInt32(&m.requesting) != 0 {
		runtime.Gosched()
	}
}

// preemptValue is what RequestInterrupt stores through HdrGPreempt (SetPreemptValue).
var preemptValue uintptr

// SetPreemptValue names the value that asks the goroutine running native code to stop: RequestInterrupt
// stores it into the word HdrGPreempt points at, which native back edges test (docs/55). The backend
// sets it once, at init.
func SetPreemptValue(v uintptr) { atomic.StoreUintptr(&preemptValue, v) }

// preemptRunner stores preemptValue into the word the header at intr's backing names. The store comes
// after the interrupt word's, so a native entry that misses the interrupt word starts before this
// store and sees it at its next back edge; Go code that runs in between and resets the word goes
// back through a native entry, which checks the interrupt word first.
func preemptRunner(intr unsafe.Pointer) {
	v := atomic.LoadUintptr(&preemptValue)
	if g := atomic.LoadPointer((*unsafe.Pointer)(unsafe.Add(intr, HdrGPreempt-HdrInterrupt))); g != nil && v != 0 {
		atomic.StoreUintptr((*uintptr)(g), v)
	}
}

// PreemptRunner asks the goroutine that last entered native code over this memory to take a yield
// exit at its next back edge, without an interrupt: its owner then decides why (a thread switch,
// docs/56 §7.46). Safe from any goroutine.
func (m *Memory) PreemptRunner() {
	atomic.AddInt32(&m.requesting, 1)
	preemptRunner(atomic.LoadPointer(&m.intrPtr))
	atomic.AddInt32(&m.requesting, -1)
}

// ForgetRunner clears the goroutine RunAt recorded, before that goroutine ends, and waits out the
// requests that may have read it already, so none writes the goroutine after.
func (m *Memory) ForgetRunner() {
	atomic.StorePointer((*unsafe.Pointer)(unsafe.Add(atomic.LoadPointer(&m.intrPtr), HdrGPreempt-HdrInterrupt)), nil)
	m.settle()
}

// ClearInterrupt withdraws a request (the owner, between runs). A word already clear is not
// stored: an atomic store is a full barrier, and between runs there is almost never a request.
func (m *Memory) ClearInterrupt() {
	if m.InterruptPending() {
		m.clearInterrupt()
	}
}

// InterruptPending reports whether a request, or the word code polls, is set for ClearInterrupt to clear.
func (m *Memory) InterruptPending() bool {
	pending := atomic.LoadUint32(&m.intrReq) != 0 || atomic.LoadUint32((*uint32)(atomic.LoadPointer(&m.intrPtr))) != 0
	runtime.KeepAlive(m) // the word lies in a backing m's cleanup gives back
	return pending
}

func (m *Memory) clearInterrupt() {
	atomic.StoreUint32(&m.intrReq, 0)
	m.settle()
	w := (*uint32)(atomic.LoadPointer(&m.intrPtr))
	atomic.StoreUint32(w, 0)
	if atomic.LoadUint32(&m.intrReq) != 0 {
		atomic.StoreUint32(w, 1)
	}
}

// InterruptRequested reports whether RequestInterrupt has been called since the last ClearInterrupt.
func (m *Memory) InterruptRequested() bool { return atomic.LoadUint32(&m.intrReq) != 0 }

// InterruptFlag is the request flag itself, for a Go loop that polls it with atomic.LoadUint32.
func (m *Memory) InterruptFlag() *uint32 { return &m.intrReq }

// SetJITReady raises AttnJITReady. Safe from any goroutine, with RequestInterrupt's protocol:
// the flag is recorded first, and a grow republishes the word from it.
func (m *Memory) SetJITReady() {
	m.SetAttention(AttnJITReady)
}

// ClearJITReady withdraws AttnJITReady (the owner, before it drains what was published).
func (m *Memory) ClearJITReady() {
	m.ClearAttention(AttnJITReady)
}

// JITReady reports whether SetJITReady has been called since the last ClearJITReady.
func (m *Memory) JITReady() bool { return m.AttentionRequested(AttnJITReady) }

// publishInterruptWord points intrPtr at the current backing's HdrInterrupt word and carries a
// pending request onto it. The owner only (New, grow).
func (m *Memory) publishInterruptWord() {
	w := unsafe.Pointer(&m.mem[HdrInterrupt])
	atomic.StorePointer(&m.intrPtr, w)
	if atomic.LoadUint32(&m.intrReq) != 0 {
		atomic.StoreUint32((*uint32)(w), 1)
		preemptRunner(w)
	}
	if r := atomic.LoadUint32(&m.attnReq); r != 0 {
		atomic.OrUint32(attnWord(w), r)
	}
}

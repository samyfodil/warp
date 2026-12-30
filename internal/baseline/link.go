//go:build arm64 || amd64

package baseline

import (
	"fmt"
	"math"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Linked is a baseline function (docs/67, docs/71): its code, each instruction's template in order
// and then its return and interrupt stubs, its handoffs, its yield sites and its frame: a window of
// NumRegs slots, then the metadata (the call record, this, the function object and, with
// NeedsNewTarget, new.target), FrameSlots in all.
type Linked struct {
	Code []byte
	// Handoffs is the code's handoffs, in k's buffers until its next link as Code is.
	Handoffs       []Handoff
	Yields         []int
	NumRegs        uint16
	FrameSlots     uint32
	NeedsNewTarget bool
	// Offsets is each instruction's code, by instruction index, and the code's end: where an
	// instruction the bytecode tier runs continues the function.
	Offsets []int32
	// ColdOffs is where each cold part of the instructions' code starts, ascending, the code only
	// their slow paths run, gathered in islands between instructions and after the rest
	// (Linker.placeIsland); ColdPCs is each one's instruction, -1 where an island ends. A part ends
	// where the next starts.
	ColdOffs, ColdPCs []int32
	// RetStub and IntrStub are the offsets of the return and interrupt stubs.
	RetStub, IntrStub int32
	// CallEntry is the offset of the function's call entry (codegen's CallEntry), 0 if it has none.
	CallEntry int32
	// SiteEntry is the offset of the function's site entry (codegen's SiteEntry), 0 if it has none.
	SiteEntry int32
	// PyEntry is a Python function's call templates' entry (codegen's PyCallEntry), before its
	// first instruction.
	PyEntry int32
	// CallResumes is, in a link that counts (SetCounting), each call and construct instruction's
	// resume, where its callee returns to: the offset a frame materialized as its callee has in its
	// call record (docs/74 §2.4).
	CallResumes []PCRange
	// FwdIns is, in a link that counts, each instruction linked to read the result the one before
	// left in the forward registers, ascending: a tier-2 body's deoptimization into it loads them
	// first (Linker.FwdReload).
	FwdIns []FwdIn
	// FwdEntries is, for each of FwdIns, code that loads what it reads and goes on at it, for a
	// frame tier 2 builds to resume there (an inlined body's deoptimization).
	FwdEntries []PCRange
	// Counts is, in a link that counts, each check's count, which SkipCounts skips in a copy of the
	// code: a function that tier 2 is done with counts no more.
	Counts []CountCheck
}

// A CountCheck is a check's count, Code[At:End].
type CountCheck struct{ At, End int32 }

// A FwdIn is instruction PC's read of register Reg, a Boolean with Bool, from the forward registers.
type FwdIn struct {
	PC   int32
	Reg  uint16
	Bool bool
}

// A Handoff is an exit to the bytecode tier at code[At:], the exit code's immediate: the tier steps
// instruction SourcePC, and the code continues at NextOff, the next instruction's, when the step falls
// through.
type Handoff struct {
	At       int
	SourcePC uint32
	NextOff  int32
	Call     bool // the instruction is an OpCall
	Owed     bool // an owed exit (Template.Owed): the instruction ran, Go lets go of what it owes
	Return   bool // a return's exit from a frame Go entered (Template.Returns)
}

// entryCheck and backEdge are the checks at a function's entry and ahead of a back edge (the
// backend's BaselineEntry and BaselineBackEdge), the same in every function; handoff is the template
// of an instruction with none of its own.
var entryCheck, backEdge, handoff = baselineEntry(), baselineBackEdge(), handoffTemplate()

// A Linker links functions with buffers it keeps from one link to the next: a function's code is in
// them until the next link (Linked.Code), and only what the function keeps is allocated.
type Linker struct {
	tb       templateBuf
	code     []byte
	handoffs []Handoff
	fwdIns   []FwdIn
	counts   []CountCheck
	fixes    []fix
	intrs    []intrBranch
	tramps   []int // jumps to the interrupt stub, for branches that cannot reach it
	intrDone int   // intrs before it branch to a jump of tramps
	covered  []bool
	depths   []int32
	work     []seed
	// targets is, per instruction, whether a branch or a handler names it, made by the scan for
	// handlers (markTargets) or when first asked (targetsMade); values and jumps are a chain's.
	targets     []bool
	targetsMade bool
	values      []int16
	strs        []uint16
	jumps       []int32
	loads       []loopLoad // a rotated loop test's (loopTest)
	// linked is the instructions, code bytes and handoffs of the large functions linked so far.
	linked   struct{ instrs, code, handoffs int }
	indirect bool
	// counting links checks that count calls and back edges on the function's hotness counter
	// (SetCounting).
	counting bool
	// recording is the feedback cell of a recording link (SetRecording), 0 for none.
	recording uint32
	// sites is the function's property-site table (SetSites), 0 for none.
	sites uint32
	// callSites is the function's call-site table (SetCallSites), 0 for none.
	callSites uint32
	// at is the function being linked, which instrTemplate reads, and t its template.
	at instrAt
	t  template
	// hot is the feedback a tier-2 relink specializes sites by (relinkTier2A), nil for none.
	hot *Feedback
	// fin is the operands of the instruction instrTemplate links that it reads from the forward
	// registers, fbool whether the one there is a Boolean (forwarded), and ftail whether the next
	// instruction may read its result there (readsNext).
	fin          uint8
	fbool, ftail bool
	// kc is the constant constIn found, in slot kslot.
	kc    constOperand
	kslot uint16
	// py is a LangPy link's state (LinkPy).
	py pyLink
	// isl is the cold parts of the templates of the function being linked (linkSplit), and unsplit
	// links every template whole: its island out of a branch's reach.
	isl     island
	unsplit bool
}

// An island is the cold parts of a function's templates (TemplateBuf.Cold), the code only their slow
// paths run, out of the way of the code its instructions run: placed between instructions, behind a
// jump over it, once islandSpan of their code or of its own has gathered, and after the rest of the
// code (placeIsland). What it holds is counted from its start: fixes, handoffs, the kernel jumps in it
// (indexes of TemplateBuf.Kernels), and each part's start and instruction; jumps is the branches to it
// from the rest, and backs its branches back to the rest. since is where the code stood when the last island was placed, and placed every part
// placed so far and each island's end (Linked.ColdOffs, ColdPCs).
type island struct {
	code     []byte
	fixes    []fix
	handoffs []islandHandoff
	kernels  []int
	offs     []int32
	pcs      []int32
	jumps    []coldJump
	backs    []coldJump
	sites    []coldSite
	since    int
	placed   struct{ offs, pcs []int32 }
}

// due reports whether the island is to be placed where the code ends at end.
func (in *island) due(end int) bool {
	return len(in.code) > 0 && (end-in.since >= islandSpan || len(in.code) >= islandSpan)
}

// An islandHandoff is a handoff in the island, continuing in it at NextOff with reload.
type islandHandoff struct {
	Handoff
	reload bool
}

// A coldJump is the branch at at, in the code before the island, to its offset to.
type coldJump struct{ at, to int32 }

// A coldSite is a call's site word at at (EdgeSite), naming its continuation at to: each an offset in
// the island when its isl flag is set, else in the code.
type coldSite struct {
	at, to       int32
	atIsl, toIsl bool
}

// reset empties the island, which the code of a link starts at since.
func (in *island) reset(since int) {
	in.code, in.fixes, in.handoffs, in.kernels = in.code[:0], in.fixes[:0], in.handoffs[:0], in.kernels[:0]
	in.offs, in.pcs, in.jumps, in.backs, in.sites = in.offs[:0], in.pcs[:0], in.jumps[:0], in.backs[:0], in.sites[:0]
	in.since, in.placed.offs, in.placed.pcs = since, in.placed.offs[:0], in.placed.pcs[:0]
}

// coldPart is where template t of a split link, reloading a forwarded result at reload, starts its
// cold part (TemplateBuf.Cold), 0 to link it whole: a template that marks none, has an exit before it
// or reloads there, resumes a call in its cold part, or calls the host. A Python template that resumes
// a call or calls the host is split only in a link that does not count.
func (k *Linker) coldPart(t *template, reload int) int {
	cold, _ := k.tb.Cold()
	py := k.at.art.Lang == bytecode.LangPy
	if cold == 0 || reload != 0 && reload < cold ||
		py && k.counting && (t.Resume != 0 || len(t.HostCalls) != 0) ||
		!py && (t.Resume >= cold || len(t.HostCalls) != 0) {
		return 0
	}
	for _, x := range t.Exits {
		if x < cold {
			return 0
		}
	}
	return cold
}

// linkSplit links template t of instruction pc, op, whose cold part starts at cold (coldPart): its
// code before that at the end of l's, falling into the next instruction's, and its cold part in the
// island, going on to the next instruction from its end. Its kernel jumps are from mark on.
func (k *Linker) linkSplit(l *Linked, t *template, pc int, op bytecode.Op, cold, reload, mark int) {
	in, base, cb := &k.isl, len(l.Code), len(k.isl.code)
	hot := t.Code[:cold]
	for _, e := range t.Edges {
		switch {
		case e.Kind == edgeSite:
			s := coldSite{at: int32(e.Off), to: int32(t.Resume), atIsl: e.Off >= cold, toIsl: t.Resume >= cold}
			if s.atIsl {
				s.at += int32(cb - cold)
			} else {
				s.at += int32(base)
			}
			if s.toIsl {
				s.to += int32(cb - cold)
			} else {
				s.to += int32(base)
			}
			in.sites = append(in.sites, s)
		case e.Off >= cold:
			in.fixes = append(in.fixes, fix{at: int32(cb + e.Off - cold), kind: e.Kind, pc: int32(pc)})
		case e.Kind == edgeToNext && e.Off == cold-len(nextJmp)+nextJmpEdge:
			hot = hot[:cold-len(nextJmp)]
		default:
			k.fixes = append(k.fixes, fix{at: int32(base + e.Off), kind: e.Kind, pc: int32(pc)})
		}
	}
	l.Code = append(l.Code, hot...)
	if t.Resume > 0 && k.counting {
		l.CallResumes = append(l.CallResumes, PCRange{Off: int32(base + t.Resume), PC: int32(pc)})
	}
	_, refs := k.tb.Cold()
	for _, r := range refs {
		to := coldTarget(t.Code, r)
		if r < cold {
			in.jumps = append(in.jumps, coldJump{at: int32(base + r), to: int32(cb + to - cold)})
		} else {
			// Back to the code before the part, or to the next instruction's past the dropped jump.
			in.backs = append(in.backs, coldJump{at: int32(cb + r - cold), to: int32(base + min(to, len(hot)))})
		}
	}
	in.offs, in.pcs = append(in.offs, int32(cb)), append(in.pcs, int32(pc))
	in.code = append(in.code, t.Code[cold:]...)
	in.fixes = append(in.fixes, fix{at: int32(len(in.code) + nextJmpEdge), kind: edgeToNext, pc: int32(pc)})
	in.code = append(in.code, nextJmp[:]...)
	for _, x := range t.Exits {
		h := islandHandoff{Handoff: Handoff{At: cb + x - cold, SourcePC: uint32(pc), Owed: slices.Contains(t.Owed, x),
			Return: slices.Contains(t.Returns, x)}}
		h.Call = !h.Owed && (op == bytecode.OpCall || op == bytecode.OpCallSpread || slices.Contains(t.Done, x))
		if reload > 0 {
			h.NextOff, h.reload = int32(cb+reload-cold), true
		}
		if slices.Contains(t.HostCalls, x) {
			if t.Resume >= cold {
				h.NextOff, h.reload = int32(cb+t.Resume-cold), true
			} else {
				h.NextOff = int32(base + t.Resume)
			}
		}
		in.handoffs = append(in.handoffs, h)
	}
	kernels := k.tb.Kernels()
	for i := mark; i < len(kernels); i++ {
		if at := int(kernels[i].At) - base; at >= cold {
			kernels[i].At = int32(cb + at - cold)
			in.kernels = append(in.kernels, i)
		}
	}
}

// placeIsland places the island at the end of l's code and empties it, false when a branch to it is
// out of reach.
func (k *Linker) placeIsland(l *Linked) bool {
	in := &k.isl
	if len(in.code) == 0 {
		return true
	}
	at := int32(len(l.Code))
	for _, j := range in.jumps {
		if !patchCold(l.Code, int(j.at), int(at+j.to)) {
			return false
		}
	}
	l.Code = append(l.Code, in.code...)
	for _, j := range in.backs {
		if !patchCold(l.Code, int(at+j.at), int(j.to)) {
			return false
		}
	}
	for _, s := range in.sites {
		if s.atIsl {
			s.at += at
		}
		if s.toIsl {
			s.to += at
		}
		patchSite(l.Code, int(s.at), uint32(s.to))
	}
	for _, f := range in.fixes {
		f.at += at
		k.fixes = append(k.fixes, f)
	}
	for _, h := range in.handoffs {
		h.At += int(at)
		if h.reload {
			h.NextOff += at
		}
		k.handoffs = append(k.handoffs, h.Handoff)
	}
	kernels := k.tb.Kernels()
	for _, i := range in.kernels {
		kernels[i].At += at
	}
	for i, off := range in.offs {
		in.placed.offs, in.placed.pcs = append(in.placed.offs, at+off), append(in.placed.pcs, in.pcs[i])
	}
	in.placed.offs, in.placed.pcs = append(in.placed.offs, int32(len(l.Code))), append(in.placed.pcs, -1)
	in.code, in.fixes, in.handoffs, in.kernels = in.code[:0], in.fixes[:0], in.handoffs[:0], in.kernels[:0]
	in.offs, in.pcs, in.jumps, in.backs, in.sites = in.offs[:0], in.pcs[:0], in.jumps[:0], in.backs[:0], in.sites[:0]
	in.since = len(l.Code)
	return true
}

// linkUnsplit is link with every template's code whole, for a function whose island a branch could
// not reach.
func (k *Linker) linkUnsplit(art *bytecode.Artifact, fi, self int, prefix *Linked, plain bool) (*Linked, error) {
	k.unsplit = true
	defer func() { k.unsplit = false }()
	return k.link(art, fi, self, prefix, plain)
}

// instrAt is the function Linker.instrTemplate links instructions of: function fi of art, function
// self of the VM's table, its code, which instructions a handler covers, and its unit's tables.
type instrAt struct {
	art     *bytecode.Artifact
	fn      *bytecode.FuncProto
	fi      int
	self    int
	body    []byte
	covered []bool
	unit    jitcore.Unit
	// sites counts the recording link's sites so far.
	sites int
	// propN is how many property sites (PropSites) the instructions before propPC hold (propSite).
	propPC, propN int
	// callN is how many call sites (CallSites) the instructions before callPC hold (callSite).
	callPC, callN int
}

// SetIndirect has k's code enter kernels through the kernel table, for code its placement cannot
// put in reach of a direct jump to them (on), or by such jumps (off, the default).
func (k *Linker) SetIndirect(on bool) {
	k.indirect = on
	k.tb.SetIndirect(on)
}

// SetCounting has k's code count its calls and loop back edges down on its function's hotness counter
// in the unit's TierCountersConst cell, yielding when the count goes below zero (on), for the second
// tier (docs/74 §2.1); off, the default, its checks count nothing. A generator's or an async
// function's code, which the second tier does not take, counts nothing either.
func (k *Linker) SetCounting(on bool) { k.counting = on }

// SetShapes has k's property templates read and write a shaped receiver through its site's shape
// ways first (docs/45), for a VM with shapes; off, the default, they are as without shapes. A
// relink of installed code must repeat it, as its offsets must match.
func (k *Linker) SetShapes(on bool) { k.tb.SetShapes(on) }

// SetSites gives the property sites of the functions k links next their own inline cache entries,
// from table, 0 for none: the j-th GETPROP or SETPROP (PropSites) has the entry whose base is
// table+j*value.ICEntrySize, its fields past a cell header from there. With none, a site uses its
// name's entry in the unit's per-name cell (NameICConst). A recording site uses its feedback cell's.
func (k *Linker) SetSites(table uint32) { k.sites = table }

// SetCallSites gives the call sites of the functions k links next their own caches of their callee
// (codegen's SetCallSite), from table, 0 for none: the j-th CALL (CallSites) has the u32 at table+4*j,
// all ones until it learns a callee.
func (k *Linker) SetCallSites(table uint32) { k.callSites = table }

// CallSites is how many call sites, CALL instructions, function code body has: the entries of its
// call-site table (SetCallSites).
func CallSites(body []byte) int {
	n := 0
	for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(body, at); op == bytecode.OpCall {
			n++
		}
	}
	return n
}

// PropSites is how many property sites, GETPROP and SETPROP instructions, function code body has: the
// entries of its site table (SetSites).
func PropSites(body []byte) int {
	n := 0
	for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(body, at); isPropSite(op) {
			n++
		}
	}
	return n
}

// isPropSite reports whether op is a property site's (PropSites).
func isPropSite(op bytecode.Op) bool {
	return op == bytecode.OpGetProp || op == bytecode.OpSetProp
}

// propSite is the ordinal of property site pc of the function k.at names (PropSites' order), counted
// on from the last one asked for.
func (k *Linker) propSite(pc int) uint32 {
	at := &k.at
	if pc < at.propPC {
		at.propPC, at.propN = 0, 0
	}
	for ; at.propPC < pc; at.propPC++ {
		if op, _, _, _ := bytecode.DecodeAt(at.body, at.propPC*bytecode.InstrSize); isPropSite(op) {
			at.propN++
		}
	}
	return uint32(at.propN)
}

// callSite is the ordinal of call site pc of the function k.at names (CallSites' order), counted on
// from the last one asked for.
func (k *Linker) callSite(pc int) uint32 {
	at := &k.at
	if pc < at.callPC {
		at.callPC, at.callN = 0, 0
	}
	for ; at.callPC < pc; at.callPC++ {
		if op, _, _, _ := bytecode.DecodeAt(at.body, at.callPC*bytecode.InstrSize); op == bytecode.OpCall {
			at.callN++
		}
	}
	return uint32(at.callN)
}

// Indirect reports whether k's code enters kernels through the kernel table (SetIndirect).
func (k *Linker) Indirect() bool { return k.indirect }

// Kernels is the jumps to kernels of the code k linked last, which its placement sets: valid until
// k's next link, as the code is.
func (k *Linker) Kernels() []kernelRef { return k.tb.Kernels() }

// A fix is the edge of kind at code offset at, in instruction pc's template.
type fix struct {
	at   int32
	kind templateEdgeKind
	pc   int32
}

// check appends c to l's code and records its yield's resume and its interrupt branch.
func (k *Linker) check(l *Linked, c baselineCheck) {
	at := len(l.Code)
	l.Code = append(l.Code, c.Code...)
	if c.Yield >= 0 {
		patchWord(l.Code, at+c.Yield, uint64(yieldExitFlag)|uint64(len(l.Yields)))
		l.Yields = append(l.Yields, at+len(c.Code))
	}
	k.intrs = append(k.intrs, intrBranch{at: at + c.Intr, via: -1})
	if c.Count != 0 {
		k.counts = append(k.counts, CountCheck{At: int32(at + c.Count), End: int32(at + len(c.Code))})
	}
}

// An intrBranch is a check's branch at code offset at to the interrupt stub, or to the jump to it
// tramps[via] when via is not -1.
type intrBranch struct{ at, via int }

// intrFar reports whether code ending at end is half an interrupt branch's reach past the first
// branch no jump to the stub serves yet.
func (k *Linker) intrFar(end int) bool {
	return k.intrDone < len(k.intrs) && end-k.intrs[k.intrDone].at >= intrReach/2
}

// placeTramp appends a jump to the interrupt stub, patched at the end of the link, for the interrupt
// branches since the last one.
func (k *Linker) placeTramp(l *Linked) {
	for i := k.intrDone; i < len(k.intrs); i++ {
		k.intrs[i].via = len(k.tramps)
	}
	k.intrDone = len(k.intrs)
	k.tramps = append(k.tramps, len(l.Code))
	l.Code = append(l.Code, nextJmp[:]...)
}

// Link links function fi of art, function self of the VM's table, with a Linker of its own.
func Link(art *bytecode.Artifact, fi, self int) (*Linked, error) {
	var k Linker
	return k.Link(art, fi, self)
}

// Link links function fi of art, function self of the VM's table, from its instructions' templates.
// An instruction with no template is a handoff: the bytecode tier steps it in the frame and the code
// continues where the step leaves the pc. So is a return under a handler or in a generator or async
// function, whose finally blocks run, or whose activation ends, on the bytecode tier, and one in a
// derived constructor with a `this` box, whose frame [[Construct]] reads the box from after the
// return (the template's result goes in register 0). The code is in k's buffers until k's next link.
func (k *Linker) Link(art *bytecode.Artifact, fi, self int) (*Linked, error) {
	return k.link(art, fi, self, nil, false)
}

// keptScratch bounds the bytes of each buffer a Linker keeps after Trim.
const keptScratch = 256 << 10

// Trim lets go of the buffers a link grew past keptScratch, so that the largest function a Linker
// ever links does not size what it keeps for the rest of its life: a module-sized function's code
// and tables run to tens of megabytes. Call it once done with the last Linked.
func (k *Linker) Trim() {
	k.code = trim(k.code)
	k.handoffs = trim(k.handoffs)
	k.fwdIns = trim(k.fwdIns)
	k.counts = trim(k.counts)
	k.fixes = trim(k.fixes)
	k.intrs = trim(k.intrs)
	k.tramps = trim(k.tramps)
	k.covered = trim(k.covered)
	k.depths = trim(k.depths)
	k.work = trim(k.work)
	k.targets, k.targetsMade = trim(k.targets), false
	k.values = trim(k.values)
	k.strs = trim(k.strs)
	k.jumps = trim(k.jumps)
	k.loads = trim(k.loads)
	in := &k.isl
	in.code, in.fixes, in.handoffs, in.kernels = trim(in.code), trim(in.fixes), trim(in.handoffs), trim(in.kernels)
	in.offs, in.pcs, in.jumps = trim(in.offs), trim(in.pcs), trim(in.jumps)
	in.placed.offs, in.placed.pcs = trim(in.placed.offs), trim(in.placed.pcs)
}

// reserveFrom is the instructions from which a link reserves its code and handoffs up front.
const reserveFrom = 1024

// reserve readies k's code and handoff buffers for a function of n instructions after prefix, at a
// quarter over what the large functions linked so far took per instruction. Grown by appends
// instead, a buffer of tens of megabytes is allocated several times over, each one memory the Go
// heap may have to take back from the operating system.
func (k *Linker) reserve(n int, prefix *Linked) {
	code, handoffs := 96*n, n
	if r := k.linked; r.instrs > 0 {
		code, handoffs = r.code*n/r.instrs*5/4, r.handoffs*n/r.instrs*5/4
	}
	if prefix != nil {
		code += len(prefix.Code)
	}
	if cap(k.code) < code {
		k.code = make([]byte, 0, code)
	}
	if cap(k.handoffs) < handoffs {
		k.handoffs = make([]Handoff, 0, handoffs)
	}
}

func trim[T any](s []T) []T {
	var t T
	if uintptr(cap(s))*unsafe.Sizeof(t) > keptScratch {
		return nil
	}
	return s
}

// link is Link after prefix's code and yields when prefix is not nil, every offset in the result
// counted from the prefix's start; plain links checks that count nothing whatever SetCounting says.
func (k *Linker) link(art *bytecode.Artifact, fi, self int, prefix *Linked, plain bool) (*Linked, error) {
	fn := art.Funcs[fi]
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	n := len(body) / bytecode.InstrSize
	off := make([]int32, n+1)
	if n >= reserveFrom {
		k.reserve(n, prefix)
	}
	l := &Linked{Code: k.code[:0], NumRegs: fn.NumRegs}
	if prefix != nil {
		l.Code = append(l.Code, prefix.Code...)
		l.Yields = append(l.Yields, prefix.Yields...)
	}
	k.handoffs, k.fixes, k.intrs, k.fwdIns, k.counts = k.handoffs[:0], k.fixes[:0], k.intrs[:0], k.fwdIns[:0], k.counts[:0]
	k.tramps, k.intrDone = k.tramps[:0], 0
	k.tb.DropKernels(0)
	k.isl.reset(len(l.Code))
	k.targetsMade = false
	py := art.Lang == bytecode.LangPy
	// Templates' cold parts go to islands in a baseline link, not a tier-2 one or a recording body
	// (which other code jumps into at its baseline offsets alone).
	split := prefix == nil && k.hot == nil && k.recording == 0 && !k.unsplit
	var covered []bool
	if !py {
		covered = k.coveredInstrs(body)
	}
	entry, back := entryCheck, backEdge
	counts := k.counting && !plain && !fn.IsGenerator && !fn.IsAsync
	if counts {
		constDisp := uint32(art.TierCountersConst())*16 + 8
		counterDisp := uint32(mem.CellHeaderSize) + uint32(fi)*4
		entry, back = baselineEntryCounting(constDisp, counterDisp, callWeight(n)), baselineBackEdgeCounting(constDisp, counterDisp)
	}
	k.check(l, entry)
	if py {
		closure, params := -1, fn.NumParams
		if fi < len(art.PyFuncs) {
			pf := &art.PyFuncs[fi]
			if pf.Frees != 0 {
				closure = int(pf.ClosureReg)
			}
			if !pf.VarArgs && !pf.VarKw {
				// A call template fills the keyword-only parameters too (py/runtime fnCall.kwonly).
				params += pf.KwOnly
			} else if pf.VarArgs && !pf.VarKw && pf.KwOnly == 0 {
				// And the *args tuple's register (mem.FnTabFlagPyVarArgs).
				params++
			}
		}
		l.PyEntry = int32(len(l.Code))
		l.Code = append(l.Code, k.tb.PyCallEntry(params, fn.NumRegs, closure)...)
	}
	k.at = instrAt{art: art, fn: &art.Funcs[fi], fi: fi, self: self, body: body, covered: covered, unit: unitOf(art)}
	// Results are forwarded in registers (forwarded), but not in a tier-2 relink or a recording body;
	// fwd is what the instruction before left of its result, register fwdReg, there. A tier-2 body
	// that deoptimizes into an instruction reading them loads them first (FwdIns).
	forward := k.hot == nil && k.recording == 0 && !py
	fwd, fwdReg := uint8(0), uint16(0)
	chainEnd, strEnd := 0, 0
	for pc := range n {
		if split && pc >= chainEnd && pc >= strEnd && k.isl.due(len(l.Code)) {
			// The island goes here, the code before it jumping over it to this instruction's.
			k.fixes = append(k.fixes, fix{at: int32(len(l.Code) + nextJmpEdge), kind: edgeToNext, pc: int32(pc - 1)})
			l.Code = append(l.Code, nextJmp[:]...)
			if !k.placeIsland(l) {
				return k.linkUnsplit(art, fi, self, prefix, plain)
			}
		}
		if pc > 0 && pc >= chainEnd && pc >= strEnd && k.intrFar(len(l.Code)) {
			// A jump to the interrupt stub for the branches before it, the code jumping over it.
			k.fixes = append(k.fixes, fix{at: int32(len(l.Code) + nextJmpEdge), kind: edgeToNext, pc: int32(pc - 1)})
			l.Code = append(l.Code, nextJmp[:]...)
			k.placeTramp(l)
		}
		off[pc] = int32(len(l.Code))
		if pc < chainEnd {
			continue // inside a switch chain, whose code is all at its first instruction
		}
		op, a, b, c := bytecode.DecodeAt(body, pc*bytecode.InstrSize)
		if op == bytecode.OpLoadSmallInt {
			if chainEnd = k.linkSwitch(l, body, pc); chainEnd > pc {
				fwd = 0
				continue
			}
		}
		if op == bytecode.OpLoadConst && pc >= strEnd && !py {
			strEnd = k.linkStrSwitch(l, body, pc)
		}
		k.fin, k.fbool = 0, false
		if isJump(op) && bytecode.TargetAt(body, pc*bytecode.InstrSize) <= pc*bytecode.InstrSize || py && pyBackEdge(body, pc, op) {
			// A back edge: Go's preemption and an interrupt are checked on every iteration.
			k.check(l, back)
		} else if fwd != 0 && forward && fwdAny[op] {
			k.forwarded(body, pc, op, a, b, c, fwdReg, fwd)
			if k.fin != 0 && counts {
				k.fwdIns = append(k.fwdIns, FwdIn{PC: int32(pc), Reg: fwdReg, Bool: k.fbool})
			}
		}
		k.ftail = forward && tailOps[op] && readsNext(body, pc+1, a)
		if k.hot != nil {
			k.hotOp(l, pc, op, a, b, c)
		}
		mark := k.tb.KernelsAt(len(l.Code))
		t := &k.t
		fwd, fwdReg = 0, a
		reload := 0
		rotated := -1 // a loop's back edge that runs its test (loopTest): the test's instruction
		// A recording body keeps its loops' tests where they are, at their sites, which record them.
		if op == bytecode.OpJump && k.hot == nil && k.recording == 0 {
			var test int
			var top bytecode.Op
			var tb, tc uint16
			if test, top, tb, tc, k.loads = loopTest(body, pc, k.loads); test >= 0 {
				var ok bool
				if *t, ok = k.tb.LoopTest(k.loads, top, tb, tc, fn.NumRegs); ok {
					rotated = test
				}
			}
		}
		if rotated < 0 && !k.instrTemplate(pc, op, a, b, c) {
			k.tb.DropKernels(mark)
			t = &handoff
		} else if value, boolean, r := k.tb.Forwards(); value || boolean {
			if reload = r; len(t.Exits) == 0 || reload > 0 {
				fwd = fwdOf(value, boolean)
			}
		}
		if split && rotated < 0 && t == &k.t {
			if cold := k.coldPart(t, reload); cold > 0 {
				k.linkSplit(l, t, pc, op, cold, reload, mark)
				continue
			}
		}
		base := len(l.Code)
		l.Code = append(l.Code, t.Code...)
		if t.Resume > 0 && k.counting {
			l.CallResumes = append(l.CallResumes, PCRange{Off: int32(base + t.Resume), PC: int32(pc)})
		}
		for _, x := range t.Exits {
			// A Python call's CALL-DONE exits (Template.Done): the callee returned.
			h := Handoff{At: base + x, SourcePC: uint32(pc), Owed: slices.Contains(t.Owed, x), Return: slices.Contains(t.Returns, x)}
			h.Call = !h.Owed && (op == bytecode.OpCall || op == bytecode.OpCallSpread || slices.Contains(t.Done, x))
			if reload > 0 {
				h.NextOff = int32(base + reload) // the reload of a forwarded result
			}
			if slices.Contains(t.HostCalls, x) {
				h.NextOff = int32(base + t.Resume)
			}
			k.handoffs = append(k.handoffs, h)
		}
		for _, e := range t.Edges {
			if e.Kind == edgeSite {
				patchSite(l.Code, base+e.Off, uint32(base+t.Resume))
				continue
			}
			f := fix{at: int32(base + e.Off), kind: e.Kind, pc: int32(pc)}
			if rotated >= 0 && e.Kind == edgeToTarget {
				f.kind, f.pc = edgeToNext, int32(rotated) // the loop's body, past its test
			}
			k.fixes = append(k.fixes, f)
		}
	}
	off[n] = int32(len(l.Code))
	l.Offsets = off
	l.FwdIns, l.Counts = k.fwdIns, k.counts
	for _, f := range k.fwdIns {
		code, ok := k.FwdReload(f)
		if !ok {
			continue
		}
		l.FwdEntries = append(l.FwdEntries, PCRange{Off: int32(len(l.Code)), PC: f.PC})
		l.Code = append(l.Code, code...)
		k.fixes = append(k.fixes, fix{at: int32(len(l.Code) + nextJmpEdge), kind: edgeToNext, pc: f.PC - 1})
		l.Code = append(l.Code, nextJmp[:]...)
	}
	end := jitcore.NumHand
	switch {
	case py:
	case fn.IsAsync && !fn.IsGenerator:
		end = jitcore.HandAsyncEnd
	case fn.IsGenerator && !fn.IsAsync:
		end = jitcore.HandGenEnd
	}
	stubs, retStub, intrStub := k.tb.Stubs(fn.NumRegs, end)
	stubBase := int32(len(l.Code))
	l.RetStub, l.IntrStub = stubBase+int32(retStub), stubBase+int32(intrStub)
	l.Code = append(l.Code, stubs...)
	// A call entry for a callee the call kernel enters with its parameters alone in its frame: no
	// arguments object, rest parameter, generator or async function, nor new.target.
	reserve := fn.JSMetaSlots()
	if !py && !fn.UsesArguments && !fn.HasRest && !fn.IsGenerator && !fn.IsAsync && !fn.IsClassCtor && !fn.UsesNewTarget && !fn.UsesSuper {
		at := len(l.Code)
		if entry := k.tb.CallEntry(at, fn.NumParams, fn.NumRegs, uint32(fn.NumRegs)+uint32(reserve)); entry != nil {
			l.CallEntry = int32(at)
			l.Code = append(l.Code, entry...)
			at = len(l.Code)
			if entry := k.tb.SiteEntry(at, fn.NumParams, fn.NumRegs, uint32(fn.NumRegs)+uint32(reserve), uint32(self), fn.Strict); entry != nil {
				l.SiteEntry = int32(at)
				l.Code = append(l.Code, entry...)
			}
		}
	}
	if !k.placeIsland(l) {
		return k.linkUnsplit(art, fi, self, prefix, plain)
	}
	if p := &k.isl.placed; len(p.offs) > 0 {
		l.ColdOffs, l.ColdPCs = slices.Clone(p.offs), slices.Clone(p.pcs)
	}
	for i := range k.handoffs {
		h := &k.handoffs[i]
		if h.NextOff == 0 {
			h.NextOff = off[h.SourcePC+1]
		}
		patchHandoff(l.Code, h.At, h.SourcePC, h.NextOff, h.Call, h.Owed, h.Return)
	}
	for _, at := range k.tramps {
		patchEdge(l.Code, at+nextJmpEdge, int(stubBase)+intrStub)
	}
	for _, b := range k.intrs {
		to := int(stubBase) + intrStub
		if b.via >= 0 {
			to = k.tramps[b.via]
		}
		if !patchIntr(l.Code, b.at, to) {
			return nil, fmt.Errorf("function %d: an interrupt branch %d bytes before its target", fi, to-b.at)
		}
	}
	l.Handoffs = k.handoffs
	k.code = l.Code
	if n >= reserveFrom {
		k.linked.instrs += n
		k.linked.code += len(l.Code)
		k.linked.handoffs += len(l.Handoffs)
	}
	for _, f := range k.fixes {
		var dst int32
		switch f.kind {
		case edgeToNext:
			dst = off[f.pc+1]
		case edgeToTarget:
			dst = off[bytecode.TargetAt(body, int(f.pc)*bytecode.InstrSize)/bytecode.InstrSize]
		case edgeToReturn:
			dst = stubBase + int32(retStub)
		default:
			return nil, fmt.Errorf("function %d pc %d: edge %d", fi, f.pc*bytecode.InstrSize, f.kind)
		}
		patchEdge(l.Code, int(f.at), int(dst))
	}
	// The metadata reserve: the call record, this, the
	// function object, and new.target where a step reads it.
	l.NeedsNewTarget = fn.UsesNewTarget || fn.UsesSuper
	l.FrameSlots = uint32(fn.NumRegs) + uint32(reserve)
	return l, nil
}

// instrTemplate puts in k.t the template of instruction pc (op, a, b, c) of the function k.at names,
// with what the linker knows of its operands; false for an instruction that hands off.
func (k *Linker) instrTemplate(pc int, op bytecode.Op, a, b, c uint16) bool {
	art, fn, fi, self, body, covered, unit := k.at.art, k.at.fn, k.at.fi, k.at.self, k.at.body, k.at.covered, &k.at.unit
	if art.Lang == bytecode.LangPy {
		return k.pyTemplate(pc, op, a, b, c)
	}
	var d uint16
	if op == bytecode.OpFuncIs {
		// The guard compares flat functions: this unit's function c is flat self-fi+c.
		flat := self - fi + int(c)
		c, d = uint16(flat), uint16(flat>>16)
	}
	if op == bytecode.OpTypeofIs {
		// typeof is a function of the kind alone (value.TypeofNameForKind): a test of the literal's
		// kinds, as a nullish test is of its mask.
		op, c = bytecode.OpNullishTest, typeofKinds(art.Strings[c])
	}
	if k.sites != 0 && isPropSite(op) {
		k.tb.SetIC(k.sites + k.propSite(pc)*value.ICEntrySize)
	}
	if k.callSites != 0 && op == bytecode.OpCall {
		k.tb.SetCallSite(k.callSites + 4*k.callSite(pc))
	}
	t := &k.t
	ok := false
	switch {
	case op == bytecode.OpMakeFunc || op == bytecode.OpMakeClosure:
		if br, can := birthOf(art, fi, self, op, bytecode.FuncAt(body, pc*bytecode.InstrSize)); can {
			if op == bytecode.OpMakeClosure {
				br.Context = c // a closure that keeps a context (docs/72)
			}
			*t, ok = k.tb.Birth(a, br, *unit)
		}
	case op == bytecode.OpConcatTemplate:
		if int(b) < len(art.Concats) {
			*t, ok = k.tb.Concat(a, c, art.Concats[b].SegConsts)
		}
	case (op == bytecode.OpJumpIfTrue || op == bytecode.OpJumpIfFalse) && k.fin == 0 && k.boolIn(pc, b):
		*t, ok = k.tb.BoolBranch(op, b)
	case (op == bytecode.OpStrictEq || op == bytecode.OpStrictNeq || op == bytecode.OpJumpIfStrictEq || op == bytecode.OpJumpIfStrictNeq) &&
		k.recording == 0 && k.constIn(pc, b, c):
		v := b
		if v == k.kslot {
			v = c
		}
		*t, ok = k.tb.ConstEq(op, a, b, c, v, k.kc)
	case op == bytecode.OpReturn && k.prevIs(pc, bytecode.OpLoadUndef, a) && !(covered != nil && covered[pc]) &&
		!fn.IsGenerator && !fn.IsAsync && !fn.DerivedCtor:
		// A derived constructor's undefined gives its bound this (RETURN's derived form).
		*t, ok = k.tb.ReturnUndef()
	case (op == bytecode.OpYieldStar || op == bytecode.OpYieldStarResume) && (!fn.IsGenerator || fn.IsAsync):
		// An async generator's delegation awaits each step: the bytecode tier's.
	case op == bytecode.OpDefineProp && indexLikeKey(art, b):
		// The kernel appends without the choke point that marks an object holding an index-like
		// named key (value.ObjHasIndexedEntry), which the hole-skipping array methods consult.
	case op != bytecode.OpReturn || !(covered != nil && covered[pc]) && !(fn.IsGenerator && fn.IsAsync) && fn.DerivedThisBoxReg == 0:
		switch op {
		case bytecode.OpGetProp:
			d = keyFlags(art, c)
		case bytecode.OpSetProp:
			d = keyFlags(art, b)
			if name := constName(art, b); indexLikeKey(art, b) || name == "length" || name == "return" {
				d |= jitcore.KeyNoAppend
			}
		case bytecode.OpPushHandler:
			d = uint16(bytecode.TargetAt(body, pc*bytecode.InstrSize) / bytecode.InstrSize >> 16)
		case bytecode.OpYield, bytecode.OpYieldStar:
			c, d = jitcore.ParkOperands(fn.Entry+uint32(pc+1)*bytecode.InstrSize, c)
		case bytecode.OpReturn:
			// A derived constructor's return gives the bound this for undefined (derivedResult).
			if fn.DerivedCtor && fn.EnvRole == bytecode.EnvNone && !fn.TopLevelEval {
				d = 1
			}
			// An async function's or a generator's return leaves its code offset on the generator, as a
			// park leaves its resume point (b 1, c and d jitcore.ParkOperands): there the promise hooks
			// see the frame as its promise is resolved, and a trace sees a generator's.
			if fn.IsAsync || fn.IsGenerator {
				b = 1
				c, d = jitcore.ParkOperands(fn.Entry+uint32(pc+1)*bytecode.InstrSize, 0)
			}
		case bytecode.OpSuperCall, bytecode.OpSuperCallSpread:
			// The super call's kernel binds this in the frame alone: none of a field initializer, a box
			// arrows share this through, or an environment a direct eval binds it in.
			if fn.DerivedCtor && fn.FieldInit == 0 && fn.DerivedThisBoxReg == 0 && fn.EnvRole == bytecode.EnvNone && !fn.TopLevelEval {
				d = 1
			}
		case bytecode.OpGetUpval, bytecode.OpSetUpval:
			d = keptUpvals(body)
		case bytecode.OpIterNext:
			// A sync for-of's step, whose Object test and done read follow: a built-in iterator's
			// step may lend it the VM's scratch result, and next()'s call needs no test of its own.
			if pc+2 < len(body)/bytecode.InstrSize {
				c1, _, _, _ := bytecode.DecodeAt(body, (pc+1)*bytecode.InstrSize)
				c2, _, _, _ := bytecode.DecodeAt(body, (pc+2)*bytecode.InstrSize)
				if c1 == bytecode.OpIterResultCheck && c2 == bytecode.OpGetProp {
					d = 1
				}
			}
		}
		switch {
		case k.recording != 0 && IsSite(op):
			*t, ok = k.tb.SiteTemplate(op, a, b, c, d, fn.NumRegs, *unit, k.site(op, &k.at.sites))
		case k.fin != 0 || k.ftail:
			*t, ok = k.tb.ForwardTemplate(op, a, b, c, d, fn.NumRegs, *unit, k.fin, k.fbool, k.ftail)
		default:
			*t, ok = k.tb.Template(op, a, b, c, d, fn.NumRegs, *unit)
		}
	}
	k.tb.SetIC(0)
	k.tb.SetCallSite(0)
	return ok
}

// boolIn reports whether slot r holds a Boolean at instruction pc of the function k.at names: the
// instruction before it wrote r with an operator whose answer is always a Boolean, and no branch
// reaches pc but from it.
func (k *Linker) boolIn(pc int, r uint16) bool {
	switch k.prevWrite(pc, r) {
	case bytecode.OpNot, bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpEq, bytecode.OpNeq, bytecode.OpLt,
		bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpTypeofIs, bytecode.OpNullishTest, bytecode.OpInstanceof,
		bytecode.OpIn:
		return !k.isTarget(k.at.body, pc)
	}
	return false
}

// constIn reports whether the instruction before instruction pc of the function k.at names, with no
// branch reaching pc but from it, loaded slot b or c (not both) with a Number, undefined, null or a
// Boolean, which it leaves in k.kc, the slot in k.kslot.
func (k *Linker) constIn(pc int, b, c uint16) bool {
	if pc == 0 || b == c {
		return false
	}
	op, r, x, _ := bytecode.DecodeAt(k.at.body, (pc-1)*bytecode.InstrSize)
	if r != b && r != c || op != bytecode.OpLoadUndef && op != bytecode.OpLoadSmallInt && op != bytecode.OpLoadConst ||
		k.isTarget(k.at.body, pc) {
		return false
	}
	k.kslot = r
	switch op {
	case bytecode.OpLoadUndef:
		k.kc = constOperand{Kind: value.KindUndefined}
		return true
	case bytecode.OpLoadSmallInt:
		k.kc = constOperand{Kind: value.KindNumber, Payload: math.Float64bits(float64(int16(x)))}
		return true
	case bytecode.OpLoadConst:
		if int(x) >= len(k.at.art.Constants) {
			return false
		}
		switch v := k.at.art.Constants[x]; v.Kind {
		case value.KindNumber, value.KindNull, value.KindBool:
			k.kc = constOperand{Kind: uint16(v.Kind), Payload: v.Payload}
			return true
		}
	}
	return false
}

// prevIs reports whether the instruction before instruction pc of the function k.at names is op into
// slot r, with no branch reaching pc but from it.
func (k *Linker) prevIs(pc int, op bytecode.Op, r uint16) bool {
	return k.prevWrite(pc, r) == op && !k.isTarget(k.at.body, pc)
}

// prevWrite is the instruction before instruction pc of the function k.at names when its A operand is
// r, OpNop otherwise. What it wrote is in r at pc only when no branch reaches pc (isTarget).
func (k *Linker) prevWrite(pc int, r uint16) bytecode.Op {
	if pc == 0 {
		return bytecode.OpNop
	}
	if op, a, _, _ := bytecode.DecodeAt(k.at.body, (pc-1)*bytecode.InstrSize); a == r {
		return op
	}
	return bytecode.OpNop
}

// unitOf is what art's templates read of its unit: its tables' constant pool indexes.
func unitOf(art *bytecode.Artifact) jitcore.Unit {
	return jitcore.Unit{NameIC: uint32(art.NameICConst()), GlobalCache: uint32(art.GlobalCacheConst()),
		FnMeta: uint32(art.FnMetaConst()), ForOfTable: uint32(art.IntrinsicForOfTableConst()),
		TypeofTable: uint32(art.TypeofTableConst()), IterScratch: uint32(art.IterScratchMirrorConst()),
		FoldTable: uint32(art.IntrinsicFoldTableConst()), PushTable: uint32(art.IntrinsicPushTableConst()),
		WideConsts: uint32(art.WideConstBase())}
}

// callWeight is what a call of a function of n instructions counts on its hotness counter: one, and
// one more per sixteen instructions, as a call of a long function runs more code than a loop's
// iteration, which counts one (V8's interrupt budget counts code size). At most 127.
func callWeight(n int) uint32 { return uint32(min(1+n/16, 127)) }

// linkSwitch links the switch chain at instruction pc of body (switchChain) from one template, and
// returns the instruction past it; pc when there is none, having linked nothing.
func (k *Linker) linkSwitch(l *Linked, body []byte, pc int) int {
	end, disc, temp, neq := k.switchChain(body, pc)
	if end == pc || end == pc+2 && k.recording == 0 {
		// One test is cheaper as its two instructions, the compare taking the value as an immediate
		// (constIn): the template converts the discriminant to an int32 first.
		return pc
	}
	mark := k.tb.KernelsAt(len(l.Code))
	t, ok := k.tb.Switch(disc, temp, k.values)
	if !ok {
		k.tb.DropKernels(mark)
		return pc
	}
	k.appendSwitch(l, t, pc, end, neq)
	return end
}

// appendSwitch appends switch template t of the chain from instruction pc to end to l's code: the
// edge for none equal, then each value's, a lone !== test jumping when none is equal.
func (k *Linker) appendSwitch(l *Linked, t template, pc, end int, neq bool) {
	base := len(l.Code)
	l.Code = append(l.Code, t.Code...)
	for i, e := range t.Edges {
		f := fix{at: int32(base + e.Off), kind: edgeToTarget, pc: int32(pc + 1)}
		switch {
		case i == 0 && !neq:
			f.kind, f.pc = edgeToNext, int32(end-1)
		case i > 0 && neq:
			f.kind = edgeToNext
		case i > 0:
			f.pc = k.jumps[i-1]
		}
		k.fixes = append(k.fixes, f)
	}
}

// linkStrSwitch links the fast path of the chain of string case tests at instruction pc of body
// (strChain) ahead of the chain's own instructions, which still follow it, and returns the instruction
// past the chain; pc when there is none, having linked nothing.
func (k *Linker) linkStrSwitch(l *Linked, body []byte, pc int) int {
	end, disc, temp, neq := k.strChain(body, pc)
	if end == pc {
		return pc
	}
	mark := k.tb.KernelsAt(len(l.Code))
	t, ok := k.tb.StrSwitch(disc, temp, k.strs)
	if !ok {
		k.tb.DropKernels(mark)
		return pc
	}
	k.appendSwitch(l, t, pc, end, neq)
	return end
}

// strChain is switchChain's chain of case tests on string constants: pairs of LOADCONST t,k of a
// string constant k and JUMPIFSTRICTEQ of the discriminant d and t, each jump forward. The chain's
// instructions keep their own code, which runs when the fast path does not decide, so one may be a
// branch's target. It returns the instruction past the chain, pc when there is none, with the
// constants in k.strs and the jumps' instructions in k.jumps.
func (k *Linker) strChain(body []byte, pc int) (end int, disc, temp uint16, neq bool) {
	n := len(body) / bytecode.InstrSize
	consts := k.at.art.Constants
	k.strs, k.jumps = k.strs[:0], k.jumps[:0]
	end = pc
	for p := pc; p+1 < n && len(k.strs) < maxSwitchValues; p += 2 {
		op, t, v, _ := bytecode.DecodeAt(body, p*bytecode.InstrSize)
		jop, _, x, y := bytecode.DecodeAt(body, (p+1)*bytecode.InstrSize)
		if op != bytecode.OpLoadConst || jop != bytecode.OpJumpIfStrictEq && (jop != bytecode.OpJumpIfStrictNeq || p != pc) {
			break
		}
		if int(v) >= len(consts) || !consts[v].IsStringConst() {
			break
		}
		if x == t {
			x, y = y, x
		}
		if y != t || x == t || p > pc && (x != disc || t != temp) {
			break
		}
		if bytecode.TargetAt(body, (p+1)*bytecode.InstrSize)/bytecode.InstrSize <= p+1 {
			break
		}
		disc, temp = x, t
		k.strs = append(k.strs, v)
		k.jumps = append(k.jumps, int32(p+1))
		end = p + 2
		if jop == bytecode.OpJumpIfStrictNeq {
			return end, disc, temp, true
		}
	}
	return end, disc, temp, false
}

// switchChain is the chain of case tests at instruction pc of body that a switch's small-integer
// cases compile to: pairs of LOADSMALLINT t,v and JUMPIFSTRICTEQ of the discriminant d and t, the same
// t and d throughout, t not d, each jump forward, and no instruction past the first a branch's or a
// handler's target, so the code runs the chain from its first instruction or not at all. A lone
// JUMPIFSTRICTNEQ pair is a chain too (neq). A chain stops at maxSwitchValues pairs, which keeps its
// template's branches in reach (arm64's conditional branches reach 1 MB); the rest is the next chain.
// It returns the instruction past the chain, pc when there is none, with the values in k.values and the
// jumps' instructions in k.jumps.
func (k *Linker) switchChain(body []byte, pc int) (end int, disc, temp uint16, neq bool) {
	n := len(body) / bytecode.InstrSize
	k.values, k.jumps = k.values[:0], k.jumps[:0]
	end = pc
	for p := pc; p+1 < n && len(k.values) < maxSwitchValues; p += 2 {
		op, t, v, _ := bytecode.DecodeAt(body, p*bytecode.InstrSize)
		jop, _, x, y := bytecode.DecodeAt(body, (p+1)*bytecode.InstrSize)
		if op != bytecode.OpLoadSmallInt || jop != bytecode.OpJumpIfStrictEq && (jop != bytecode.OpJumpIfStrictNeq || p != pc) {
			break
		}
		if x == t {
			x, y = y, x
		}
		if y != t || x == t || p > pc && (x != disc || t != temp) {
			break
		}
		if bytecode.TargetAt(body, (p+1)*bytecode.InstrSize)/bytecode.InstrSize <= p+1 || p > pc && k.isTarget(body, p) || k.isTarget(body, p+1) {
			break
		}
		disc, temp = x, t
		k.values = append(k.values, int16(v))
		k.jumps = append(k.jumps, int32(p+1))
		end = p + 2
		if jop == bytecode.OpJumpIfStrictNeq {
			return end, disc, temp, true
		}
	}
	return end, disc, temp, false
}

const maxSwitchValues = 4096

// What an instruction leaves of its result in the forward registers (TemplateBuf.Forwards): the
// value, a Boolean.
const (
	fwdValue uint8 = 1 << iota
	fwdBoolean
)

// fwdOf is what a template leaves in the forward registers.
func fwdOf(value, boolean bool) uint8 {
	var f uint8
	if value {
		f |= fwdValue
	}
	if boolean {
		f |= fwdBoolean
	}
	return f
}

// forwarded sets k.fin to the operands of instruction pc of body (op, a, b, c) that read register r,
// the result the instruction before left in the forward registers (what fwd says), from there: those
// its template reads there (fwdIn, or fwdBoolIn for a Boolean, k.fbool), none when pc is a branch's
// or a handler's target, which other code reaches.
func (k *Linker) forwarded(body []byte, pc int, op bytecode.Op, a, b, c, r uint16, fwd uint8) {
	var in uint8
	if fwd&fwdBoolean != 0 {
		in = fwdBoolIn[op]
	}
	isBool := in != 0
	if !isBool && fwd&fwdValue != 0 {
		in = fwdIn[op]
	}
	if in == 0 {
		return
	}
	var m uint8
	if in&fwdA != 0 && a == r {
		m |= fwdA
	}
	if in&fwdB != 0 && b == r {
		m |= fwdB
	}
	if in&fwdC != 0 && c == r {
		m |= fwdC
	}
	if m == 0 || k.isTarget(body, pc) {
		return
	}
	k.fin, k.fbool = m, isBool
}

// readsNext reports whether instruction i of body may read register r from the forward registers
// (fwdIn, fwdBoolIn), which the instruction before, register r's, then reloads after its slow paths.
func readsNext(body []byte, i int, r uint16) bool {
	if (i+1)*bytecode.InstrSize > len(body) {
		return false
	}
	op, a, b, c := bytecode.DecodeAt(body, i*bytecode.InstrSize)
	in := fwdIn[op] | fwdBoolIn[op]
	return in != 0 && (in&fwdA != 0 && a == r || in&fwdB != 0 && b == r || in&fwdC != 0 && c == r)
}

// fwdIn and fwdBoolIn are, by op, the operands its template can read from the forward registers
// (forwardIn), and those it reads there as a Boolean (forwardBoolIn), and fwdAny whether it reads any:
// tables, as the linker asks them of most instructions.
var fwdIn, fwdBoolIn, fwdAny = func() (in, boolIn [bytecode.NumOps]uint8, any [bytecode.NumOps]bool) {
	for op := range bytecode.Op(bytecode.NumOps) {
		in[op], boolIn[op] = forwardIn(op), forwardBoolIn(op)
		any[op] = in[op]|boolIn[op] != 0
	}
	return in, boolIn, any
}()

// tailOps is, by op, whether its template may end with the reload of a forwarded result after its
// slow paths (fwdTail), which it emits only when the next instruction reads the result (readsNext):
// the others' results are forwarded from code with no slow path, or not at all.
var tailOps = func() (t [bytecode.NumOps]bool) {
	for _, op := range []bytecode.Op{bytecode.OpGetProp, bytecode.OpGetBox, bytecode.OpGetUpval, bytecode.OpGetGlobal,
		bytecode.OpGetGlobalLex, bytecode.OpNot, bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpLt, bytecode.OpLte,
		bytecode.OpGt, bytecode.OpGte, bytecode.OpCall, bytecode.OpStrCharCodeAt, bytecode.OpArrayPush, bytecode.OpIsArray,
		bytecode.OpBuiltinFold} {
		t[op] = true
	}
	return t
}()

// targetOps is, by op, whether it names a branch's or a handler's target (bytecode.Op.HasTarget):
// a table, as isTarget asks it of every instruction and HasTarget looks the op up in a map.
var targetOps = func() (t [bytecode.NumOps]bool) {
	for op := range bytecode.Op(bytecode.NumOps) {
		t[op] = op.HasTarget()
	}
	return t
}()

// isTarget reports whether instruction i of body is a branch's or a handler's target.
func (k *Linker) isTarget(body []byte, i int) bool {
	if !k.targetsMade {
		k.markTargets(body)
	}
	return k.targets[i]
}

// markTargets marks the instructions of body a branch or a handler names (isTarget), and reports
// whether it pushes a handler.
func (k *Linker) markTargets(body []byte) (handlers bool) {
	n := len(body) / bytecode.InstrSize
	k.targets = slices.Grow(k.targets[:0], n)[:n]
	clear(k.targets)
	for off := 0; off < len(body); off += bytecode.InstrSize {
		if op := bytecode.Op(uint16(body[off])|uint16(body[off+1])<<8) & bytecode.OpMask; targetOps[op] {
			handlers = handlers || op == bytecode.OpPushHandler
			if t := bytecode.TargetAt(body, off) / bytecode.InstrSize; t < n {
				k.targets[t] = true
			}
		}
	}
	k.targetsMade = true
	return handlers
}

// indexLikeKey reports whether the property name constant at pool index b could be an array index:
// it starts with a digit, or it is not a name constant the pools decode (the safe side).
func indexLikeKey(art *bytecode.Artifact, b uint16) bool {
	if int(b) >= len(art.Constants) {
		return true
	}
	k := art.Constants[b]
	if !k.IsStringConst() || int(k.StringConstIndex()) >= len(art.Strings) {
		return true
	}
	name := art.Strings[k.StringConstIndex()]
	return name != "" && name[0] >= '0' && name[0] <= '9'
}

// keyFlags is what a property read's kernel is told of name constant c (jitcore.KeyLength,
// jitcore.KeyTail, jitcore.KeyMeta).
func keyFlags(art *bytecode.Artifact, c uint16) uint16 {
	switch constName(art, c) {
	case "length":
		return jitcore.KeyLength | jitcore.KeyMeta
	case "name":
		return jitcore.KeyMeta
	case "prototype", "caller", "arguments":
		return jitcore.KeyTail
	case "byteLength":
		return jitcore.KeyByteLength
	case "byteOffset":
		return jitcore.KeyByteOffset
	case "buffer":
		return jitcore.KeyBuffer
	}
	return 0
}

// typeofKinds is the mask of the kinds a JavaScript value can have whose typeof is name.
func typeofKinds(name string) uint16 {
	var m uint16
	for k := range uint64(16) {
		if value.TypeofNameForKind(k) == name {
			m |= 1 << k
		}
	}
	return m
}

// birthOf is the birth MAKEFUNC or MAKECLOSURE in function fi of art, function self of the VM's
// table, makes of function local; false for one the birth kernel does not make: a generator's (its
// eager .prototype), a class constructor's (its eager .prototype), and a closure an environment-mode
// function builds (it captures the environment). An async function's has no .prototype. Nor does it
// make one whose local index is past the 16 bits the kernel takes it in.
func birthOf(art *bytecode.Artifact, fi, self int, op bytecode.Op, local int) (birth, bool) {
	if local > 0xFFFF {
		return birth{}, false
	}
	fn, child := art.Funcs[fi], art.Funcs[local]
	if child.IsGenerator || !child.NoPrototype && child.IsClassCtor {
		return birth{}, false
	}
	b := birth{Flat: uint32(self - fi + local), Lazy: !child.NoPrototype && !child.IsAsync,
		Async: child.IsAsync, FnObj: fn.NumRegs + 2}
	if op == bytecode.OpMakeClosure {
		if fn.EnvRole != bytecode.EnvNone || fn.TopLevelEval {
			return birth{}, false
		}
		b.Captures = child.Upvalues
	}
	return b, true
}

// constName is the string name constant c holds, "" for any other constant.
func constName(art *bytecode.Artifact, c uint16) string {
	if int(c) >= len(art.Constants) {
		return ""
	}
	k := art.Constants[c]
	if !k.IsStringConst() || int(k.StringConstIndex()) >= len(art.Strings) {
		return ""
	}
	return art.Strings[k.StringConstIndex()]
}

// keptUpvals is 1 + the register a closure's first instruction, OpLoadUpvals, keeps its upvalue array
// in, or 0.
func keptUpvals(body []byte) uint16 {
	if op, a, _, _ := bytecode.DecodeAt(body, 0); op == bytecode.OpLoadUpvals {
		return a + 1
	}
	return 0
}

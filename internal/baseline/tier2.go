//go:build arm64 || amd64

package baseline

import (
	"cmp"
	"errors"
	"slices"
	"sync"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// KernelRef is a jump of linked code to a hand kernel, which the code's placement sets.
type KernelRef = kernelRef

// recordSite is the backend's recording site (TemplateBuf.SiteTemplate).
type recordSite = site

// A Tier2Request is a hot function for a second-tier compiler to compile again (docs/74), on a
// background goroutine: everything in it is the compile's own or read only.
type Tier2Request struct {
	// Art is the function's unit, read only; Fi is the function's index in it and Self its flat index
	// (Link's fi and self).
	Art      *bytecode.Artifact
	Fi, Self int
	// Shapes is the linker's SetShapes of the function's baseline code, which a relink must repeat.
	Shapes bool
	// Base is the function's installed code byte for byte: its baseline code at the baseline offsets
	// (Base.Offsets), then the body a warm function records its feedback in, if it has one; BaseKernels
	// is its kernel jumps. The compiled code starts with it, at the same offsets.
	Base        *Linked
	BaseKernels []KernelRef
	// Indirect is whether the code enters kernels through the kernel table (Linker.SetIndirect).
	Indirect bool
	// Sites is the function's property-site table (Linker.SetSites), which its code addresses.
	Sites uint32
	// CallSites is the function's call-site table (Linker.SetCallSites), which its code addresses.
	CallSites uint32
	// Feedback is what the function's sites recorded while it was warm; nil when nothing was.
	Feedback *Feedback
	// Deopts is a cell of one uint32 per instruction (0: none), past its header, that the code counts
	// the deoptimizations of the guards made from each instruction in; past DeoptLimit of one, the code
	// sets the uint32 at arena offset DeoptFlag and asks for a yield exit. Generic is the instructions
	// to compile with no guard (true at an instruction index): ones that deoptimized again and again.
	Deopts, DeoptFlag uint32
	Generic           []bool
	// Stress, for tests, is the arena offset of a uint32 the code takes one off ahead of each guard:
	// at zero it is set to StressEvery again and the guard's stub runs, the guard's deoptimization
	// forced. 0: none.
	Stress, StressEvery uint32
	// Callees is, by flat id, the functions the compile may build into the function's calls, and into
	// those bodies' calls: ones the recorded call sites named that need no more than a frame.
	Callees map[int]*Tier2Callee
	// Globals is, by const index of Art, the free globals the function and Callees name that a
	// compile may read; Builtins, by "Holder.name", the builtins they may call.
	Globals  map[int]bool
	Builtins map[string]Tier2Builtin
	// DeoptBase is how many Deopts the function's earlier code names: the body's follow them.
	DeoptBase int
	// Births is the arena offset of the birth sites' caches (value.BirthSize bytes each, one per
	// tier2.MaxBirthSites), 0 for none: then nothing is born inline. Spill is the offset of
	// BirthSpillSlots 16-byte slots a birth's slow path keeps its registers in, BirthBase how many
	// Births the function's earlier code names.
	Births, Spill uint32
	BirthBase     int
}

// BirthSpillSlots is the slots of Tier2Request.Spill.
const BirthSpillSlots = 64

// A Birth is one inline birth site of tier-2 code. Its slow path, which exits to Go naming it, has
// stored the registers in the spill cell, Spill slots of it with slot 0: for a constructor's (Ctor)
// the constructor in slot 1. Go fills the site's cache at arena offset Cache, births the object,
// leaves its ref in slot 0 (0 for none) and resumes the code at offset Resume. PC is the function's
// own instruction. The object is a plain one of direct capacity Cap.
type Birth struct {
	Resume, PC int32
	Cache      uint32
	Ctor       bool
	Cap, Spill int
	Appends    []BirthAppend
	// Virtual is a birth whose object is never made (escape analysis): Go only fills the cache and
	// leaves the prototype in slot 0.
	Virtual bool
}

// A BirthAppend is a shape a birth site's objects take: that of Appends[Parent] (-1: the root) and a
// data property named by constant Key. A Set one is a [[Set]]: the name must be absent from the
// prototype chain.
type BirthAppend struct {
	Parent int
	Key    uint16
	Set    bool
}

// A Tier2Callee is what a compile reads of a function it may inline: what its sites recorded (nil:
// nothing), its baseline code's instruction offsets and call resumes, the instructions whose code
// there reads registers the one before left and has no entry that loads them (Linked.FwdIns), those
// entries (Linked.FwdEntries), and its frame's window slots.
type Tier2Callee struct {
	Feedback *Feedback
	Offsets  []int32
	Resumes  []PCRange
	Forwards []int32
	Entries  []PCRange
	Slots    int
	// Sites and CallSites are the function's Tier2Request.Sites and CallSites, which a template of
	// its instruction addresses.
	Sites, CallSites uint32
}

// A Deopt is the frames of the bodies inlined where a guard of tier-2 code failed, which the code
// leaves Go to push (docs/74), outermost first. The code wrote each frame's live slots where the
// frame goes: the first's window a frame header past the stack top, each next one's past the frame
// before it.
type Deopt struct {
	Frames []DeoptFrame
	// Off is the offset in the innermost function's code where it goes on, PC the function's own
	// call instruction the frames are under.
	Off, PC int32
	// Poll is a loop's check for Go's stop request in an inlined body: no guard failed, and the
	// activation is to go back onto the tier-2 code.
	Poll bool
	// Objects are the objects the code never made that the frames hold (escape analysis), which Go
	// makes; the code left what they need in the first Spill slots of the spill cell
	// (Tier2Request.Spill). With no Frames, Off is where the function's own code goes on.
	Objects []DeoptObject
	Spill   int
}

// A DeoptObject is an object a deoptimization makes: plain, of direct capacity Cap and of the
// prototype in spill slot Proto, Ctor a constructor's instance, which takes its root shape at birth.
// Fields are its properties in entry order; Into the frame slots that hold it.
type DeoptObject struct {
	Proto, Cap int
	Ctor       bool
	Fields     []DeoptField
	Into       []DeoptSlot
}

// A DeoptField is the property named by constant Key of a DeoptObject: its value in spill slot
// Spill, else (Spill 0) the constant pool's entry Pool, else (Pool -1) Value.
type DeoptField struct {
	Key         uint16
	Spill, Pool int
	Value       value.Value
}

// A DeoptSlot is slot Slot of frame Frame of a deoptimization: 0 the function's own, k the k-th of
// Deopt.Frames.
type DeoptSlot struct {
	Frame int
	Slot  uint16
}

// A DeoptFrame is one frame of a Deopt: of flat function Fn, its window Slots slots, the Live ones
// written. Its caller is the frame before it (the first's, the function's own), which calls it with
// this in slot Base and the function in Base+1, and resumes at code offset Ret with its value in
// slot Dst. A Meta frame's this and function object are no slots of the caller's (an accessor's, a
// bound function's): the code wrote them in the frame's own, among Live.
type DeoptFrame struct {
	Fn        int
	Slots     int
	Ret       int32
	Dst, Base uint16
	Live      []uint16
	Meta      bool
}

// An InlineRange is the code of instruction PC, of kind Op, of flat function Fn's body inlined,
// from Off to the next PCRange.
type InlineRange struct {
	Off, Fn, PC int32
	Op          bytecode.Op
}

// An InlineFrame is the template, code [Lo, Hi), of an instruction of flat function Fn's body
// inlined: the code pushed the body's frames around it, and its window is the innermost's while the
// running function stays the tier-2 code's. Code Go sees there goes on in Fn's own code instead: at
// Redo from the instruction's start, at Next past it; a call record resuming in the template stands
// for one resuming at Resume. PC is the tier-2 function's call instruction the frames are under.
type InlineFrame struct {
	Lo, Hi, Fn, Redo, Next, Resume, PC int32
}

// DeoptLimit is how many times the guards made from one instruction deoptimize before the code asks
// for its function to be compiled again (Tier2Request.Deopts).
const DeoptLimit = 16

// A Feedback is a hot function's per-site feedback (docs/74 §2.2), what its recording body saw while
// it was warm, copied when it went hot.
type Feedback struct {
	// Sites is one entry per site, a GETPROP, SETPROP or CALL instruction (IsSite), in instruction order.
	Sites []SiteFeedback
	// Layouts is, by shape, the entries of the shapes the property sites' ways hold, copied while
	// they lived: what a check of the shape proves of an object's other names.
	Layouts map[uint32]ShapeLayout
}

// A ShapeLayout is a shape's entries in order, each one's key and attributes (value.ShapeAttrsOff),
// and how many of them are direct (value.ShapeLayoutCap).
type ShapeLayout struct {
	Keys, Attrs []uint32
	Direct      int
}

// A SiteFeedback is what one site saw.
type SiteFeedback struct {
	PC int32 // the instruction's index
	Op bytecode.Op
	// IC, for a GETPROP or SETPROP, is the site's own inline-cache entry, in the per-name cell's
	// format (value.ICEntrySize: its index word and its ways): which receivers and holders the site's
	// kernel saw. Its ways all empty (value.ICWayEmpty): it never filled.
	IC [value.ICEntrySize / 4]uint32
	// Callee, for a CALL, is the flat function id plus one of the function the site called first, 0
	// if it called none, CalleeMegamorphic if it called more than two or one with no flat id; Callee2
	// that of a second, 0 for none. A bound function is its target's, with CalleeBound.
	Callee, Callee2 uint32
	// Accessor, for a GETPROP or SETPROP whose one way found the name an accessor of the receiver's
	// prototype, is the flat function id plus one of the getter, a write's setter; 0 for none.
	Accessor uint32
	// Recv, for a GETPROP, is what its receivers were: RecvPlain for a plain object (an object cell
	// with no internal cell), RecvOther for anything else, 0 when it read none. For a GETINDEX or
	// SETINDEX it is RecvDense and RecvOther.
	Recv uint32
	// Kinds, for an arithmetic, bitwise or compare instruction (KindSite), is per operand, B then C,
	// the kinds it saw: bit k for a value of value.Kind k, KindNotInt32 for a Number not an int32.
	Kinds [2]uint32
	// At, for a GETPROP or SETPROP, is the arena ref of a pinned copy of IC that the code may read,
	// whose ways the collector empties as their shapes die; 0 for none.
	At uint32
	// Key, for a GETPROP or SETPROP, is its name's key, as a shape's entries hold it.
	Key uint32
}

// KindNotInt32 is a Kinds bit: the operand was a Number that is not an int32.
const KindNotInt32 = 1 << 31

// KindSite reports whether op's instructions record their operands' kinds: the arithmetic, bitwise
// and compare instructions of two operands B and C, and GETINDEX and SETINDEX, whose receivers are
// recorded too (ElemSite). (A switch chain's JUMPIFSTRICTEQ links as one
// template, so the strict-equality jumps are not sites.)
func KindSite(op bytecode.Op) bool {
	switch op {
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
		bytecode.OpEq, bytecode.OpNeq, bytecode.OpStrictEq, bytecode.OpStrictNeq,
		bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte,
		bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte, bytecode.OpGetIndex, bytecode.OpSetIndex:
		return true
	}
	return false
}

// ElemSite reports whether op is an element access, whose site records its receivers (Recv) past
// its operands' kinds.
func ElemSite(op bytecode.Op) bool { return op == bytecode.OpGetIndex || op == bytecode.OpSetIndex }

// ElemRecv is the offset of an element site's Recv word in its entry, past its operands' kind masks
// and their countdown.
const ElemRecv = 12

// Site is the feedback of the site at instruction pc, nil when the instruction is not a site or f is
// nil.
func (f *Feedback) Site(pc int32) *SiteFeedback {
	if f == nil {
		return nil
	}
	i, ok := slices.BinarySearchFunc(f.Sites, pc, func(s SiteFeedback, pc int32) int { return cmp.Compare(s.PC, pc) })
	if !ok {
		return nil
	}
	return &f.Sites[i]
}

// CalleeMegamorphic is a CALL site's Callee past two functions.
const CalleeMegamorphic = 0xFFFFFFFF

// CalleeBound and the fields under it are a bound function's callee word, as the recording code
// writes it (the codegen packages' constants of the same names).
const (
	CalleeBound     = 1 << 31
	CalleeArgsShift = 24
)

// A Target is a function a call site called: flat function Fn, through bound functions of
// BoundArgs bound arguments when Bound.
type Target struct {
	Fn, BoundArgs int
	Bound         bool
}

// Targets is the functions CALL site s called, none when it called more than two or one with no flat
// id.
func (s *SiteFeedback) Targets() []Target {
	if s.Op != bytecode.OpCall || s.Callee == CalleeMegamorphic {
		return nil
	}
	var out []Target
	for _, w := range [2]uint32{s.Callee, s.Callee2} {
		switch {
		case w == 0:
		case w&CalleeBound != 0:
			out = append(out, Target{Fn: int(w&(1<<CalleeArgsShift-1)) - 1, BoundArgs: int(w &^ CalleeBound >> CalleeArgsShift), Bound: true})
		default:
			out = append(out, Target{Fn: int(w) - 1})
		}
	}
	return out
}

// The bits of a GETPROP, GETINDEX or SETINDEX site's Recv. RecvDense, for an element access, is a
// dense array receiver.
const (
	RecvPlain = 1 << iota
	RecvOther
	RecvDense
)

// SiteEntries is how many value.ICEntrySize entries of a feedback cell site op (IsSite) takes: two for
// a GETPROP, its inline cache's and one whose first word is its receivers' (SiteFeedback.Recv), else
// one.
func SiteEntries(op bytecode.Op) int {
	if op == bytecode.OpGetProp {
		return 2
	}
	return 1
}

// IsSite reports whether op's instructions are feedback sites: GETPROP, SETPROP, CALL, CONSTRUCT and
// the instructions that record their operands' kinds (KindSite).
func IsSite(op bytecode.Op) bool {
	return op == bytecode.OpGetProp || op == bytecode.OpSetProp || op == bytecode.OpCall || op == bytecode.OpConstruct || KindSite(op)
}

// Constructed is the one function CONSTRUCT site s constructed, none when it constructed another, a
// bound one or one with no flat id.
func (s *SiteFeedback) Constructed() (int, bool) {
	if s.Op != bytecode.OpConstruct || s.Callee == 0 || s.Callee == CalleeMegamorphic || s.Callee2 != 0 || s.Callee&CalleeBound != 0 {
		return 0, false
	}
	return int(s.Callee) - 1, true
}

// SetRecording has k link recording templates (docs/74 §2.2) for a function whose feedback cell is
// cell, 0 for none: the sites (IsSite, in instruction order) keep their feedback in the cell's
// entries, value.ICEntrySize bytes each, SiteEntries of them per site, a CALL's callee word at the
// start of its entry.
func (k *Linker) SetRecording(cell uint32) { k.recording = cell }

// site is the recording site of instruction op, a site (IsSite), of a recording link: the function's
// *n-th, counting it. A call or kind site whose entry a template cannot address records nothing.
func (k *Linker) site(op bytecode.Op, n *int) (s recordSite) {
	i := *n
	*n = i + SiteEntries(op)
	entry := uint64(k.recording) + uint64(mem.CellHeaderSize) + uint64(i)*value.ICEntrySize
	switch {
	case op == bytecode.OpCall || op == bytecode.OpConstruct || KindSite(op):
		if entry+12 >= 1<<31 {
			return s
		}
		if op == bytecode.OpCall || op == bytecode.OpConstruct {
			s.Callee = uint32(entry)
			break
		}
		s.Kinds = uint32(entry)
		if recv := entry + ElemRecv; ElemSite(op) && recv+4 < 1<<31 {
			s.Recv = uint32(recv)
		}
	default:
		// The kernel takes the entry's base, its fields past a cell header.
		s.IC = uint32(entry) - mem.CellHeaderSize
		if recv := entry + value.ICEntrySize; op == bytecode.OpGetProp && recv+4 < 1<<31 {
			s.Recv = uint32(recv)
		}
	}
	return s
}

// A Tier2Code is a compiled hot function: its baseline code (Tier2Request.Base) at the same offsets, so
// that the activations running it and the call records naming its offsets stay valid, then the body.
// Every offset is from the start of Code.
type Tier2Code struct {
	Code []byte
	// Kernels is Base's kernel jumps and then the body's; Yields Base's yield resumes and then the
	// body's, a body yield's exit code naming its index here.
	Kernels []KernelRef
	Yields  []int
	// Entry is where a call starts the body, with the frame its caller built; installing the code puts
	// a jump to it over offset 0, Base's entry check (PatchEntry).
	Entry int
	// OSR is, per instruction, where the body continues an activation stopped at that instruction with
	// its frame in its slots: a running loop's activation moves onto the body at the backward jump
	// whose check yielded. -1: none; nil: no instruction has one.
	OSR []int32
	// PCs maps the body's code to instructions, ascending by Off, for a call's resume offset in the body.
	PCs []PCRange
	// CallResumes is Base's (Linked.CallResumes), the baseline code's call resumes, RetStub and
	// IntrStub Base's return and interrupt stubs, and FwdIns and Counts its forwarded reads and
	// counts, for the next body. CallEntry and SiteEntry are Base's call and site entries
	// (Linked.CallEntry, SiteEntry), 0 for none: they enter the code at offset 0, the body's entry jump.
	CallResumes          []PCRange
	RetStub, IntrStub    int32
	FwdIns               []FwdIn
	Counts               []CountCheck
	CallEntry, SiteEntry int32
	// Inlined is how many calls the body has their callee built into, Deopts what its guards inside
	// them leave Go (their exit codes count from Tier2Request.DeoptBase), Ranges its inlined code.
	Inlined int
	Deopts  []Deopt
	Ranges  []InlineRange
	// Frames is the body's templates run on pushed frames, ascending.
	Frames []InlineFrame
	// Refused is, per call left generic, why its callee was not built in.
	Refused []string
	// Births is the body's inline births, their exits naming them from Tier2Request.BirthBase.
	Births []Birth
}

// A PCRange is the code of instruction PC: from Off to the next range's Off.
type PCRange struct{ Off, PC int32 }

// A Tier2Compiler compiles hot functions for the second tier. An error declines the function, which
// keeps its baseline code.
type Tier2Compiler interface {
	Compile(req *Tier2Request) (*Tier2Code, error)
}

var tier2 struct {
	sync.Mutex
	byName map[string]Tier2Compiler
}

// RegisterTier2 makes c the second-tier compiler called name.
func RegisterTier2(name string, c Tier2Compiler) {
	tier2.Lock()
	defer tier2.Unlock()
	if tier2.byName == nil {
		tier2.byName = map[string]Tier2Compiler{}
	}
	tier2.byName[name] = c
}

// Tier2 is the second-tier compiler called name, nil for none.
func Tier2(name string) Tier2Compiler {
	tier2.Lock()
	defer tier2.Unlock()
	return tier2.byName[name]
}

// SkipCounts puts a jump past each of counts over its start in code, a copy of the code they were
// linked in: its checks count nothing.
func SkipCounts(code []byte, counts []CountCheck) {
	for _, c := range counts {
		patchSkip(code, int(c.At), int(c.End))
	}
}

// PatchEntry puts a jump to the body's entry over offset 0 of c's code: calls enter the body.
func (c *Tier2Code) PatchEntry() { patchEntryJump(c.Code, c.Entry) }

// ErrTier2Base is a Tier2Request whose base is not the function's baseline code.
var ErrTier2Base = errors.New("baseline: tier-2 request without its baseline code")

// LinkBody links req's function from its templates again, as the body after req.Base, with checks that
// count nothing: the body is the baseline code once more, every instruction an OSR entry.
func (k *Linker) LinkBody(req *Tier2Request) (*Tier2Code, error) {
	if req.Base == nil || len(req.Base.Code) == 0 {
		return nil, ErrTier2Base
	}
	k.SetIndirect(req.Indirect)
	k.SetSites(req.Sites)
	k.SetCallSites(req.CallSites)
	k.SetShapes(req.Shapes)
	l, err := k.link(req.Art, req.Fi, req.Self, req.Base, true)
	if err != nil {
		return nil, err
	}
	return k.body(req, l), nil
}

// LinkRecordingBody links req's function again as the body after req.Base, with recording templates
// keeping its sites' feedback in cell (SetRecording) and checks that count as Base's do: the body a
// warm function runs until its tier-2 code installs.
func (k *Linker) LinkRecordingBody(req *Tier2Request, cell uint32) (*Tier2Code, error) {
	if req.Base == nil || len(req.Base.Code) == 0 {
		return nil, ErrTier2Base
	}
	k.SetIndirect(req.Indirect)
	k.SetSites(req.Sites)
	k.SetCallSites(req.CallSites)
	k.SetShapes(req.Shapes)
	k.SetCounting(true)
	k.SetRecording(cell)
	defer k.SetRecording(0)
	l, err := k.link(req.Art, req.Fi, req.Self, req.Base, false)
	if err != nil {
		return nil, err
	}
	return k.body(req, l), nil
}

// body is the Tier2Code of l, linked after req.Base.
func (k *Linker) body(req *Tier2Request, l *Linked) *Tier2Code {
	n := len(l.Offsets) - 1
	c := &Tier2Code{Code: slices.Clone(l.Code), Yields: l.Yields, Entry: len(req.Base.Code), OSR: l.Offsets[:n],
		CallResumes: req.Base.CallResumes, RetStub: req.Base.RetStub, IntrStub: req.Base.IntrStub, FwdIns: req.Base.FwdIns,
		Counts: req.Base.Counts, CallEntry: req.Base.CallEntry, SiteEntry: req.Base.SiteEntry}
	c.Kernels = append(slices.Clone(req.BaseKernels), k.Kernels()...)
	c.PCs = make([]PCRange, n)
	for pc := range n {
		c.PCs[pc] = PCRange{Off: l.Offsets[pc], PC: int32(pc)}
	}
	return c
}

// relinkTier2 is the trivial second tier: the body is the baseline code linked again (LinkBody). It
// exercises installation, the body's entry and OSR with no change of code.
type relinkTier2 struct{}

func (relinkTier2) Compile(req *Tier2Request) (*Tier2Code, error) {
	var k Linker
	return k.LinkBody(req)
}

func init() { RegisterTier2("relink", relinkTier2{}) }

// A Tier2Builtin is the builtin function Fn, the value of the data property named Key in the builtin
// object Holder's entry at arena offset At.
type Tier2Builtin struct{ Holder, At, Key, Fn uint32 }

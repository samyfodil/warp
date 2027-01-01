//go:build arm64 || amd64

// Package hot is the second tier's back end (docs/74 §4, Option B): it takes a hot function's SSA
// form (internal/tier2), allocates registers to its numbers and emits machine code that follows the
// function's baseline code in one page, every slow path through the baseline templates' kernels.
package hot

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// A Compiler compiles functions to tier-2 code with buffers it keeps from one to the next.
type Compiler struct {
	k baseline.Linker
	h hotAsm
	// virtual is the last compile's births with no object (tier2.Func.Virtual).
	virtual int
}

// Speculate is feedback that says every operand held kinds Kinds and no call had one callee: a
// stand-in for recorded feedback.
type Speculate struct{ Kinds tier2.KindSet }

// Operands is the kinds every operand is said to have held.
func (s Speculate) Operands(*tier2.Fn, int) (tier2.KindSet, tier2.KindSet) { return s.Kinds, s.Kinds }

// Callee reports no callee.
func (Speculate) Callee(*tier2.Fn, int) (*tier2.Fn, bool) { return nil, false }

// speculate is the kinds a compile without recorded feedback assumes every operand held: none, unless
// a test sets it.
var speculate atomic.Uint32

// SetSpeculateForTest has compiles without recorded feedback assume every operand held kinds,
// returning the func that restores what they assumed.
func SetSpeculateForTest(kinds tier2.KindSet) (restore func()) {
	old := speculate.Swap(uint32(kinds))
	return func() { speculate.Store(old) }
}

// Compile compiles req's function to tier-2 code: its SSA form (tier2.Build, tier2.Optimize), then the
// body after req.Base. It fails, and the function keeps its baseline code, when tier 2 does not take
// it: the front end declines it, it is past the slots tier-2 code addresses, the back end has no code
// for one of its values, or a branch cannot reach across the code.
func (c *Compiler) Compile(req *baseline.Tier2Request) (*baseline.Tier2Code, error) {
	if req.Base == nil || len(req.Base.Code) == 0 || req.Base.RetStub <= 0 || req.Base.IntrStub <= 0 {
		return nil, baseline.ErrTier2Base
	}
	if int(req.Art.Funcs[req.Fi].NumRegs)+4 > maxSlot {
		return nil, ErrDeclined
	}
	opt := tier2.DefaultOptions()
	opt.Generic = req.Generic
	opt.Inline = len(req.Callees) > 0
	opt.Alloc = req.Births != 0 && birthCellsReach(req)
	opt.Frames = true
	opt.Escape = opt.Alloc
	for {
		code, inlined, err := c.compile(req, opt)
		if err != nil && c.virtual > 0 {
			// The back end has no code for something a virtual object left: every birth is made.
			opt.Escape = false
			continue
		}
		if err == nil || inlined == 0 {
			return code, err
		}
		opt.Escape = opt.Alloc
		// The back end has no code for something of an inlined body: the function goes without
		// that callee, or, where the decline names none, without safe points and loops in inlined
		// bodies, then without any inlining.
		inlineFallbacks.Add(1)
		var d *inlineDeclined
		if errors.As(err, &d) && req.Callees[d.callee] != nil {
			r := *req
			r.Callees = maps.Clone(req.Callees)
			delete(r.Callees, d.callee)
			req = &r
			continue
		}
		if opt.Frames {
			opt.Frames = false
			continue
		}
		opt.Inline = false
	}
}

// inlineFallbacks counts the compiles that left their callees out after the back end declined.
var inlineFallbacks atomic.Uint64

// framedTemplates counts the templates emitted to run on pushed frames (emitter.framed).
var framedTemplates atomic.Uint64

// FramedForTest is how many templates of inlined bodies have been emitted to run on pushed frames.
func FramedForTest() uint64 { return framedTemplates.Load() }

// compile is Compile with opt, and how many calls the SSA form has their callee built into.
func (c *Compiler) compile(req *baseline.Tier2Request, opt tier2.Options) (*baseline.Tier2Code, int, error) {
	art, fi := req.Art, req.Fi
	fn := &art.Funcs[fi]
	src := &tier2.Fn{Art: art, Idx: fi, Ref: uint32(req.Self), Proto: fn}
	c.virtual = 0
	f, err := tier2.Build(src, newUnitFeedback(src, req), opt)
	if err != nil {
		return nil, 0, err
	}
	inlined := len(f.Inlined)
	if err := tier2.Optimize(f); err != nil {
		c.virtual = f.Virtual
		return nil, inlined, err
	}
	c.virtual = f.Virtual
	base := req.Base
	c.k.SetIndirect(req.Indirect)
	c.k.SetSites(req.Sites)
	c.k.SetCallSites(req.CallSites)
	c.k.SetShapes(req.Shapes)
	c.k.ResetKernels()
	c.h.Reset()
	e := &emitter{f: f, h: &c.h, k: &c.k, art: art, fi: fi, self: req.Self, base: len(base.Code), offsets: base.Offsets,
		covered: c.k.CoveredInstrs(art, fi), retStub: int(base.RetStub), intr: int(base.IntrStub), nregs: int(fn.NumRegs),
		fwdIns: base.FwdIns, deopts: req.Deopts, deoptFlag: req.DeoptFlag, baseYields: len(base.Yields),
		stressAt: req.Stress, stressEvery: req.StressEvery, callees: req.Callees, resumes: base.CallResumes, deoptBase: req.DeoptBase,
		birthCache: req.Births, birthSpill: req.Spill, birthBase: req.BirthBase, sites: req.Sites, callSites: req.CallSites}
	if err := e.run(); err != nil {
		return nil, inlined, err
	}
	code := make([]byte, 0, len(base.Code)+c.h.Len())
	code = append(append(code, base.Code...), c.h.Code()...)
	pcs := make([]baseline.PCRange, len(e.pcs))
	for i, p := range e.pcs {
		pcs[i] = baseline.PCRange{Off: int32(p >> 32), PC: int32(uint32(p))}
	}
	return &baseline.Tier2Code{Code: code, Kernels: append(slices.Clone(req.BaseKernels), c.k.Kernels()...),
		Yields: append(slices.Clone(base.Yields), e.yields...), Entry: len(base.Code), OSR: e.osr, PCs: pcs,
		CallResumes: base.CallResumes, RetStub: base.RetStub, IntrStub: base.IntrStub, FwdIns: base.FwdIns,
		Counts: base.Counts, CallEntry: base.CallEntry, SiteEntry: base.SiteEntry,
		Inlined: inlined, Deopts: e.exits, Ranges: e.ranges, Frames: e.frames, Refused: f.Refused, Births: e.births}, inlined, nil
}

// siteFeedback is what the sites of src recorded while it was warm (f), as the front end takes it:
// each kind site's operand kinds and each call site's one callee. fnBase is the flat id of the
// unit's first function. A function with no record speculates as SetSpeculateForTest says.
func siteFeedback(src *tier2.Fn, fnBase int, f *baseline.Feedback) tier2.Feedback {
	if f == nil {
		return Speculate{Kinds: tier2.KindSet(speculate.Load())}
	}
	fb := tier2.NewSiteFeedback()
	for _, s := range f.Sites {
		switch {
		case s.Op == bytecode.OpCall:
			if t := s.Targets(); len(t) == 1 && !t[0].Bound {
				fb.SetCallee(src, int(s.PC), uint32(fnBase), uint32(t[0].Fn))
			}
		case baseline.KindSite(s.Op):
			fb.SetOperands(src, int(s.PC), operandKinds(s.Kinds[0]), operandKinds(s.Kinds[1]))
		}
	}
	return fb
}

// operandKinds is the kinds a recorded kind mask (baseline.SiteFeedback.Kinds: bit k for a value of
// value.Kind k, baseline.KindNotInt32 for a Number not an int32) says an operand held.
func operandKinds(m uint32) tier2.KindSet {
	var k tier2.KindSet
	for kind := range uint64(31) {
		switch {
		case m&(1<<kind) == 0:
		case kind == value.KindNumber && m&baseline.KindNotInt32 != 0:
			k |= tier2.SeenDouble
		default:
			k |= tier2.KindOf(value.Value{Kind: kind})
		}
	}
	return k
}

// backEnd is the SSA tier as the runtime's second tier "b" (runtime.WithTier2, warp -tier2 b): each
// compile takes a Compiler of its own from a pool, for compiles on more than one goroutine.
type backEnd struct{ pool sync.Pool }

// Compile is Compiler.Compile.
func (b *backEnd) Compile(req *baseline.Tier2Request) (*baseline.Tier2Code, error) {
	c, ok := b.pool.Get().(*Compiler)
	if !ok {
		c = &Compiler{}
	}
	defer b.pool.Put(c)
	return c.Compile(req)
}

func init() { baseline.RegisterTier2("b", &backEnd{}) }

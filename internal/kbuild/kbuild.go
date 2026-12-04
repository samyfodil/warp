// Package kbuild is the builtin kernel builder (docs/76): a builtin's native form is written once, in
// Go, against B, which makes the kernel's internal/tier2 SSA (the kernel ops). The generator
// (internal/hot/kernels/kgen) compiles every registered Def for amd64 and arm64 at build time into
// internal/jitcore's generated code; tests run a Def on the tier2 kernel interpreter (Run).
package kbuild

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"sync"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// A Def is one builtin kernel: its name (jitcore.Gen<Name>), the builtins it is the native form of
// in each language, and the code that builds it.
type Def struct {
	Name string
	JS   []Binding
	Py   []Binding
	// Core is a kernel that is its builtins' implementation (docs/80): every path a call from the
	// builtin's Go entry takes answers, raises, asks for room or asks for a coercion. The generator
	// makes each Python binding's Go entry run it (Binding.GoName), and the Go body is built only for
	// the architectures jitcore has no machine code for.
	Core bool
	// Mutates is a kernel that stores into a container its builtin's Go entry remembers when it is
	// sealed (py/runtime core).
	Mutates bool
	// Window is, for a variadic JavaScript builtin that folds its arguments (Math.min), how many a
	// run reads: the Go entry folds a longer call a window at a time, the answer of one the first
	// argument of the next.
	Window int
	Build  func(b *B)
	// NoFMA is Build for an amd64 machine without fused multiply-add, for a kernel whose results
	// depend on it: jitcore runs it there in Build's place, as glibc picks its code by the machine.
	NoFMA func(b *B)
}

// A Binding names a builtin: JS {"Map.prototype", "get"} (an empty Name is the holder itself, a
// constructor; "get " and a property's name its accessor's getter, "set " and it its setter; "@@" and a well-known symbol's
// name the method keyed by that symbol), Python {"builtins", "isinstance"} or {"str", "lower"} (a method: self is argument 0).
type Binding struct{ Holder, Name string }

// GoName is the Go entry a core kernel's Python binding has (Def.Core): its holder's name, but for
// builtins, and its name in mixed caps, then Fn (str.lower's strLowerFn, len's lenFn). Its Go body
// is the same name ending in Go.
func (bd Binding) GoName() string {
	var s []byte
	upper := false
	for _, part := range []string{bd.Holder, bd.Name} {
		if part == "builtins" {
			continue
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			switch {
			case c == '%' || c == '@':
			case c == '_' || c == '.' || c == ' ':
				upper = len(s) > 0
			case upper && 'a' <= c && c <= 'z':
				s = append(s, c-'a'+'A')
				upper = false
			default:
				if len(s) == 0 && 'A' <= c && c <= 'Z' {
					c += 'a' - 'A'
				}
				s = append(s, c)
				upper = false
			}
		}
		upper = true
	}
	return string(s) + "Fn"
}

var (
	defsMu sync.Mutex
	defs   = map[string]Def{}
	// built is Run's kernels, built once each.
	built = map[string]*tier2.Func{}
)

// Register adds d to the kernels the generator builds. A name registered twice panics.
func Register(d Def) {
	defsMu.Lock()
	defer defsMu.Unlock()
	if _, dup := defs[d.Name]; dup {
		panic("kbuild: kernel " + d.Name + " registered twice")
	}
	defs[d.Name] = d
}

// Defs is every registered kernel, by name.
func Defs() []Def {
	defsMu.Lock()
	defer defsMu.Unlock()
	out := make([]Def, 0, len(defs))
	for _, d := range defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Lookup is the kernel registered as name.
func Lookup(name string) (Def, bool) {
	defsMu.Lock()
	defer defsMu.Unlock()
	d, ok := defs[name]
	return d, ok
}

// Func builds d's SSA, checked.
func (d Def) Func() (*tier2.Func, error) {
	f, _, err := d.Compile()
	return f, err
}

// Compile builds d's SSA, checked, and the raises its paths name (OutRaise's operand indexes them).
//
// A JavaScript kernel that reads a word of the running realm is built again with ownRealm at its entry.
func (d Def) Compile() (*tier2.Func, []coreout.Raise, error) {
	b := d.build(false)
	if b.readsRealm && len(d.JS) > 0 {
		b = d.build(true)
	}
	f, err := b.finish()
	return f, b.raises, err
}

// OwnRealm is whether d's kernel takes ownRealm at its entry.
func (d Def) OwnRealm() bool { return d.build(false).readsRealm && len(d.JS) > 0 }

func (d Def) build(own bool) *B {
	b := newB(d.Name)
	if d.Core {
		b.fullArgc()
	}
	if own {
		b.ownRealm()
	}
	d.Build(b)
	return b
}

// Run runs kernel name on the tier2 kernel interpreter: region is the call's operand pairs (the
// receiver, the function, then the arguments), argc its argument count. It answers as the machine
// code would, or declined.
func Run(name string, arena []byte, region []value.Value, argc int) (ans value.Value, declined bool, err error) {
	defsMu.Lock()
	f := built[name]
	defsMu.Unlock()
	if f == nil {
		d, ok := Lookup(name)
		if !ok {
			return value.Value{}, false, fmt.Errorf("kbuild: no kernel %s", name)
		}
		var err error
		if f, err = d.Func(); err != nil {
			return value.Value{}, false, err
		}
		defsMu.Lock()
		built[name] = f
		defsMu.Unlock()
	}
	return tier2.RunKernel(f, &tier2.KernelMem{Arena: arena, Region: region, Argc: argc})
}

// V is a 64-bit word of a kernel.
type V struct{ v *tier2.Value }

// Pair is an operand pair: a value's kind and payload words.
type Pair struct{ Kind, Payload V }

// B builds one kernel. Every path through it ends in Answer or Decline.
type B struct {
	f    *tier2.Func
	cur  *tier2.Block // nil once the current path has ended
	argc *tier2.Value
	// SSA construction of Vars (Braun et al.): each block's current definitions, the phis of
	// unsealed blocks waiting for their predecessors, and which blocks are sealed.
	defs   map[*tier2.Block]map[int]*tier2.Value
	incomp map[*tier2.Block]map[int]*tier2.Value
	sealed map[*tier2.Block]bool
	nvars  int
	raises []coreout.Raise
	err    error
	// onDecline replaces Decline while Declining runs its body.
	onDecline func()
	// readsRealm is whether the kernel loads a realm word (noteLoad).
	readsRealm bool
	anyRealm   int
}

func newB(name string) *B {
	f := &tier2.Func{Kernel: name}
	b := &B{f: f, defs: map[*tier2.Block]map[int]*tier2.Value{}, incomp: map[*tier2.Block]map[int]*tier2.Value{},
		sealed: map[*tier2.Block]bool{}}
	entry := f.NewBlock(tier2.BlockPlain, -1)
	b.sealed[entry] = true
	b.cur = entry
	// The count first: the machine code reads it from the ops register, which later values reuse.
	b.argc = f.NewValue(entry, tier2.OpKArgc, tier2.RepWord, -1)
	return b
}

func (b *B) fail(format string, args ...any) {
	if b.err == nil {
		b.err = fmt.Errorf("kbuild %s: "+format, append([]any{b.f.Kernel}, args...)...)
	}
}

func (b *B) block() *tier2.Block {
	if b.cur == nil {
		// Code after an Answer or a Decline: unreachable, built into a block of its own that the
		// finish drops.
		b.cur = b.f.NewBlock(tier2.BlockPlain, -1)
		b.sealed[b.cur] = true
	}
	return b.cur
}

func (b *B) val(op tier2.Op, aux int64, args ...V) V {
	vs := make([]*tier2.Value, len(args))
	for i, a := range args {
		if a.v == nil {
			b.fail("%s of an unset value", op)
			return b.Const(0)
		}
		vs[i] = a.v
	}
	rep := tier2.RepWord
	switch op {
	case tier2.OpKStore8, tier2.OpKStore32, tier2.OpKStore64:
		rep = tier2.RepNone
	}
	v := b.f.NewValue(b.block(), op, rep, -1, vs...)
	v.Aux = aux
	return V{v}
}

// Argc is the call's argument count (a Python method's counts self).
func (b *B) Argc() V { return V{b.argc} }

func (b *B) pair(i int64) Pair {
	return Pair{b.val(tier2.OpKArgKind, i), b.val(tier2.OpKArgPayload, i)}
}

// Arg is argument i. Reading past Argc reads the caller's slot there: check Argc first.
func (b *B) Arg(i int) Pair { return b.pair(2 + int64(i)) }

// ArgAt is argument i, a word below Argc.
func (b *B) ArgAt(i V) Pair {
	return Pair{b.val(tier2.OpKArgAt, 0, i), b.val(tier2.OpKArgAt, 1, i)}
}

// Recv is a JS call's this. A Python kernel never reads it.
func (b *B) Recv() Pair { return b.pair(0) }

// Fn is the function called.
func (b *B) Fn() Pair { return b.pair(1) }

// Const is the word x.
func (b *B) Const(x uint64) V {
	v := b.f.NewValue(b.block(), tier2.OpConst, tier2.RepWord, -1)
	v.Aux = int64(x)
	return V{v}
}

// ConstI is the word of int64 x.
func (b *B) ConstI(x int64) V { return b.Const(uint64(x)) }

// Load8, Load16, Load32 and Load64 read the arena at base+disp, zero-extended.
func (b *B) Load8(base V, disp int32) V  { return b.load(tier2.OpKLoad8, base, disp) }
func (b *B) Load16(base V, disp int32) V { return b.load(tier2.OpKLoad16, base, disp) }
func (b *B) Load32(base V, disp int32) V { return b.load(tier2.OpKLoad32, base, disp) }
func (b *B) Load64(base V, disp int32) V { return b.load(tier2.OpKLoad64, base, disp) }

func (b *B) load(op tier2.Op, base V, disp int32) V {
	b.noteLoad(base, disp)
	return b.val(op, int64(disp), base)
}

// Store8, Store32 and Store64 write x's low bytes to the arena at base+disp. The collector's rules
// (a young cell, or mem.Barrier) are the caller's.
func (b *B) Store8(base V, disp int32, x V)  { b.val(tier2.OpKStore8, int64(disp), base, x) }
func (b *B) Store32(base V, disp int32, x V) { b.val(tier2.OpKStore32, int64(disp), base, x) }
func (b *B) Store64(base V, disp int32, x V) { b.val(tier2.OpKStore64, int64(disp), base, x) }

// Wrapping 64-bit arithmetic.
func (b *B) Add(x, y V) V { return b.val(tier2.OpKAdd, 0, x, y) }
func (b *B) Sub(x, y V) V { return b.val(tier2.OpKSub, 0, x, y) }
func (b *B) Mul(x, y V) V { return b.val(tier2.OpKMul, 0, x, y) }

// DivU and RemU are the unsigned quotient and remainder of x by y, which is not 0.
func (b *B) DivU(x, y V) V { return b.val(tier2.OpKDivU, 0, x, y) }
func (b *B) RemU(x, y V) V { return b.val(tier2.OpKRemU, 0, x, y) }

func (b *B) And(x, y V) V { return b.val(tier2.OpKAnd, 0, x, y) }
func (b *B) Or(x, y V) V  { return b.val(tier2.OpKOr, 0, x, y) }
func (b *B) Xor(x, y V) V { return b.val(tier2.OpKXor, 0, x, y) }
func (b *B) Not(x V) V    { return b.val(tier2.OpKNot, 0, x) }

// Mul32 is the low 32 bits of the product of x's and y's low 32 bits (one instruction, for 32-bit
// hashes).
func (b *B) Mul32(x, y V) V { return b.val(tier2.OpKMul32, 0, x, y) }

// Zext32 is x's low 32 bits.
func (b *B) Zext32(x V) V { return b.val(tier2.OpKZext32, 0, x) }

// I2F is the float64 bits of the signed word x, rounded to nearest.
func (b *B) I2F(x V) V { return b.val(tier2.OpKI2F, 0, x) }

// FAdd, FSub, FMul, FDiv and FSqrt are IEEE double arithmetic on float64 bits, rounded to nearest.
func (b *B) FAdd(x, y V) V { return b.val(tier2.OpKFAdd, 0, b.freg(x), b.freg(y)) }
func (b *B) FSub(x, y V) V { return b.val(tier2.OpKFSub, 0, b.freg(x), b.freg(y)) }
func (b *B) FMul(x, y V) V { return b.val(tier2.OpKFMul, 0, b.freg(x), b.freg(y)) }
func (b *B) FDiv(x, y V) V { return b.val(tier2.OpKFDiv, 0, b.freg(x), b.freg(y)) }
func (b *B) FSqrt(x V) V   { return b.val(tier2.OpKFSqrt, 0, b.freg(x)) }

// FMA is x*y + z on float64 bits, rounded once.
func (b *B) FMA(x, y, z V) V { return b.val(tier2.OpKFMA, 0, b.freg(x), b.freg(y), b.freg(z)) }

// freg is x as a float op's operand: a constant gets a location of its own, as the float
// instructions take no immediate.
func (b *B) freg(x V) V {
	if x.v != nil && x.v.Op == tier2.OpConst {
		return V{b.f.NewValue(b.block(), tier2.OpCopy, tier2.RepWord, -1, x.v)}
	}
	return x
}

// F2I is the signed word the float64 bits x truncate to. It is only defined for x below 2^63 in
// magnitude: a NaN or a larger x differs by architecture.
func (b *B) F2I(x V) V { return b.val(tier2.OpKF2I, 0, x) }

// Shl, ShrU and Sar shift x by the constant n (mod 64).
func (b *B) Shl(x V, n uint8) V  { return b.val(tier2.OpKShl, int64(n&63), x) }
func (b *B) ShrU(x V, n uint8) V { return b.val(tier2.OpKShrU, int64(n&63), x) }
func (b *B) Sar(x V, n uint8) V  { return b.val(tier2.OpKSar, int64(n&63), x) }

// C is a condition: a compare of two words, or a short-circuit combination. It is only used to
// branch (If, IfElse, Branch, Loop's helpers).
type C struct {
	op     tier2.Op // a compare, or 0 for and (kids), 1 for or, 2 for not (kids[0])
	x, y   V
	kids   []C
	invert bool
}

const (
	cAnd tier2.Op = iota
	cOr
	cNot
)

func cmp(op tier2.Op, x, y V) C { return C{op: op, x: x, y: y} }

func (b *B) Eq(x, y V) C  { return cmp(tier2.OpKEq, x, y) }
func (b *B) Ne(x, y V) C  { return cmp(tier2.OpKNe, x, y) }
func (b *B) LtU(x, y V) C { return cmp(tier2.OpKLtU, x, y) }
func (b *B) LeU(x, y V) C { return cmp(tier2.OpKLeU, x, y) }
func (b *B) GtU(x, y V) C { return cmp(tier2.OpKGtU, x, y) }
func (b *B) GeU(x, y V) C { return cmp(tier2.OpKGeU, x, y) }
func (b *B) Lt(x, y V) C  { return cmp(tier2.OpKLt, x, y) }
func (b *B) Le(x, y V) C  { return cmp(tier2.OpKLe, x, y) }
func (b *B) Gt(x, y V) C  { return cmp(tier2.OpKGt, x, y) }
func (b *B) Ge(x, y V) C  { return cmp(tier2.OpKGe, x, y) }

// The float compares take float64 bits and are false when either is NaN.
func (b *B) FEq(x, y V) C { return cmp(tier2.OpKFEq, x, y) }
func (b *B) FLt(x, y V) C { return cmp(tier2.OpKFLt, x, y) }
func (b *B) FLe(x, y V) C { return cmp(tier2.OpKFLe, x, y) }
func (b *B) FGt(x, y V) C { return cmp(tier2.OpKFLt, y, x) }
func (b *B) FGe(x, y V) C { return cmp(tier2.OpKFLe, y, x) }

// Zero and NonZero compare x with 0.
func (b *B) Zero(x V) C    { return b.Eq(x, b.Const(0)) }
func (b *B) NonZero(x V) C { return b.Ne(x, b.Const(0)) }

// And2, Or2 and NotC combine conditions, short-circuit.
func (b *B) And2(cs ...C) C { return C{op: cAnd, kids: slices.Clone(cs)} }
func (b *B) Or2(cs ...C) C  { return C{op: cOr, kids: slices.Clone(cs)} }
func (b *B) NotC(c C) C     { return C{op: cNot, kids: []C{c}} }

// A Label is a block to jump to, placed with Bind.
type Label struct{ blk *tier2.Block }

// Label makes a label.
func (b *B) Label() *Label {
	return &Label{b.f.NewBlock(tier2.BlockPlain, -1)}
}

// Jump ends the current path with a jump to l.
func (b *B) Jump(l *Label) {
	if b.cur == nil {
		return
	}
	b.cur.Kind = tier2.BlockPlain
	tier2.AddEdge(b.cur, l.blk)
	b.cur = nil
}

// Branch ends the current path: to t when c holds, else to f.
func (b *B) Branch(c C, t, f *Label) {
	if b.cur == nil {
		return
	}
	switch c.op {
	case cAnd:
		for _, k := range c.kids[:len(c.kids)-1] {
			mid := b.Label()
			b.Branch(k, mid, f)
			b.Bind(mid)
		}
		b.Branch(c.kids[len(c.kids)-1], t, f)
	case cOr:
		for _, k := range c.kids[:len(c.kids)-1] {
			mid := b.Label()
			b.Branch(k, t, mid)
			b.Bind(mid)
		}
		b.Branch(c.kids[len(c.kids)-1], t, f)
	case cNot:
		b.Branch(c.kids[0], f, t)
	default:
		if c.x.v == nil || c.y.v == nil {
			b.fail("compare of an unset value")
			return
		}
		if c.op.IsFloatCompare() {
			c.x, c.y = b.freg(c.x), b.freg(c.y)
		}
		blk := b.cur
		ctl := b.f.NewValue(blk, c.op, tier2.RepBool, -1, c.x.v, c.y.v)
		blk.Kind = tier2.BlockIf
		blk.Control = ctl
		ctl.Uses++
		tier2.AddEdge(blk, t.blk)
		tier2.AddEdge(blk, f.blk)
		b.cur = nil
	}
}

// Bind makes l the current block, the current path falling into it. All of l's predecessors must
// be known by then (labels jumped to from later code: use Loop, or BindOpen and Seal).
func (b *B) Bind(l *Label) {
	b.BindOpen(l)
	b.Seal(l)
}

// BindOpen makes l the current block while jumps into it may still come (a loop head).
func (b *B) BindOpen(l *Label) {
	b.Jump(l)
	b.cur = l.blk
}

// Seal says l has all its predecessors.
func (b *B) Seal(l *Label) {
	blk := l.blk
	if b.sealed[blk] {
		return
	}
	b.sealed[blk] = true
	for _, id := range slices.Sorted(maps.Keys(b.incomp[blk])) {
		b.addPhiOperands(id, b.incomp[blk][id])
	}
	delete(b.incomp, blk)
}

// If runs then when c holds.
func (b *B) If(c C, then func()) {
	t, done := b.Label(), b.Label()
	b.Branch(c, t, done)
	b.Bind(t)
	then()
	b.Bind(done)
}

// IfElse runs then when c holds, else els.
func (b *B) IfElse(c C, then, els func()) {
	t, e, done := b.Label(), b.Label(), b.Label()
	b.Branch(c, t, e)
	b.Bind(t)
	then()
	b.Jump(done)
	b.Bind(e)
	els()
	b.Bind(done)
}

// A Loop is the loop Loop runs: its body's way to the next iteration or out.
type Loop struct {
	b          *B
	head, exit *Label
}

// Continue jumps to the loop's next iteration.
func (l *Loop) Continue() { l.b.Jump(l.head) }

// Break jumps out of the loop.
func (l *Loop) Break() { l.b.Jump(l.exit) }

// Loop runs body over and over: it leaves through Break, an Answer or a Decline; falling off the
// body's end continues.
func (b *B) Loop(body func(l *Loop)) {
	l := &Loop{b: b, head: b.Label(), exit: b.Label()}
	b.BindOpen(l.head)
	body(l)
	b.Jump(l.head)
	b.Seal(l.head)
	b.Bind(l.exit)
}

// Answer ends the path: the call's result is the pair (kind, payload).
func (b *B) Answer(kind, payload V) {
	if kind.v == nil || payload.v == nil {
		b.fail("answer of an unset value")
		return
	}
	blk := b.block()
	p := b.f.NewValue(blk, tier2.OpKPair, tier2.RepTagged, -1, kind.v, payload.v)
	blk.Kind = tier2.BlockReturn
	blk.Control = p
	p.Uses++
	b.cur = nil
}

// AnswerKind answers a pair whose kind is the constant k.
func (b *B) AnswerKind(k uint64, payload V) { b.Answer(b.Const(k), payload) }

// Declining runs body with every Decline in it ending the path as to does instead: to must end it
// (a callback, a raise). It lets a core kernel use a helper that declines where the core builtin has
// an answer to ask for.
func (b *B) Declining(to func(), body func()) {
	prev := b.onDecline
	b.onDecline = to
	body()
	b.onDecline = prev
}

// Decline ends the path: the Go builtin runs the call.
func (b *B) Decline() {
	if to := b.onDecline; to != nil {
		b.onDecline = nil
		to()
		b.onDecline = to
		return
	}
	blk := b.block()
	blk.Kind = tier2.BlockDecline
	b.cur = nil
}

// A Var is a kernel local the code may change: SSA values with phis where paths join.
type Var struct {
	b  *B
	id int
}

// Var makes a local holding init.
func (b *B) Var(init V) *Var {
	v := &Var{b: b, id: b.nvars}
	b.nvars++
	v.Set(init)
	return v
}

// Set makes x the local's value from here.
func (v *Var) Set(x V) {
	blk := v.b.block()
	m := v.b.defs[blk]
	if m == nil {
		m = map[int]*tier2.Value{}
		v.b.defs[blk] = m
	}
	m[v.id] = x.v
}

// Get is the local's value here.
func (v *Var) Get() V { return V{v.b.readVar(v.id, v.b.block())} }

func (b *B) readVar(id int, blk *tier2.Block) *tier2.Value {
	if x, ok := b.defs[blk][id]; ok {
		return x
	}
	var x *tier2.Value
	switch {
	case !b.sealed[blk]:
		x = b.newPhi(blk)
		m := b.incomp[blk]
		if m == nil {
			m = map[int]*tier2.Value{}
			b.incomp[blk] = m
		}
		m[id] = x
	case len(blk.Preds) == 1:
		x = b.readVar(id, blk.Preds[0])
	case len(blk.Preds) == 0:
		b.fail("variable %d read before it is set", id)
		x = b.f.NewValue(blk, tier2.OpConst, tier2.RepWord, -1)
	default:
		x = b.newPhi(blk)
		b.writeVar(id, blk, x)
		x = b.addPhiOperands(id, x)
	}
	b.writeVar(id, blk, x)
	return x
}

func (b *B) writeVar(id int, blk *tier2.Block, x *tier2.Value) {
	m := b.defs[blk]
	if m == nil {
		m = map[int]*tier2.Value{}
		b.defs[blk] = m
	}
	m[id] = x
}

func (b *B) newPhi(blk *tier2.Block) *tier2.Value {
	return b.f.NewPhi(blk, tier2.RepWord)
}

func (b *B) addPhiOperands(id int, phi *tier2.Value) *tier2.Value {
	for _, p := range phi.Block.Preds {
		a := b.readVar(id, p)
		phi.Args = append(phi.Args, a)
		a.Uses++
	}
	return phi
}

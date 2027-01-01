package tier2

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/value"
)

// Options bound what Build takes on.
type Options struct {
	// MaxInstrs declines a function with more bytecode instructions.
	MaxInstrs int
	// MaxStateWords declines a function whose frame states would hold more register entries in all.
	MaxStateWords int
	// Inline enables inlining of small monomorphic callees: a callee of at most MaxInlineInstrs
	// instructions, at most MaxInlineDepth frames deep, while the inlined instructions stay within
	// (MaxGrowth-1) times the function's own.
	Inline          bool
	MaxInlineInstrs int
	MaxInlineDepth  int
	MaxGrowth       int
	// MaxTime declines a function whose build takes longer (0: no limit). A background compile
	// gives up on a function rather than hold the queue.
	MaxTime time.Duration
	// OSR builds the function entered at instruction OSR instead of 0, for an activation moving
	// onto tier-2 code there (a loop's backward jump, not yet run): every register comes from its
	// slot, and code only the way in from instruction 0 reaches is left out.
	OSR int
	// Generic is the instructions of the function's own frame to build as generic ops, with no guard:
	// ones whose guards deoptimized again and again in an earlier compile (true at an instruction index).
	Generic []bool
	// Alloc builds object literals and constructors' instances born inline (OpNewObject,
	// OpNewInstance), for a back end that has their code.
	Alloc bool
	// Frames builds safe points (framable) into inlined bodies, for a back end that pushes the inlined
	// frames around them.
	Frames bool
	// Escape has Optimize make no object of a birth nothing else sees (escape), for a back end whose
	// deoptimizations make them.
	Escape bool
}

// DefaultOptions are the budgets docs/74 §4 sets.
func DefaultOptions() Options {
	return Options{MaxInstrs: 4000, MaxStateWords: 1 << 20, Inline: true, MaxInlineInstrs: 60, MaxInlineDepth: 2, MaxGrowth: 2,
		MaxTime: 50 * time.Millisecond}
}

// Declined is Build's answer for a function it does not take: the function keeps its baseline code.
type Declined struct {
	Fn  string
	Why string
}

func (d *Declined) Error() string { return fmt.Sprintf("tier2: %s declined: %s", d.Fn, d.Why) }

// frameRes marks a register whose value is in its frame slot: the SSA value is a LoadReg made when
// something reads it.
var frameRes = &Value{ID: -1}

// abortInline unwinds an inlining attempt that met an instruction an inlined body cannot have.
type abortInline struct{ why string }

type builder struct {
	f        *Func
	fb       Feedback
	opt      Options
	deadline time.Time
	ticks    int
	inlined  int
	stateCnt int
	// why is the reason the last inlining attempt gave up.
	why string
}

// frame builds one function's bytecode into f: the function's own, or an inlined callee.
type frame struct {
	b      *builder
	fn     *Fn
	depth  int
	outer  *FrameState
	this   *Value
	callee *Value
	meta   bool // FrameState.Meta
	// frames is whether this inlined body may have safe points (Options.Frames).
	frames   bool
	n        int
	nregs    int
	blockAt  []*Block // the block an instruction starts, nil inside a block
	live     []liveSet
	inner    []int32 // each instruction's innermost handler (its PUSHHANDLER), -1 for none
	static   [][2]KindSet
	loopHead []bool // an instruction a backward jump targets
	entryIP  int    // the instruction the frame is entered at (Options.OSR, else 0)
	leader   []bool
	reach    []bool
	// proven is, at a METHODGUARD's jump, that the guard before it proves the builtin: the jump is
	// always taken.
	proven []bool
	cur    *Block
	stIP   int
	st     *FrameState
	rets   []retEdge
}

type retEdge struct {
	from *Block
	v    *Value
}

// Build makes fn's SSA form from its bytecode and fb (nil: no feedback). A *Declined error means
// the function keeps its baseline code.
func Build(fn *Fn, fb Feedback, opt Options) (*Func, error) {
	if why := declineFn(fn, opt.MaxInstrs); why != "" {
		return nil, &Declined{fn.Proto.Name, why}
	}
	b := &builder{f: &Func{Fn: fn, escapes: opt.Escape}, fb: fb, opt: opt}
	if opt.MaxTime > 0 {
		b.deadline = time.Now().Add(opt.MaxTime)
	}
	fr, why := b.newFrame(fn, 0)
	if why != "" {
		return nil, &Declined{fn.Proto.Name, why}
	}
	entry := b.f.NewBlock(BlockPlain, 0)
	entry.bst().defs = fr.allRes()
	if why := fr.runGuarded(entry); why != "" {
		return nil, &Declined{fn.Proto.Name, why}
	}
	for _, blk := range b.f.Blocks {
		blk.bs = nil
	}
	cleanup(b.f)
	if pf, ok := fb.(PropFeedback); ok {
		shapeAccesses(b.f, pf)
	}
	return b.f, nil
}

// declineFn is why fn is not one tier 2 takes, or "".
func declineFn(fn *Fn, maxInstrs int) string {
	p := fn.Proto
	switch {
	case p.IsGenerator || p.IsAsync:
		return "a generator or async function"
	case p.UsesArguments && p.MappedArgs:
		return "mapped arguments"
	case p.TopLevelEval:
		return "an eval body"
	case fn.Len() > maxInstrs:
		return "over the instruction budget"
	case fn.Len() == 0:
		return "no body"
	}
	return ""
}

// newFrame scans fn: its blocks, their predecessor counts and register liveness.
func (b *builder) newFrame(fn *Fn, depth int) (*frame, string) {
	n := fn.Len()
	fr := &frame{b: b, fn: fn, depth: depth, n: n, nregs: int(fn.Proto.NumRegs), stIP: -1,
		blockAt: make([]*Block, n+1)}
	leader := make([]bool, n+1)
	leader[0] = true
	start := 0
	if depth == 0 && b.opt.OSR > 0 && b.opt.OSR < n {
		start = b.opt.OSR
		leader[start] = true
	}
	for ip := 0; ip < n; ip++ {
		op, _, _, _ := fn.Instr(ip)
		if why := declineOp(op); why != "" {
			return nil, why
		}
		if op.HasTarget() {
			t := fn.Target(ip)
			if t < 0 || t >= n {
				return nil, "a jump out of the body"
			}
			leader[t] = true
			leader[ip+1] = true
		}
		if op.EndsBlock() {
			leader[ip+1] = true
		}
	}
	if op, _, _, _ := fn.Instr(n - 1); !op.EndsBlock() {
		return nil, "the body falls off its end"
	}
	fr.leader = leader
	fr.proveGuards()
	// Reachable blocks and their predecessor counts, from the entry.
	reach := make([]bool, n)
	work := []int{start}
	reach[start] = true
	for len(work) > 0 {
		ip := work[len(work)-1]
		work = work[:len(work)-1]
		for _, s := range fr.succs(ip) {
			if !reach[s] {
				reach[s] = true
				work = append(work, s)
			}
		}
	}
	inner, lreach, ok := handlerStacks(fn)
	if !ok {
		return nil, "irregular handler regions"
	}
	for ip := range lreach {
		lreach[ip] = lreach[ip] && leader[ip] || reach[ip]
	}
	fr.live = computeLiveness(fn, leader, lreach, inner)
	fr.inner = inner
	if fr.live == nil {
		return nil, "an instruction the register model does not cover"
	}
	fr.leader, fr.reach, fr.entryIP = leader, reach, start
	fr.loopHead = make([]bool, n)
	for ip := 0; ip < n; ip++ {
		if op, _, _, _ := fn.Instr(ip); isJump(op) && fn.Target(ip) <= ip {
			fr.loopHead[fn.Target(ip)] = true
		}
	}
	fr.static = staticKinds(fn, leader, lreach) // from instruction 0 even for an OSR entry: what reaches the loop
	return fr, ""
}

// succIPs is the leaders the block starting at ip goes to.
func succIPs(fn *Fn, leader []bool, ip int) []int {
	end := ip + 1
	for end < fn.Len() && !leader[end] {
		end++
	}
	last := end - 1
	op, _, _, _ := fn.Instr(last)
	switch {
	case op == bytecode.OpReturn || op == bytecode.OpThrow:
		return nil
	case op == bytecode.OpJump:
		return []int{fn.Target(last)}
	case op == bytecode.OpPushHandler:
		return []int{end} // the handler's block is entered by a throw, in baseline code
	case op.HasTarget():
		return []int{end, fn.Target(last)}
	}
	return []int{end}
}

// declineOp is why a function using op is not one tier 2 takes, or "".
func declineOp(op bytecode.Op) string {
	switch op {
	case bytecode.OpYield, bytecode.OpYieldStar, bytecode.OpYieldStarResume, bytecode.OpGenStart:
		return "a suspension"
	case bytecode.OpDirectEval, bytecode.OpDirectEvalSpread, bytecode.OpPushWithEnv, bytecode.OpWithGet,
		bytecode.OpWithSet, bytecode.OpWithHas, bytecode.OpGetEnvName, bytecode.OpSetEnvName, bytecode.OpGetEnvRef,
		bytecode.OpSetEnvRef, bytecode.OpDeleteName, bytecode.OpGetEnvNameForCall:
		return "a dynamic scope"
	}
	switch {
	case op.HasTarget() && !isJump(op) && op != bytecode.OpPushHandler:
		return "a branch the builder does not model"
	case op.Lang() != bytecode.LangJS && op.Lang() != bytecode.LangCore:
		return "a non-JS instruction"
	}
	return ""
}

func isJump(op bytecode.Op) bool {
	switch op {
	case bytecode.OpJump, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		return true
	}
	return false
}

// allRes is a def table with every register in its slot.
func (fr *frame) allRes() []*Value {
	d := make([]*Value, fr.nregs)
	for i := range d {
		d[i] = frameRes
	}
	return d
}

// runGuarded is run with an abort turned into its reason.
func (fr *frame) runGuarded(entry *Block) (why string) {
	defer func() {
		if r := recover(); r != nil {
			a, ok := r.(abortInline)
			if !ok {
				panic(r)
			}
			why = a.why
		}
	}()
	return fr.run(entry)
}

// run fills the blocks reachable from entry (whose defs are set), in instruction order: entry
// falls into instruction 0's block.
func (fr *frame) run(entry *Block) (why string) {
	leader := fr.leader
	entry.bst().sealed, entry.bst().filled = true, true
	first := fr.blockFor(fr.entryIP)
	first.bst().pending++
	for ip := 0; ip < fr.n; ip++ {
		if leader[ip] && fr.reach[ip] {
			for _, s := range fr.succs(ip) {
				fr.blockFor(s).bst().pending++
			}
		}
	}
	fr.cur = entry
	fr.edge(entry, first)
	for ip := 0; ip < fr.n; ip++ {
		if !leader[ip] || !fr.reach[ip] {
			continue
		}
		blk := fr.blockAt[ip]
		fr.start(blk)
		if fr.depth == 0 && fr.loopHead[ip] {
			blk.Entry = fr.state(ip)
		}
		if w := fr.fill(blk, ip); w != "" {
			return w
		}
	}
	for _, blk := range fr.blockAt {
		if blk != nil && !blk.bst().sealed {
			return "an unsealed block"
		}
	}
	return ""
}

func (fr *frame) blockFor(ip int) *Block {
	if blk := fr.blockAt[ip]; blk != nil {
		return blk
	}
	blk := fr.b.f.NewBlock(BlockPlain, ip)
	blk.Depth = uint8(fr.depth)
	fr.blockAt[ip] = blk
	return blk
}

// start makes blk the current block, sealing it if every predecessor is filled.
func (fr *frame) start(blk *Block) {
	fr.cur = blk
	fr.stIP = -1
	if blk.bst().defs == nil {
		blk.bst().defs = make([]*Value, fr.nregs)
	}
	if blk.bst().pending == 0 {
		fr.seal(blk)
		inheritFresh(blk)
	}
}

// edge adds from -> to and seals to when it was its last unfilled predecessor's.
func (fr *frame) edge(from, to *Block) {
	AddEdge(from, to)
	to.bst().pending--
	if to.bst().pending == 0 && to.bst().defs != nil {
		fr.seal(to)
	}
}

func (fr *frame) seal(blk *Block) {
	if blk.bst().sealed {
		return
	}
	blk.bst().sealed = true
	for _, phi := range blk.bst().incomp {
		fr.addPhiArgs(phi, uint16(phi.Aux))
	}
	blk.bst().incomp = nil
}

// write makes v register r's value in the current block.
func (fr *frame) write(r uint16, v *Value) { fr.cur.bst().defs[r] = v }

// readIn is register r's value at the current point of blk: possibly frameRes.
func (fr *frame) readIn(blk *Block, r uint16) *Value {
	if d := blk.bst().defs; d != nil {
		if v := d[r]; v != nil {
			return resolve(v)
		}
	}
	return fr.readRecursive(blk, r)
}

func (fr *frame) readRecursive(blk *Block, r uint16) *Value {
	if blk.bst().defs == nil {
		blk.bst().defs = make([]*Value, fr.nregs)
	}
	var v *Value
	if p := blk.bst().varPred; p != nil {
		v = fr.readIn(p, r)
	} else if !blk.bst().sealed {
		v = fr.newPhi(blk, r)
		blk.bst().incomp = append(blk.bst().incomp, v)
	} else if len(blk.Preds) == 1 {
		v = fr.readIn(blk.Preds[0], r)
	} else if len(blk.Preds) == 0 {
		// Only the entry of an inlined body has no predecessor, and its defs are complete.
		panic(abortInline{"a read of an undefined register"})
	} else {
		v = fr.newPhi(blk, r)
		blk.bst().defs[r] = v
		v = fr.addPhiArgs(v, r)
	}
	blk.bst().defs[r] = v
	return v
}

func (fr *frame) newPhi(blk *Block, r uint16) *Value {
	phi := fr.b.f.newValue(blk, OpPhi, RepTagged, int(blk.PC), nil)
	phi.Aux = int64(r)
	blk.Values = append([]*Value{phi}, blk.Values...)
	return phi
}

// addPhiArgs gives phi register r's value from each predecessor (tagged: boxed at the
// predecessor's end), then folds it away when it is trivial.
func (fr *frame) addPhiArgs(phi *Value, r uint16) *Value {
	blk := phi.Block
	for _, p := range blk.Preds {
		a := fr.readIn(p, r)
		if a == frameRes {
			a = fr.b.f.NewValueAtEnd(p, OpLoadReg, RepTagged, int(p.PC))
			a.Aux = int64(r)
			p.bst().defs[r] = a
		}
		a = fr.taggedAt(p, a)
		phi.Args = append(phi.Args, a)
		a.Uses++
	}
	var same *Value
	for _, a := range phi.Args {
		a = resolve(a)
		if a == same || a == phi {
			continue
		}
		if same != nil {
			return phi
		}
		same = a
	}
	if same == nil {
		return phi // unreachable or a self-reference only; cleanup drops it
	}
	for _, a := range phi.Args {
		a.Uses--
	}
	phi.Op, phi.Args = OpCopy, []*Value{same}
	same.Uses++
	return same
}

// resolve follows copies.
func resolve(v *Value) *Value {
	for v.Op == OpCopy {
		v = v.Args[0]
	}
	return v
}

// use is register r's value at the current point, read from its slot when it lives there.
func (fr *frame) use(r uint16, ip int) *Value {
	v := fr.readIn(fr.cur, r)
	if v == frameRes {
		v = fr.b.f.NewValue(fr.cur, OpLoadReg, RepTagged, ip)
		v.Aux = int64(r)
		fr.write(r, v)
	}
	return v
}

// state is the frame state before instruction ip: every live register's value.
func (fr *frame) state(ip int) *FrameState {
	if fr.stIP == ip && fr.st != nil {
		return fr.st
	}
	if fr.depth > 0 && slices.Contains(fr.fn.Forwards, int32(ip)) {
		panic(abortInline{"a guard where baseline code reads a forwarded value"})
	}
	regs := make([]*Value, fr.nregs)
	live := fr.live[ip]
	// A sloppy function's legacy arguments read its parameters from its frame: an inlined frame a
	// deoptimization builds holds them, live or not.
	params := 0
	if fr.depth > 0 && fr.fn.Proto.LegacyAccessors() {
		params = int(fr.fn.Proto.NumParams)
	}
	for r := 0; r < fr.nregs; r++ {
		if r < params || live.has(uint16(r)) {
			if v := fr.readIn(fr.cur, uint16(r)); v != frameRes {
				regs[r] = v
			}
		}
	}
	fr.b.stateCnt += fr.nregs
	if fr.b.stateCnt > fr.b.opt.MaxStateWords {
		panic(abortInline{"over the frame-state budget"})
	}
	fr.st = &FrameState{Fn: fr.fn, PC: ip, Regs: regs, This: fr.this, Callee: fr.callee, Outer: fr.outer, Meta: fr.meta}
	fr.stIP = ip
	return fr.st
}

// value helpers: the representation conversions an operand needs, appended to the current block.

func (fr *frame) val(op Op, rep Rep, ip int, args ...*Value) *Value {
	return fr.b.f.NewValue(fr.cur, op, rep, ip, args...)
}

func (fr *frame) guard(op Op, rep Rep, ip int, args ...*Value) *Value {
	v := fr.val(op, rep, ip, args...)
	v.State = fr.state(ip)
	return v
}

func (fr *frame) constI32(i int32, ip int) *Value {
	v := fr.val(OpConst, RepInt32, ip)
	v.Aux = int64(i)
	return v
}

func (fr *frame) constF64(f float64, ip int) *Value {
	v := fr.val(OpConst, RepFloat64, ip)
	v.Aux = int64(math.Float64bits(f))
	return v
}

func (fr *frame) constTagged(x value.Value, ip int) *Value {
	v := fr.val(OpConst, RepTagged, ip)
	v.AuxV = x
	return v
}

// taggedAt is v as a tagged value, boxed at the end of blk when it is not one.
func (fr *frame) taggedAt(blk *Block, v *Value) *Value {
	var op Op
	switch v.Rep {
	case RepTagged:
		return v
	case RepInt32:
		op = OpBoxI32
	case RepFloat64:
		op = OpBoxF64
	case RepBool:
		op = OpBoxBool
	}
	return fr.b.f.NewValueAtEnd(blk, op, RepTagged, int(blk.PC), v)
}

func (fr *frame) tagged(v *Value) *Value { return fr.taggedAt(fr.cur, v) }

// i32 is v as an int32, guarded at ip when it is not one already.
func (fr *frame) i32(v *Value, ip int) *Value {
	switch v.Rep {
	case RepInt32:
		return v
	case RepFloat64:
		return fr.guard(OpF64CheckI32, RepInt32, ip, v)
	case RepBool:
		return fr.guard(OpCheckI32, RepInt32, ip, fr.tagged(v)) // deopts: a bool is no Number
	}
	return fr.guard(OpCheckI32, RepInt32, ip, v)
}

// f64 is v as a float64, guarded at ip when it is not a number already.
func (fr *frame) f64(v *Value, ip int) *Value {
	switch v.Rep {
	case RepFloat64:
		return v
	case RepInt32:
		return fr.val(OpI32ToF64, RepFloat64, ip, v)
	case RepBool:
		return fr.guard(OpCheckF64, RepFloat64, ip, fr.tagged(v))
	}
	return fr.guard(OpCheckF64, RepFloat64, ip, v)
}

// toInt32 is ToInt32(v) for a bitwise operand: exact for an int32, modular for a number.
func (fr *frame) toInt32(v *Value, k KindSet, ip int) *Value {
	if v.Rep == RepInt32 || (v.Rep == RepTagged && k.Int32Only()) {
		return fr.i32(v, ip)
	}
	return fr.val(OpF64ToI32, RepInt32, ip, fr.f64(v, ip))
}

// cond is v as a bool for a branch.
func (fr *frame) cond(v *Value, ip int) *Value {
	if v.Rep == RepBool {
		return v
	}
	// Its state lets a back end run the kinds it does not test inline on baseline code.
	t := fr.val(OpTruthy, RepBool, ip, fr.tagged(v))
	t.State = fr.state(ip)
	return t
}

// numKind is the arithmetic an instruction's two operands take: 'i' int32, 'f' float64, 0 generic.
func (fr *frame) numKind(ip int, x, y *Value, kb, kc KindSet) byte {
	if kb == 0 && kc == 0 {
		// The site never ran (or no feedback): speculate only on operands already unboxed.
		switch {
		case x.Rep == RepInt32 && y.Rep == RepInt32:
			return 'i'
		case isNum(x.Rep) && isNum(y.Rep):
			return 'f'
		}
		return 0
	}
	switch {
	case kindNum(kb, x) == 'i' && kindNum(kc, y) == 'i':
		return 'i'
	case kindNum(kb, x) != 0 && kindNum(kc, y) != 0:
		return 'f'
	}
	return 0
}

func isNum(r Rep) bool { return r == RepInt32 || r == RepFloat64 }

func kindNum(k KindSet, v *Value) byte {
	switch {
	case v.Rep == RepInt32:
		return 'i'
	case v.Rep == RepFloat64:
		return 'f'
	case v.Rep == RepBool:
		return 0
	case k.Int32Only():
		return 'i'
	case k.NumberOnly():
		return 'f'
	}
	return 0
}

// operands is instruction ip's operand kinds: the site's feedback, or what the bytecode says
// (staticKinds) where the site has none.
func (fr *frame) operands(ip int) (KindSet, KindSet) {
	if fr.b.fb != nil {
		if kb, kc := fr.b.fb.Operands(fr.fn, ip); kb != 0 || kc != 0 {
			return kb, kc
		}
	}
	return fr.static[ip][0], fr.static[ip][1]
}

// fill builds the instructions of the block starting at ip.
func (fr *frame) fill(blk *Block, ip int) (why string) {
	blk.bst().filled = true
	if b := fr.b; !b.deadline.IsZero() {
		if b.ticks++; b.ticks&63 == 0 && time.Now().After(b.deadline) {
			panic(abortInline{"over the time budget"})
		}
	}
	for ; ; ip++ {
		if ip > int(blk.PC) && fr.leader[ip] {
			// Fell through into the next block.
			fr.cur.Kind = BlockPlain
			fr.edge(fr.cur, fr.blockFor(ip))
			return ""
		}
		done, w := fr.instr(ip)
		if w != "" {
			return w
		}
		if done {
			return ""
		}
	}
}

// unguarded reports whether instruction ip of the function's own frame is one Options.Generic names.
func (fr *frame) unguarded(ip int) bool {
	g := fr.b.opt.Generic
	return fr.depth == 0 && ip < len(g) && g[ip]
}

// genericOp reports whether op's instructions, which speculate on their operands, can be built as
// an OpGeneric instead (Options.Generic).
func genericOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpNeg, bytecode.OpBitNot, bytecode.OpToNum, bytecode.OpToNumeric, bytecode.OpInc, bytecode.OpGetProp, bytecode.OpSetProp,
		bytecode.OpCall, bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
		bytecode.OpEq, bytecode.OpNeq, bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpLt, bytecode.OpLte,
		bytecode.OpGt, bytecode.OpGte, bytecode.OpToPropertyKey, bytecode.OpGetGlobal, bytecode.OpGetGlobalLex,
		bytecode.OpMethodGuard, bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs,
		bytecode.OpMathSqrt, bytecode.OpMathRound, bytecode.OpMathMax, bytecode.OpMathMin, bytecode.OpPow,
		bytecode.OpGetIndex, bytecode.OpSetIndex, bytecode.OpNewObject, bytecode.OpDefineProp, bytecode.OpConstruct:
		return true
	}
	return false
}

// refused records why the function's own call was not built in: the last attempt's reason, else none.
func (fr *frame) refused(none string) {
	if fr.depth == 0 {
		fr.b.f.Refused = append(fr.b.f.Refused, cmp.Or(fr.b.why, none))
	}
}

// generic makes instruction ip an OpGeneric and updates the registers it writes.
func (fr *frame) generic(ip int, op bytecode.Op, a, b, c uint16) {
	if fr.depth > 0 && !(fr.frames && framable(op)) {
		panic(abortInline{"a safe point in an inlined body: " + op.String()})
	}
	g := fr.val(OpGeneric, RepNone, ip)
	g.Aux = int64(ip)
	g.State = fr.state(ip)
	fr.cur.bst().fresh = nil
	if fr.depth == 0 {
		fr.afterSafePoint(ip, op, a, b, c)
		return
	}
	// The pushed frame goes after the safe point: what the instruction wrote is read back now.
	fr.stIP = -1
	liveness.Effects(fr.fn.Art, fr.fn.Proto, ip, op, a, b, c, func(uint16) {}, func(r uint16) {
		if int(r) < fr.nregs {
			v := fr.val(OpReload, RepTagged, ip, g)
			v.Aux = int64(r)
			fr.write(r, v)
		}
	})
}

// framable reports whether instruction op of an inlined body can run on a frame pushed for it and
// popped after: one that keeps nothing in the frame past itself (no handler, iterator or
// suspension), constructs nothing, and whose written registers the effects model lists exactly.
func framable(op bytecode.Op) bool {
	switch op {
	case bytecode.OpPushHandler, bytecode.OpPopHandler, bytecode.OpConstruct:
		return false
	}
	return exactWrites(op)
}

// afterSafePoint updates the defs of the registers instruction (op, a, b, c) wrote: read back from
// their slots, all of them for an op whose writes the effects model does not list exactly.
func (fr *frame) afterSafePoint(ip int, op bytecode.Op, a, b, c uint16) {
	fr.stIP = -1
	if !exactWrites(op) {
		d := fr.cur.bst().defs
		for r := range d {
			d[r] = frameRes
		}
		return
	}
	liveness.Effects(fr.fn.Art, fr.fn.Proto, ip, op, a, b, c, func(uint16) {}, func(r uint16) {
		if int(r) < fr.nregs {
			fr.write(r, frameRes)
		}
	})
}

// instr builds instruction ip. done reports that it ended the block.
func (fr *frame) instr(ip int) (done bool, why string) {
	op, a, b, c := fr.fn.Instr(ip)
	if isJump(op) && fr.fn.Target(ip) <= ip {
		fr.poll(ip)
	}
	if fr.unguarded(ip) && genericOp(op) {
		fr.generic(ip, op, a, b, c)
		return false, ""
	}
	switch op {
	case bytecode.OpNop:
	case bytecode.OpMov:
		fr.write(a, fr.use(b, ip))
	case bytecode.OpLoadUndef:
		fr.write(a, fr.constTagged(value.Undefined, ip))
	case bytecode.OpLoadSmallInt:
		fr.write(a, fr.constI32(int32(int16(b)), ip))
	case bytecode.OpLoadConst, bytecode.OpLoadWideConst:
		var k value.Value
		var at int64
		if op == bytecode.OpLoadWideConst {
			w := int(b) | int(c)<<16
			k, at = fr.fn.Art.WideConstants[w], int64(fr.fn.Art.WideConstBase()+w)
		} else {
			k, at = fr.fn.Art.Constants[b], int64(b)
		}
		switch k.Kind {
		case value.KindNumber:
			x := math.Float64frombits(k.Payload)
			if i := int32(x); float64(i) == x && (i != 0 || !math.Signbit(x)) {
				fr.write(a, fr.constI32(i, ip))
			} else {
				fr.write(a, fr.constF64(x, ip))
			}
		case value.KindBool, value.KindUndefined, value.KindNull:
			fr.write(a, fr.constTagged(k, ip))
		default:
			if fr.fn.Art != fr.b.f.Fn.Art {
				panic(abortInline{"a constant of another module"})
			}
			v := fr.val(OpLoadConst, RepTagged, ip)
			v.Aux = at
			fr.write(a, v)
		}
	case bytecode.OpLoadTDZ:
		fr.write(a, fr.constTagged(value.Missing(0), ip))
	case bytecode.OpCheckTDZ:
		// Only a tagged value can be the dead zone's sentinel: the check runs generically on one
		// that is not a known constant.
		if x := fr.use(a, ip); x.Rep == RepTagged && (x.Op != OpConst || x.AuxV.Kind == value.KindMissing) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpGetBox:
		fr.write(a, fr.guard(OpCheckInit, RepTagged, ip, fr.val(OpLoadBox, RepTagged, ip, fr.tagged(fr.use(b, ip)))))
	case bytecode.OpSetBox:
		fr.val(OpStoreBox, RepNone, ip, fr.tagged(fr.use(a, ip)), fr.tagged(fr.use(b, ip))).State = fr.state(ip)
	case bytecode.OpGetUpval:
		fr.write(a, fr.guard(OpCheckInit, RepTagged, ip, fr.val(OpLoadBox, RepTagged, ip, fr.upvalBox(b, ip))))
	case bytecode.OpSetUpval:
		bx := fr.upvalBox(a, ip)
		fr.guard(OpCheckInit, RepTagged, ip, fr.val(OpLoadBox, RepTagged, ip, bx))
		fr.val(OpStoreBox, RepNone, ip, bx, fr.tagged(fr.use(b, ip))).State = fr.state(ip)
	case bytecode.OpLoadFuncObj:
		fr.write(a, fr.funcObj(ip))
	case bytecode.OpLoadUpvals:
		// No array kept: the second tier reads upvalues through the function, and baseline code it
		// leaves for reads them that way too.
		fr.write(a, fr.constTagged(value.Number(0), ip))
	case bytecode.OpLoadThis:
		if fr.fn.Proto.DerivedCtor {
			fr.generic(ip, op, a, b, c)
		} else if fr.this != nil {
			fr.write(a, fr.this)
		} else {
			fr.write(a, fr.val(OpThis, RepTagged, ip))
		}
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod:
		x, y := fr.use(b, ip), fr.use(c, ip)
		kb, kc := fr.operands(ip)
		switch nk := fr.numKind(ip, x, y, kb, kc); {
		case nk == 'i' && (op == bytecode.OpAdd || op == bytecode.OpSub || op == bytecode.OpMul || op == bytecode.OpMod):
			xi, yi := fr.i32(x, ip), fr.i32(y, ip)
			fr.write(a, fr.guard(bcNumOps[op][0], RepInt32, ip, xi, yi))
		case nk != 0:
			xf, yf := fr.f64(x, ip), fr.f64(y, ip)
			fr.write(a, fr.val(bcNumOps[op][1], RepFloat64, ip, xf, yf))
		default:
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr:
		x, y := fr.use(b, ip), fr.use(c, ip)
		kb, kc := fr.operands(ip)
		if fr.numKind(ip, x, y, kb, kc) == 0 {
			fr.generic(ip, op, a, b, c)
			break
		}
		xi, yi := fr.toInt32(x, kb, ip), fr.toInt32(y, kc, ip)
		if op == bytecode.OpUShr {
			fr.write(a, fr.val(OpShrUF64, RepFloat64, ip, xi, yi))
			break
		}
		fr.write(a, fr.val(bcNumOps[op][0], RepInt32, ip, xi, yi))
	case bytecode.OpToPropertyKey:
		// Only an object runs code to become a key: a number or a constant is its own.
		x := fr.use(b, ip)
		kb, _ := fr.operands(ip)
		switch {
		case x.Op == OpConst || x.Op == OpLoadConst:
			fr.write(a, x)
		case kindNum(kb, x) == 'i':
			fr.write(a, fr.i32(x, ip))
		case kindNum(kb, x) == 'f':
			fr.write(a, fr.f64(x, ip))
		default:
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpNeg, bytecode.OpBitNot, bytecode.OpToNum, bytecode.OpToNumeric:
		x := fr.use(b, ip)
		kb, _ := fr.operands(ip)
		nk := kindNum(kb, x)
		if kb == 0 && !isNum(x.Rep) {
			nk = 0
		}
		switch {
		case nk == 0:
			fr.generic(ip, op, a, b, c)
		case op == bytecode.OpBitNot:
			fr.write(a, fr.val(OpNotI32, RepInt32, ip, fr.toInt32(x, kb, ip)))
		case op == bytecode.OpNeg && nk == 'i':
			fr.write(a, fr.guard(OpNegI32, RepInt32, ip, fr.i32(x, ip)))
		case op == bytecode.OpNeg:
			fr.write(a, fr.val(OpNegF64, RepFloat64, ip, fr.f64(x, ip)))
		case nk == 'i':
			fr.write(a, fr.i32(x, ip))
		default:
			fr.write(a, fr.f64(x, ip))
		}
	case bytecode.OpInc:
		x := fr.use(b, ip)
		kb, _ := fr.operands(ip)
		nk := kindNum(kb, x)
		if kb == 0 && !isNum(x.Rep) {
			nk = 0
		}
		switch nk {
		case 'i':
			one := fr.constI32(1, ip)
			fr.write(a, fr.guard(incOps[c&1][0], RepInt32, ip, fr.i32(x, ip), one))
		case 'f':
			one := fr.constF64(1, ip)
			fr.write(a, fr.val(incOps[c&1][1], RepFloat64, ip, fr.f64(x, ip), one))
		default:
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpEq, bytecode.OpNeq:
		x, y := fr.use(b, ip), fr.use(c, ip)
		kb, kc := fr.operands(ip)
		if v := fr.compare(op, x, y, kb, kc, ip); v != nil {
			fr.write(a, v)
		} else {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpStrictEq, bytecode.OpStrictNeq:
		x, y := fr.use(b, ip), fr.use(c, ip)
		v := fr.strictEq(x, y, ip)
		if op == bytecode.OpStrictNeq {
			v = fr.val(OpNot, RepBool, ip, v)
		}
		fr.write(a, v)
	case bytecode.OpNot:
		fr.write(a, fr.val(OpNot, RepBool, ip, fr.cond(fr.use(b, ip), ip)))
	case bytecode.OpTypeofIs:
		// typeof is a function of the kind word: the test is a kind set.
		var mask int64
		for k := range 64 {
			if value.TypeofNameForKind(uint64(k)) == fr.fn.Art.Strings[c] {
				mask |= 1 << k
			}
		}
		v := fr.val(OpKindIs, RepBool, ip, fr.tagged(fr.use(b, ip)))
		v.Aux = mask
		fr.write(a, v)
	case bytecode.OpNullishTest:
		v := fr.val(OpKindIs, RepBool, ip, fr.tagged(fr.use(b, ip)))
		v.Aux = int64(c)
		fr.write(a, v)
	case bytecode.OpJump:
		fr.cur.Kind = BlockPlain
		fr.edge(fr.cur, fr.blockFor(fr.fn.Target(ip)))
		return true, ""
	case bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		if fr.proven != nil && fr.proven[ip] {
			fr.cur.Kind = BlockPlain
			fr.edge(fr.cur, fr.blockFor(fr.fn.Target(ip)))
			return true, ""
		}
		// jumped is true when the instruction takes its target.
		var jumped *Value
		switch op {
		case bytecode.OpJumpIfTrue:
			jumped = fr.cond(fr.use(b, ip), ip)
		case bytecode.OpJumpIfFalse:
			jumped = fr.val(OpNot, RepBool, ip, fr.cond(fr.use(b, ip), ip))
		case bytecode.OpJumpIfNotNullish:
			jumped = fr.val(OpNot, RepBool, ip, fr.val(OpIsNullish, RepBool, ip, fr.tagged(fr.use(b, ip))))
		case bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
			x, y := fr.use(b, ip), fr.use(c, ip)
			jumped = fr.strictEq(x, y, ip)
			if op == bytecode.OpJumpIfStrictNeq {
				jumped = fr.val(OpNot, RepBool, ip, jumped)
			}
		default:
			var v *Value
			if !fr.unguarded(ip) {
				kb, kc := fr.operands(ip)
				v = fr.compare(bytecode.FusedRelOp(op), fr.use(b, ip), fr.use(c, ip), kb, kc, ip)
			}
			if v != nil {
				jumped = fr.val(OpNot, RepBool, ip, v)
			} else {
				if fr.depth > 0 {
					panic(abortInline{"a safe point in an inlined body"})
				}
				jumped = fr.val(OpGenericTest, RepBool, ip)
				jumped.Aux = int64(ip)
				jumped.State = fr.state(ip)
				fr.cur.bst().fresh = nil
				fr.stIP = -1
			}
		}
		fr.cur.Kind = BlockIf
		fr.cur.Control = jumped
		from := fr.cur
		fr.edge(from, fr.blockFor(fr.fn.Target(ip)))
		fr.edge(from, fr.blockFor(ip+1))
		return true, ""
	case bytecode.OpReturn:
		if fr.inner[ip] >= 0 {
			// A return inside a try region runs the finally blocks and drops the handlers: baseline
			// code makes it.
			fr.cur.Kind = BlockDeopt
			fr.cur.State = fr.state(ip)
			if fr.depth > 0 {
				panic(abortInline{"a return inside a try"})
			}
			return true, ""
		}
		if fr.fn.Proto.DerivedCtor {
			// A derived constructor's return gives its bound this for undefined and throws for any
			// other value not an object: baseline code makes it.
			fr.cur.Kind = BlockDeopt
			fr.cur.State = fr.state(ip)
			if fr.depth > 0 {
				panic(abortInline{"a derived constructor's return"})
			}
			return true, ""
		}
		v := fr.use(a, ip)
		if fr.depth > 0 {
			fr.rets = append(fr.rets, retEdge{fr.cur, v})
			fr.cur.Kind = BlockPlain
			return true, ""
		}
		fr.cur.Kind = BlockReturn
		fr.cur.Control = fr.tagged(v)
		fr.cur.State = fr.state(ip)
		return true, ""
	case bytecode.OpThrow:
		fr.generic(ip, op, a, b, c)
		fr.cur.Kind = BlockThrow
		return true, ""
	case bytecode.OpCall:
		fr.b.why = ""
		if fr.builtinCall(ip, a, b, c) || fr.inlineCall(ip, a, b, c) || fr.targetCall(ip, a, b, c) {
			return false, ""
		}
		fr.refused("no one callee on record")
		fr.generic(ip, op, a, b, c)
	case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
		if !fr.loadGlobal(ip, a, b) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpMethodGuard:
		if fr.proven != nil && fr.proven[ip+1] {
			row := bytecode.MethodGuardRows()[c]
			bi, _ := fr.builtin(row.Holder, row.Method)
			fr.write(a, fr.checkBuiltin(ip, fr.use(b, ip), bi))
		} else {
			// Unproven, as the baseline code answers: the property read after it runs.
			fr.write(a, fr.constTagged(value.Undefined, ip))
		}
	case bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs, bytecode.OpMathSqrt,
		bytecode.OpMathRound, bytecode.OpMathMax, bytecode.OpMathMin:
		if !fr.mathFold(ip, op, a, b) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpPow:
		if !fr.power(ip, a, fr.use(b, ip), fr.use(c, ip)) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpGetProp:
		if !fr.getAccessor(ip, a, b, c) && !fr.builtinRead(ip, a, b, c) && !fr.getLength(ip, a, b, c) && !fr.getShaped(ip, a, b, c) && !fr.getOwn(ip, a, b, c) &&
			!fr.getProto(ip, a, b, c) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpGetIndex:
		if !fr.getElem(ip, a, b, c) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpSetIndex:
		if !fr.setElem(ip, a, b, c) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpSetProp:
		if !fr.setAccessor(ip, a, b, c) && !fr.appendProp(ip, resolve(fr.use(a, ip)), b, c, true) &&
			!fr.setShaped(ip, a, b, c) && !fr.setOwn(ip, a, b, c) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpDefineProp:
		if !fr.appendProp(ip, resolve(fr.use(a, ip)), b, c, false) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpNewObject:
		if !fr.newLiteral(ip, a, b) {
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpConstruct:
		fr.b.why = ""
		if !fr.inlineConstruct(ip, a, b, c) {
			fr.refused("no one constructor on record")
			fr.generic(ip, op, a, b, c)
		}
	case bytecode.OpPushHandler, bytecode.OpPopHandler:
		fr.generic(ip, op, a, b, c)
	default:
		if op.HasTarget() {
			return true, "a branch the builder does not model"
		}
		if !liveness.Effects(fr.fn.Art, fr.fn.Proto, ip, op, a, b, c, func(uint16) {}, func(uint16) {}) {
			return true, fmt.Sprintf("%s has no register model", op)
		}
		fr.generic(ip, op, a, b, c)
	}
	return false, ""
}

// getOwn builds property read ip (a = b.<constant c>) as an own data property's load from the plain
// receiver at the direct entries its feedback names (PropFeedback), each guard deopting to the read.
// It reports whether it did: not for a site with no such feedback or a receiver that is no tagged
// value.
func (fr *frame) getOwn(ip int, a, b, c uint16) bool {
	pf, ok := fr.b.fb.(PropFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return false
	}
	own, own2, ok := pf.Prop(fr.fn, ip)
	if !ok || own < 0 || own >= value.DirectProps+value.ExtProps || own >= value.DirectProps && own2 >= 0 || own2 >= value.DirectProps || own2 == own {
		return false
	}
	recv := fr.use(b, ip)
	if recv.Rep != RepTagged {
		return false
	}
	obj := fr.guard(OpCheckPlain, RepTagged, ip, recv)
	ld := fr.guard(OpLoadField, RepTagged, ip, obj)
	ld.Aux = PropAux(c, own, own2)
	fr.write(a, ld)
	return true
}

// shaped is the plain receiver in register r of property access ip, its shape checked against its
// feedback's (PropFeedback.Shaped), and the direct entry the name is at; ok false when the site has
// no such feedback, an entry from limit on, or the register holds no tagged value.
func (fr *frame) shaped(ip int, r uint16, limit int) (obj *Value, own int, ok bool) {
	pf, ok := fr.b.fb.(PropFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return nil, 0, false
	}
	at, shape, own, ok := pf.Shaped(fr.fn, ip)
	if !ok || own < 0 || own >= limit {
		return nil, 0, false
	}
	recv := fr.use(r, ip)
	if recv.Rep != RepTagged {
		return nil, 0, false
	}
	obj = fr.guard(OpCheckPlain, RepTagged, ip, recv)
	check := fr.guard(OpCheckShape, RepNone, ip, obj)
	check.Aux = int64(shape)
	check.AuxV = value.Value{Payload: uint64(at)}
	return obj, own, true
}

// getShaped builds property read ip (a = b.<constant c>) as a load from the entry the receiver's
// shape places the name at (fr.shaped). It reports whether it did.
func (fr *frame) getShaped(ip int, a, b, c uint16) bool {
	obj, own, ok := fr.shaped(ip, b, value.DirectProps+value.ExtProps)
	if !ok {
		return false
	}
	ld := fr.val(OpLoadSlot, RepTagged, ip, obj)
	ld.Aux = int64(own)
	fr.write(a, ld)
	return true
}

// setShaped builds property write ip (a.<constant b> = c) as a store into the entry the receiver's
// shape places the name at (fr.shaped), its guard deopting to the write. It reports whether it did.
func (fr *frame) setShaped(ip int, a, b, c uint16) bool {
	obj, own, ok := fr.shaped(ip, a, value.DirectProps)
	if !ok {
		return false
	}
	st := fr.guard(OpStoreSlot, RepNone, ip, obj, fr.tagged(fr.use(c, ip)))
	st.Aux = PropAux(b, own, -1)
	return true
}

// getProto builds property read ip (a = b.<constant c>) as a load from the prototype the receiver's
// shape proves it has and lacks the name in (PropFeedback.Proto), each guard deopting to the read. It
// reports whether it did.
func (fr *frame) getProto(ip int, a, b, c uint16) bool {
	pf, ok := fr.b.fb.(PropFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return false
	}
	at, own, ok := pf.Proto(fr.fn, ip)
	if !ok || own < 0 || own >= value.DirectProps {
		return false
	}
	recv := fr.use(b, ip)
	if recv.Rep != RepTagged {
		return false
	}
	obj := fr.guard(OpCheckPlain, RepTagged, ip, recv)
	ld := fr.guard(OpLoadProto, RepTagged, ip, obj)
	ld.Aux = PropAux(c, own, -1)
	ld.AuxV = value.Value{Payload: uint64(at)}
	fr.write(a, ld)
	return true
}

// setOwn builds property write ip (a.<constant b> = c) as a store into the own data property of the
// plain receiver at the direct entry its feedback names (PropFeedback), the guards deopting to the
// write. It reports whether it did: not for a site with no such feedback or a receiver that is no
// tagged value.
func (fr *frame) setOwn(ip int, a, b, c uint16) bool {
	pf, ok := fr.b.fb.(PropFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return false
	}
	own, _, ok := pf.Prop(fr.fn, ip)
	if !ok || own < 0 || own >= value.DirectProps {
		return false
	}
	recv := fr.use(a, ip)
	if recv.Rep != RepTagged {
		return false
	}
	obj := fr.guard(OpCheckPlain, RepTagged, ip, recv)
	st := fr.guard(OpStoreField, RepNone, ip, obj, fr.tagged(fr.use(c, ip)))
	st.Aux = PropAux(b, own, -1)
	return true
}

// poll is a back edge's check at jump instruction ip. An inlined body with a loop is built in only
// where the back end can push its frames (Options.Frames).
func (fr *frame) poll(ip int) {
	if fr.depth > 0 && !fr.b.opt.Frames {
		panic(abortInline{"a loop in an inlined body"})
	}
	p := fr.val(OpPoll, RepNone, ip)
	p.State = fr.state(ip)
	fr.cur.bst().fresh = nil
	fr.stIP = -1
}

// funcObj is the frame's running function value.
func (fr *frame) funcObj(ip int) *Value {
	if fr.callee != nil {
		return fr.callee
	}
	return fr.val(OpFuncObj, RepTagged, ip)
}

// upvalBox is the box of the running closure's upvalue i.
func (fr *frame) upvalBox(i uint16, ip int) *Value {
	v := fr.val(OpUpvalBox, RepTagged, ip, fr.funcObj(ip))
	v.Aux = int64(i)
	return v
}

// compare is a relational or loose-equality compare of two numbers, or nil when the operands are
// not known numbers.
func (fr *frame) compare(op bytecode.Op, x, y *Value, kb, kc KindSet, ip int) *Value {
	nk := fr.numKind(ip, x, y, kb, kc)
	if nk == 0 {
		return nil
	}
	if nk == 'i' {
		xi, yi := fr.i32(x, ip), fr.i32(y, ip)
		return fr.val(bcNumOps[op][0], RepBool, ip, xi, yi)
	}
	xf, yf := fr.f64(x, ip), fr.f64(y, ip)
	return fr.val(bcNumOps[op][1], RepBool, ip, xf, yf)
}

// strictEq is x === y: on the integers or the doubles when both operands are numbers (unboxed, or
// numbers by the site's feedback), else on the tagged values.
func (fr *frame) strictEq(x, y *Value, ip int) *Value {
	kb, kc := fr.operands(ip)
	switch fr.numKind(ip, x, y, kb, kc) {
	case 'i':
		return fr.val(OpEqI32, RepBool, ip, fr.i32(x, ip), fr.i32(y, ip))
	case 'f':
		return fr.val(OpEqF64, RepBool, ip, fr.f64(x, ip), fr.f64(y, ip))
	}
	// Its state lets a back end run what it does not compare inline on baseline code.
	v := fr.val(OpStrictEq, RepBool, ip, fr.tagged(x), fr.tagged(y))
	v.State = fr.state(ip)
	return v
}

// bcNumOps is a bytecode arithmetic, bitwise or compare op's int32 and float64 IR ops.
var bcNumOps = map[bytecode.Op][2]Op{
	bytecode.OpAdd: {OpAddI32, OpAddF64}, bytecode.OpSub: {OpSubI32, OpSubF64}, bytecode.OpMul: {OpMulI32, OpMulF64},
	bytecode.OpDiv: {OpInvalid, OpDivF64}, bytecode.OpMod: {OpModI32, OpModF64},
	bytecode.OpBitAnd: {OpAndI32}, bytecode.OpBitOr: {OpOrI32}, bytecode.OpBitXor: {OpXorI32},
	bytecode.OpShl: {OpShlI32}, bytecode.OpShr: {OpSarI32},
	bytecode.OpLt: {OpLtI32, OpLtF64}, bytecode.OpLte: {OpLeI32, OpLeF64}, bytecode.OpGt: {OpGtI32, OpGtF64},
	bytecode.OpGte: {OpGeI32, OpGeF64}, bytecode.OpEq: {OpEqI32, OpEqF64}, bytecode.OpNeq: {OpNeI32, OpNeF64},
}

// incOps is an increment's (C=0) or decrement's (C=1) int32 and float64 IR ops.
var incOps = [2][2]Op{{OpAddI32, OpAddF64}, {OpSubI32, OpSubF64}}

// exactWrites reports whether the effects model lists every register op can write: the ops with
// one destination register, or none.
func exactWrites(op bytecode.Op) bool {
	switch op {
	case bytecode.OpLoadConst, bytecode.OpLoadWideConst, bytecode.OpGetGlobal, bytecode.OpSetGlobal, bytecode.OpGetGlobalLex,
		bytecode.OpSetGlobalLex, bytecode.OpToString, bytecode.OpToNumeric, bytecode.OpInc, bytecode.OpToPropertyKey,
		bytecode.OpNeg, bytecode.OpNot, bytecode.OpBitNot, bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul,
		bytecode.OpDiv, bytecode.OpMod, bytecode.OpPow, bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor,
		bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr, bytecode.OpToNum, bytecode.OpTypeof, bytecode.OpEq,
		bytecode.OpNeq, bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpNewObject,
		bytecode.OpGetProp, bytecode.OpSetProp, bytecode.OpCall, bytecode.OpMakeFunc, bytecode.OpLoadThis,
		bytecode.OpNewArray, bytecode.OpGetIndex, bytecode.OpSetIndex, bytecode.OpSpread, bytecode.OpInstanceof,
		bytecode.OpDeleteProp, bytecode.OpDeleteIndex, bytecode.OpIn,
		bytecode.OpCheckCoercible, bytecode.OpBoxLocal, bytecode.OpGetBox, bytecode.OpSetBox, bytecode.OpMakeClosure,
		bytecode.OpGetUpval, bytecode.OpSetUpval, bytecode.OpLoadFuncObj, bytecode.OpLoadTDZ, bytecode.OpCheckTDZ,
		bytecode.OpConcatTemplate, bytecode.OpTypeofIs, bytecode.OpConstruct, bytecode.OpAppendElem,
		bytecode.OpDefineProp, bytecode.OpDefineIndex, bytecode.OpArrayPush, bytecode.OpIsArray,
		bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN, bytecode.OpNewCtx, bytecode.OpGetCtx,
		bytecode.OpSetCtx, bytecode.OpLoadClosureCtx, bytecode.OpLoadUpvals, bytecode.OpThrow, bytecode.OpThrowTypeError,
		bytecode.OpThrowReferenceError, bytecode.OpTemplateObject, bytecode.OpPushHandler, bytecode.OpPopHandler,
		bytecode.OpMethodGuard, bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs,
		bytecode.OpMathSqrt, bytecode.OpMathRound, bytecode.OpMathMax, bytecode.OpMathMin:
		return true
	}
	return false
}

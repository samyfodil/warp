package compiler

import (
	"sort"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
)

// The GENERAL INLINER: an ordinary call site `f(args)` or `o.m(args)` whose callee is, by a static
// bet, a small known function compiles that function's body in place of the call, behind an identity
// guard on the callee value the call itself reads:
//
//	[this, fn, args...]                      <- the ordinary call frame, evaluated exactly as for the call
//	if FuncIs(fn, L1) [&& typeof this === "object"] { <L1's body> } else
//	if FuncIs(fn, L2) ...                    { <L2's body> } else
//	                                         { the call }
//
// It generalizes the closure splice (closuresplice.go) from "a local that holds a closure of a known
// FuncProto" to any callee value a bet can name:
//
//   - a local, an upvalue or a global bound to a function (closureBet in the binding's own function; a
//     script-level function declaration for a global);
//   - a METHOD: `o.m(args)` bets on every FuncProto the program stored under the static name m before
//     this call site compiled -- an object literal's `m: function(){}` / `m(){}` / `m: f` (f a declared
//     function), an assignment `X.m = function(){}` (`P.prototype.m = ...`), a class's `m(){}` --
//     up to inlineMaxCandidates of them, each behind its own guard (a polymorphic site);
//   - a call inside an inlined body, with the same bets, down to inlineMaxDepth.
//
// SOUNDNESS is the closure splice's argument, extended in three places:
//
//   - The guard is OpFuncIs on the value the call would have invoked, read by the call's own code (the
//     member read is the ordinary OpGetProp, its IC and method guard intact). Every closure of L runs
//     L's code; the body reaches each free variable through the callee's OWN upvalue box
//     (OpClosureUpvalBox), and a name L resolved as a global must resolve as a global here too. A bet
//     that is wrong -- the method was replaced, the variable reassigned, a different object -- fails
//     its guard and takes the call, byte for byte the ordinary call.
//   - `this` is the receiver register, which the frame already holds (undefined for a plain call).
//     That is OrdinaryCallBindThis exactly for a STRICT callee; for a sloppy one it is exact only when
//     the receiver is an object, so a sloppy body that reads `this` is inlined only at a method call
//     and behind a second guard, `typeof receiver === "object"` (a method read has already thrown on a
//     null/undefined receiver). An arrow's `this` is lexical: an arrow that reads it is refused.
//   - Strictness is a runtime property of the RUNNING function (a [[Set]] that fails, a write to an
//     undeclared global, a delete), and the inlined body runs as the caller. So a callee whose
//     strictness differs from the caller's is inlined only when its body does none of those things:
//     no write through a member, no write to a name it does not bind, no delete.
//
// What it REFUSES: generators, async functions, class constructors and anything using arguments /
// new.target / super / a direct eval (the call is not "run the body"); a self-named function
// expression; a callee on the inline stack (recursion: the inner call stays a call); a body with a
// nested function or class, a let/const/catch binding, a for-in/for-of, a switch or a labeled
// statement, a tagged template, a private name, a regexp literal, or an object/array literal the
// callee's own scalar replacement would delete (the SRA trade, funcdecl_splice.go's
// literalSpliceRefused); a body that mentions `caller` or `arguments`; and a
// body that makes a call unless both it and the caller are strict. That last one is the legacy
// Function.prototype.caller: a sloppy function a real call reaches from the inlined body would see the
// CALLER's function as its caller, where the real call shows the callee -- or, for a strict callee,
// null -- and both are exact only when nothing sloppy is involved.
//
// A `return` inside a try of the body crosses the try's handlers (running a finally) to the join
// point, which is a break target (spliceBodyOpts); exceptions thrown by the body propagate to the
// caller's handlers exactly as the call's would. The body is compiled with the caller's frame, so the
// inlined locals are ordinary registers: the GC maps and deopt state at every exit name them like any
// other register.
//
// THE BUDGET. Each inlined body costs code in the caller and frame slots in every activation of the
// caller (TestHostChargeKeepsTheRecursionCeiling, TestRegCompactRecursionCeiling), and compile time.
// Four named constants bound it; only call sites inside a loop inline (a call that runs once buys
// nothing for the size it adds, and hides the callee's own lowering).
const (
	// inlineMaxCalleeInstrs caps the callee's own bytecode, in instructions.
	inlineMaxCalleeInstrs = 48
	// inlineMaxFuncInstrs caps the callee bytecode one function takes in, summed over every inlined
	// body (nested ones included).
	inlineMaxFuncInstrs = 384
	// inlineMaxDepth caps nesting: a call inside an inlined body inlines only this many levels deep.
	inlineMaxDepth = 3
	// inlineMaxCandidates caps the guarded bodies at one polymorphic method site.
	inlineMaxCandidates = 4
	// inlinePropBets caps how many FuncProtos are remembered per property name.
	inlinePropBets = 8
)

var enableInline = true

// SetInlineForTest is the ablation knob (ZZ_KNOB=inline).
func SetInlineForTest(v bool) (restore func()) {
	old := enableInline
	enableInline = v
	return func() { enableInline = old }
}

// inlineSource is a compiled FuncProto's source as the inliner needs it.
type inlineSource struct {
	fn *ast.FuncLit // Params, Rest, Body; Name = its self-binding name; IsArrow
	// upBet is, for each upvalue that names a function declared at the top of the defining function,
	// that declaration's FuncProto: the bet for a call of the upvalue inside the inlined body.
	upBet map[string]int32
}

// recordInlineSource is called at the end of compileFunc for FuncProto idx.
func (c *compiler) recordInlineSource(idx int, fc *funcCompiler, params []ast.Param, rest string, body []ast.Stmt, selfName string) {
	src := &inlineSource{fn: &ast.FuncLit{Params: params, Rest: rest, Body: body, Name: selfName, IsArrow: fc.isArrow}}
	if p := fc.parent; p != nil {
		for _, u := range fc.upvals {
			if d := p.declFuncs[u.name]; d != nil {
				if slot, ok := p.locals[u.name]; ok && slot == d.slot {
					if src.upBet == nil {
						src.upBet = map[string]int32{}
					}
					src.upBet[u.name] = int32(d.idx)
				}
			}
		}
	}
	if c.inlineSrcs == nil {
		c.inlineSrcs = map[int]*inlineSource{}
	}
	c.inlineSrcs[idx] = src
}

// noteGlobalFunc records a script-level function declaration (a global binding); a second one of the
// same name leaves no bet.
func (c *compiler) noteGlobalFunc(name string, idx int) {
	if c.globalFuncs == nil {
		c.globalFuncs = map[string]int32{}
	}
	if _, dup := c.globalFuncs[name]; dup {
		c.globalFuncs[name] = -1
		return
	}
	c.globalFuncs[name] = int32(idx)
}

// notePropFunc records the function a static property named key is given, when the value is a
// function literal or the name of a function declared at this function's top level.
func (fc *funcCompiler) notePropFunc(key string, v ast.Expr) {
	switch x := v.(type) {
	case *ast.FuncLit:
		if idx, ok := fc.c.litProto[x]; ok {
			fc.c.notePropProto(key, idx)
		}
	case *ast.Ident:
		if d := fc.declFuncs[x.Name]; d != nil {
			if slot, ok := fc.locals[x.Name]; ok && slot == d.slot {
				fc.c.notePropProto(key, d.idx)
			}
		}
	}
}

// notePropProto records FuncProto idx as a bet for method calls named key.
func (c *compiler) notePropProto(key string, idx int) {
	if c.propFuncs == nil {
		c.propFuncs = map[string][]int{}
	}
	l := c.propFuncs[key]
	for _, x := range l {
		if x == idx {
			return
		}
	}
	if len(l) < inlinePropBets {
		c.propFuncs[key] = append(l, idx)
	}
}

// inlineCand is one guarded body at a site.
type inlineCand struct {
	si      *spliceInfo
	idx     uint16
	ups     []closureUp
	bets    map[string]int32
	objThis bool // a sloppy body reading `this`: also guard typeof receiver === "object"
	instrs  int
	lex     []string // the body's let/const names, one slot each for the whole body (inlineLexicals)
}

// inlinePlan is one call site's inline: the member callee (nil for a plain call) and its candidates.
type inlinePlan struct {
	member *ast.MemberExpr
	cands  []inlineCand
}

// inLoop reports whether a loop encloses the current point (fc.loops also holds switch contexts).
func (fc *funcCompiler) inLoop() bool {
	for _, l := range fc.loops {
		if l.isLoop {
			return true
		}
	}
	return false
}

// inlinePlanFor returns the plan for call n, or nil.
func (fc *funcCompiler) inlinePlanFor(n *ast.CallExpr) *inlinePlan {
	if !enableInline || n.Optional || hasSpreadArg(n.Args) || len(n.Args) > maxOperand ||
		len(fc.withScopes) > 0 || fc.envRole != bytecode.EnvNone || len(fc.inlineStack) >= inlineMaxDepth ||
		fc.inlinedInstrs >= inlineMaxFuncInstrs || !fc.inLoop() {
		return nil
	}
	var bets []int
	var member *ast.MemberExpr
	switch cal := n.Callee.(type) {
	case *ast.Ident:
		if cal.Name == "eval" {
			return nil
		}
		bets = fc.identBets(cal.Name)
	case *ast.MemberExpr:
		if cal.Computed || cal.Optional {
			return nil
		}
		member = cal
		bets = fc.c.propFuncs[cal.Key]
	default:
		return nil
	}
	var plan *inlinePlan
	budget := inlineMaxFuncInstrs - fc.inlinedInstrs
	for _, idx := range bets {
		if plan != nil && len(plan.cands) >= inlineMaxCandidates {
			break
		}
		c, ok := fc.inlineCandidate(idx, member != nil)
		if !ok || c.instrs > budget {
			continue
		}
		budget -= c.instrs
		if plan == nil {
			plan = &inlinePlan{member: member}
		}
		plan.cands = append(plan.cands, c)
	}
	return plan
}

// identBets names the FuncProto a call of the identifier name is expected to reach: through the
// binding's own function (closureBet, or what an inlined body's binding was bound with), or a
// script-level function declaration for a global.
func (fc *funcCompiler) identBets(name string) []int {
	one := func(b int32) []int {
		if b < 0 {
			return nil
		}
		return []int{int(b)}
	}
	for f := fc; f != nil; f = f.parent {
		if len(f.withScopes) > 0 || f.envRole != bytecode.EnvNone {
			return nil
		}
		if _, ok := f.locals[name]; ok {
			if b, bound := f.inlineBound[name]; bound {
				return one(b)
			}
			if _, idx, ok := f.closureBet(name); ok {
				return []int{idx}
			}
			return nil
		}
	}
	if b, ok := fc.c.globalFuncs[name]; ok && fc.resolvesGlobal(name) {
		return one(b)
	}
	return nil
}

// inlineCandidate decides whether FuncProto idx can be inlined here, and how.
func (fc *funcCompiler) inlineCandidate(idx int, isMember bool) (inlineCand, bool) {
	c := fc.c
	src, info := c.inlineSrcs[idx], c.closureInfos[idx]
	if src == nil || info == nil || !info.plain || info.badUp || idx >= len(c.funcs) || idx > maxOperand { // OpFuncIs names it by an operand
		return inlineCand{}, false
	}
	fe := &c.funcs[idx]
	if fe.isGenerator || fe.isAsync || fe.classCtor || fe.derivedCtor || fe.fieldInit != 0 || fe.usesSuper ||
		fe.usesNewTarget || fe.usesArguments || fe.envRole != bytecode.EnvNone || fe.selfName != "" {
		return inlineCand{}, false
	}
	for _, s := range fc.inlineStack {
		if s == idx {
			return inlineCand{}, false // recursion: the inner call stays a call
		}
	}
	instrs := calleeInstrs(fe.code)
	if instrs > inlineMaxCalleeInstrs {
		return inlineCand{}, false
	}
	fl := src.fn
	params, ok := inlineParams(fl)
	if !ok {
		return inlineCand{}, false
	}
	own := map[string]bool{}
	for _, p := range params {
		own[p] = true
	}
	if fl.Rest != "" {
		own[fl.Rest] = true
	}
	for _, v := range spliceAllVarDecls(fl.Body, nil) {
		if own[v.name] {
			return inlineCand{}, false // a var shadowing a parameter (or a repeated var): one binding in JS
		}
		own[v.name] = true
	}
	lex, ok := inlineLexicals(fl.Body, own)
	if !ok {
		return inlineCand{}, false
	}
	for _, n := range lex {
		own[n] = true
	}
	sc := &inlineScan{ok: true, own: own}
	for _, st := range fl.Body {
		sc.VisitNode(st)
	}
	if !sc.ok || sc.legacy || literalSpliceRefused(fl.Body) {
		return inlineCand{}, false // literalSpliceRefused: the SRA trade and the literal-in-a-loop policy
	}
	var objThis bool
	if sc.usesThis {
		if fl.IsArrow {
			return inlineCand{}, false // lexical `this`: the defining activation's, not the receiver
		}
		if !info.strict {
			if !isMember {
				return inlineCand{}, false // sloppy `this` of a plain call is the global object
			}
			objThis = true
		}
	}
	if info.strict != fc.strict && sc.strictSens {
		return inlineCand{}, false
	}
	if sc.hasCall && !(info.strict && fc.strict) {
		return inlineCand{}, false
	}
	names := map[string]bool{}
	collectSpliceBodyNames(fl.Body, names)
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var ups []closureUp
	var bets map[string]int32
	for _, n := range sorted {
		if own[n] {
			continue
		}
		if k, ok := info.upIndex[n]; ok {
			ups = append(ups, closureUp{n, k})
			if b, ok := src.upBet[n]; ok {
				if bets == nil {
					bets = map[string]int32{}
				}
				bets[n] = b
			}
			continue
		}
		if !fc.resolvesGlobal(n) || fc.spliceLocals[n] != nil || fc.sraLocals[n] != nil || fc.lenOnlyLocals[n] {
			// The callee resolved it as a global; here it would hit a binding -- or one of this
			// function's own rewrites of that name.
			return inlineCand{}, false
		}
	}
	return inlineCand{si: &spliceInfo{fn: fl, params: params, name: fe.name, proto: idx + 1}, idx: uint16(idx), ups: ups, bets: bets, objThis: objThis,
		instrs: instrs, lex: lex}, true
}

// inlineVarDeclOK admits a declaration in an inlined body: a `var` as the splices take it, or a
// let/const whose every target is a plain name (inlineLexicals gives each its slot). A function or
// class initializer is refused either way.
func inlineVarDeclOK(vd *ast.VarDecl) bool {
	if vd.Kind == "var" {
		return spliceVarDeclOK(vd, nil)
	}
	if vd.Kind != "let" && vd.Kind != "const" {
		return false
	}
	for _, b := range vd.Bindings {
		if _, ok := b.Target.(*ast.IdentPat); !ok {
			return false
		}
		switch b.Init.(type) {
		case *ast.FuncLit, *ast.ClassExpr:
			return false
		}
	}
	return true
}

// inlineLexicals returns the let/const names an inlined body declares, when the inliner can give
// each ONE slot for the whole body (spliceBodyOpts binds them all at entry, and openLexScope then
// TDZ-initializes the slot at each entry of the declaring scope, so every entry of a block or a loop
// body starts the binding over, as a fresh environment would). That is exact when:
//
//   - every name is declared once in the body and is not a parameter or a var — two bindings of a
//     name, sibling blocks' or a shadowing one's, would share the slot;
//   - every mention of a NESTED declaration's name is inside its scope (its block, try or finally
//     list, or its for statement) — a reference outside one resolves to an outer binding in JS, not
//     to the slot. Counted over every string of the body, property keys included, so the test is
//     conservative. A declaration at the body's top level is in scope everywhere.
//
// Nothing can capture these bindings, since the scan refuses a nested function or class, so
// per-iteration copies of a for-head binding are unobservable and the slot is never boxed.
func inlineLexicals(body []ast.Stmt, own map[string]bool) ([]string, bool) {
	var names []string
	seen := map[string]bool{}
	ok := true
	declare := func(vd *ast.VarDecl, scope func(string) int) {
		for _, b := range vd.Bindings {
			ip, isIdent := b.Target.(*ast.IdentPat)
			if !isIdent || own[ip.Name] || seen[ip.Name] {
				ok = false
				return
			}
			seen[ip.Name] = true
			names = append(names, ip.Name)
			if scope != nil && scope(ip.Name) != countNameInBody(ip.Name, body) {
				ok = false
				return
			}
		}
	}
	var walkList func(list []ast.Stmt, top bool)
	walkStmt := func(st ast.Stmt) {
		if st != nil {
			walkList([]ast.Stmt{st}, false)
		}
	}
	walkList = func(list []ast.Stmt, top bool) {
		for _, st := range list {
			if !ok {
				return
			}
			switch n := st.(type) {
			case *ast.VarDecl:
				if n.Kind == "var" {
					continue
				}
				if top {
					declare(n, nil)
				} else {
					declare(n, func(name string) int { return countNameInBody(name, list) })
				}
			case *ast.BlockStmt:
				walkList(n.Body, false)
			case *ast.IfStmt:
				walkStmt(n.Then)
				walkStmt(n.Else)
			case *ast.WhileStmt:
				walkStmt(n.Body)
			case *ast.DoWhileStmt:
				walkStmt(n.Body)
			case *ast.ForStmt:
				if vd, isDecl := n.Init.(*ast.VarDecl); isDecl && vd.Kind != "var" {
					declare(vd, func(name string) int { return countNameInBody(name, []ast.Stmt{n}) })
				}
				walkStmt(n.Body)
			case *ast.TryStmt:
				walkList(n.Body, false)
				walkList(n.CatchBody, false)
				walkList(n.Finally, false)
			}
		}
	}
	walkList(body, true)
	return names, ok
}

// countNameInBody counts the strings equal to name in list (every string field of every node).
func countNameInBody(name string, list []ast.Stmt) int {
	c := &nameCounter{name: name}
	for _, st := range list {
		c.VisitNode(st)
	}
	return c.n
}

type nameCounter struct {
	name string
	n    int
}

func (c *nameCounter) VisitNode(child any) {
	if w, ok := child.(walkable); ok {
		w.WalkChildren(c)
	}
}

func (c *nameCounter) VisitString(s string) {
	if s == c.name {
		c.n++
	}
}

// inlineParams returns fl's parameter names when every parameter is a simple, distinct name (a plain
// `...rest` is allowed; a default, a pattern or a pattern rest is not).
func inlineParams(fl *ast.FuncLit) ([]string, bool) {
	params := make([]string, 0, len(fl.Params))
	seen := map[string]bool{}
	for _, p := range fl.Params {
		if p.Pat != nil || p.Default != nil || p.Rest || p.Name == "" || seen[p.Name] {
			return nil, false
		}
		seen[p.Name] = true
		params = append(params, p.Name)
	}
	if fl.Rest != "" && seen[fl.Rest] {
		return nil, false
	}
	return params, true
}

// inlineScan walks a callee body: ok goes false on anything the inliner refuses; the rest are facts
// the candidate check weighs.
type inlineScan struct {
	ok         bool
	usesThis   bool
	hasCall    bool
	strictSens bool // a write through a member, to a name the body does not bind, or a delete
	legacy     bool // mentions `caller` or `arguments`
	own        map[string]bool
}

func (v *inlineScan) VisitString(s string) {
	if s == "arguments" || s == "caller" {
		v.legacy = true
	}
}

func (v *inlineScan) VisitNode(n any) {
	if !v.ok || n == nil {
		return
	}
	if _, isStmt := n.(ast.Stmt); isStmt {
		switch t := n.(type) {
		case *ast.ExprStmt:
			if _, ok := t.X.(*ast.StringLit); ok {
				v.ok = false // a directive: strictness of its own
				return
			}
		case *ast.EmptyStmt, *ast.ReturnStmt, *ast.ThrowStmt, *ast.IfStmt, *ast.BlockStmt,
			*ast.WhileStmt, *ast.DoWhileStmt:
		case *ast.ForStmt:
			switch init := t.Init.(type) {
			case nil, *ast.ExprStmt:
			case *ast.VarDecl:
				if !inlineVarDeclOK(init) {
					v.ok = false
					return
				}
			default:
				v.ok = false
				return
			}
		case *ast.BreakStmt:
			if t.Label != "" {
				v.ok = false
				return
			}
		case *ast.ContinueStmt:
			if t.Label != "" {
				v.ok = false
				return
			}
		case *ast.VarDecl:
			if !inlineVarDeclOK(t) {
				v.ok = false // a pattern, a function or class initializer
				return
			}
		case *ast.TryStmt:
			if t.CatchParam != "" || t.CatchPat != nil {
				v.ok = false // a catch binding is a block-lexical slot the caller's reserve did not size
				return
			}
		default:
			v.ok = false // for-in/of, switch, labeled, with, using, a declaration, ...
			return
		}
	}
	switch t := n.(type) {
	case *ast.FuncLit, *ast.ClassExpr, *ast.NewTargetExpr,
		*ast.SuperCallExpr, *ast.SuperMemberExpr, *ast.SuperMemberAssign, *ast.SuperMemberCompound, *ast.SuperMemberUpdate,
		*ast.YieldExpr, *ast.AwaitExpr, *ast.TaggedTemplateExpr, *ast.RegExpLit,
		*ast.PrivateMemberExpr, *ast.PrivateInExpr, *ast.PrivateMemberAssign, *ast.PrivateFieldInit, *ast.PrivateMethodInstall,
		*ast.ImportCall, *ast.ImportMeta, *ast.PrecomputedKey:
		v.ok = false
		return
	case *ast.ObjectLit, *ast.ArrayLit:
		if !enableLiteralSplice {
			v.ok = false // literalSpliceRefused's knob: off, any literal keeps the call
			return
		}
	case *ast.ThisExpr:
		v.usesThis = true
	case *ast.CallExpr:
		v.hasCall = true
		if id, ok := t.Callee.(*ast.Ident); ok && id.Name == "eval" {
			v.ok = false
			return
		}
	case *ast.NewExpr:
		v.hasCall = true
	case *ast.AssignExpr:
		if !v.own[t.Name] {
			v.strictSens = true
		}
	case *ast.UpdateExpr:
		if t.Target != nil || t.PrivTarget != nil || !v.own[t.Name] {
			v.strictSens = true
		}
	case *ast.MemberAssignExpr, *ast.CompoundMemberAssign, *ast.DestructureAssign:
		v.strictSens = true
	case *ast.UnaryExpr:
		if t.Op == "delete" {
			v.strictSens = true
		}
	}
	if w, ok := n.(walkable); ok {
		w.WalkChildren(v)
	}
}

// compileInlinedCall compiles call n under plan p: the ordinary call frame [this, fn, args...] at
// base, then one guarded body per candidate, then the call. The result lands in base.
func (fc *funcCompiler) compileInlinedCall(n *ast.CallExpr, p *inlinePlan) uint16 {
	base := fc.top
	if m := p.member; m != nil {
		this := fc.compileExpr(m.Obj) // receiver → base (this)
		if this != base {
			fc.c.bail("inline: receiver register mismatch")
		}
		fn := fc.pushTemp() // base+1
		fc.e.Emit(bytecode.OpGetProp, fn, this, fc.c.propNameConst(m.Key))
	} else {
		this := fc.pushTemp() // base
		fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
		if fc.compileExpr(n.Callee) != base+1 {
			fc.c.bail("inline: callee register mismatch")
		}
	}
	for _, a := range n.Args {
		fc.compileExpr(a) // base+2 ...
	}
	nargs := len(n.Args)
	argEnd := fc.top
	var ends []int
	for _, cd := range p.cands {
		t := fc.guardTempAbove(len(cd.si.params)-nargs, len(cd.ups))
		fc.e.Emit(bytecode.OpFuncIs, t, base+1, cd.idx)
		miss := []int{fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)}
		if cd.objThis {
			fc.e.Emit(bytecode.OpTypeofIs, t, base, fc.c.typeName("object"))
			miss = append(miss, fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0))
		}
		fc.popTo(argEnd)
		for i := nargs; i < len(cd.si.params); i++ {
			fc.e.Emit(bytecode.OpLoadUndef, fc.pushTemp(), 0, 0) // base+2+i: a missing parameter
		}
		bound := nargs
		if bound < len(cd.si.params) {
			bound = len(cd.si.params)
		}
		extras := make([]spliceExtra, 0, len(cd.ups))
		for _, u := range cd.ups {
			bx := fc.pushTemp()
			fc.e.Emit(bytecode.OpClosureUpvalBox, bx, base+1, u.idx)
			extras = append(extras, spliceExtra{name: u.name, box: bx})
		}
		res := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, res, 0, 0)
		thisReg := base
		fc.inlineStack = append(fc.inlineStack, int(cd.idx))
		fc.inlinedInstrs += cd.instrs
		fc.closureSpliceDepth++ // the closure splice's bets scan THIS function's body, not the callee's
		fc.spliceBodyOpts(cd.si, res, base+2, bound, extras, &spliceOpts{thisReg: &thisReg, bets: cd.bets, lex: cd.lex, argc: nargs})
		fc.closureSpliceDepth--
		fc.inlineStack = fc.inlineStack[:len(fc.inlineStack)-1]
		fc.e.Emit(bytecode.OpMov, base, res, 0)
		fc.popTo(argEnd)
		ends = append(ends, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		for _, j := range miss {
			fc.e.PatchTarget(j, fc.here())
		}
	}
	fc.e.Emit(bytecode.OpCall, base, base, uint16(nargs))
	for _, j := range ends {
		fc.e.PatchTarget(j, fc.here())
	}
	fc.popTo(base + 1)
	return base
}

// calleeInstrs is the size of callee code that inlining weighs: its instructions but the reserved
// first one (keepUpvals's NOP or OpLoadUpvals), which no inlined body carries.
func calleeInstrs(code []byte) int {
	n := len(code) / bytecode.InstrSize
	if op, _, _, _ := bytecode.DecodeAt(code, 0); op == bytecode.OpNop || op == bytecode.OpLoadUpvals {
		n--
	}
	return n
}

package parser

import (
	"strings"
	"sync"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/wtf8"
)

// V8's FuncNameInferrer (src/parsing/func-name-inferrer.cc) names an anonymous function after what took
// it: `o.a.b = function () {}` makes a function a stack trace shows as "o.a.b". The parser keeps the
// names an expression reads (variables, property names) on a stack, notes the anonymous functions it
// makes, and names the noted functions after the stack at an assignment, an object-literal property, a
// variable's initializer and a class member. A State (fniOpen/fniClose) is where V8 opens one: around
// an assignment expression, an object-literal property, a formal parameter, a variable declarator, a
// function declaration, a class's heritage and each class member.
//
// The names a function gets are those of the parse that builds the code V8 compiles it in. V8 compiles
// a function lazily, from a parse of that function alone, which starts with the function's name when it
// starts with an uppercase letter (the compiler puts that in front, see ast.Inferred). A function V8
// guesses runs at once ((function () {})(), !function () {}(), an arrow in parentheses) it compiles with
// its parent, from the parent's parse. Each parse is a frame. A parse that preparses a function, skipping
// its body, does not see the body: V8 preparses a function in its lazy mode (in the body of a function
// or a script) unless it guesses the function runs at once, and an arrow with a block body only at a
// classic script's top level. A parse in eager mode (the body of an arrow V8 parses on its own)
// preparses nothing. The frames that see a position all take the same operations, but only the frame
// of the code that compiles a function names it (fniOwner).
//
// Where V8 parses a construct once as an expression and reinterprets it (a destructuring assignment's
// target, an arrow's parameters), this parser parses it twice: the second parse replays the first
// (fniReplay), taking the functions the first one made, with the names its operations gave them.
//
// The inferrer runs only in a parse made for the names (InferNames sets infer), which a stack trace
// has made of a script when it first shows one of its functions that has no name of its own; V8 too
// infers names only in the parse that compiles a function, which it makes of code that runs. The
// parse that compiles a script skips the operations, each one test of infer: run there, they made it
// up to 15% slower, mostly in instruction cache misses on a small core.

type fniKind uint8

const (
	fniEnclosing fniKind = iota
	fniLiteral
	fniVariable
)

type fniName struct {
	s    string
	kind fniKind
}

// fniPair is a function made in the body of a function V8 may yet compile with its parent (see
// fniCall): alt is the name the parent's parse gives it.
type fniPair struct {
	to, alt *ast.Inferred
}

type fniFrame struct {
	names []fniName
	marks []int32 // the length of names at each open State; none open: the inferrer is closed
	// funcs are the functions waiting for a name; nil for one another frame names.
	funcs []*ast.Inferred
	eager bool // V8 parses in eager mode here
	sees  bool
	// amb is the frame of the function around, in eager mode, whose parse also names this frame's
	// functions, in pairs (-1 for none): see fniCall.
	amb   int
	pairs []fniPair
}

// fniMade is a function or class the parse made, of source text src: the name it gets (none for inf
// nil), and whether V8 compiles it with the code around it. A function a replay parses again keeps the
// record of the first parse, the only one; one parsed again otherwise takes the later record.
type fniMade struct {
	inf   *ast.Inferred
	src   string
	eager bool
}

// fniPending is the function expression just parsed (fniMade[made]) whose parent parsed it fully, in
// eager mode: V8 compiles it with its parent when a call follows it at once (`function () {}()`), from
// the names its parent's parse gives the functions in its body (pairs).
type fniPending struct {
	fn    *ast.FuncLit
	pairs []fniPair
	made  int
}

// fniState is the inferrer's state over a parse. Parses take it from fniPool and give it back with
// what it grew, so a parse makes no garbage keeping it.
type fniState struct {
	// The frames, the one that names the functions made at the current position, the frames' bits
	// each open body saved, the open bodies, the functions made so far, and the count of replays
	// open. A parse that infers no names (EagerCompile) is one replay throughout.
	fni          []fniFrame
	fniOwner     int
	fniSaved     []uint8
	fniBodies    []fniBody
	fniLast      fniPending
	fniMade      []fniMade
	fniReplaying int
	// fniScratch is fniTop where no frame sees: it takes the operations, which change nothing else.
	// fniMoreBuf keeps fniMore's array between parses.
	fniScratch fniFrame
	fniMoreBuf []*fniFrame
	// fniNext and fniPrev are V8's hints in the function body being parsed: the next function made is
	// likely called at once, and the last one was.
	fniNext, fniPrev bool
	// fniParenAt is where the token after the last `(` of a parenthesized expression begins: an arrow
	// there V8 guesses runs at once.
	fniParenAt file.Idx
	// fniNest counts the blocks, functions and classes around the current position, fniParens the
	// parenthesized expressions: at the top level of a classic script (fniScript), outside both, V8
	// preparses an arrow.
	fniNest, fniParens int
	fniScript          bool
	// fniSlab is where the names of this parse's functions are taken from.
	fniSlab []ast.Inferred
}

var fniPool = sync.Pool{New: func() any { return new(fniState) }}

// fniStart begins the parse of a program: a classic script, or a sloppy eval (script), preparses the
// arrows at its top level.
func (self *_parser) fniStart(script bool) {
	if !self.infer {
		return
	}
	self.fniState = fniPool.Get().(*fniState)
	self.fniMore = self.fniMoreBuf
	self.fniPushFrame(false, -1)
	self.fniScript = script
	if self.eagerAll {
		self.fniReplaying = 1
	}
	self.fniSync()
}

// fniSync sets fniTop and fniMore after a change to the frames or to what they see.
//
//go:noinline
func (self *_parser) fniSync() {
	self.fniTop, self.fniMore = &self.fniScratch, self.fniMore[:0]
	if self.fniReplaying > 0 {
		return
	}
	for i := len(self.fni) - 1; i >= 0; i-- {
		switch f := &self.fni[i]; {
		case !f.sees:
		case self.fniTop == &self.fniScratch:
			self.fniTop = f
		default:
			self.fniMore = append(self.fniMore, f)
		}
	}
}

// fniEnd ends the parse fniStart began, putting the names of the functions it made in named. The
// arrays it keeps for the next parse hold names and Inferred values past their lengths, which are
// small; the record of the functions made, which holds source texts, it clears.
func (self *_parser) fniEnd() {
	if !self.infer {
		return
	}
	s := self.fniState
	for _, m := range s.fniMade {
		off, ok := ast.TextOffset(self.str, m.src)
		if !ok {
			continue
		}
		n := FuncName{Eager: m.eager}
		if m.inf != nil {
			n.Inferred = *m.inf
		}
		self.named[off] = n
	}
	more := self.fniMore[:0]
	self.fniState, self.fniTop, self.fniMore = nil, nil, nil
	clear(s.fniMade)
	made := s.fniMade[:0]
	if cap(made) > 1<<16 {
		made = nil
	}
	f := &s.fniScratch
	scratch := fniFrame{names: f.names[:0], marks: f.marks[:0], funcs: f.funcs[:0]}
	*s = fniState{fni: s.fni[:0], fniSaved: s.fniSaved[:0], fniBodies: s.fniBodies[:0], fniMade: made, fniScratch: scratch,
		fniMoreBuf: more}
	fniPool.Put(s)
}

// fniNew is a function's name to be: an empty one from the slab.
func (self *_parser) fniNew() *ast.Inferred {
	if len(self.fniSlab) == 0 {
		self.fniSlab = make([]ast.Inferred, 32)
	}
	inf := &self.fniSlab[0]
	self.fniSlab = self.fniSlab[1:]
	return inf
}

// The operations apply to fniTop and the frames in fniMore. Each statement that reslices a frame's
// slice writes only its length. The parser calls the frequent ones from many places, through a test
// of infer that inlines there; what they do when it is set stays out of line (noinline, the On
// methods), so that the parse that compiles, where it is not, carries only the tests.

func (f *fniFrame) open() { f.marks = append(f.marks, int32(len(f.names))) }

func (self *_parser) fniOpen() {
	if self.infer {
		self.fniOpenOn()
	}
}

//go:noinline
func (self *_parser) fniOpenOn() {
	self.fniTop.open()
	for _, f := range self.fniMore {
		f.open()
	}
}

func (f *fniFrame) close() {
	n := len(f.marks) - 1
	at := f.marks[n]
	f.marks = f.marks[:n]
	f.names = f.names[:at]
}

func (self *_parser) fniClose() {
	if self.infer {
		self.fniCloseOn()
	}
}

//go:noinline
func (self *_parser) fniCloseOn() {
	self.fniTop.close()
	for _, f := range self.fniMore {
		f.close()
	}
}

func (f *fniFrame) reset() {
	if n := len(f.marks); n > 0 {
		f.names = f.names[:f.marks[n-1]]
	}
}

// fniReset drops the names pushed in the innermost State.
func (self *_parser) fniReset() {
	if self.infer {
		self.fniResetOn()
	}
}

//go:noinline
func (self *_parser) fniResetOn() {
	self.fniTop.reset()
	for _, f := range self.fniMore {
		f.reset()
	}
}

func (f *fniFrame) push(s string, kind fniKind) {
	if len(f.marks) > 0 {
		f.names = append(f.names, fniName{s, kind})
	}
}

func (self *_parser) fniPush(s string, kind fniKind) {
	if self.infer {
		self.fniPushOn(s, kind)
	}
}

//go:noinline
func (self *_parser) fniPushOn(s string, kind fniKind) {
	if kind == fniLiteral && s == "prototype" {
		return
	}
	self.fniTop.push(s, kind)
	for _, f := range self.fniMore {
		f.push(s, kind)
	}
}

// fniPushEnclosing is V8's PushEnclosingName: a function declaration's name, when it looks like a
// constructor's, pushed even where the inferrer is closed.
func (self *_parser) fniPushEnclosing(s string) {
	if !self.infer || !ast.StartsUpper(s) {
		return
	}
	self.fniTop.names = append(self.fniTop.names, fniName{s, fniEnclosing})
	for _, f := range self.fniMore {
		f.names = append(f.names, fniName{s, fniEnclosing})
	}
}

// fniPushKey pushes the name of `[key]` (V8's PushPropertyName): a string that is not an array index,
// else "<computed>".
func (self *_parser) fniPushKey(key ast.Expr) {
	if self.infer {
		self.fniPushKeyOn(key)
	}
}

//go:noinline
func (self *_parser) fniPushKeyOn(key ast.Expr) {
	if s, ok := key.(*ast.StringLit); ok {
		if name := wtf8.Encode(s.Value); !isArrayIndex(name) {
			self.fniPushOn(name, fniLiteral)
			return
		}
	}
	self.fniPushOn("<computed>", fniLiteral)
}

// fniPushProp pushes an object literal's or a class's property name, none for a computed one.
func (self *_parser) fniPushProp(k objKey) {
	if self.infer && !k.computed {
		self.fniPushPropOn(k.key, k.private)
	}
}

//go:noinline
func (self *_parser) fniPushPropOn(key string, private bool) {
	if private {
		key = "#" + key
	}
	self.fniPushOn(key, fniLiteral)
}

// isArrayIndex reports whether s is the canonical decimal form of an integer below 2**32-1.
func isArrayIndex(s string) bool {
	if s == "" || len(s) > 10 || len(s) > 1 && s[0] == '0' {
		return false
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + uint64(c-'0')
	}
	return n < 1<<32-1
}

// fniMakeClass records a class, or a class's method with a computed key, of source text src, which
// the parse just made: V8 names it by inference (fniMakeOn).
func (self *_parser) fniMakeClass(src string) {
	if self.infer {
		self.fniMakeOn(src, true, false)
	}
}

// fniMakeOn records the function of source text src the parse just made and, when V8 names it by
// inference (anon), notes it to be named by the next fniInfer. A replay makes no record.
func (self *_parser) fniMakeOn(src string, anon, eager bool) {
	if self.fniReplaying > 0 {
		return
	}
	var inf *ast.Inferred
	if anon {
		inf = self.fniNew()
		self.fniAdd(inf)
	}
	self.fniMade = append(self.fniMade, fniMade{inf, src, eager})
}

func (self *_parser) fniAdd(to *ast.Inferred) {
	owner := &self.fni[self.fniOwner]
	var alt *ast.Inferred
	if owner.amb >= 0 && self.fni[owner.amb].sees {
		alt = self.fniNew()
		owner.pairs = append(owner.pairs, fniPair{to, alt})
	}
	for i := range self.fni {
		f := &self.fni[i]
		if !f.sees || len(f.marks) == 0 {
			continue
		}
		var fn *ast.Inferred
		switch {
		case i == self.fniOwner:
			fn = to
		case i == owner.amb:
			fn = alt
		}
		f.funcs = append(f.funcs, fn)
	}
}

func (f *fniFrame) removeLast() {
	if n := len(f.funcs); n > 0 && len(f.marks) > 0 {
		f.funcs = f.funcs[:n-1]
	}
}

func (self *_parser) fniRemoveLast() {
	if self.infer {
		self.fniRemoveLastOn()
	}
}

//go:noinline
func (self *_parser) fniRemoveLastOn() {
	self.fniTop.removeLast()
	for _, f := range self.fniMore {
		f.removeLast()
	}
}

// fniInferValue is fniInfer after an assignment of value: V8 names no function by what a call's result
// is assigned to, and forgets the last one instead.
func (self *_parser) fniInferValue(value ast.Expr) {
	if self.infer {
		self.fniInferValueOn(value)
	}
}

//go:noinline
func (self *_parser) fniInferValueOn(value ast.Expr) {
	switch value.(type) {
	case *ast.CallExpr, *ast.NewExpr, *ast.SuperCallExpr, *ast.TaggedTemplateExpr:
		self.fniRemoveLastOn()
	default:
		self.fniInferOn()
	}
}

// parseAssignmentInState is parseAssignment in a State of its own.
//
//go:noinline
func (self *_parser) parseAssignmentInState() ast.Expr {
	self.fniOpenOn()
	e := self.parseAssignment(false)
	self.fniCloseOn()
	return e
}

// parseAssignedValue parses the value an `=` assigns, whose functions take the target's name.
func (self *_parser) parseAssignedValue() ast.Expr {
	val := self.parseAssignmentExpression()
	self.fniInferValue(val)
	return val
}

// fniCompound ends a compound assignment of rhs: a logical one (`||=`, `&&=`, `??=`) names its
// functions as `=` does, and any other forgets the last.
func (self *_parser) fniCompound(rhs ast.Expr, logical bool) {
	if self.infer {
		self.fniCompoundOn(rhs, logical)
	}
}

//go:noinline
func (self *_parser) fniCompoundOn(rhs ast.Expr, logical bool) {
	if logical {
		self.fniInferValueOn(rhs)
	} else {
		self.fniRemoveLastOn()
	}
}

// fniDeclarator ends a variable declarator: V8 names functions by the initializer of a single name only.
func (self *_parser) fniDeclarator(target ast.Pat, init ast.Expr) {
	if self.infer {
		if _, ok := target.(*ast.IdentPat); ok {
			self.fniInferValueOn(init)
		}
	}
}

// fniInfer names the waiting functions after the stack.
func (self *_parser) fniInfer() {
	if self.infer {
		self.fniInferOn()
	}
}

//go:noinline
func (self *_parser) fniInferOn() {
	self.fniTop.infer()
	for _, f := range self.fniMore {
		f.infer()
	}
}

func (f *fniFrame) infer() {
	if len(f.funcs) == 0 || len(f.marks) == 0 {
		return
	}
	var inf ast.Inferred
	made := false
	for _, to := range f.funcs {
		if to == nil {
			continue
		}
		if !made {
			inf, made = f.name(), true
		}
		*to = inf
	}
	f.funcs = f.funcs[:0]
}

// name is V8's MakeNameFromStack: the names joined by dots, skipping a variable's name that another
// variable's follows. Like V8's, it puts a dot after an empty name but none before one at the start
// (Lead counts those).
func (f *fniFrame) name() ast.Inferred {
	size := 0
	for _, n := range f.names {
		size += len(n.s) + 1
	}
	var b strings.Builder
	b.Grow(size)
	var lead int32
	for i, n := range f.names {
		if n.kind == fniVariable && i+1 < len(f.names) && f.names[i+1].kind == fniVariable {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		} else if n.s == "" {
			lead++
		}
		b.WriteString(n.s)
	}
	return ast.Inferred{Name: b.String(), Set: true, Lead: lead}
}

type fniBodyKind uint8

const (
	fniFunction      fniBodyKind = iota // a function V8 compiles on its own
	fniEagerFunction                    // one it compiles with its parent
	fniArrow                            // an arrow V8 compiles on its own
	fniEagerArrow
	fniInitializer // a class field's initializer or a static block
)

// fniBody is an open body (fniEnter): its kind, and what its end puts back.
type fniBody struct {
	kind                       fniBodyKind
	saved, frames, owner, hide int
	prev, amb                  bool
}

const (
	fniSees  = 1
	fniEager = 2
)

// fniEnter begins the parameters and body of a function, or a class member's initializer whose class
// body frame is init. It is V8 making a FunctionState there: the function state around takes the hint
// that this function is likely called as the previous one's, and the body starts with none. expr marks
// a function expression, which a call may yet have V8 compile with its parent.
func (self *_parser) fniEnter(kind fniBodyKind, expr bool, init int) {
	if self.infer {
		self.fniEnterOn(kind, expr, init)
	}
}

func (self *_parser) fniEnterOn(kind fniBodyKind, expr bool, init int) {
	b := fniBody{kind: kind, saved: len(self.fniSaved), frames: len(self.fni), owner: self.fniOwner, prev: self.fniNext}
	self.fniNext, self.fniPrev = false, false
	if kind != fniInitializer {
		self.fniNest++
	}
	if self.fniReplaying > 0 {
		self.fniBodies = append(self.fniBodies, b)
		return
	}
	for i := range self.fni {
		f := &self.fni[i]
		var bits uint8
		if f.sees {
			bits |= fniSees
		}
		if f.eager {
			bits |= fniEager
		}
		self.fniSaved = append(self.fniSaved, bits)
		switch kind {
		case fniFunction:
			if !f.eager {
				f.sees = false
			}
			f.eager = false
		case fniEagerFunction:
			f.eager = false
		}
	}
	switch kind {
	case fniFunction, fniArrow:
		amb := -1
		if kind == fniFunction && expr && self.fni[self.fniOwner].eager {
			amb, b.amb = self.fniOwner, true
		}
		self.fniPushFrame(kind == fniArrow, amb)
		self.fniOwner = len(self.fni) - 1
	case fniInitializer:
		self.fniOwner = init
	}
	self.fniBodies = append(self.fniBodies, b)
	self.fniSync()
}

// fniArrowBody begins the body of an arrow whose parameters the open body began: V8 preparses one it
// compiles on its own that has a block body at the top level of a classic script, so the parses
// around do not see into it.
func (self *_parser) fniArrowBody(block bool) {
	if !self.infer || !block || self.fniReplaying > 0 || !self.fniScript || self.fniNest != 1 || self.fniParens != 0 {
		return
	}
	b := &self.fniBodies[len(self.fniBodies)-1]
	if b.kind != fniArrow {
		return
	}
	for i := range b.frames {
		if f := &self.fni[i]; !f.eager {
			f.sees = false
		}
	}
	self.fniSync()
}

// fniArrowParams begins the parameters of the arrow whose body is open, which the parse parses again
// after its head: V8 builds those of an arrow it compiles with its parent from the head it parsed (a
// replay), and parses those of one it compiles on its own again, in that arrow's parse only.
func (self *_parser) fniArrowParams() {
	if self.infer {
		self.fniArrowParamsOn()
	}
}

func (self *_parser) fniArrowParamsOn() {
	b := &self.fniBodies[len(self.fniBodies)-1]
	if b.kind == fniEagerArrow {
		self.fniReplay()
	} else {
		b.hide = self.fniHide()
	}
}

func (self *_parser) fniArrowParamsEnd() {
	if self.infer {
		self.fniArrowParamsEndOn()
	}
}

func (self *_parser) fniArrowParamsEndOn() {
	b := &self.fniBodies[len(self.fniBodies)-1]
	if b.kind == fniEagerArrow {
		self.fniEndReplay()
	} else {
		self.fniShow(b.hide)
	}
}

func (self *_parser) fniPushFrame(eager bool, amb int) {
	n := len(self.fni)
	if n < cap(self.fni) {
		self.fni = self.fni[:n+1]
		f := &self.fni[n]
		f.names, f.marks, f.funcs, f.pairs = f.names[:0], f.marks[:0], f.funcs[:0], nil
		f.eager, f.sees, f.amb = eager, true, amb
		return
	}
	self.fni = append(self.fni, fniFrame{eager: eager, sees: true, amb: amb})
}

// fniLeave ends the open body: a function declaration's, a class method's with a key, or a class
// member's initializer.
func (self *_parser) fniLeave() {
	if self.infer {
		self.fniLeaveOn(nil)
	}
}

// fniLeaveFunc ends the open body, of function fl, which V8 names by inference when anon.
func (self *_parser) fniLeaveFunc(fl *ast.FuncLit, anon bool) {
	if self.infer {
		k := self.fniLeaveOn(fl)
		self.fniMakeOn(fl.Source, anon, k == fniEagerFunction || k == fniEagerArrow)
	}
}

func (self *_parser) fniLeaveOn(fn *ast.FuncLit) fniBodyKind {
	n := len(self.fniBodies) - 1
	b := self.fniBodies[n]
	self.fniBodies = self.fniBodies[:n]
	self.fniOwner, self.fniNext, self.fniPrev = b.owner, false, b.prev
	if b.kind != fniInitializer {
		self.fniNest--
	}
	if self.fniReplaying > 0 {
		return b.kind
	}
	if b.amb {
		self.fniLast = fniPending{fn: fn, pairs: self.fni[b.frames].pairs, made: len(self.fniMade)}
	}
	self.fni = self.fni[:b.frames]
	for i := range self.fni {
		bits := self.fniSaved[b.saved+i]
		self.fni[i].sees, self.fni[i].eager = bits&fniSees != 0, bits&fniEager != 0
	}
	self.fniSaved = self.fniSaved[:b.saved]
	self.fniSync()
	return b.kind
}

// fniHide keeps the frames below the innermost from seeing what follows, until fniShow(mark): the
// parameters of an arrow V8 compiles on its own, which only the arrow's own parse parses again (the
// parse around saw them once, as the arrow's head).
func (self *_parser) fniHide() (mark int) {
	if !self.infer {
		return 0
	}
	mark = len(self.fniSaved)
	if self.fniReplaying > 0 {
		return mark
	}
	for i := range len(self.fni) - 1 {
		var bits uint8
		if self.fni[i].sees {
			bits = fniSees
		}
		self.fniSaved = append(self.fniSaved, bits)
		self.fni[i].sees = false
	}
	self.fniSync()
	return mark
}

func (self *_parser) fniShow(mark int) {
	if !self.infer || self.fniReplaying > 0 {
		return
	}
	for i := range len(self.fni) - 1 {
		self.fni[i].sees = self.fniSaved[mark+i]&fniSees != 0
	}
	self.fniSaved = self.fniSaved[:mark]
	self.fniSync()
}

// fniCall is the call that follows left at once: a function expression its parent parsed fully V8 then
// compiles with the parent (SetShouldEagerCompile), and its body's functions take the names the
// parent's parse gave them, as do those still waiting in the parent's frame.
func (self *_parser) fniCall(left ast.Expr) {
	if self.infer && self.fniLast.fn != nil {
		self.fniCallOn(left)
	}
}

//go:noinline
func (self *_parser) fniCallOn(left ast.Expr) {
	fl, ok := left.(*ast.FuncLit)
	if !ok || fl != self.fniLast.fn {
		return
	}
	self.fniMade[self.fniLast.made].eager = true
	for _, p := range self.fniLast.pairs {
		*p.to = *p.alt
		for i := range self.fni {
			f := &self.fni[i]
			for j := range f.funcs {
				if f.funcs[j] == p.alt {
					f.funcs[j] = p.to
				}
			}
		}
	}
	self.fniLast = fniPending{}
}

// fniEnterClass begins a class body. V8 parses the body again to compile the initializer of its fields
// and static blocks: that parse is a frame of its own, which preparses the methods; it returns the
// frame.
func (self *_parser) fniEnterClass() int {
	if !self.infer || self.fniReplaying > 0 {
		return -1
	}
	self.fniPushFrame(false, -1)
	self.fniSync()
	return len(self.fni) - 1
}

func (self *_parser) fniLeaveClass(frame int) {
	if frame >= 0 {
		self.fni = self.fni[:frame]
		self.fniSync()
	}
}

// fniReplay begins parsing again, as something else, what the parse just parsed as an expression, as
// V8 parses it once: a destructuring assignment's target or the parameters of an arrow V8 compiles with
// its parent. Until fniEndReplay, the replay does none of the inferrer's operations, and the functions
// it makes keep the names of the first parse (fniMade).
func (self *_parser) fniReplay() {
	if !self.infer {
		return
	}
	self.fniReplaying++
	self.fniSync()
}

func (self *_parser) fniEndReplay() {
	if !self.infer {
		return
	}
	self.fniReplaying--
	self.fniSync()
}

// fniBlock and fniBlockEnd count a block, class or loop scope around what follows (fniNest).
func (self *_parser) fniBlock() {
	if self.infer {
		self.fniNest++
	}
}

func (self *_parser) fniBlockEnd() {
	if self.infer {
		self.fniNest--
	}
}

// fniParen begins a parenthesized expression at the current token: V8 guesses an arrow there, or a
// function, runs at once.
func (self *_parser) fniParen() {
	if self.infer {
		self.fniParenOn()
	}
}

//go:noinline
func (self *_parser) fniParenOn() {
	self.fniParenAt = self.idx
	if self.token == token.FUNCTION || self.token == token.ASYNC && self.peek() == token.FUNCTION {
		self.fniNext = true
	}
	self.fniParens++
}

func (self *_parser) fniParenEnd() {
	if self.infer {
		self.fniParens--
	}
}

// fniNot is a `!` before the current token: V8 guesses `!function () {}()` runs at once.
func (self *_parser) fniNot() {
	if self.infer && self.token == token.FUNCTION {
		self.fniNext = true
	}
}

// fniArguments parses the arguments of a call of left, as parseArgumentList does, with the name
// inferrer's operations around them: V8 names no function an argument passes. They may be an async
// arrow's parameters (`async (`), where V8 parses no arrow on its own.
//
//go:noinline
func (self *_parser) fniArguments(left ast.Expr, optional bool) []ast.Expr {
	self.fniCall(left)
	async := !optional && self.prevToken == token.ASYNC
	if id, ok := left.(*ast.Ident); !ok || id.Name != "async" {
		async = false
	}
	if async {
		self.fniParens++
	}
	args := self.parseArgumentList()
	if async {
		self.fniParens--
	}
	if !async || self.token != token.ARROW {
		self.fniRemoveLastOn()
	}
	return args
}

// fniEagerHint reports whether V8 guesses the function that begins here runs at once.
func (self *_parser) fniEagerHint() bool { return self.infer && self.fniNext }

// fniIIFE reports whether V8 guesses an arrow that begins at start runs at once: one in parentheses.
func (self *_parser) fniIIFE(start file.Idx) bool { return self.infer && start == self.fniParenAt }

// fniEndMember ends a class member, when one is open, whose functions take its name; it returns that
// none is.
func (self *_parser) fniEndMember(open bool) bool {
	if open {
		self.fniInferOn()
		self.fniCloseOn()
	}
	return false
}

// fniMember begins a class member; it reports whether it opened a State for it, which fniEndMember
// ends.
func (self *_parser) fniMember() bool {
	self.fniOpen()
	return self.infer
}

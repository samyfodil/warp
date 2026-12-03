package runtime

import (
	"fmt"
	"sort"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
)

// Setting a frame's f_lineno from a trace function (Objects/frameobject.c frame_setlineno): the
// frame continues at the first statement of the line, if what that statement runs inside is what
// the frame runs inside now, less what it leaves. CPython compares evaluation stacks; warp compares
// the constructs an instruction runs inside, in nesting order, which hold the same things: a for
// loop's iterator, a with statement's __exit__, an except clause's exception, and the temporaries of
// a statement under way. A jump into one is refused, as the frame would not have what it holds; a
// jump out drops it (a with statement's __exit__ is not called), and the frame's handler stack
// becomes the one its new instruction runs with.

// jumpItem is a construct an instruction runs inside: its kind and the instruction it opens at,
// which tells constructs of one kind apart.
type jumpItem struct {
	kind, at int
}

const (
	jumpIter = iota
	jumpWith
	jumpExcept
	jumpTemps
)

// jumpCode is what jumps in function fi read, worked out once: the handlers installed at each
// instruction (the PushHandler instructions, innermost last; unreached instructions have none
// recorded), and the instructions the lines start at.
type jumpCode struct {
	handlers [][]int
	reached  []bool
	starts   []lineStart
}

type lineStart struct {
	pc, line int
}

func (r *Runtime) jumpCodeOf(fi int) *jumpCode {
	if jc, ok := r.jumpCodes[fi]; ok {
		return jc
	}
	f := r.fn(fi)
	code := r.unitOf(fi).art.Code[f.Entry : f.Entry+f.Length]
	n := len(code) / bytecode.InstrSize
	jc := &jumpCode{handlers: make([][]int, n), reached: make([]bool, n)}
	// The handler stacks flow along the code as the interpreter's does: an install pushes, a pop
	// pops, and an exception reaches a handler with the stack below its install.
	var work []int
	flow := func(pc int, hs []int) {
		if pc < n && !jc.reached[pc] {
			jc.reached[pc], jc.handlers[pc] = true, hs
			work = append(work, pc)
		}
	}
	flow(0, nil)
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		op, _, _, _ := bytecode.DecodeAt(code, pc*bytecode.InstrSize)
		hs := jc.handlers[pc]
		next := hs
		switch op {
		case bytecode.OpPushHandler:
			next = append(hs[:len(hs):len(hs)], pc)
			flow(bytecode.TargetAt(code, pc*bytecode.InstrSize)/bytecode.InstrSize, hs)
		case bytecode.OpPopHandler:
			if len(hs) > 0 {
				next = hs[:len(hs)-1]
			}
		default:
			if op.HasTarget() {
				flow(bytecode.TargetAt(code, pc*bytecode.InstrSize)/bytecode.InstrSize, next)
			}
		}
		if !op.EndsBlock() && op != bytecode.OpPyRaise && op != bytecode.OpPyAssertFail {
			flow(pc+1, next)
		}
	}
	// A line starts where the line table first gives it after another line (marklines), in code
	// that can run: CPython's compiler leaves out the rest.
	last := -1
	for _, row := range r.pyFunc(fi).Lines {
		if line := int(row.Pos); line != 0 && row.Pos != bytecode.NoLine && line != last && int(row.IP) < n {
			if jc.reached[row.IP] {
				jc.starts = append(jc.starts, lineStart{int(row.IP), line})
			}
			last = line
		}
	}
	if r.jumpCodes == nil {
		r.jumpCodes = map[int]*jumpCode{}
	}
	r.jumpCodes[fi] = jc
	return jc
}

// jumpStack is what instruction pc of function fi runs inside, outermost first.
func (r *Runtime) jumpStack(fi, pc int, jc *jumpCode) []jumpItem {
	pf := r.pyFunc(fi)
	f := r.fn(fi)
	code := r.unitOf(fi).art.Code[f.Entry : f.Entry+f.Length]
	var items []jumpItem
	for _, h := range jc.handlers[pc] {
		switch op, _, _, _ := bytecode.DecodeAt(code, bytecode.TargetAt(code, h*bytecode.InstrSize)); op {
		case bytecode.OpPyWithExc, bytecode.OpPyAWithExc:
			items = append(items, jumpItem{jumpWith, h})
		}
	}
	for _, l := range pf.Loops {
		if int(l.Lo) <= pc && pc < int(l.Hi) {
			items = append(items, jumpItem{jumpIter, int(l.Lo)})
		}
	}
	for _, h := range pf.Handlers {
		if int(h.Lo) <= pc && pc < int(h.Hi) {
			items = append(items, jumpItem{jumpExcept, int(h.Lo)})
		}
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].at < items[b].at })
	if k := sort.Search(len(pf.Stmts), func(k int) bool { return int(pf.Stmts[k]) >= pc }); k == len(pf.Stmts) || int(pf.Stmts[k]) != pc {
		items = append(items, jumpItem{jumpTemps, pc})
	}
	return items
}

// jumpFits reports whether a frame running inside from can continue inside to: to is what from
// keeps once it leaves its innermost constructs. One with statement's body stands for another's,
// as CPython's stack holds an __exit__ either way: the one the frame has is the one called.
func jumpFits(from, to []jumpItem) bool {
	if len(from) < len(to) {
		return false
	}
	for k := range to {
		if from[k] != to[k] && (from[k].kind != jumpWith || to[k].kind != jumpWith) {
			return false
		}
	}
	return true
}

// withExit is the register the with statement whose handler PushHandler h installs keeps its
// __exit__ in.
func withExit(code []byte, h int) int {
	op, a, b, _ := bytecode.DecodeAt(code, bytecode.TargetAt(code, h*bytecode.InstrSize))
	if op == bytecode.OpPyAWithExc {
		return int(b)
	}
	return int(a)
}

// jumpRefusal is why a jump into to does not fit (explain_incompatible_stack).
func jumpRefusal(to []jumpItem) string {
	switch to[len(to)-1].kind {
	case jumpExcept:
		return "can't jump into an 'except' block as there's no exception"
	case jumpIter:
		return "can't jump into the body of a for loop"
	}
	return "incompatible stacks"
}

// frameSetLineno is the f_lineno setter.
func frameSetLineno(r *Runtime, args []Value) (Value, error) {
	frame, v := args[0], args[1]
	if v.Kind != model.KInt {
		if v.Kind == model.KBool || r.classOf(v) != typeValue(typeIDs["int"]) {
			return Value{}, raise("ValueError", "lineno must be an integer")
		}
		return Value{}, raise("ValueError", "lineno out of range")
	}
	if r.cur.tracing == 0 {
		return Value{}, raise("ValueError", "f_lineno can only be set in a trace function")
	}
	if r.cur.jumpErr != "" {
		return Value{}, raise("ValueError", "%s", r.cur.jumpErr)
	}
	i := r.cur.jumpAt
	if i >= len(r.frames) || r.frames[i].fobj != frame {
		// Another frame than the one the event is for runs a call, or has finished.
		for j := range r.frames {
			if r.frames[j].fobj == frame {
				return Value{}, raise("ValueError", "can't jump during a call")
			}
		}
		return Value{}, raise("ValueError", "f_lineno can only be set in a trace function")
	}
	want := int64(v.Payload)
	if want > 1<<31-1 || want < -1<<31 {
		return Value{}, raise("ValueError", "lineno out of range")
	}
	af := &r.frames[i]
	fi := af.fi
	pf := r.pyFunc(fi)
	if want < int64(pf.FirstLine) {
		return Value{}, raise("ValueError", "line %d comes before the current code block", want)
	}
	jc := r.jumpCodeOf(fi)
	line := -1
	for _, s := range jc.starts {
		if int64(s.line) >= want && (line < 0 || s.line < line) {
			line = s.line
		}
	}
	if line < 0 {
		return Value{}, raise("ValueError", "line %d comes after the current code block", want)
	}
	from := r.jumpStack(fi, af.pc, jc)
	best, bestDepth := -1, -1
	msg := "cannot find bytecode for specified line"
	refused := false
	for _, s := range jc.starts {
		if s.line != line {
			continue
		}
		if !jc.reached[s.pc] {
			if !refused {
				msg, refused = "can't jump into an exception handler, or code may be unreachable", true
			}
			continue
		}
		to := r.jumpStack(fi, s.pc, jc)
		if jumpFits(from, to) {
			if len(to) > bestDepth {
				best, bestDepth = s.pc, len(to)
			}
		} else if !refused {
			msg, refused = jumpRefusal(to), true
		}
	}
	if best < 0 {
		return Value{}, raise("ValueError", "%s", msg)
	}
	// A local the new place may read that is unbound now is bound to None, with a warning; so is
	// counted an inlined comprehension's variable outside the comprehension, as CPython's slot is
	// empty there.
	var unbound []int
	named := map[string]bool{}
	for reg, name := range pf.Locals {
		if name == "" || name[0] == '.' {
			continue
		}
		named[name] = true
		if r.get(af.frame, reg).Kind == 0 {
			unbound = append(unbound, reg)
		}
	}
	comp := 0
	seen := map[string]bool{}
	for _, c := range pf.CompLocals {
		if !named[c.Name] && !seen[c.Name] {
			seen[c.Name] = true
			if af.pc < int(c.Lo) || af.pc >= int(c.Hi) {
				comp++
			}
		}
	}
	if n := len(unbound) + comp; n > 0 {
		s := "s"
		if n == 1 {
			s = ""
		}
		if err := r.warn("RuntimeWarning", fmt.Sprintf("assigning None to %d unbound local%s", n, s)); err != nil {
			return Value{}, err
		}
		for _, reg := range unbound {
			r.set(af.frame, reg, None)
		}
	}
	f := r.fn(fi)
	code := r.unitOf(fi).art.Code[f.Entry : f.Entry+f.Length]
	for k, to := range r.jumpStack(fi, best, jc) {
		if to.kind == jumpWith && from[k] != to {
			r.set(af.frame, withExit(code, to.at), r.get(af.frame, withExit(code, from[k].at)))
		}
	}
	hs := make([]handler, 0, len(jc.handlers[best]))
	for _, h := range jc.handlers[best] {
		_, _, b, _ := bytecode.DecodeAt(code, h*bytecode.InstrSize)
		hs = append(hs, handler{bytecode.TargetAt(code, h*bytecode.InstrSize) / bytecode.InstrSize, b})
	}
	af.jumping, af.jumpPC = true, best
	if r.jumpHS == nil {
		r.jumpHS = map[int][]handler{}
	}
	r.jumpHS[i] = hs
	r.setTbAttr(frame, "f_lineno", Int(int64(line)))
	return None, nil
}

// jumped moves stack entry i to where a trace function jumped it, its handler stack to *hs, and
// returns the instruction it continues at, where no "line" event is due.
func (r *Runtime) jumped(i int, hs *[]handler) int {
	af := &r.frames[i]
	af.jumping = false
	*hs = r.jumpHS[i]
	delete(r.jumpHS, i)
	pc := af.jumpPC
	af.pc, af.lastPC, af.runPC, af.lastLine = pc, pc, pc, r.lineAt(af.fi, pc)
	return pc
}

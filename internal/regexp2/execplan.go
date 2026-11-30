package regexp2

import "github.com/samyfodil/warp/internal/regexp2/syntax"

// ExecPlan is a pattern's exec() for a code generator to emit inline (internal/compile's exec arm):
// the leading run (syntax.LeadingRun) that finds the start of the only possible match, and the tagged
// DFA of the pattern's tail -- every state and every ASCII transition computed up front, each with the
// register program the search would run (tdfa.search over the tail, anchored at the literal). Only a
// ONE-PASS tail is materialized: every state holds at most one thread, so its registers are one file
// the generated code keeps in machine registers.
//
// The generated code answers exactly what FindGroupSpans answers on an all-ASCII subject when the
// search succeeds at the first occurrence f of the literal's first character: the run is [st, f)
// (taggedRun's argument), the tail is walked from f with the registers all unset, and
//
//	state s at position i < len: read byte b; t := Trans[s][b]; if t.Match { res = regs; apply
//	t.MatchOps to res at i; found } ; apply t.Ops to regs at i; i++; go to t.Next (ExecDead: stop)
//	state s at position len: the same with End[s], then stop.
//
// On a stop with a match the registers res hold the groups' extents (group 0 starts at st and every
// group in Run.Groups is [st, f) -- the caller writes those); without one, or when the run before f
// is shorter than its minimum, the caller must take the full search (which goes on from f+1).
type ExecPlan struct {
	Groups int      // capture groups, group 0 included: the registers are 2*Groups
	Run    *RunPlan // the leading run
	Trans  [][128]ExecTrans
	End    []ExecTrans // per state: the step on "no character" at the end of the subject
}

// RunPlan is the leading run of an ExecPlan (see syntax.LeadingRun).
type RunPlan struct {
	In       [128]bool
	Min, Max int // Max < 0: unbounded
	Lit      byte
	Groups   []int
}

// ExecTrans is one transition of an ExecPlan's tail automaton.
type ExecTrans struct {
	Next     int16 // the target state, or ExecDead
	Ops      []ExecOp
	Match    bool // a match ends here (its registers are the ones BEFORE Ops, then MatchOps)
	MatchOps []ExecOp
}

// ExecOp sets register A to the current position, or with Reset, registers [A, B) to unset.
type ExecOp struct {
	Reset bool
	A, B  int16
}

// ExecDead is ExecTrans.Next for "no thread is left": the search stops.
const ExecDead int16 = -1

// JSLiteralExecPlan, set by the embedding JS engine (internal/js/runtime, at init) like JSLiteralTestDFA, is
// the regexp LITERAL /source/flags's ExecPlan with at most maxStates states, or nil.
var JSLiteralExecPlan func(source, flags string, maxStates int) *ExecPlan

// InlineExecPlan materializes re's ExecPlan, or nil: no leading run with a tail automaton, a named
// group, a tail state with more than one thread, a program it does not model, or more than maxStates
// states. The engine refuses sticky and d-flag literals before asking (internal/js/runtime).
func (re *Regexp) InlineExecPlan(maxStates int) *ExecPlan {
	fp := re.fast
	if fp == nil || fp.run == nil || fp.run.Tail == nil || re.namedGroups || re.RightToLeft() {
		return nil
	}
	lr := fp.run
	for _, in := range lr.Tail.Insts {
		if in.Op == syntax.NAssert {
			return nil // a state's behaviour would depend on the previous character's class
		}
	}
	d := newTDFA(lr.Tail, fp.groups, false)
	// With no assertion in the tail, a state behaves the same whatever class the previous character
	// had (the tagged DFA still keys its states by it), so the start for "no character" stands for
	// every start, and two states with the same threads and flags are one state of the plan.
	start := d.start(0)
	if start < 0 || d.cm.overflow {
		return nil
	}
	var classes []uint16
	seen := map[uint16]bool{}
	for b := 0; b < 128; b++ {
		if c := d.cm.ascii[b]; !seen[c] {
			seen[c] = true
			classes = append(classes, c)
		}
	}
	canon := func(t int32) string {
		st := &d.states[t]
		k := []byte{st.flags}
		for _, pc := range st.kernel {
			k = append(k, byte(pc), byte(pc>>8), byte(pc>>16), byte(pc>>24))
		}
		return string(k)
	}
	idx := map[string]int{canon(start): 0}
	order := []int32{start}
	type tr struct {
		next int32
		pr   *tprog
	}
	var trans []map[uint16]tr
	var ends []tr
	conv := func(ops []tdop) []ExecOp {
		out := make([]ExecOp, len(ops))
		for i, op := range ops {
			out[i] = ExecOp{Reset: op.reset, A: op.a, B: op.b}
		}
		return out
	}
	// step answers the cached transition's encoding (a row offset and flags); the state is its row.
	stateOf := func(t int32) int32 { return (t & tdfaRow) / int32(d.stride) }
	modeled := func(t int32, pr *tprog) bool {
		if t < 0 || d.cm.overflow || len(d.states[stateOf(t)].kernel) > 1 {
			return false
		}
		if pr == nil {
			return true
		}
		if pr.threads && !pr.inPlace {
			return false
		}
		return !pr.match || pr.matchSrc == 0
	}
	for k := 0; k < len(order); k++ {
		if len(order) > maxStates {
			return nil
		}
		s := order[k]
		if len(d.states[s].kernel) > 1 {
			return nil
		}
		m := map[uint16]tr{}
		for _, c := range classes {
			t, pr := d.step(s, c)
			if !modeled(t, pr) {
				return nil
			}
			t = stateOf(t)
			m[c] = tr{t, pr}
			if d.sflag[t]&sfDead == 0 {
				if _, ok := idx[canon(t)]; !ok {
					idx[canon(t)] = len(order)
					order = append(order, t)
				}
			}
		}
		e, epr := d.step(s, 0)
		if !modeled(e, epr) {
			return nil
		}
		e = stateOf(e)
		trans = append(trans, m)
		ends = append(ends, tr{e, epr})
	}
	mk := func(x tr) ExecTrans {
		et := ExecTrans{Next: ExecDead}
		if d.sflag[x.next]&sfDead == 0 {
			et.Next = int16(idx[canon(x.next)])
		}
		if x.pr != nil {
			if x.pr.threads {
				et.Ops = conv(x.pr.flatOps)
			}
			if x.pr.match {
				et.Match = true
				et.MatchOps = conv(x.pr.matchOps)
			}
		}
		return et
	}
	plan := &ExecPlan{Groups: fp.groups, Trans: make([][128]ExecTrans, len(order)), End: make([]ExecTrans, len(order)),
		Run: &RunPlan{In: lr.In, Min: lr.Min, Max: lr.Max, Lit: lr.Lit, Groups: append([]int(nil), lr.Groups...)}}
	for k := range order {
		for b := 0; b < 128; b++ {
			plan.Trans[k][b] = mk(trans[k][d.cm.ascii[b]])
		}
		plan.End[k] = mk(ends[k])
	}
	return plan
}

package tier2

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// escapeFeedback adds to int32Feedback the constructors construct instructions called, and for
// property accesses the direct entry each name was at.
type escapeFeedback struct {
	int32Feedback
	ctors map[int]*Fn
}

func (fb escapeFeedback) Constructor(fn *Fn, ip int) (*Fn, bool) {
	c, ok := fb.ctors[ip]
	return c, ok
}

func (escapeFeedback) Prop(fn *Fn, ip int) (int, int, bool) {
	var k uint16
	switch op, _, b, c := fn.Instr(ip); op {
	case bytecode.OpGetProp:
		k = c
	case bytecode.OpSetProp:
		k = b
	default:
		return 0, 0, false
	}
	own, ok := map[string]int{"x": 0, "y": 1, "q": 0}[constName(fn.Art, k)]
	return own, -1, ok
}

func (fb escapeFeedback) Operands(fn *Fn, ip int) (KindSet, KindSet) {
	switch op, _, _, _ := fn.Instr(ip); op {
	case bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		return SeenObject, SeenObject
	}
	return fb.int32Feedback.Operands(fn, ip)
}

func (escapeFeedback) Proto(*Fn, int) (uint32, int, bool)          { return 0, 0, false }
func (escapeFeedback) Shaped(*Fn, int) (uint32, uint32, int, bool) { return 0, 0, 0, false }
func (escapeFeedback) ShapeOwn(*Fn, int, uint32, bool) (int, bool) { return 0, false }

// TestTier2Escape: a birth nothing but field reads and stores sees makes no object, its frame states
// holding a virtual one; a birth something else sees, or one a safe point or a loop keeps, is made.
//
// The literals are mk's, built into f: the bytecode compiler already replaces one no other function
// sees by registers.
//
// Ablate: drop escape from Optimize; every virtual case makes its object.
func TestTier2Escape(t *testing.T) {
	const mk = `function mk(a, b){ return {x: a, y: b} } function mq(q){ return {q: q} }
		function P(x, y){ "use strict"; this.x = x; this.y = y } function g(o){} `
	for _, c := range []struct {
		name, src string
		// calls is what each call of f, in order, has built in ("" none).
		calls         []string
		virtual, made int
	}{
		{"literal", `function f(a){ var o = mk(a, 2); return o.x + o.y }`, []string{"mk"}, 1, 0},
		{"constructor", `function f(a){ var p = new P(a, a); return p.x + p.y }`, nil, 1, 0},
		{"field changed", `function f(a){ var o = mk(a, 2); o.x = o.x + 1; return o.x }`, []string{"mk"}, 1, 0},
		{"two names", `function f(a){ var o = mk(a, 2); var p = o; p.x = 5; return o.x + a }`, []string{"mk"}, 1, 0},
		{"identity", `function f(a){ var o = mk(a, 2), p = o; if (o !== p || o === a || !o || o === null || o === undefined) return 0; return o.x }`, []string{"mk"}, 1, 0},
		{"per iteration", `function f(a){ var s = 0; for (var i = 0; i < a; i++) { var v = new P(i, 1); s += v.x } return s }`, nil, 1, 0},
		{"stored value", `function f(a){ var q = mk(a, 1); var o = mq(q); return o.q }`, []string{"mk", "mq"}, 1, 1},
		{"returned", `function f(a){ var o = mk(a, 2); return o }`, []string{"mk"}, 0, 1},
		{"passed", `function f(a){ var o = mk(a, 2); g(o); return a }`, []string{"mk", ""}, 0, 1},
		{"live across a call", `function f(a){ var o = mk(a, 2); g(a); return o.x }`, []string{"mk", ""}, 0, 1},
		{"loop carried", `function f(a){ var p = new P(0, 0); for (var i = 0; i < a; i++) p = new P(p.x + 1, 0); return p.x }`, nil, 0, 2},
		{"joined", `function f(a){ var o; if (a > 0) o = mk(1, 1); else o = mk(2, 2); return o.x }`, []string{"mk", "mk"}, 0, 2},
	} {
		art := compile(t, mk+c.src)
		fn := fnNamed(t, art, "f")
		fb := escapeFeedback{int32Feedback: int32Feedback{map[int]*Fn{}}, ctors: map[int]*Fn{}}
		for ip, call := 0, 0; ip < fn.Len(); ip++ {
			switch op, _, _, _ := fn.Instr(ip); op {
			case bytecode.OpConstruct:
				fb.ctors[ip] = fnNamed(t, art, "P")
			case bytecode.OpCall:
				if name := c.calls[call]; name != "" {
					fb.callees[ip] = fnNamed(t, art, name)
				}
				call++
			}
		}
		opt := DefaultOptions()
		opt.Alloc, opt.Escape = true, true
		f, err := Build(fn, fb, opt)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := Optimize(f); err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, f)
		}
		made := count(f, OpNewObject, RepNone) + count(f, OpNewInstance, RepNone)
		if f.Virtual != c.virtual || made != c.made || count(f, OpCheckBirth, RepNone) != c.virtual {
			t.Errorf("%s: %d virtual, %d made, want %d and %d\n%s", c.name, f.Virtual, made, c.virtual, c.made, f)
			continue
		}
		// No guard may hold the birth itself: it is the prototype, not the object.
		for _, b := range f.Blocks {
			for _, v := range b.Values {
				for s := v.State; s != nil; s = s.Outer {
					for r, x := range s.Regs {
						if x != nil && resolve(x).Op == OpCheckBirth {
							t.Errorf("%s: v%d's state holds a virtual birth in r%d\n%s", c.name, v.ID, r, f)
						}
					}
				}
			}
		}
	}
}

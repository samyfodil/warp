//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// owedExit is the exit code runTemplate gives a template's owed exits (Template.Owed).
const owedExit = 3

// TestPyMoveTemplate: a Python MOV's template moves every pair of values the way the interpreter's set
// does, counts included, or hands off having changed nothing, of a dead value (a revival). Over an old
// value whose count would reach zero it moves the value and leaves the old one at mem.HdrPyOwed, its
// count and the dying source untouched, for Go at an owed exit. With the source dying after it, the
// source is unbound and the value's count ends where it was (docs/75).
func TestPyMoveTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	shared, _ := r.newList([]Value{Int(1)})
	r.incRef(shared) // held twice: a move over it leaves it alive
	lonely, _ := r.newList(nil)
	immortal, _ := r.newTuple([]Value{None})
	*r.m.CellPrefixWord(mem.Ref(immortal.Payload)) |= rcImmortal
	dead, _ := r.newList(nil)
	*r.m.CellPrefixWord(mem.Ref(dead.Payload)) |= rcDead
	str, _ := r.newStr("s")
	values := []Value{Int(3), Float(2.5), None, Bool(true), str, Value{}, shared, lonely, immortal, dead}
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	for _, moved := range []bool{false, true} {
		var deaths []uint16
		if moved {
			deaths = []uint16{2}
		}
		for _, old := range values {
			for _, v := range values {
				name := fmt.Sprintf("moved=%v old=%#x new=%#x", moved, old, v)
				same := old != (Value{}) && old == v
				c, ok := counted(v)
				newDead := ok && *r.m.CellPrefixWord(c)&(rcDead|rcImmortal) == rcDead
				if same && !newDead {
					r.incRef(v) // both slots hold it
				}
				oldAlive := countOf(r, old) == -1 || countOf(r, old) >= 2
				beforeOld, beforeNew := countOf(r, old), countOf(r, v)
				slotBytes(window, 1, old)
				slotBytes(window, 2, v)
				got := runTemplate(t, bytecode.OpMov, 1, 2, 0, deaths, window, arena)
				switch {
				case newDead:
					if got != 0 || slotOf(window, 1) != old || slotOf(window, 2) != v || countOf(r, old) != beforeOld || countOf(r, v) != beforeNew {
						t.Errorf("%s: exit %d: want a handoff, nothing changed", name, got)
					}
					continue
				case !oldAlive:
					owed := Value{Kind: r.m.ReadUint64(mem.HdrPyOwed), Payload: r.m.ReadUint64(mem.HdrPyOwed + 8)}
					wantNew := beforeNew
					if beforeNew >= 0 {
						wantNew++
					}
					if got != owedExit || slotOf(window, 1) != v || slotOf(window, 2) != v || owed != old || countOf(r, old) != beforeOld || countOf(r, v) != wantNew {
						t.Errorf("%s: exit %d, slots %#x %#x, owed %#x, counts %d %d: want an owed exit leaving the old value", name, got, slotOf(window, 1), slotOf(window, 2), owed, countOf(r, old), countOf(r, v))
					}
					r.m.WriteUint64(mem.HdrPyOwed, 0)
					r.m.WriteUint64(mem.HdrPyOwed+8, 0)
					if beforeNew >= 0 {
						r.decRef(v)
					}
					continue
				case got != 1 || slotOf(window, 1) != v:
					t.Errorf("%s: exit %d, slot %#x", name, got, slotOf(window, 1))
				case moved && slotOf(window, 2) != (Value{}):
					t.Errorf("%s: source %#x, want it unbound", name, slotOf(window, 2))
				case !moved && slotOf(window, 2) != v:
					t.Errorf("%s: source %#x changed", name, slotOf(window, 2))
				}
				wantNew := beforeNew
				if !moved && beforeNew >= 0 {
					wantNew++
				}
				if same && beforeNew >= 0 {
					wantNew--
				}
				if countOf(r, v) != wantNew {
					t.Errorf("%s: new count %d, want %d", name, countOf(r, v), wantNew)
				}
				if !same && beforeOld >= 0 && countOf(r, old) != beforeOld-1 {
					t.Errorf("%s: old count %d, want %d", name, countOf(r, old), beforeOld-1)
				}
				// Back to the counts before: the old value's reference returns, the new one's goes.
				r.incRef(old)
				if !moved {
					r.decRef(v)
				}
				if same {
					r.decRef(v)
				}
			}
		}
	}
}

// TestPyClearTemplate: a MOV into a slot that dies at it only empties the slot: the old value is let go
// of as the write does or, at a count that would reach zero, left at mem.HdrPyOwed with its count for Go
// at an owed exit. The source and its count are untouched, a dead source too. A source dying with it
// is let go of after, or, at a last reference, left to Go at the owed exit with the slot it holds.
func TestPyClearTemplate(t *testing.T) {
	r := newOpsRuntime(t)
	shared, _ := r.newList([]Value{Int(1)})
	r.incRef(shared)
	lonely, _ := r.newList(nil)
	dead, _ := r.newList(nil)
	*r.m.CellPrefixWord(mem.Ref(dead.Payload)) |= rcDead
	str, _ := r.newStr("s")
	values := []Value{Int(3), None, str, Value{}, shared, lonely, dead}
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	owed := func() Value {
		v := Value{Kind: r.m.ReadUint64(mem.HdrPyOwed), Payload: r.m.ReadUint64(mem.HdrPyOwed + 8)}
		r.m.WriteUint64(mem.HdrPyOwed, 0)
		r.m.WriteUint64(mem.HdrPyOwed+8, 0)
		return v
	}
	for _, old := range values {
		for _, v := range values {
			name := fmt.Sprintf("old=%#x new=%#x", old, v)
			same := old != (Value{}) && old == v && countOf(r, v) >= 0 && v != dead
			if same {
				r.incRef(v) // both slots hold it
			}
			beforeOld, beforeNew := countOf(r, old), countOf(r, v)
			slotBytes(window, 1, old)
			slotBytes(window, 2, v)
			got := runTemplate(t, bytecode.OpMov, 1, 2, 0, []uint16{1}, window, arena)
			wantOld, wantNew := beforeOld, beforeNew
			switch {
			case beforeOld == 1:
				if got != owedExit || owed() != old {
					t.Errorf("%s: exit %d: want an owed exit leaving the old value", name, got)
				}
			case got != 1:
				t.Errorf("%s: exit %d, want the next instruction", name, got)
			case beforeOld > 1:
				wantOld--
				if same {
					wantNew--
				}
			}
			if slotOf(window, 1) != (Value{}) || slotOf(window, 2) != v || countOf(r, old) != wantOld || countOf(r, v) != wantNew {
				t.Errorf("%s: slots %#x %#x, counts %d %d, want empty, the source, %d %d", name, slotOf(window, 1), slotOf(window, 2), countOf(r, old), countOf(r, v), wantOld, wantNew)
			}
			if wantOld != beforeOld {
				r.incRef(old)
			}
			if same {
				r.decRef(v)
			}
		}
	}
	for _, c := range []struct {
		old, v    Value
		exit      uint64
		owed      Value
		vCount    int
		sourceSet bool
	}{
		{Int(1), shared, 1, Value{}, 1, false},
		{lonely, shared, owedExit, lonely, 2, true},
		{Int(1), lonely, owedExit, Value{}, 1, true},
	} {
		name := fmt.Sprintf("dying source: old=%#x new=%#x", c.old, c.v)
		slotBytes(window, 1, c.old)
		slotBytes(window, 2, c.v)
		got := runTemplate(t, bytecode.OpMov, 1, 2, 0, []uint16{1, 2}, window, arena)
		wantSource := Value{}
		if c.sourceSet {
			wantSource = c.v
		}
		if got != c.exit || owed() != c.owed || slotOf(window, 1) != (Value{}) || slotOf(window, 2) != wantSource || countOf(r, c.v) != c.vCount {
			t.Errorf("%s: exit %d, slots %#x %#x, count %d", name, got, slotOf(window, 1), slotOf(window, 2), countOf(r, c.v))
		}
		if c.vCount == 1 && c.v == shared {
			r.incRef(shared)
		}
	}
}

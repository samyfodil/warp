package runtime

// Tests for the "expression-gaps" test262 slice: the comma operator, compound member
// assignment, and the delete operator. Each clears a real test262 compile blocker.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ── comma operator (SeqExpr) ─────────────────────────────────────────────────

func TestRunCommaOperator(t *testing.T) {
	// The comma operator yields its last operand.
	wantNumber(t, "1, 2, 3", runSrc(t, "1, 2, 3"), 3)
	wantNumber(t, "(1 + 1, 2 + 2, 3 + 3)", runSrc(t, "(1 + 1, 2 + 2, 3 + 3)"), 6)

	// Earlier operands run for their side effects; only the last is the value.
	wantNumber(t, "side effects", runSrc(t, "var x = 0; (x = 5, x + 1)"), 6)

	// The side effect persists in the binding (left-to-right evaluation).
	wantNumber(t, "persisted side effect", runSrc(t, "var x = 1; (x = x + 10, 99); x"), 11)
}

// ── compound member assignment (CompoundMemberAssign) ────────────────────────

func TestRunCompoundMemberAssign(t *testing.T) {
	// Arithmetic compound assignment on a static member target.
	wantNumber(t, "o.x += static", runSrc(t, "var o = {x: 5}; o.x += 3; o.x"), 8)
	wantNumber(t, "o.x += yields", runSrc(t, "var o = {x: 5}; o.x += 3"), 8) // assignment yields stored value
	wantNumber(t, "o.x *=", runSrc(t, "var o = {x: 4}; o.x *= 2; o.x"), 8)
	wantNumber(t, "o.x -=", runSrc(t, "var o = {x: 10}; o.x -= 4; o.x"), 6)
	wantNumber(t, "o.x **=", runSrc(t, "var o = {x: 2}; o.x **= 3; o.x"), 8)
	wantNumber(t, "o.x &=", runSrc(t, "var o = {x: 6}; o.x &= 3; o.x"), 2)

	// Arithmetic compound assignment on a computed (index) target.
	wantNumber(t, "a[i] *= computed", runSrc(t, "var a = [1, 2, 3]; a[1] *= 5; a[1]"), 10)
	wantNumber(t, "o[k] +=", runSrc(t, "var o = {q: 7}; var k = 'q'; o[k] += 1; o[k]"), 8)

	// The object and key sub-expressions are evaluated exactly once.
	wantNumber(t, "obj evaluated once", runSrc(t,
		"var n = 0; function f(){ n += 1; return o; } var o = {x: 1}; f().x += 10; n"), 1)

	// Logical compound assignment: short-circuit means no store on the skipped branch.
	wantNumber(t, "||= truthy keeps", runSrc(t, "var o = {x: 5}; o.x ||= 9; o.x"), 5)
	wantNumber(t, "||= falsy stores", runSrc(t, "var o = {x: 0}; o.x ||= 9; o.x"), 9)
	wantNumber(t, "&&= truthy stores", runSrc(t, "var o = {x: 5}; o.x &&= 9; o.x"), 9)
	wantNumber(t, "&&= falsy keeps", runSrc(t, "var o = {x: 0}; o.x &&= 9; o.x"), 0)
	wantNumber(t, "??= nullish stores", runSrc(t, "var o = {x: undefined}; o.x ??= 9; o.x"), 9)
	wantNumber(t, "??= present keeps", runSrc(t, "var o = {x: 0}; o.x ??= 9; o.x"), 0)

	// ||= must NOT call [[Set]] when it short-circuits: a side effect in the value is skipped.
	wantNumber(t, "||= skips rhs side effect", runSrc(t,
		"var hits = 0; var o = {x: 5}; o.x ||= (hits = 1, 9); hits"), 0)
}

// ── delete operator ──────────────────────────────────────────────────────────

func TestRunDelete(t *testing.T) {
	// delete of an existing own property: returns true and the property is gone.
	if got := runSrc(t, "var o = {x: 5}; delete o.x"); got != value.True {
		t.Errorf("delete o.x = %v, want true", got)
	}
	if got := runSrc(t, "var o = {x: 5}; delete o.x; o.x"); got != value.Undefined {
		t.Errorf("o.x after delete = %v, want undefined", got)
	}
	// delete of an absent property still succeeds (true).
	if got := runSrc(t, "var o = {}; delete o.missing"); got != value.True {
		t.Errorf("delete o.missing = %v, want true", got)
	}
	// Computed delete.
	if got := runSrc(t, "var o = {x: 5}; var k = 'x'; delete o[k]; o.x"); got != value.Undefined {
		t.Errorf("o.x after delete o[k] = %v, want undefined", got)
	}

	// Sibling properties survive the swap-with-last removal (delete a middle property, the
	// others remain readable). Sum the survivors.
	wantNumber(t, "siblings survive delete", runSrc(t,
		"var o = {a: 1, b: 2, c: 3, d: 4}; delete o.b; o.a + o.c + o.d"), 8)
	if got := runSrc(t, "var o = {a: 1, b: 2, c: 3, d: 4}; delete o.b; o.b"); got != value.Undefined {
		t.Errorf("o.b after delete = %v, want undefined", got)
	}

	// delete on a nullish base is a TypeError (observed via try/catch).
	wantNumber(t, "delete nullish throws", runSrc(t,
		"var u; var caught = 0; try { delete u.x; } catch (e) { caught = 1; } caught"), 1)

	// delete of a non-reference yields true and still runs the operand's side effects.
	if got := runSrc(t, "delete (1, 2)"); got != value.True {
		t.Errorf("delete (1, 2) = %v, want true", got)
	}
	wantNumber(t, "delete runs operand side effect", runSrc(t,
		"var n = 0; delete (n = 7); n"), 7)
}

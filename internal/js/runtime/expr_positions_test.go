package runtime

import "testing"

// TestExprPositions checks where a frame points when an operator, a conversion or a store in it runs
// user code that throws, against node: V8's expression positions (compiler expressionPos).
func TestExprPositions(t *testing.T) {
	checkNodeFixture(t, "expr_positions")
}

// TestFoldPositions checks the positions in a call the compiler folds to one instruction (push,
// charCodeAt, the Math and predicate folds) against node: a construct in its argument keeps its own,
// an await in it parks at its own, and the call the fold makes on a guard miss is at the fold's.
//
// Ablate: drop OpArrayPush from isCallShaped (push and await take the push's column).
func TestFoldPositions(t *testing.T) {
	checkNodeFixture(t, "fold_positions")
}

// TestMethodCallSites checks a method call whose method cannot be read or called, inside a function,
// against node, whatever the call compiles to: the message names the callee as the source has it (a
// builtin fold's refusal, too) and the read points at the property name.
//
// Ablate: in emitMethodGet, emit the GETPROP without its mark (reads take the receiver's column), or
// drop the OpBuiltinFold arms' callable check (the folds' rows say "undefined is not a function").
func TestMethodCallSites(t *testing.T) {
	checkNodeFixture(t, "method_call_sites")
}

// TestMemberReadSites checks where a member read that throws reports itself, against node: at the
// property name until the chain has a call or a `?.`, at the `.` or `?.` after.
//
// Ablate: in parseDotMember, keep the name's position when called.
func TestMemberReadSites(t *testing.T) {
	checkNodeFixture(t, "member_read_sites")
}

// TestEvalPositions checks where a frame making a direct eval points when the eval's source does not
// compile, and when its code throws, against node: the source is checked before the eval's call, at
// the position V8's ResolvePossiblyDirectEval has (compiler noteEval).
//
// Ablate: in frameSourcePos, skip the frameEvalResolve arm (the frames take the eval's column), or
// drop the callee's readPos in the env-name call (nested takes the statement's column).
func TestEvalPositions(t *testing.T) {
	checkNodeFixture(t, "eval_positions")
}

// TestTDZPositions checks the message and frame of a binding read or written in its dead zone, of
// `this` before super() and of a derived constructor's return, against node.
func TestTDZPositions(t *testing.T) {
	checkNodeFixture(t, "tdz_positions")
}

package runtime

import (
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/value"
)

// The lowering's inline matcher for `/re/.test(s)` (internal/compile/lower_regexplit.go) needs the
// literal's compiled matcher at LOWERING time, and only the VM knows which literals are valid and how
// a literal compiles. This hands it the VM's own pure answer: regExpParse -- the validation and
// compilation every literal evaluation runs -- then the matcher's anchored DFA. A literal the VM would
// reject gets no inline matcher, so its evaluation still raises its SyntaxError (from the exit). The
// hook lives in regexp2 because this package cannot import internal/compile (compile's tests import it).
func init() {
	regexp2.JSLiteralTestDFA = regExpInlineTestDFA
	regexp2.JSLiteralSet = regExpInlineLiterals
	regexp2.JSLiteralExecPlan = regExpInlineExecPlan
}

// regExpInlineExecPlan is regexp2.JSLiteralExecPlan. Sticky and d-flag literals are refused: the plan
// models an unanchored search from 0 and the plain result (no indices).
func regExpInlineExecPlan(pattern, flags string, maxStates int) *regexp2.ExecPlan {
	bits, prog, msg := regExpParse(pattern, flags)
	if msg != "" || bits&(value.ReSticky|value.ReHasIndices) != 0 {
		return nil
	}
	return prog.InlineExecPlan(maxStates)
}

// regExpInlineLiterals is regexp2.JSLiteralSet. A sticky literal is refused: its match is anchored at
// lastIndex 0, which the inline search (a match anywhere) does not model.
func regExpInlineLiterals(pattern, flags string) [][]byte {
	bits, prog, msg := regExpParse(pattern, flags)
	if msg != "" || bits&value.ReSticky != 0 {
		return nil
	}
	return prog.InlineLiterals()
}

// regExpInlineTestDFA is regexp2.JSLiteralTestDFA. A sticky literal is refused: the DFA is the
// unanchored (seeding) one MatchSubject runs, whose anchoring comes from the pattern, never from y.
func regExpInlineTestDFA(pattern, flags string, maxStates int) *regexp2.TestDFA {
	bits, prog, msg := regExpParse(pattern, flags)
	if msg != "" || bits&value.ReSticky != 0 {
		return nil
	}
	return prog.InlineTestDFA(maxStates)
}

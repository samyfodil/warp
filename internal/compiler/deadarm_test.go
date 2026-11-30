package compiler

import (
	"strings"
	"testing"
)

func TestLiteralBranchesDropDeadCode(t *testing.T) {
	cases := []struct {
		name, src string
		calls     int // CALL sites left
	}{
		{"if_true", `function f(x){ if (true) { x(1) } else { x(2) } }`, 1},
		{"if_zero", `function f(x){ if (0) { x(1) } else { x(2) } }`, 1},
		{"if_no_else", `function f(x){ if (false) { x(1) } }`, 0},
		{"if_folded_compare", `function f(x){ if (1 < 2) x(1); else x(2); }`, 1},
		{"if_folded_arith", `function f(x){ if (3 % 3) x(1); else x(2); }`, 1},
		{"cond_true", `function f(x){ return 1 ? x(1) : x(2); }`, 1},
		{"cond_not_zero", `function f(x){ return !0 ? x(1) : x(2); }`, 1},
		{"while_false", `function f(x){ while (0) { x(1) } }`, 0},
		{"dowhile_false", `function f(x){ do { x(1) } while (false); }`, 1},
		{"and_literal", `function f(x){ if (false && x()) x(1); else x(2); }`, 1},
		{"or_literal", `function f(x){ if (true || x()) x(1); else x(2); }`, 1},
		{"after_return", `function f(x){ return 1; x(1); x(2); }`, 0},
		{"after_throw", `function f(x){ throw 1; x(1); }`, 0},
		{"after_break", `function f(x){ for (;;) { break; x(1); } }`, 0},
		{"after_continue", `function f(x){ for (var i = 0; i < 2; i++) { continue; x(1); } }`, 0},
		{"live_arm_kept", `function f(x){ if (x) x(1); else x(2); }`, 2},
		{"dead_break_kept", `function f(x){ for (;;) { if (0) break; x(1); } }`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := disasmOf(t, tc.src)
			if got := strings.Count(d, "CALL"); got != tc.calls {
				t.Fatalf("CALL sites = %d, want %d\n%s", got, tc.calls, d)
			}
		})
	}
}

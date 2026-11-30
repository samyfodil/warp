//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestHandlerKernels: try blocks run their handler pushes and pops in machine code, and a throw still
// lands in the catch or finally the bytecode tier lands in. Only the first push, which makes the
// handler stack, hands off.
func TestHandlerKernels(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"no throw", `function f(i) { try { return i + 1; } catch (e) { return -1; } } var r = 0; for (var i = 0; i < 50; i++) r += f(i); r`, 1},
		{"caught", `function f(i) { try { if (i % 3 == 0) throw i; return i; } catch (e) { return e * 100; } } var r = 0; for (var i = 0; i < 50; i++) r += f(i); r`, 1},
		{"nested", `function f(i) { var s = ""; try { try { if (i % 2) throw "a"; s += "x"; } catch (e) { s += e; throw "b"; } finally { s += "f"; } } catch (e) { s += e; } return s; }
			var r = ""; for (var i = 0; i < 50; i++) r += f(i); r`, 1},
		{"finally return", `function f(i) { try { return i; } finally { if (i % 5 == 0) i = -i; } } var r = 0; for (var i = 0; i < 50; i++) r += f(i); r`, 1},
		{"deep", `function g(i) { if (i % 4 == 0) throw new Error("e" + i); return i; } function f(i) { try { return g(i); } catch (e) { return e.message.length; } }
			var r = 0; for (var i = 0; i < 50; i++) r += f(i); r`, 1},
		{"loop", `function f(n) { var s = 0; for (var i = 0; i < n; i++) { try { if (i % 7 == 0) throw i; s += i; } catch (e) { s -= e; } } return s; } f(500)`, 1},
		{"generator", `function* g(n) { for (var i = 0; i < n; i++) { try { if (i % 3 == 0) throw i; yield i; } catch (e) { yield -e; } } } var r = 0; for (var v of g(60)) r += v; r`, 2}, // its own handler stack and the caller's
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpPushHandler || op == bytecode.OpPopHandler {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d handler handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

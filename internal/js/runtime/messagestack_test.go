package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func detailText(frames []StackFrame) string {
	var b []string
	for _, f := range frames {
		if f.IsEval {
			b = append(b, fmt.Sprintf("[eval] (%s:%d:%d)", f.ScriptName, f.Line, f.Column))
			break
		}
		if f.FunctionName == "" {
			b = append(b, fmt.Sprintf("%s:%d:%d", f.ScriptName, f.Line, f.Column))
		} else {
			b = append(b, fmt.Sprintf("%s (%s:%d:%d)", f.FunctionName, f.ScriptName, f.Line, f.Column))
		}
	}
	return strings.Join(b, " | ")
}

// TestMessageStack: with SetCaptureStackTraceForUncaughtExceptions, the stack trace of the message
// of an uncaught throw, as node's --trace-uncaught prints it ("Thrown at:"): an error's own, as it
// was made, at most the frame limit whatever Error.stackTraceLimit is (0, or not a Number); a
// primitive's, from where it was thrown, past a builtin's frame, ending at eval code; the trace
// Error.captureStackTrace took for an object; the place an engine error was raised, inside a
// function another one runs inlined too. The want is node 23's.
//
// Ablate: have throwDetail return Undefined (primitive, builtin, caught-first and eval fail); trim
// the detailed capture to Error.stackTraceLimit (limit-zero and deep-limit fail); require
// [[ErrorData]] in errorDetail (captured-object fails).
func TestMessageStack(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"error", "function f() {\n  throw new Error('a');\n}\nfunction g() {\n  f();\n}\ng();",
			"f (test.js:2:9) | g (test.js:5:3) | test.js:7:1"},
		{"primitive", "function f() {\n  throw 1;\n}\nf();", "f (test.js:2:3) | test.js:4:1"},
		{"read", "function g(o) {\n  return o.x;\n}\ng(null);", "g (test.js:2:12) | test.js:4:1"},
		{"inlined", "function g(o) { return o.x }\nfunction f() { return g(null) }\nf()",
			"g (test.js:1:26) | f (test.js:2:23) | test.js:3:1"},
		{"limit-zero", "Error.stackTraceLimit = 0;\nfunction f() {\n  throw new Error('z');\n}\nf();",
			"f (test.js:3:9) | test.js:5:1"},
		{"limit-none", "Error.stackTraceLimit = undefined;\nfunction f() {\n  throw new Error('u');\n}\nf();",
			"f (test.js:3:9) | test.js:5:1"},
		{"deep-limit", "Error.stackTraceLimit = 2;\nfunction r(n) {\n  if (n === 0) throw new Error('d');\n  r(n - 1);\n}\nr(12);",
			"r (test.js:3:22)" + strings.Repeat(" | r (test.js:4:3)", 9)},
		{"builtin", "[1].forEach(function cb() {\n  throw 2;\n});", "cb (test.js:2:3) | test.js:1:5"},
		{"captured-object", "const o = {};\nfunction h() {\n  Error.captureStackTrace(o);\n}\nh();\nthrow o;",
			"h (test.js:3:9) | test.js:5:1"},
		{"rethrown", "function mk() {\n  return new Error('m');\n}\nconst e = mk();\nfunction t() {\n  throw e;\n}\nt();",
			"mk (test.js:2:10) | test.js:4:11"},
		{"caught-first", "try { throw 7; } catch {}\nfunction f() {\n  throw 7;\n}\nf();", "f (test.js:3:3) | test.js:5:1"},
		{"eval", "function g() {\n  eval('throw 1');\n}\ng();", "[eval] (:1:1)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, native := range []bool{false, true} {
				for _, stress := range []bool{false, true} {
					v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
					v.SetCaptureStackTraceForUncaughtExceptions(true, 10)
					if err := v.LoadProgram(p); err != nil {
						t.Fatalf("LoadProgram: %v", err)
					}
					if err := v.InstallBuiltins(); err != nil {
						t.Fatalf("InstallBuiltins: %v", err)
					}
					v.mem.SetGCStress(stress)
					_, err := v.Run()
					var te *ThrownError
					if !errors.As(err, &te) {
						t.Fatalf("native=%v: no throw: %v", native, err)
					}
					frames, ok := v.MessageStack(te.Value, true)
					if got := detailText(frames); !ok || got != tc.want {
						t.Errorf("native=%v stress=%v:\n got: %s (%v)\nwant: %s", native, stress, got, ok, tc.want)
					}
				}
			}
		})
	}
}

// TestMessageStackOff: without SetCaptureStackTraceForUncaughtExceptions, a message keeps no stack
// trace, and an error captures only the frames Error.stackTraceLimit asks for.
func TestMessageStackOff(t *testing.T) {
	p := compileProgram(t, "function f() {\n  throw new Error('a');\n}\nf();")
	v := New(mem.New(1<<24, 1<<18))
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	_, err := v.Run()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("no throw: %v", err)
	}
	if frames, ok := v.MessageStack(te.Value, true); ok {
		t.Errorf("a stack trace with capture off: %s", detailText(frames))
	}
	if _, _, ok := v.privateSlot(te.Value.Ref(), errorDetailKey); ok {
		t.Error("an error kept a detailed trace with capture off")
	}
}

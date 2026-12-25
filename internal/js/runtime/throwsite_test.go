package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func siteText(s ThrowSite, ok bool) string {
	if !ok {
		return "none"
	}
	name := s.Script
	if name == "" {
		name = "-"
	}
	if s.SourceMappingURL != "" {
		return fmt.Sprintf("%s %d:%d %s map=%s", name, s.Line, s.Start, s.Text, s.SourceMappingURL)
	}
	return fmt.Sprintf("%s %d:%d %s", name, s.Line, s.Start, s.Text)
}

// TestThrowSite: the site of an uncaught throw is V8's message location of it, where node's report
// puts its caret: the throw statement (not the error's creation), the property read that failed,
// the place in a JSON text, the yield a generator was thrown into, a line of eval or Function code
// (a script with no name); a script with a sourceURL is named by it, as node's report names it,
// and the site carries its sourceMappingURL; a throw that goes on through a builtin or out of a
// finally keeps its site, even past more throws caught in the finally than the sites kept, and a
// catch that throws again makes a new one, as does a throw statement in the finally. The want is
// node's report of each.
//
// Ablate: return at the top of noteThrow (every case but json and gen-throw fails); drop the
// throwStmtAt test from noteThrow (finally-throw fails); have caughtThrow do nothing (finally-many
// fails); drop the markPoint of the ThrowStmt in the compiler (stmt and eval fail).
func TestThrowSite(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"stmt", "function f() {\n  throw new Error('a');\n}\nf();", "test.js 2:2   throw new Error('a');"},
		{"catch-rethrow", "const e = new Error('b');\ntry {\n  throw e;\n} catch (x) {\n  throw x;\n}", "test.js 5:2   throw x;"},
		{"finally", "const e = new Error('c');\ntry {\n  throw e;\n} finally {\n  e.n = 1;\n}", "test.js 3:2   throw e;"},
		{"finally-many", "const e = new Error('c');\ntry {\n  throw e;\n} finally {\n  for (let i = 0; i < 20; i++) try { throw i; } catch {}\n}", "test.js 3:2   throw e;"},
		{"finally-throw", "const e = new Error('h');\ntry {\n  throw e;\n} finally {\n  throw e;\n}", "test.js 5:2   throw e;"},
		{"map", "const e = new Error('d');\n[1].map(function f() {\n  throw e;\n});", "test.js 3:2   throw e;"},
		{"apply", "const e = new Error('d');\nReflect.apply(function f() {\n  throw e;\n}, null, []);", "test.js 3:2   throw e;"},
		{"read", "const o = null;\nfunction g() {\n  return o.x;\n}\ng();", "test.js 3:11   return o.x;"},
		{"json", "JSON.parse('[1,\\n 2,,]');", "- 2:3  2,,]"},
		{"gen-throw", "function* g() {\n  yield 1;\n}\nconst it = g();\nit.next();\nit.throw(new Error('e'));", "test.js 2:2   yield 1;"},
		{"eval", "eval('1;\\n  throw new Error(\"f\")');", "- 2:2   throw new Error(\"f\")"},
		{"function", "new Function('a', '\\n  throw 1')();", "- 4:2   throw 1"},
		{"primitive", "throw 42;", "test.js 1:0 throw 42;"},
		{"source-url", "throw 1;\n//# sourceURL=n.js", "n.js 1:0 throw 1;"},
		{"eval-source-url", "eval('1;\\n  throw new Error(\"f\")\\n//# sourceURL=e.js');", "e.js 2:2   throw new Error(\"f\")"},
		{"source-mapping-url", "throw 1;\n//# sourceMappingURL=m.map", "test.js 1:0 throw 1; map=m.map"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, native := range []bool{false, true} {
				v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				_, err := v.Run()
				var te *ThrownError
				if !errors.As(err, &te) {
					t.Fatalf("native=%v: no throw: %v", native, err)
				}
				if got := siteText(v.ThrowSite(te.Value)); got != tc.want {
					t.Errorf("native=%v:\n got: %s\nwant: %s", native, got, tc.want)
				}
			}
		})
	}
}

// TestErrorSite: where a report of an error no throw is known for points (a rejection's): the first
// frame of its trace with a script, past a builtin's frame; the trace Error.captureStackTrace took
// for it; none once its stack was read or set, as V8 keeps the frames or the formatted stack -- with
// Error.prototype.stack, and with V8's own accessor on each error (v8, as node runs).
//
// Ablate: drop the capturedStack test from ErrorSite (set-v8 fails); drop the errorStackKey test
// (read and read-v8 fail); drop the capturedTraceKey lookup (captured fails).
func TestErrorSite(t *testing.T) {
	cases := []struct {
		name, src, want string
		v8              bool
	}{
		{"builtin", "function f() {\n  return [1].map(Error)[0];\n}\nf()", "test.js 2:13   return [1].map(Error)[0];", false},
		{"read", "const e = new Error('x');\ne.stack;\ne", "none", false},
		{"read-v8", "const e = new Error('x');\ne.stack;\ne", "none", true},
		{"set-v8", "const e = new Error('x');\ne.stack = 'S';\ne", "none", true},
		{"unread-v8", "const e = new Error('x');\ne", "test.js 1:10 const e = new Error('x');", true},
		{"captured", "function mk() {\n  const o = new Error('y');\n  Error.captureStackTrace(o);\n  return o;\n}\nmk()", "test.js 3:8   Error.captureStackTrace(o);", false},
		{"other-captured", "const e = new Error('z');\nError.captureStackTrace({});\ne", "test.js 1:10 const e = new Error('z');", false},
		{"primitive", "42", "none", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var opts []Option
			if tc.v8 {
				opts = append(opts, WithoutFeatures(FeatureErrorStackAccessor))
			}
			for i, r := range runBothTiersVM(t, tc.src, opts...) {
				if got := siteText(r.vm.ErrorSite(r.v)); got != tc.want {
					t.Errorf("native=%v:\n got: %s\nwant: %s", i == 1, got, tc.want)
				}
			}
		})
	}
}

type tierRun struct {
	vm *VM
	v  value.Value
}

func runBothTiersVM(t *testing.T, src string, opts ...Option) [2]tierRun {
	t.Helper()
	p := compileProgram(t, src)
	var out [2]tierRun
	for i, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), append(boolOpt(native), opts...)...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		r, err := v.Run()
		if err != nil {
			t.Fatalf("run (native=%v): %v", native, err)
		}
		out[i] = tierRun{v, r}
	}
	return out
}

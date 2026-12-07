package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// TestNewRegExpKernel checks a regexp literal's machine-code birth (jitcore.HandNewRegExp) against the
// bytecode tier under GC stress, and counts the evaluations that hand off with no stress (whose
// collections empty the allocation buffer): a literal's first, which validates it and enters it in the
// VM's literal table, and none after.
func TestNewRegExpKernel(t *testing.T) {
	var many strings.Builder
	for i := range 200 {
		fmt.Fprintf(&many, "function g%d() { return /p%d+/g; }\n", i, i)
	}
	many.WriteString("var r = 0; for (var k = 0; k < 3; k++) {\n")
	for i := range 200 {
		fmt.Fprintf(&many, "r += g%d().source.length + g%d().lastIndex;\n", i, i)
	}
	many.WriteString("} r")
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"fresh", `function f() { return /a+/g; } var a = f(), r = 0;
			for (var i = 0; i < 50; i++) { var x = f(); r += (x !== a) + x.lastIndex + (x.source === "a+") + x.global; }
			r + "," + (f() !== f()) + "," + (Object.getPrototypeOf(f()) === RegExp.prototype)`, 1},
		{"exec", `function f(s) { var re = /(\d+)-(\d+)/g, m, t = 0; while ((m = re.exec(s))) t += +m[1] + +m[2] + re.lastIndex; return t; }
			var r = 0; for (var i = 0; i < 50; i++) r += f("1-2 30-40 " + i + "-" + i); r`, 1},
		{"lastIndex", `function f() { return /x/y; } var r = [];
			for (var i = 0; i < 50; i++) { var o = f(); o.lastIndex = i; r.push(o.lastIndex); }
			var d = Object.getOwnPropertyDescriptor(f(), "lastIndex");
			r.join() + "|" + d.value + d.writable + d.enumerable + d.configurable + "|" + Object.getOwnPropertyNames(f()).join() +
				"|" + Object.keys(f()).length + "|" + JSON.stringify(f())`, 1},
		{"own keys after", `function f() { return /x/; } var r = 0;
			for (var i = 0; i < 50; i++) { var o = f(); o.k = i; o[0] = i; r += o.k + o[0] + Object.keys(o).length; } r`, 1},
		{"flags", `function f() { return [/a/, /a/g, /a/y, /a/gimsuy.flags]; } var r = "";
			for (var i = 0; i < 50; i++) { var a = f(); r = a[0].flags + a[1].flags + a[2].flags + a[3]; } r`, 4},
		{"test and replace", `function f(s) { return /b+/.test(s) + s.replace(/b/g, "c") + s.split(/,/).length; } var r = "";
			for (var i = 0; i < 50; i++) r = f("abba,b" + i); r`, 3},
		{"many literals", many.String(), 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			if got := runStressed(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpNewRegExp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q unstressed, bytecode %q", got, want)
			}
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d NEWREGEXP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestNewRegExpKernelOtherRealm: another realm's literal is born with that realm's %RegExp.prototype%
// when machine code switched realms to run it, and the realm's cell, which still names the table the
// main realm's literals have since replaced, finds the literal once its first evaluation renames it.
func TestNewRegExpKernelOtherRealm(t *testing.T) {
	var src strings.Builder
	src.WriteString("(function () { var mk = other[0], OtherRegExp = other[1], r = [], x, i, n = 0;\n")
	for i := range 100 {
		fmt.Fprintf(&src, "n += /m%d/.source.length;\n", i)
	}
	src.WriteString(`for (i = 0; i < 100; i++) x = mk();
r.push(Object.getPrototypeOf(x) === OtherRegExp.prototype, Object.getPrototypeOf(x) === RegExp.prototype, x.source, x.lastIndex, x !== mk());
x = /main/y; r.push(Object.getPrototypeOf(x) === RegExp.prototype, x.sticky, n);
return r.join(); })()`)
	const want = "true,false,o+,0,true,true,true,290"
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		if _, err := v.EvalScript("/warm/.test('warm')"); err != nil {
			t.Fatal(err)
		}
		g, err := v.CreateRealm()
		if err != nil {
			t.Fatalf("CreateRealm: %v", err)
		}
		other, err := v.EvalInRealm(g.Ref(), "[function () { return /o+/g; }, RegExp]")
		if err != nil {
			t.Fatalf("EvalInRealm: %v", err)
		}
		if err := v.DefineGlobal("other", other); err != nil {
			t.Fatal(err)
		}
		n := 0
		ZZBaselineStepHook = func(op bytecode.Op) {
			if op == bytecode.OpNewRegExp {
				n++
			}
		}
		got, err := v.EvalScript(src.String())
		ZZBaselineStepHook = nil
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v: got %q, want %q", native, s, want)
		}
		if native && n > 102 && boundsHold() {
			t.Fatalf("%d NEWREGEXP handoffs, want at most 102", n)
		}
	}
}

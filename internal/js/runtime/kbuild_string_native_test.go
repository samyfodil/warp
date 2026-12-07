package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// countHostCalls wraps the Go builtin holder.name of v so that each call of it in Go counts.
func countHostCalls(t *testing.T, v *VM, holder, name string) *int {
	t.Helper()
	h, err := v.globalProtoRef(holder)
	if err != nil || h == 0 {
		t.Fatalf("%s: %v", holder, err)
	}
	fn, err := v.getMember(h, name)
	if err != nil || !fn.IsFunction() {
		t.Fatalf("%s.%s: %v", holder, name, err)
	}
	idx := v.readU32(v.objInternal(fn.Ref()), value.FuncTargetOff)
	n := new(int)
	orig := v.hostFuncs[idx]
	v.hostFuncs[idx] = func(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
		*n++
		return orig(vm, this, args)
	}
	return n
}

// TestKbuildStringNative: the generated toLowerCase, toUpperCase and JSON.stringify kernels answer
// in machine code (the Go builtin runs only for what they decline: non-ASCII, escapes, a replacer,
// a space object) and their answers are what node prints, on both tiers.
func TestKbuildStringNative(t *testing.T) {
	src := `(function () {
var out = [], i, t = 0, w = ["Content-Type", "x-forwarded-for", "ACCEPT", "", "MiXeD 123_-", "{}[]:,"];
for (i = 0; i < 600; i++) {
	var s = w[i % w.length];
	t += s.toLowerCase().length + s.toUpperCase().length + JSON.stringify(s).length;
}
out.push(t);
for (i = 0; i < w.length; i++) out.push(w[i].toLowerCase(), w[i].toUpperCase(), JSON.stringify(w[i]));
out.push("Caf\u00c9".toLowerCase(), "stra\u00dfe".toUpperCase(), JSON.stringify("a\"b\n"), JSON.stringify("\u00e9"));
out.push(JSON.stringify("x", null, 2), JSON.stringify("x", function (k, v) { return v + "!"; }), JSON.stringify("x", null, new String("  ")));
var cons = "ab"; for (i = 0; i < 20; i++) cons += "CD" + i; out.push(cons.toLowerCase(), JSON.stringify(cons));
var keep = "keep"; out.push(keep.toLowerCase() === keep, "KEEP".toUpperCase() === "KEEP");
var low = "HeLLo".toLowerCase(); out.push(low.length, low + "!", low.charCodeAt(1), low.indexOf("l"), low === "hello", low.slice(1, 3));
return JSON.stringify(out).replace(/[^\x00-\x5f\x61-\x7f]/g, function (c) { return "\\u" + ("000" + c.charCodeAt(0).toString(16)).slice(-4); });
})()`
	want := `[16200,"content-type","CONTENT-TYPE","\"Content-Type\"","x-forwarded-for","X-FORWARDED-FOR","\"x-forwarded-for\"","accept","ACCEPT","\"ACCEPT\"","","","\"\"","mixed 123_-","MIXED 123_-","\"MiXeD 123_-\"","{}[]:,","{}[]:,","\"{}[]:,\"","caf\u00e9","STRASSE","\"a\\\"b\\n\"","\"\u00e9\"","\"x\"","\"x!\"","\"x\"","abcd0cd1cd2cd3cd4cd5cd6cd7cd8cd9cd10cd11cd12cd13cd14cd15cd16cd17cd18cd19","\"abCD0CD1CD2CD3CD4CD5CD6CD7CD8CD9CD10CD11CD12CD13CD14CD15CD16CD17CD18CD19\"",true,true,5,"hello!",101,2,true,"el"]`
	p := compileProgram(t, src)
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		lower := countHostCalls(t, v, "String.prototype", "toLowerCase")
		upper := countHostCalls(t, v, "String.prototype", "toUpperCase")
		str := countHostCalls(t, v, "JSON", "stringify")
		got, err := v.Run()
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v:\n got %s\nwant %s", native, s, want)
		}
		t.Logf("native=%v: Go toLowerCase %d, toUpperCase %d, JSON.stringify %d calls", native, *lower, *upper, *str)
		if native && (*lower > 60 || *upper > 60 || *str > 60) {
			t.Errorf("the kernels did not answer: Go toLowerCase %d, toUpperCase %d, JSON.stringify %d of ~610 calls each", *lower, *upper, *str)
		}
	}
}

// TestKbuildStringReplaceNative: replace with string operands answers in machine code, on both tiers
// as node does; a Symbol.replace on Object.prototype or String.prototype, or a new prototype for
// String.prototype, changes nothing, as a string search value is no Object and has no @@replace
// looked up.
func TestKbuildStringReplaceNative(t *testing.T) {
	loop := `var t = 0, i, w = ["text/html; charset=utf-8", "a-b-c", "nothing", ""];
for (i = 0; i < 400; i++) t += w[i % 4].replace("-", "+").length + w[i % 4].replace("; charset=utf-8", "").length;
var out = [t, "a-b-c".replace("-", "+"), "abc".replace("", "X"), "abc".replace("z", "Y"), "abc".replace("b", "$&$&"), "café".replace("f", "F")];`
	for _, c := range []struct{ name, src, want string }{
		{"plain", loop + ` return out.join(",");`, `5700,a+b-c,Xabc,abc,abbc,caFé`},
		{"object proto", loop + ` Object.prototype[Symbol.replace] = function (s, r) { return "OP:" + s + r; };
out.push("abc".replace("b", "x")); delete Object.prototype[Symbol.replace]; out.push("abc".replace("b", "x")); return out.join(",");`,
			`5700,a+b-c,Xabc,abc,abbc,caFé,axc,axc`},
		{"string proto", loop + ` String.prototype[Symbol.replace] = function (s, r) { return "SP:" + this + s + r; };
out.push("abc".replace("b", "x")); delete String.prototype[Symbol.replace]; return out.join(",");`, `5700,a+b-c,Xabc,abc,abbc,caFé,axc`},
		{"new proto", loop + ` Object.setPrototypeOf(String.prototype, {[Symbol.replace]: function (s, r) { return "NP"; }});
out.push("abc".replace("b", "x")); return out.join(",");`, `5700,a+b-c,Xabc,abc,abbc,caFé,axc`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, "(function () {"+c.src+"})()")
			for _, native := range []bool{false, true} {
				var opts []Option
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				n := countHostCalls(t, v, "String.prototype", "replace")
				got, err := v.Run()
				if err != nil {
					t.Fatalf("native=%v: %v", native, err)
				}
				if s := v.ToString(got); s != c.want {
					t.Fatalf("native=%v: got %s, want %s", native, s, c.want)
				}
				t.Logf("native=%v: Go replace %d calls", native, *n)
				if native && *n > 80 {
					t.Errorf("the kernel did not answer: Go replace ran %d of ~805 calls", *n)
				}
			}
		})
	}
}

// TestKbuildStringSplitNative: split by a string answers in machine code, on both tiers as node does,
// with enough of them to make the collector run among the arrays.
func TestKbuildStringSplitNative(t *testing.T) {
	p := compileProgram(t, `(function () {
var t = 0, i, keep = [], w = ["a,b,c", "text/html; charset=utf-8", "", "no-sep", "en-US,en;q=0.9,fr;q=0.8"];
for (i = 0; i < 20000; i++) {
	var a = w[i % 5].split(","), b = w[i % 5].split("; ");
	t += a.length + b.length + a[a.length - 1].length;
	if (i % 5000 === 0) keep.push(a);
}
var out = [t, JSON.stringify("a,b,,c,".split(",")), JSON.stringify("x".split("xyz")), "1-2-3".split("-").map(Number).join("+"),
	JSON.stringify("a,b,c".split(",", 2)), JSON.stringify("ab".split("")), JSON.stringify("café,x".split(",")), keep.length, keep[3].join("|")];
var arr = "p,q".split(","); arr.push("r"); out.push(arr.join(""), Array.isArray(arr), arr instanceof Array);
return out.join(" ");
})()`)
	want := `216000 ["a","b","","c",""] ["x"] 1+2+3 ["a","b"] ["a","b"] ["café","x"] 4 a|b|c pqr true true`
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<22, 1<<18), opts...) // small: the collector runs among the arrays
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		n := countHostCalls(t, v, "String.prototype", "split")
		got, err := v.Run()
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v: got %s, want %s", native, s, want)
		}
		t.Logf("native=%v: Go split %d calls", native, *n)
		if native && *n > 200 && boundsHold() {
			t.Errorf("the kernel did not answer: Go split ran %d of ~40008 calls", *n)
		}
	}
}

// TestKbuildParseIntNative: parseInt of hexadecimal and decimal strings answers in machine code, on
// both tiers as node does.
func TestKbuildParseIntNative(t *testing.T) {
	p := compileProgram(t, `(function () {
var t = 0, i, w = ["1f", "a", "ff0", "0", "12abc"];
for (i = 0; i < 1000; i++) t += parseInt(w[i % 5], 16) + Number.parseInt(String(i % 7)) + parseInt("-" + (i % 3), 10);
return [t, parseInt("0x1f"), parseInt("0x1f", 16), parseInt(" 42"), parseInt("z", 16), parseInt("-0"), 1 / parseInt("-0", 16), parseInt("123456789012345678"), parseInt("7", 8)].join(",");
})()`)
	want := `16121398,31,31,42,NaN,0,-Infinity,123456789012345680,7`
	for _, native := range []bool{false, true} {
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		n := countHostCalls(t, v, "Number", "parseInt")
		got, err := v.Run()
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if s := v.ToString(got); s != want {
			t.Fatalf("native=%v: got %s, want %s", native, s, want)
		}
		t.Logf("native=%v: Go parseInt %d calls", native, *n)
		if native && *n > 60 {
			t.Errorf("the kernel did not answer: Go parseInt ran %d of ~3009 calls", *n)
		}
	}
}

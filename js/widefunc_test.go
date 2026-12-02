package js

import (
	"fmt"
	"strings"
	"testing"
)

// wideFuncProgram is a script of n functions, made a thousand to a function, ahead of a declaration,
// closures, a class, a generator and an arrow, which an operand's 16 bits do not reach once n passes
// 65,535. The loop that calls them runs long enough for the compiling tiers to take it. Its value is
// a digest of all of them.
func wideFuncProgram(n int) string {
	var b strings.Builder
	b.WriteString("var fs = [];\n")
	for i := range n {
		if i%1000 == 0 {
			b.WriteString("(function () {\n")
		}
		fmt.Fprintf(&b, "fs.push(function () { return %d; });\n", i)
		if i%1000 == 999 || i == n-1 {
			b.WriteString("})();\n")
		}
	}
	b.WriteString(`var k = 3;
function late(i) { return i + k; }
var add = function (x) { return function (y) { return x + y + k; }; };
class C { m() { return 7; } static s() { return 8; } }
function* gen() { yield 1; yield 2; }
var sum = 0;
for (var i = 0; i < 5000; i++) sum += late(i) + add(i)(1) + ((a) => a * 2)(i);
var g = 0;
for (var v of gen()) g += v;
[fs.length, fs[0](), fs[fs.length - 1](), sum, new C().m() + C.s(), g].join(",");
`)
	return b.String()
}

// TestWideFuncs runs a script with more functions than an operand reaches on each tier.
func TestWideFuncs(t *testing.T) {
	const n = 70000
	src := wideFuncProgram(n)
	want := fmt.Sprintf("%d,0,%d,50025000,15,3", n, n-1)
	p, err := Compile("widefunc.js", src)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.art.Funcs) <= n {
		t.Fatalf("%d functions, want more than %d", len(p.art.Funcs), n)
	}
	tiers := []struct {
		name string
		opts []Option
	}{{"interp", []Option{WithInterpreterOnly()}}, {"native", nil}, {"jit", []Option{WithJIT()}}}
	for _, tier := range tiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunProgram(p)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}

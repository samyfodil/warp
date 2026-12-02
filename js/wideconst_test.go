package js

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// wideProgram is a script with more constants than an operand reaches: names distinct property
// names, which property instructions name as operands, and loads distinct string literals and
// numbers, which only load into registers, ahead of the names. Its value is a digest of all of them.
func wideProgram(names, loads int) string {
	var b strings.Builder
	b.WriteString("var o = {}, a = [];\n")
	for i := range loads {
		fmt.Fprintf(&b, "a.push(\"s%d\", %d.5);\n", i, i)
	}
	for i := range names {
		fmt.Fprintf(&b, "o.p%d = %d;\n", i, i)
	}
	// The late sites: a type name, a hot function's literal, a key past them all.
	b.WriteString(`function late(i) { return typeof i === "number" ? "late" + i : "no"; }
var hot = "";
for (var i = 0; i < 5000; i++) hot = late(i);
var sum = 0, n = 0;
for (var k in o) { sum += o[k]; n++; }
var len = 0, half = 0;
for (var j = 0; j < a.length; j += 2) { len += a[j].length; half += a[j + 1]; }
[n, sum, a.length, len, half, a[a.length - 2], hot].join(",");
`)
	return b.String()
}

func wideWant(names, loads int) string {
	sum, chars, half := 0, 0, 0.0
	for i := range names {
		sum += i
	}
	for i := range loads {
		chars += len(fmt.Sprint("s", i))
		half += float64(i) + 0.5
	}
	return fmt.Sprintf("%d,%d,%d,%d,%s,s%d,late4999", names, sum, 2*loads, chars, strconv.FormatFloat(half, 'f', -1, 64), loads-1)
}

// TestWideConstants runs scripts with more constants than an operand reaches on each tier: one
// whose literals past half the pool spill to the wide constants, and one whose names after them
// leave the literals no room, which compiles again with every literal wide.
func TestWideConstants(t *testing.T) {
	cases := []struct{ names, loads int }{{1000, 17000}, {33000, 17000}}
	tiers := []struct {
		name string
		opts []Option
	}{{"interp", []Option{WithInterpreterOnly()}}, {"native", nil}, {"jit", []Option{WithJIT()}}}
	for _, c := range cases {
		src, want := wideProgram(c.names, c.loads), wideWant(c.names, c.loads)
		p, err := Compile("wide.js", src)
		if err != nil {
			t.Fatal(err)
		}
		// The second's first compile overflows the pool: all its literals are wide, the first's
		// only those past half the pool.
		if w := len(p.art.WideConstants); c.names < c.loads && (w == 0 || w >= 2*c.loads) || c.names > c.loads && w < 2*c.loads {
			t.Errorf("%d names, %d loads: %d wide constants of %d", c.names, c.loads, w, w+len(p.art.Constants))
		}
		for _, tier := range tiers {
			t.Run(fmt.Sprintf("%d-%d-%s", c.names, c.loads, tier.name), func(t *testing.T) {
				r, err := New(tier.opts...)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				v, err := r.RunScript("wide.js", src)
				if err != nil {
					t.Fatal(err)
				}
				if got := v.String(); got != want {
					t.Fatalf("got %s, want %s", got, want)
				}
			})
		}
	}
}

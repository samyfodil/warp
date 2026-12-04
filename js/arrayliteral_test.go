package js

import (
	"fmt"
	"strings"
	"testing"
)

// TestLongArrayLiteral checks an array literal longer than the compiler builds from a register window
// (holes, element order, side effects in order), in a function hot enough for every tier to compile,
// and one longer than an operand can count.
func TestLongArrayLiteral(t *testing.T) {
	var b strings.Builder
	b.WriteString("function build(x) { let k = 0; return [")
	for i := range 2000 {
		switch i % 4 {
		case 0:
			b.WriteString(",")
		case 1:
			fmt.Fprintf(&b, "x + %d,", i)
		case 2:
			b.WriteString("k++,")
		default:
			fmt.Fprintf(&b, "'s%d',", i)
		}
	}
	b.WriteString("]; }\n")
	b.WriteString(`let a;
for (let i = 0; i < 3000; i++) a = build(i);
const big = [` + strings.Repeat("7,", 70000) + `];
[a.length, 0 in a, 4 in a, a[1], a[2], a[6], a[3], a[1999], a.filter(v => typeof v === 'number').length, big.length, big[69999]].join()`)
	for _, tier := range undetectableTiers {
		t.Run(tier.name, func(t *testing.T) {
			r, err := New(tier.opts...)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			v, err := r.RunScript("array.js", b.String())
			if err != nil {
				t.Fatal(err)
			}
			if got, want := v.String(), "2000,false,false,3000,0,1,s3,s1999,1000,70000,7"; got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}

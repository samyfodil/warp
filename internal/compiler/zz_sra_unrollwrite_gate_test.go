package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// TestZZSRAUnrollWriteFires pins that the constant-trip WRITE widening ADMITS the shapes it was
// built for. A correctness test passes whether or not SRA fires, so this pins that the optimization
// actually happens.
//
// `var a=[0,...x8]` filled by a constant-trip loop and then read by one has strCount 17 == 1 +
// accCount 16 (one declaration, 8 recognized writes, 8 recognized reads).
func TestZZSRAUnrollWriteFires(t *testing.T) {
	for _, c := range []struct {
		name, src, wantGate string
	}{
		{"prealloc_fill_then_read",
			`(function(){ var a=[0,0,0,0,0,0,0,0]; for(var j=0;j<8;j=j+1){ a[j]=j+1; } var s=0; for(var i=0;i<8;i=i+1){ s=s+a[i]; } return s; })()`,
			"SCALAR-REPLACED"},
		{"prealloc_fill_named_fn",
			`function f(){ var a=[0,0,0,0]; for(var j=0;j<4;j=j+1){ a[j]=j+1; } return a[3] } f();`,
			"SCALAR-REPLACED"},
		// Writing past the literal's own indices must still be REFUSED, and by the layout gate,
		// not by the counting invariant.
		{"write_past_literal_is_layout",
			`function f(){ var a=[]; for(var j=0;j<8;j=j+1){ a[j]=j+1; } return a.length } f();`,
			"layout"},
		// As a top-level IIFE the same empty-array shape must stay SPLICED, which shows as
		// markSRALocals never running for it (no gate recorded). sraWouldFold asks the layout
		// question too, so the splice is not declined while SRA then bails at `layout`.
		{"empty_build_iife_stays_spliced",
			`(function(){ var a=[]; for(var j=0;j<8;j=j+1){ a[j]=j+1; } return a.length; })()`,
			""},
		// Controls: the read-only shapes the unroll already handled must be untouched.
		{"read_only_dense_control",
			`(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`,
			"SCALAR-REPLACED"},
		{"object_control",
			`(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+o.x; } return s; })()`,
			"SCALAR-REPLACED"},
	} {
		got := map[string]bool{}
		ZZSRABailHook = func(name, gate string) {
			if name == "a" || name == "o" {
				got[gate] = true
			}
		}
		a, err := parser.Parse("s.js", c.src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Compile(a); err != nil {
			t.Fatal(err)
		}
		ZZSRABailHook = nil
		if c.wantGate == "" { // must be spliced: the pass never runs, so nothing is recorded
			if len(got) != 0 {
				keys := make([]string, 0, len(got))
				for k := range got {
					keys = append(keys, k)
				}
				t.Errorf("%s: want SPLICED (no gate recorded), got %v", c.name, keys)
			}
			continue
		}
		if !got[c.wantGate] {
			keys := make([]string, 0, len(got))
			for k := range got {
				keys = append(keys, k)
			}
			t.Errorf("%s: want gate %q, got %v", c.name, c.wantGate, keys)
		}
	}
}

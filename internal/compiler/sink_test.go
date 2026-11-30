package compiler

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/parser"
)

// sraGates compiles src and returns every (name, gate) the SRA pass reported, as "name:gate".
func sraGates(t *testing.T, src string) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	ZZSRABailHook = func(name, gate string) { got[name+":"+gate] = true }
	defer func() { ZZSRABailHook = nil }()
	a, err := parser.Parse("s.js", src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(a); err != nil {
		t.Fatal(err)
	}
	return got
}

// TestSRASinkLocals pins which locals are write-only (their stores dropped, sraSinkSet) and that a
// dead use through one keeps a literal scalar-replaced. Each refused row names the gate that must
// refuse it; the run with the knob off proves the accepted rows depend on the mechanism.
func TestSRASinkLocals(t *testing.T) {
	type row struct {
		name, src string
		sink      string // the write-only local expected, "" for none
		sra       string // the scalar-replaced local expected, "" for none
	}
	rows := []row{
		{"obj_literal_loop", `function f(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var o={x:i, y:i+1}; keep=o; s=s+o.x+o.y; } return s; } f();`, "keep", "o"},
		{"arr_literal_loop", `function f(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var a=[i, i+1, i+2]; keep=a; s=s+a[0]+a[2]; } return s; } f();`, "keep", "a"},
		{"new_array_n", `function f(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var a=new Array(8); a[0]=i; keep=a; s=s+a.length+a[0]; } return s; } f();`, "keep", "a"},
		{"iife", `(function(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var o={x:i}; keep=o; s=s+o.x; } return s; })()`, "keep", "o"},
		{"init kept", `function f(){ var keep = 1; var o={x:2}; keep=o; return o.x; } f();`, "keep", "o"},
		// refusals
		{"read after", `function f(){ var keep; var o={x:1}; keep=o; return keep; } f();`, "", ""},
		{"typeof", `function f(){ var keep; var o={x:1}; keep=o; return typeof keep + o.x; } f();`, "", ""},
		{"captured", `function f(){ var keep; var o={x:1}; keep=o; return function(){ return keep; }; } f();`, "", ""},
		{"let", `function f(){ let keep; var o={x:1}; keep=o; return o.x; } f();`, "", ""},
		{"param", `function f(keep){ var o={x:1}; keep=o; return arguments[0]; } f();`, "", ""},
		{"chained", `function f(){ var keep, k2; var o={x:1}; k2 = keep = o; return k2.x; } f();`, "", ""},
		{"compound", `function f(){ var keep=""; var o={x:1}; keep += o; keep=o; return o.x; } f();`, "", ""},
		{"for-in head", `function f(){ var keep; var o={x:1}; for (keep in o) {} keep=o; return o.x; } f();`, "", ""},
		{"eval", `function f(){ var keep; var o={x:1}; keep=o; return eval("keep"); } f();`, "", ""},
		{"global", `var keep; var o={x:1}; keep=o; o.x;`, "", ""},
		{"use before decl", `function f(){ var keep; keep=o; var o={x:1}; return o.x; } f();`, "keep", ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got := sraGates(t, r.src)
			var sinks, sra []string
			for k := range got {
				if n, ok := strings.CutSuffix(k, ":WRITE-ONLY"); ok {
					sinks = append(sinks, n)
				}
				if n, ok := strings.CutSuffix(k, ":SCALAR-REPLACED"); ok {
					sra = append(sra, n)
				}
				if n, ok := strings.CutSuffix(k, ":new-array: SCALAR-REPLACED"); ok {
					sra = append(sra, n)
				}
			}
			want := func(what string, have []string, w string) {
				if w == "" && len(have) != 0 || w != "" && (len(have) != 1 || have[0] != w) {
					t.Errorf("%s = %v, want %q (gates %v)", what, have, w, got)
				}
			}
			want("write-only", sinks, r.sink)
			want("scalar-replaced", sra, r.sra)
		})
	}
	t.Run("ablated", func(t *testing.T) {
		defer SetSRASinksForTest(false)()
		for _, r := range rows[:5] {
			got := sraGates(t, r.src)
			for k := range got {
				if strings.HasSuffix(k, "WRITE-ONLY") || strings.HasSuffix(k, "SCALAR-REPLACED") {
					t.Errorf("%s: %s with the mechanism off", r.name, k)
				}
			}
		}
	})
}

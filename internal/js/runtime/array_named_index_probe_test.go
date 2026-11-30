//go:build amd64 || arm64

package runtime

import "testing"

// TestArrayNamedIndexProbe pins setArrayElem's named-entry probe, gated on the object having any own named entry
// (count > 0). An index defined via defineProperty lives as a named entry (a hole inside the dense region or the sparse
// tail), and routing [[Set]] there makes an accessor run and a non-writable index reject. The gate is sound only if
// count == 0 implies no own named entry, so these rows put the entry there and require it be honoured.
// named_nonwritable_at_hole and named_setter_at_hole are the load-bearing rows.
func TestArrayNamedIndexProbe(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"named_nonwritable_at_hole",
			`(function(){ var a=[]; a.length=3; Object.defineProperty(a,"1",{value:"P",writable:false,configurable:true}); a[1]=9; return a[1]+";"+a.length; })()`, "P;3"},
		{"named_setter_at_hole",
			`(function(){ var hit="no"; var a=[]; a.length=3; Object.defineProperty(a,"1",{set:function(v){hit="s"+v;},configurable:true}); a[1]=9; return hit+";"+a.length+";"+String(a[1]); })()`, "s9;3;undefined"},
		{"named_writable_at_hole",
			`(function(){ var a=[]; a.length=3; Object.defineProperty(a,"1",{value:"P",writable:true,configurable:true}); a[1]=9; return a[1]+";"+a.length; })()`, "9;3"},
		{"plain_sparse_fill",
			`(function(){ var a=[]; a.length=3; a[1]=9; return String(a[1])+";"+a.length+";"+(0 in a); })()`, "9;3;false"},
		{"newarray_fill",
			`(function(){ var a=new Array(4); for(var j=0;j<4;j=j+1){ a[j]=j+1; } return a.join(",")+";"+a.length; })()`, "1,2,3,4;4"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q (node v23.11.1)", c.name, tr.name, got, c.want)
			}
		}
	}
}

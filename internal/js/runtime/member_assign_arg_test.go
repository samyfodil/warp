package runtime

// Regression: a member assignment passed directly as a call argument must yield the assigned value,
// not the object.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestMemberAssignAsArg(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"static prop arg", `function id(v){return v;} var o={}; id(o.x = 5) === 5`, true},
		{"computed prop arg", `function id(v){return v;} var o={}; id(o["y"] = 7) === 7`, true},
		{"array index arg", `function id(v){return v;} var a=[0]; id(a[0] = 9) === 9`, true},
		{"setter prop arg", `function id(v){return v;} var o={set x(v){}}; id(o.x = 5) === 5`, true},
		{"computed setter arg", `function id(v){return v;} var o={set [1](v){}}; id(o[1] = 5) === 5`, true},
		{"first of two args", `function f(a,b){return a;} var o={}; f(o.k = 3, 99) === 3`, true},
		{"class computed accessor", `let C=class{get [1+1](){return 2;} set [1+1](v){}}; let c=new C(); (function id(v){return v;})(c[1+1] = 2) === 2`, true},
		{"still works in var binding", `var o={}; var r = (o.x = 8); r === 8`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, value.Bool(tc.want))
			}
		})
	}
}

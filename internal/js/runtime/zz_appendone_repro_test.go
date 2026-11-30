package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// runAppendOne is runSrc plus InstallBuiltins — required for anything touching Array.prototype
// or the String global. Without it every builtin call throws, which looks exactly like a bug in
// the code under test.
func runAppendOne(t *testing.T, src string) (value.Value, *mem.Memory, error) {
	t.Helper()
	prog, err := parser.Parse("t.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	m := mem.New(1<<22, 1<<16)
	v := New(m)
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	return got, m, err
}

// growElemLength exempts a one-slot append from unpacking, on the stated premise that "the value
// at slot[old] was just written". That premise does not hold for arraySetLength, which extends the
// length without writing the slot — and the guard it relies on (`rawSlot(elemsRef, old)[0] ==
// KindNumber`) cannot detect the difference, because rawSlot synthesises KindNumber for every
// packed slot. Checked against node, which returns undefined for each of these.
func TestZZAppendOneExemptionLength(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		// Every `want` is node's answer, taken directly.
		{"push then length+1", `(function(){var a=[1,2,3];a.push(4);a.length=5;return [typeof a[4],4 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,3,4,"},
		{"index-store then length+1", `(function(){var a=[1,2,3];a[3]=4;a.length=5;return [typeof a[4],4 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,3,4,"},
		{"length+1 only", `(function(){var a=[1,2,3];a.length=4;return [typeof a[3],3 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,3,"},
		{"length+2", `(function(){var a=[1,2,3];a.length=5;return [typeof a[3],3 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,3,,"},
		{"push then length+2", `(function(){var a=[1,2,3];a.push(4);a.length=6;return [typeof a[4],4 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,3,4,,"},
		{"double-element array", `(function(){var a=[1.5,2.5];a.push(3.5);a.length=4;return [typeof a[3],3 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1.5,2.5,3.5,"},
		{"shrink then grow", `(function(){var a=[1,2,3,4];a.length=2;a.length=3;return [typeof a[2],2 in a,a.join(",")].join(" | ");})()`, "undefined | false | 1,2,"},
		{"keys after push+length", `(function(){var a=[1,2,3];a.push(4);a.length=5;return Object.keys(a).join("|");})()`, "0|1|2|3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, m, err := runAppendOne(t, tc.src)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if !got.IsString() {
				t.Fatalf("result kind=%d, expected a string", got.Kind)
			}
			if s := m.ReadString(got.Ref()); s != tc.want {
				t.Errorf("got %q, want %q (node's answer)", s, tc.want)
			}
		})
	}
}

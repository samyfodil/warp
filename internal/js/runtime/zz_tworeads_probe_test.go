//go:build amd64 || arm64

package runtime

// A second shape whose aliased-object property-read scan produces the same multi-def-register
// signature as this_method (see zz_this_method_probe_test.go): a base-seed def merged with a
// scan-cursor-increment def via a genuine 2-arm reaching-def merge, not the sequential scratch reuse
// splitReusedScratch targets. splitReusedScratch is correctly a no-op here.

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func TestZZTwoFlatReadsProbe(t *testing.T) {
	src := `(function(){
		var o1 = {p0: 1};
		var o2 = {p0: 2};
		var s = 0;
		for (var i = 0; i < 3000; i = i + 1) { s = s + o1.p0 + o2.p0; }
		return s;
	})()`
	ast, err := parser.Parse("p.js", src)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatal(err)
	}
	m := mem.New(1<<30, 1<<22)
	v := New(m, WithNative())
	defer v.Close()
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	ret, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if !ret.IsNumber() || ret.Number() != 9000 {
		t.Fatalf("got %v want 9000", ret)
	}
}

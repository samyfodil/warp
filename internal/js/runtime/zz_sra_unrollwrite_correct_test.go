//go:build amd64 || arm64

package runtime

// TestZZSRAUnrollWriteCorrect pins the constant-trip WRITE widening in sralocal.go: `a[i] = v` in a
// constant-trip loop is a recognized static access, so SRA scalar-replaces an array such a loop fills.
//
// The oracle is the expected value, not the other tier: SRA runs in internal/compiler, which produces
// the artifact both tiers execute, so a bytecode-vs-native diff (and the corpus) is blind to it. Each
// case carries a hand-computed result, checked on both tiers.

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

func TestZZSRAUnrollWriteCorrect(t *testing.T) {
	run := func(t *testing.T, src string, native bool) string {
		t.Helper()
		ast, err := parser.Parse("sra.js", src)
		if err != nil {
			t.Fatal(err)
		}
		art, err := compiler.Compile(ast)
		if err != nil {
			t.Fatal(err)
		}
		var opts []Option
		if native {
			opts = append(opts, WithNative())
		}
		v := New(mem.New(1<<28, 1<<20), opts...)
		defer v.Close()
		if err := v.LoadProgram(art); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		out := ""
		for r := 0; r < 6; r++ { // several Runs: the native tier re-lowers between them
			ret, err := v.Run()
			if err != nil {
				return "ERR:" + err.Error()
			}
			out = v.ToString(ret)
		}
		return out
	}
	for _, c := range []struct{ name, src, want string }{
		{"fill8_then_sum",
			`(function(){ var a=[0,0,0,0,0,0,0,0]; for(var j=0;j<8;j=j+1){ a[j]=j+1; } var s=0; for(var i=0;i<8;i=i+1){ s=s+a[i]; } return s; })()`, "36"},
		{"partial_fill_keeps_tail",
			`(function(){ var a=[1,2,3,4]; for(var j=0;j<2;j=j+1){ a[j]=9; } return a[0]+a[1]+a[2]+a[3]; })()`, "25"},
		{"read_modify_write",
			`(function(){ var a=[1,2,3,4]; for(var j=0;j<4;j=j+1){ a[j]=a[j]+1; } return a[0]+a[1]+a[2]+a[3]; })()`, "14"},
		{"length_after_fill",
			`(function(){ var a=[0,0,0]; for(var j=0;j<3;j=j+1){ a[j]=j; } return a.length*100+a[2]; })()`, "302"},
		{"write_past_literal_refused",
			`(function(){ var a=[1,2]; for(var j=0;j<4;j=j+1){ a[j]=j; } return a.length*100+a[3]; })()`, "403"},
		{"counter_live_after_loop",
			`(function(){ var a=[0,0,0]; for(var j=0;j<3;j=j+1){ a[j]=j+1; } return j*100+a[2]; })()`, "303"},
		{"nested_unrolled_fill",
			`(function(){ var a=[0,0,0,0]; for(var k=0;k<2;k=k+1){ for(var j=0;j<4;j=j+1){ a[j]=a[j]+1; } } return a[0]+a[3]; })()`, "4"},
		{"rhs_reads_other_index",
			`(function(){ var a=[1,2,3,4]; for(var j=0;j<4;j=j+1){ a[j]=a[0]+j; } return a[0]+a[1]+a[2]+a[3]; })()`, "10"},
		{"aliased_array_refused",
			`(function(){ var a=[0,0]; for(var j=0;j<2;j=j+1){ a[j]=j+1; } var keep=[a]; return keep[0][1]; })()`, "2"},
		{"object_fill_control",
			`(function(){ var o={x:1,y:2}; o.x=5; return o.x+o.y; })()`, "7"},
	} {
		bc, nat := run(t, c.src, false), run(t, c.src, true)
		if bc != c.want || nat != c.want {
			t.Errorf("%s: want %s, bytecode %s, native %s", c.name, c.want, bc, nat)
		}
	}
}

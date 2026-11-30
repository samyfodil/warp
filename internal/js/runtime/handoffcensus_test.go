//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestHandoffCensus: WithHandoffCensus counts each instruction machine code hands to Go once, a
// construct's and a call's by its callee.
func TestHandoffCensus(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	src := `var out = 0; const p = new Proxy(function () { return 1; }, {});
		for (let i = 0; i < 300; i++) { out += new Map(new Map([[i, i]])).size + p(); }`
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	c := v.HandoffCensus()
	if c["CONSTRUCT host Map"] < 300 || c["CALL proxy"] != 300 {
		t.Fatalf("census %v: want at least 300 CONSTRUCT host Map, 300 CALL proxy", c)
	}
	if New(mem.New(1<<24, 1<<18), boolOpt(true)...).HandoffCensus() != nil {
		t.Fatal("a census without WithHandoffCensus")
	}
}

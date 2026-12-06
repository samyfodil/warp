//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestHandoffCensus: WithHandoffCensus counts each instruction machine code hands to Go once, a
// construct's and a call's by its callee, a host construct's by its first argument's kind too, and a
// host call on a RegExp by its pattern and flags.
func TestHandoffCensus(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	src := `var out = 0; const p = new Proxy(function () { return 1; }, {}), re = /a+b/i;
		for (let i = 0; i < 300; i++) { out += new Map(new Map([[i, i]])).size + p() + re.test("xAab" + i); }`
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
	if c["CONSTRUCT host Map a=arr"] != 300 || c["CALL proxy"] != 300 || c["CALL host test t=tag32 a=str /a+b/i"] != 300 {
		t.Fatalf("census %v: want 300 CONSTRUCT host Map a=arr, 300 CALL proxy, 300 CALL host test t=tag32 a=str /a+b/i", c)
	}
	if New(mem.New(1<<24, 1<<18), boolOpt(true)...).HandoffCensus() != nil {
		t.Fatal("a census without WithHandoffCensus")
	}
}

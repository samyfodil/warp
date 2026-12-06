//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestHandoffCensus: WithHandoffCensus counts each instruction machine code hands to Go once, a
// construct's and a call's by its callee, a host construct's by its first argument's kind too, and a
// host call on a RegExp by its pattern and flags. A host call machine code makes in place is counted
// apart, after "GOCALL " (one it could not make there, as when a collection is due, hands off).
func TestHandoffCensus(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	src := `var out = 0; const p = new Proxy(function () { return 1; }, {}), re = /a+b/i;
		for (let i = 0; i < 300; i++) { out += new Map([[i]]).size + p() + re.test("xAab" + i); }`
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
	const test = "CALL host test t=tag32 a=str /a+b/i"
	if c["CONSTRUCT host Map a=arr"] != 300 || c["CALL proxy"] != 300 || c[test]+c["GOCALL "+test] != 300 || c["GOCALL "+test] < 250 {
		t.Fatalf("census %v: want 300 CONSTRUCT host Map a=arr, 300 CALL proxy, 300 %s, most in place", c, test)
	}
	if New(mem.New(1<<24, 1<<18), boolOpt(true)...).HandoffCensus() != nil {
		t.Fatal("a census without WithHandoffCensus")
	}
}

// TestHandoffCensusAsync: an async function's or generator's call that hands off is counted with why:
// refused at its entry and the function's reason, or its body's exit and the instruction it exited at.
// A few bodies exit before the proxy call: the first at its global's first read, and any at a timed
// yield poll.
func TestHandoffCensusAsync(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	src := `const p = new Proxy(function () { return 1; }, {});
		async function args() { return arguments.length }
		function* gen() { yield 1 }
		async function exits() { return p() + 1 }
		for (let i = 0; i < 300; i++) { args(1); gen(); exits() }`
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
	exited := 0
	for k, n := range c {
		if strings.HasPrefix(k, "CALL js suspendable exits exited ") {
			exited += n
		}
	}
	if c["CALL js suspendable args refused:arguments"] != 300 || c["CALL js suspendable gen refused:generator"] != 300 ||
		exited != 300 || c["CALL js suspendable exits exited CALL proxy"] < 250 {
		t.Fatalf("census %v: want 300 refused:arguments, 300 refused:generator, 300 exited (most at CALL proxy)", c)
	}
}

// TestHandoffCensusWhy: a host call GoCall does not make in place is counted with why, after " why:":
// the construct of a host function that is no constructor hands off as "notctor". Reflect.apply's
// call is named by the function it applies.
func TestHandoffCensusWhy(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	if err := v.LoadProgram(compileProgram(t, `var re = /a/; for (let i = 0; i < 300; i++) { try { new JSON.parse("1") } catch (e) {} Reflect.apply(re.test, re, ["a"]) }`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatal(err)
	}
	n, apply := 0, 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "CONSTRUCT host parse") && strings.HasSuffix(k, " why:notctor") {
			n += c
		}
		if strings.Contains(k, "CALL host apply ") && strings.HasSuffix(k, " → host test") {
			apply += c
		}
	}
	if n != 300 || apply != 300 {
		t.Fatalf("census %v: want 300 CONSTRUCT host parse why:notctor, 300 Reflect.apply → host test", v.HandoffCensus())
	}
}

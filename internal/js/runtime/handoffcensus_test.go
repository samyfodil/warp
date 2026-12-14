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
// refused at its entry and the function's reason ("prologue" for the call kernel's own, such as a full
// allocation buffer), or an end the call kernel leaves to Go and its value.
// A body's exit is its own instruction's, served where the caller's are: the call does not hand off.
func TestHandoffCensusAsync(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	src := `const p = new Proxy(function () { return 1; }, {});
		async function args() { return arguments.length }
		function* gen() { yield 1 }
		async function exits() { return p() + 1 }
		async function obj() { return {} }
		for (let i = 0; i < 300; i++) { args(1); gen(); exits(); obj() }`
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
	if c["CALL js suspendable args refused:arguments"] != 300 || c["CALL js suspendable gen refused:generator"] != 300 ||
		c["CALL proxy"] != 300 || censusCount(c, "CALL js suspendable exits") != 0 && boundsHold() ||
		censusCount(c, "CALL js suspendable obj") != 300 || c["CALL js suspendable obj end:return obj"] < 290 && boundsHold() {
		t.Fatalf("census %v: want 300 refused:arguments, 300 refused:generator, 300 CALL proxy and no call of exits, obj's 300 calls end:return obj but a few a full allocation buffer refused", c)
	}
}

// TestHandoffCensusWhy: a host call GoCall does not make in place is counted with why, after " why:":
// the construct of a host function that is no constructor hands off as "notctor". Reflect.apply's
// call is named by the function it applies (a test of a pattern with no byte scan, which the
// kernel leaves to Go).
func TestHandoffCensusWhy(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
	if err := v.LoadProgram(compileProgram(t, `var re = /(?=a)/; for (let i = 0; i < 300; i++) { try { new JSON.parse("1") } catch (e) {} Reflect.apply(re.test, re, ["a"]) }`)); err != nil {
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
	if n != 300 || apply != 300 && boundsHold() {
		t.Fatalf("census %v: want 300 CONSTRUCT host parse why:notctor, 300 Reflect.apply → host test", v.HandoffCensus())
	}
}

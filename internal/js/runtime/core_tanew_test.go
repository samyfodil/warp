//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestCoreTypedArrayNewSubclass: a typed array a subclass constructs, or one Reflect.construct makes
// for another new.target (node's FastBuffer), takes the prototype new.target's own "prototype" holds,
// from a length, an ArrayBuffer and a typed array alike, and the kernel makes it. A "prototype" that is
// no object, or one a proxy's trap or a getter answers, is the Go builtin's, which takes the realm's
// default or what the trap or getter gives.
//
// Ablate: make the kernel's subclass branch hand every other new.target to Go; the Go builtin makes
// every one.
func TestCoreTypedArrayNewSubclass(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var out = [], P = Object.getPrototypeOf;
class B extends Uint8Array {}
function Fast() {} Fast.prototype = B.prototype;
var src = new Uint8Array(3); src[2] = 3;
for (var i = 0; i < 5; i++) {
  var a = new B(4), v = new B(new ArrayBuffer(8), 2, 3), c = new B(src),
    f = Reflect.construct(Uint8Array, [new ArrayBuffer(4), 1], Fast);
  out.push([a.length, a[3], P(a) === B.prototype, v.length, v.byteOffset, P(v) === B.prototype,
    c[2], P(c) === B.prototype, f.length, P(f) === B.prototype, f instanceof Uint8Array].join());
}
function F() {} F.prototype = 1;
out.push(P(Reflect.construct(Uint8Array, [2], F)) === Uint8Array.prototype);
var log = [], X = new Proxy(function () {}, {get(t, k) { log.push(String(k)); return k === 'prototype' ? B.prototype : t[k]; }});
out.push(P(Reflect.construct(Uint8Array, [1], X)) === B.prototype, log.join());
var bf = Fast.bind(); Object.defineProperty(bf, "prototype", {get() { log.push("getter"); return B.prototype; }});
out.push(P(Reflect.construct(Uint8Array, [1], bf)) === B.prototype, log.join());
out.slice(4).join('|')`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "4,0,true,3,2,true,3,true,3,true,true|true|true|prototype|true|prototype,getter"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	if n := v.HandoffCensus()[fmt.Sprintf("Whole %d", uint64(coreout.WholeTypedArrayNew)+uint64(value.TAUint8))]; n > 3 {
		t.Fatalf("%d constructions left to Go, want the three whose prototype is no own data property holding an object", n)
	}
}

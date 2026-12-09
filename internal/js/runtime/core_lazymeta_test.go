//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreLazyMetaRead: a read of the length or name a function defers answers from its native table
// entry once Go read them of another function of the same code, without making them; a function
// whose length or name was given or redefined meanwhile answers its own.
//
// Ablate: make handPropWalk's fnlazy hand off; every read is Go's.
func TestCoreLazyMetaRead(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `'use strict'; var out = [], n = 0;
for (var i = 0; i < 400; i++) {
  var f = function (a, b) { return a + i; };
  var g = (x, y, z) => x;
  var o = {meth(a) { return a; }};
  var p = Object.create(f);
  n += f.length + g.length + o.meth.length + p.length + ('length' in f ? 1 : 0);
  out.push(f.name + g.name + o.meth.name + p.name);
}
var h = function (a) {}; h.x = 1;
var k = function (a, b) {}; Object.defineProperty(k, 'name', {value: 'nm'});
var m = function (a, b, c) {}; m.length; delete m.name;
n + '|' + new Set(out).size + '|' + out[0] + '|' + [h.length, h.name, k.name, k.length, m.length, m.name === '',
  Object.getOwnPropertyNames(function (q) {}).join(), Object.getOwnPropertyNames(h).join()].join()`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "3600|1|fgmethf|1,h,nm,2,3,true,length,name,prototype,length,name,prototype,x"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	reads := 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "GETPROP") && (strings.Contains(k, ".length") || strings.Contains(k, ".name")) {
			reads += c
		}
	}
	if reads > 40 {
		t.Errorf("%d of 3200 lazy length and name reads left to Go", reads)
	}
}

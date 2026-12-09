//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreDeleteBlocks: delete with a computed key and with a name deletes a plain object's own
// property in its cell or its extension cell, the later entries one down across the cells in their
// order, and answers true for a property it has not, all in the kernel.
//
// Ablate: make handDeleteIndex hand off an object with an extension cell, or the name selector; the
// deletes are Go's.
func TestCoreDeleteBlocks(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `'use strict'; var ok = 0, kept = [];
function mk(n) { var o = {}; for (var i = 0; i < n; i++) o['h' + i] = i; return o; }
for (var r = 0; r < 300; r++) {
  var o = mk(20), k = r % 20;
  var d1 = delete o['h' + k], d2 = delete o.h19, d3 = delete o.nope, d4 = delete o['h' + k];
  var exp = [];
  for (var i = 0; i < 20; i++) if (i !== k && i !== 19) exp.push('h' + i);
  o.z = r;
  exp.push('z');
  if (d1 && d2 && d3 && d4 && Object.keys(o).join() === exp.join() && o['h' + k] === undefined && o.z === r &&
      o.h18 === (k === 18 ? undefined : 18) && !('h19' in o)) ok++;
  if (r % 30 == 0) kept.push(o);
}
ok + '|' + kept.map(function (o) { return Object.keys(o).length; }).join()`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "300|19,19,19,19,19,19,19,19,19,19"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	deletes := 0
	for k, c := range v.HandoffCensus() {
		if strings.HasPrefix(k, "DELETE") {
			deletes += c
		}
	}
	if deletes > 40 {
		t.Errorf("%d of 1200 deletes left to Go", deletes)
	}
}

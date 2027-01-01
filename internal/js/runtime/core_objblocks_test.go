//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
)

// TestCoreObjectBlocks: the kernels of Object.keys, for-in's keys, Object.entries, Object.values,
// Object.getOwnPropertyNames and Object.assign read a plain object's entries past its own cell, in its
// extension cells, skipping the deleted entries of one with a property index; Object.assign appends
// past a full target's cell into extension cells, fresh ones among them, which keep their values
// across the collections the loop's garbage brings.
//
// Ablate: make the enum path of handNewArray hand off an object with an extension cell, or
// plainObject reject one; the calls are Go's.
func TestCoreObjectBlocks(t *testing.T) {
	v := New(mem.New(1<<24, 1<<18), WithNative(), WithHandoffCensus())
	if err := v.LoadProgram(compileProgram(t, `var out = [], kept = [];
function make(n, p) { var o = {}; for (var i = 0; i < n; i++) o[p + i] = i; return o; }
var big = make(20, 'k');
var wide = make(40, 'w'); delete wide.w3; delete wide.w30;
var lit = {a: 1, b: 2, c: 3, d: 4, e: 5, f: 6, g: 7, h: 8, i: 9, j: 10};
for (var r = 0; r < 400; r++) {
  var t = {x: r, y: 2};
  Object.assign(t, {p: 1, q: 2, s: 3, u: 4}, big);
  if (r % 40 == 0) kept.push(t);
  var s = ''; for (var k in big) s += k;
  out.push([Object.keys(big).length, Object.keys(wide).length, Object.keys(wide)[3], Object.keys(lit).join(''), s.length,
    Object.entries(wide).length, Object.values(big)[19], Object.getOwnPropertyNames(t).length, t.k19, t.u].join());
}
var order = 'x,y,p,q,s,u,' + Object.keys(big).join();
out[0] + '|' + new Set(out).size + '|' + kept.every(function (t, i) { return Object.keys(t).join() === order && t.x === i * 40 && t.k7 === 7 && t.q === 2; })`)); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if s, want := v.ToString(got), "20,38,w4,abcdefghij,50,38,19,26,19,4|1|true"; s != want {
		t.Fatalf("got %q, want %q", s, want)
	}
	c := v.HandoffCensus()
	keys := 0
	for k, n := range c {
		if strings.Contains(k, "host keys ") {
			keys += n
		}
	}
	for name, n := range map[string]int{"Object.keys": keys, "for-in": c["ENUMKEYS"],
		"Object.assign":              c[fmt.Sprintf("Whole %d", coreout.WholeObjectAssign)],
		"Object.entries":             c[fmt.Sprintf("Whole %d", coreout.WholeObjectEntries)],
		"Object.values":              c[fmt.Sprintf("Whole %d", coreout.WholeObjectValues)],
		"Object.getOwnPropertyNames": c[fmt.Sprintf("Whole %d", coreout.WholeObjectGetOwnPropertyNames)]} {
		if n > 20 && boundsHold() {
			t.Errorf("%s: %d of 400 calls left to Go", name, n)
		}
	}
}

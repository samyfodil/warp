package runtime

import "testing"

// TestForOfBodyLexicalSlots pins the block-lexical slot accounting for a for-of body.
//
// compileStmt emits a for-of TWICE — an entry-guarded indexed fast path and the iterator-protocol
// slow desugar — so a body declaring `let`/`const` compiled its bindings twice out of a reserve
// collectDecls sized ONCE. The cursor ran past tempBase and the second copy's slots aliased live
// temps: the binding's initializer landed in the same register as the binding, so a boxed `let`
// emitted `SETBOX rN, rN` and OpSetBox wrote through .Ref() of a plain number = 0, i.e. arena
// offset CellHeaderSize = HdrStackSP. Fix: both paths compile the body into the same slots.
//
// One for-of with one body lexical is already enough to overrun the reserve, so these are minimal.
func TestForOfBodyLexicalSlots(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		// Unboxed: the aliased temp simply corrupts the value.
		{"body let", `(function(){ var s=""; for (let a of [1,2,3]) { let b = a*2; s += b+","; } return s })()`, "2,4,6,"},
		{"body const", `(function(){ var s=""; for (const a of [1,2]) { const b = a+10; s += b+","; } return s })()`, "11,12,"},
		{"two body lexicals", `(function(){ var s=""; for (let a of [1,2]) { let b=a, c=a*3; s += b+":"+c+","; } return s })()`, "1:3,2:6,"},
		// Boxed (a nested closure captures the body binding): this is the SETBOX rN,rN shape that
		// corrupted the VM header. Each iteration must capture its own binding.
		{"captured body let", `(function(){ var f=[]; for (let a of [1,2,3]) { let b=a*2; f.push(function(){return b}); }
			return f.map(function(g){return g()}).join(",") })()`, "2,4,6"},
		{"captured and mutated", `(function(){ var s=""; for (let a of [1,2]) { let n=2;
			var dec=function(){ n = n-1; return n; }; s += dec()+""+dec()+","; } return s })()`, "10,10,"},
		// The corpus shape: a for-of body binding captured by a closure the loop hands to a host
		// builtin (Array.prototype.toLocaleString's Go loop) which calls back into it.
		{"host callback captures body let", `(function(){
			var old = Number.prototype.toLocaleString; var out = "";
			for (let k of [1,2]) { let n = 2;
			  Number.prototype.toLocaleString = function(){ n = n-1; return k+":"+n; };
			  out += [7,8].toLocaleString()+";"; }
			Number.prototype.toLocaleString = old; return out })()`, "1:1,1:0;2:1,2:0;"},
		// Nested for-of: the inner loop's body lexicals must not collide with the outer's either.
		{"nested for-of", `(function(){ var s=""; for (let a of [1,2]) { let x=a*10;
			for (let b of [3,4]) { let y=b; s += (x+y)+","; } } return s })()`, "13,14,23,24,"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}

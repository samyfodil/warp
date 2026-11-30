package runtime

// GetIterator is spec-correct when builtins are loaded: a deleted/non-callable @@iterator means the
// value is not iterable (TypeError), with no internal-array shortcut. A user override is honored, and
// an object with .next but no @@iterator is NOT iterable.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestIteratorProtocol(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"deleted array iterator: for-of throws", `delete Array.prototype[Symbol.iterator]; var t=false; try { for (var x of [1,2,3]) {} } catch(e){ t = e instanceof TypeError; } t`, true},
		{"deleted array iterator: destructuring throws", `delete Array.prototype[Symbol.iterator]; var t=false; try { var [a] = [1]; } catch(e){ t = e instanceof TypeError; } t`, true},
		{"deleted array iterator: param pattern throws", `delete Array.prototype[Symbol.iterator]; function f([x,y]){} var t=false; try { f([1,2]); } catch(e){ t = e instanceof TypeError; } t`, true},
		// NOTE: array spread (`[...arr]`, `f(...arr)`) deliberately keeps a dense-copy fast path
		// (opAppendSpread) — routing it through GetIterator breaks the derived-class default
		// constructor's `super(...args)`, which has special spread semantics.
		{"non-callable @@iterator throws", `var o = {}; o[Symbol.iterator] = 5; var t=false; try { for (var x of o) {} } catch(e){ t = e instanceof TypeError; } t`, true},
		{".next without @@iterator is not iterable", `var o = { next(){ return {done:true}; } }; var t=false; try { for (var x of o) {} } catch(e){ t = e instanceof TypeError; } t`, true},
		{"normal array iteration still works", `var s=0; for (var x of [1,2,3]) s+=x; s === 6`, true},
		{"user @@iterator override honored", `var o = {}; o[Symbol.iterator] = function(){ var i=0; return { next(){ return i<2 ? {value:i++,done:false} : {done:true}; } }; }; var s=0; for (var x of o) s+=x; s === 1`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(tc.want) {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, value.Bool(tc.want))
			}
		})
	}
}

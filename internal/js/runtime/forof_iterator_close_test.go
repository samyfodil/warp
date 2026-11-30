package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// The for-of array FAST PATH may only skip IteratorClose while no `return` method is reachable.
//
// `for (x of arr)` over a pristine Array compiles to an indexed loop with no iterator object at all —
// no GetIterator, no handler, no close. That is observably identical to the protocol for exactly one
// reason: the intrinsic array iterator has no `return`, so the IteratorClose an abrupt exit (`break`,
// `return`, `throw`) owes it is a spec no-op. `forOfArrayFastEligible` validated @@iterator and .next
// but never `return`, so defining one anywhere on the iterator's prototype chain must make the
// loop run IteratorClose.
//
// The guard refuses via two O(1) checks: a latch set when `return` is defined on any of the three
// intrinsic protos (objHashAfterAppend), plus a pointer-only prototype-shape walk that catches a
// REPARENTED chain, which no latch on the intrinsics could see. It is on the hot path of every for-of.
func TestForOfFastPathClosesWhenReturnExists(t *testing.T) {
	// Each case restores the prototype afterwards so ordering never matters.
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// THE BUG, via each of the four routes a `return` can become reachable.
		{"return on %ArrayIteratorPrototype%", `(function(){
			var n = 0, arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ n = n + 1; return {done:true} };
			(function(){ for (var v of arr) { break } })();
			delete aip.return;
			return n })()`, value.Number(1)},
		{"return on %IteratorPrototype%", `(function(){
			var n = 0, arr = [1,2,3];
			var ip = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
			ip.return = function(){ n = n + 1; return {done:true} };
			(function(){ for (var v of arr) { break } })();
			delete ip.return;
			return n })()`, value.Number(1)},
		{"return on Object.prototype", `(function(){
			var n = 0, arr = [1,2,3];
			Object.prototype.return = function(){ n = n + 1; return {done:true} };
			(function(){ for (var v of arr) { break } })();
			delete Object.prototype.return;
			return n })()`, value.Number(1)},
		// The route the latch CANNOT see, and the reason the shape walk exists.
		{"reparented iterator prototype", `(function(){
			var n = 0, arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			var saved = Object.getPrototypeOf(aip);
			Object.setPrototypeOf(aip, { return: function(){ n = n + 1; return {done:true} } });
			(function(){ for (var v of arr) { break } })();
			Object.setPrototypeOf(aip, saved);
			return n })()`, value.Number(1)},

		// Every abrupt completion owes the close, not just `break`.
		{"return from the loop body closes", `(function(){
			var n = 0, arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ n = n + 1; return {done:true} };
			(function(){ for (var v of arr) { return 1 } })();
			delete aip.return;
			return n })()`, value.Number(1)},
		{"throw out of the loop body closes", `(function(){
			var n = 0, arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ n = n + 1; return {done:true} };
			try { (function(){ for (var v of arr) { throw 0 } })() } catch (e) {}
			delete aip.return;
			return n })()`, value.Number(1)},

		// NORMAL completion must NOT close: the loop exhausted the iterator itself, and
		// ForIn/OfBodyEvaluation only closes on an abrupt completion.
		{"normal completion does not close", `(function(){
			var n = 0, arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ n = n + 1; return {done:true} };
			(function(){ for (var v of arr) { } })();
			delete aip.return;
			return n })()`, value.Number(0)},

		// Once closing is in play, the rest of IteratorClose must hold too.
		{"a non-object return() result is a TypeError", `(function(){
			var arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ return 5 };
			var r = 0;
			try { (function(){ for (var v of arr) { break } })() } catch (e) { r = e instanceof TypeError ? 1 : -1 }
			delete aip.return;
			return r })()`, value.Number(1)},
		{"a throw from return() surfaces on break", `(function(){
			var arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ throw new RangeError("x") };
			var r = 0;
			try { (function(){ for (var v of arr) { break } })() } catch (e) { r = e instanceof RangeError ? 1 : -1 }
			delete aip.return;
			return r })()`, value.Number(1)},
		{"the body's throw outranks return()'s", `(function(){
			var arr = [1,2,3];
			var aip = Object.getPrototypeOf([][Symbol.iterator]());
			aip.return = function(){ throw new RangeError("inner") };
			var r = "";
			try { (function(){ for (var v of arr) { throw new SyntaxError("orig") } })() } catch (e) { r = e.name }
			delete aip.return;
			return r === "SyntaxError" ? 1 : 0 })()`, value.Number(1)},

		// The controls: a PRISTINE chain must keep taking the fast path and behaving correctly. If the
		// guard over-refused, these would still pass — they exist so a future tightening cannot break
		// ordinary for-of unnoticed.
		{"pristine for-of sums correctly", `(function(){
			var a = [1,2,3,4,5], s = 0; for (var x of a) { s = s + x } return s })()`, value.Number(15)},
		{"pristine for-of with break", `(function(){
			var a = [1,2,3,4,5], s = 0; for (var x of a) { if (x > 3) break; s = s + x } return s })()`, value.Number(6)},
		{"pristine for-of over an empty array", `(function(){
			var s = 0; for (var x of []) { s = s + 1 } return s })()`, value.Number(0)},
		{"a custom iterable still closes (slow path)", `(function(){
			var n = 0;
			var it = {};
			it[Symbol.iterator] = function(){
				var i = 0;
				return { next: function(){ return {value: i++, done: i > 3} },
				         "return": function(){ n = n + 1; return {done:true} } };
			};
			(function(){ for (var v of it) { break } })();
			return n })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}

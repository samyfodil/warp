//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreArrayIterators: Array.prototype and %TypedArray%.prototype values, keys and entries make
// their iterator in machine code, one Go's next steps through as it would its own, that keeps its
// array, index and kind across collections; a primitive this is Go's, which iterates ToObject(this).
func TestCoreArrayIterators(t *testing.T) {
	av, ak, ae := uint64(coreout.WholeArrayValues), uint64(coreout.WholeArrayKeys), uint64(coreout.WholeArrayEntries)
	tv, te := uint64(coreout.WholeTypedArrayValues), uint64(coreout.WholeTypedArrayEntries)
	runCoreCases(t, []coreCase{
		{`var a = ['x', , 'z']; var it = a.values(); var r = [];
			for (var s = it.next(); !s.done; s = it.next()) r.push(String(s.value));
			[r.join(), it.next().done, Object.getPrototypeOf(it) === Object.getPrototypeOf([][Symbol.iterator]()), Object.prototype.toString.call(it),
				Object.getOwnPropertyNames(it).length, Object.getOwnPropertySymbols(it).length, Array.prototype.values === Array.prototype[Symbol.iterator]].join('|')`,
			"x,undefined,z|true|true|[object Array Iterator]|0|0|true", av, false},
		{`[[...['a', 'b'].keys()].join(), [...Array.prototype.keys.call({length: 3})].join()].join('|')`, "0,1|0,1,2", ak, false},
		{`[...['a', 'b'].entries()].map(e => e.join(':')).join() + '|' + [...Array.prototype.entries.call({length: 1, 0: 'q'})].join()`, "0:a,1:b|0,q", ae, false},
		{`var its = [], sum = 0;
			for (var i = 0; i < 60000; i++) { var it = [i, i + 1].entries(); if (i % 1000 === 0) its.push(it); }
			for (var j = 0; j < its.length; j++) { its[j].next(); sum += its[j].next().value[1]; }
			sum`, "1770060", ae, false},
		{`[...Array.prototype.values.call('ab')].join() + '|' + [...Array.prototype.entries.call(7)].length`, "a,b|0", av, true},
		{`var r = []; try { Array.prototype.keys.call(null) } catch (e) { r.push(e.constructor.name) } r.join()`, "TypeError", ak, true},
		{`var u = new Uint8Array([7, 8]); [[...u.entries()].join('|'), [...u.keys()].join(), [...new Float64Array([0.5]).values()].join(),
				Object.getPrototypeOf(u.values()) === Object.getPrototypeOf([].values())].join(' ')`,
			"0,7|1,8 0,1 0.5 true", te, false},
		{`var b = new ArrayBuffer(2), u = new Uint8Array(b); b.transfer(); var r = [];
			for (var f of [() => u.values(), () => Uint8Array.prototype.values.call([1]), () => Uint8Array.prototype.entries.call(Object.create(Uint8Array.prototype))])
				try { f() } catch (e) { r.push(e.constructor.name + ': ' + e.message) }
			r.join('|')`,
			"TypeError: %TypedArray%.prototype method called on a detached or out-of-bounds TypedArray|TypeError: %TypedArray%.prototype method called on a non-TypedArray|" +
				"TypeError: %TypedArray%.prototype method called on a non-TypedArray", tv, false},
		{`[...new Uint8Array(new SharedArrayBuffer(2)).values()].join()`, "0,0", tv, true},
	})
}

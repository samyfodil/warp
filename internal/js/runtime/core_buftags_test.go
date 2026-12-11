//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreBufferTags: get %TypedArray%.prototype[@@toStringTag] names each element type in machine
// code and is undefined for anything else; get SharedArrayBuffer.prototype.growable and the
// maxByteLength of a growable buffer are machine code too, a fixed-length buffer's maxByteLength
// Go's, and both throw for any other this.
func TestCoreBufferTags(t *testing.T) {
	mx := uint64(coreout.WholeSharedArrayBufferMaxByteLength)
	runCoreCases(t, []coreCase{
		{`var g = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Int8Array.prototype), Symbol.toStringTag).get;
			[Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float16Array, Float32Array,
				Float64Array, BigInt64Array, BigUint64Array].map(C => g.call(new C(2)) + ':' + Object.prototype.toString.call(new C(0))).join() + '|' +
			[{}, 5, 'x', null, new ArrayBuffer(1), new DataView(new ArrayBuffer(1)), Object.create(Uint8Array.prototype), [1]].map(v => g.call(v)).join()`,
			"Int8Array:[object Int8Array],Uint8Array:[object Uint8Array],Uint8ClampedArray:[object Uint8ClampedArray],Int16Array:[object Int16Array]," +
				"Uint16Array:[object Uint16Array],Int32Array:[object Int32Array],Uint32Array:[object Uint32Array],Float16Array:[object Float16Array]," +
				"Float32Array:[object Float32Array],Float64Array:[object Float64Array],BigInt64Array:[object BigInt64Array]," +
				"BigUint64Array:[object BigUint64Array]|,,,,,,,", 0, false},
		{`var s = new SharedArrayBuffer(8, {maxByteLength: 24}); s.grow(16); [s.growable, s.maxByteLength, s.byteLength].join()`, "true,24,16", mx, false},
		{`var s = new SharedArrayBuffer(8); [s.growable, s.maxByteLength].join()`, "false,8", mx, true},
		{`var p = SharedArrayBuffer.prototype, r = [];
			for (var n of ['growable', 'maxByteLength']) for (var v of [new ArrayBuffer(1), {}, 1, Object.create(p)])
				try { Object.getOwnPropertyDescriptor(p, n).get.call(v); r.push('ok') } catch (e) { r.push(e.constructor.name + ':' + e.message) }
			r.join('|')`, "TypeError:Method get SharedArrayBuffer.prototype.growable called on incompatible receiver #<ArrayBuffer>|" +
			"TypeError:Method get SharedArrayBuffer.prototype.growable called on incompatible receiver #<Object>|" +
			"TypeError:Method get SharedArrayBuffer.prototype.growable called on incompatible receiver 1|" +
			"TypeError:Method get SharedArrayBuffer.prototype.growable called on incompatible receiver #<SharedArrayBuffer>|" +
			"TypeError:Method get SharedArrayBuffer.prototype.maxByteLength called on incompatible receiver #<ArrayBuffer>|" +
			"TypeError:Method get SharedArrayBuffer.prototype.maxByteLength called on incompatible receiver #<Object>|" +
			"TypeError:Method get SharedArrayBuffer.prototype.maxByteLength called on incompatible receiver 1|" +
			"TypeError:Method get SharedArrayBuffer.prototype.maxByteLength called on incompatible receiver #<SharedArrayBuffer>", mx, false},
	})
}

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestTypedArrayViewsAndConstructors: subarray, the constructors and %TypedArray%.of for all twelve
// kinds, run warm enough that machine code calls the kernels: views over one buffer, length-tracking
// views as a resizable buffer changes, detached and shrunk sources, every constructor argument form
// and its errors, a subclass and another new.target, and the cases handed to Go. The `want` is what
// node v26.0.0 prints.
func TestTypedArrayViewsAndConstructors(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"views", `(function(){
var out = [];
function show(t) { return t.constructor.name + "[" + Array.prototype.join.call(t, ",") + "]@" + t.byteOffset + "/" + t.length; }
var kinds = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array, Float16Array, BigInt64Array, BigUint64Array];
var s = 0;
for (var round = 0; round < 40; round++) {
  for (var k = 0; k < kinds.length; k++) {
    var C = kinds[k], big = C === BigInt64Array || C === BigUint64Array;
    var a = new C(12);
    for (var i = 0; i < 12; i++) a[i] = big ? BigInt(i) : i;
    var v = a.subarray(2, 9);
    var w = v.subarray(-3);
    if (round == 39) out.push(show(v), show(w), show(a.subarray(5)), show(a.subarray(-100, 3)), show(a.subarray(7, 2)), show(a.subarray()));
    s += v.length + w.byteOffset;
    var f = new C(5);
    var g = new C(a);
    var h = new C(a.buffer, C.BYTES_PER_ELEMENT * 2, 4);
    var m = new C(a.buffer, C.BYTES_PER_ELEMENT);
    if (round == 39) out.push(show(f), show(g), show(h), show(m), (g.buffer !== a.buffer) + "," + (h.buffer === a.buffer));
  }
}
out.push(s);
var src = new Float64Array([1.5, -2.5, NaN, 300, -1, 70000.7, 1e300]);
for (var k = 0; k < 10; k++) out.push(show(new kinds[k](src)));
out.push(show(new Int8Array(new Float32Array([128, 255.9, -129]))), show(new Uint8ClampedArray(new Float64Array([300, -4, 1.5, 2.5, 254.5]))));
try { new BigInt64Array(src); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { new Float64Array(new BigInt64Array(2)); out.push("no"); } catch (e) { out.push(e.constructor.name); }
out.push(show(new BigInt64Array(new BigUint64Array([2n ** 64n - 1n]))), show(new BigUint64Array(new BigInt64Array([-1n]))));
for (var k = 0; k < 12; k++) { try { kinds[k](3); out.push("no"); } catch (e) { out.push(e.message); } }
for (var arg of [-1, 1.9, "4", null, NaN, undefined, Infinity, {}, 1n]) { try { out.push(show(new Int16Array(arg))); } catch (e) { out.push(e.constructor.name + ":" + e.message); } }
var ab = new ArrayBuffer(16);
for (var args of [[3], [4, 2], [16], [20], [0, 17], [2, 3], [5], [-1], [1.5], [8, 0], [4, NaN]]) { try { out.push(show(new Int32Array(ab, ...args))); } catch (e) { out.push(e.constructor.name + ":" + e.message); } }
var ab15 = new ArrayBuffer(15);
try { out.push(show(new Int16Array(ab15))); } catch (e) { out.push(e.message); }
try { out.push(show(new Uint8Array(ab15, 3))); } catch (e) { out.push(e.message); }
var rab = new ArrayBuffer(8, {maxByteLength: 32}); var tr = new Uint16Array(rab, 2), sa = tr.subarray(1), sb = tr.subarray(1, 2);
rab.resize(20); out.push(sa.length, sb.length, tr.length); rab.resize(2); out.push(sa.length, sb.length, tr.length);
var rab2 = new ArrayBuffer(8, {maxByteLength: 32}); var t3 = new Uint8Array(rab2); var a3 = t3.subarray(2);
rab2.resize(1); try { out.push(show(t3.subarray(0))); } catch (e) { out.push(e.constructor.name); }
var det = new ArrayBuffer(8); var dv = new Uint8Array(det); det.transfer();
try { new Uint8Array(det); out.push("no"); } catch (e) { out.push(e.constructor.name + ":" + e.message); }
try { new Int16Array(det, 0); out.push("no"); } catch (e) { out.push(e.constructor.name + ":" + e.message); }
try { dv.subarray(0); out.push("no"); } catch (e) { out.push(e.constructor.name + ":" + e.message); }
try { new Int8Array(dv); out.push("no"); } catch (e) { out.push(e.constructor.name + ":" + e.message); }
var rab3 = new ArrayBuffer(16, {maxByteLength: 32}), oob = new Uint16Array(rab3, 8, 2); rab3.resize(4);
try { new Int8Array(oob); out.push("no"); } catch (e) { out.push(e.constructor.name + ":" + e.message); }
class Sub extends Int16Array {}
var sub = new Sub(4); out.push(sub.constructor.name, show(sub.subarray(1)), sub.subarray(1).constructor.name, Object.getPrototypeOf(new Sub(src)) === Sub.prototype);
out.push(Reflect.construct(Uint16Array, [3], Int8Array).constructor.name, Object.getPrototypeOf(Reflect.construct(Uint16Array, [3], Object)) === Object.prototype);
out.push(show(Int8Array.of(1, 2, 300, -129, "5")), show(Float32Array.of(1.5, NaN)), show(BigInt64Array.of(1n, -1n, 2n ** 64n + 3n)), show(Uint8ClampedArray.of()), show(Float16Array.of(1.5, 65520)));
try { BigInt64Array.of(1); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { Int8Array.of(1n); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { Int8Array.of.call(Object, 1); out.push("no"); } catch (e) { out.push(e.constructor.name); }
out.push(show(Int8Array.of.call(Sub, 1, 2)), Int8Array.of.call(Sub, 1).constructor.name);
var big = new Uint8Array(2 ** 20 + 5); out.push(big.length, new Int16Array(2 ** 19 + 1).length, new Float64Array(big).length);
var one = new Float64Array(3); one[1] = 7; out.push(show(new Float64Array(one)), show(new Int32Array(one)));
return out.join("\n");
})()`,
		`Int8Array[2,3,4,5,6,7,8]@2/7
Int8Array[6,7,8]@6/3
Int8Array[5,6,7,8,9,10,11]@5/7
Int8Array[0,1,2]@0/3
Int8Array[]@7/0
Int8Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int8Array[0,0,0,0,0]@0/5
Int8Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int8Array[2,3,4,5]@2/4
Int8Array[1,2,3,4,5,6,7,8,9,10,11]@1/11
true,true
Uint8Array[2,3,4,5,6,7,8]@2/7
Uint8Array[6,7,8]@6/3
Uint8Array[5,6,7,8,9,10,11]@5/7
Uint8Array[0,1,2]@0/3
Uint8Array[]@7/0
Uint8Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint8Array[0,0,0,0,0]@0/5
Uint8Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint8Array[2,3,4,5]@2/4
Uint8Array[1,2,3,4,5,6,7,8,9,10,11]@1/11
true,true
Uint8ClampedArray[2,3,4,5,6,7,8]@2/7
Uint8ClampedArray[6,7,8]@6/3
Uint8ClampedArray[5,6,7,8,9,10,11]@5/7
Uint8ClampedArray[0,1,2]@0/3
Uint8ClampedArray[]@7/0
Uint8ClampedArray[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint8ClampedArray[0,0,0,0,0]@0/5
Uint8ClampedArray[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint8ClampedArray[2,3,4,5]@2/4
Uint8ClampedArray[1,2,3,4,5,6,7,8,9,10,11]@1/11
true,true
Int16Array[2,3,4,5,6,7,8]@4/7
Int16Array[6,7,8]@12/3
Int16Array[5,6,7,8,9,10,11]@10/7
Int16Array[0,1,2]@0/3
Int16Array[]@14/0
Int16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int16Array[0,0,0,0,0]@0/5
Int16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int16Array[2,3,4,5]@4/4
Int16Array[1,2,3,4,5,6,7,8,9,10,11]@2/11
true,true
Uint16Array[2,3,4,5,6,7,8]@4/7
Uint16Array[6,7,8]@12/3
Uint16Array[5,6,7,8,9,10,11]@10/7
Uint16Array[0,1,2]@0/3
Uint16Array[]@14/0
Uint16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint16Array[0,0,0,0,0]@0/5
Uint16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint16Array[2,3,4,5]@4/4
Uint16Array[1,2,3,4,5,6,7,8,9,10,11]@2/11
true,true
Int32Array[2,3,4,5,6,7,8]@8/7
Int32Array[6,7,8]@24/3
Int32Array[5,6,7,8,9,10,11]@20/7
Int32Array[0,1,2]@0/3
Int32Array[]@28/0
Int32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int32Array[0,0,0,0,0]@0/5
Int32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Int32Array[2,3,4,5]@8/4
Int32Array[1,2,3,4,5,6,7,8,9,10,11]@4/11
true,true
Uint32Array[2,3,4,5,6,7,8]@8/7
Uint32Array[6,7,8]@24/3
Uint32Array[5,6,7,8,9,10,11]@20/7
Uint32Array[0,1,2]@0/3
Uint32Array[]@28/0
Uint32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint32Array[0,0,0,0,0]@0/5
Uint32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Uint32Array[2,3,4,5]@8/4
Uint32Array[1,2,3,4,5,6,7,8,9,10,11]@4/11
true,true
Float32Array[2,3,4,5,6,7,8]@8/7
Float32Array[6,7,8]@24/3
Float32Array[5,6,7,8,9,10,11]@20/7
Float32Array[0,1,2]@0/3
Float32Array[]@28/0
Float32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float32Array[0,0,0,0,0]@0/5
Float32Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float32Array[2,3,4,5]@8/4
Float32Array[1,2,3,4,5,6,7,8,9,10,11]@4/11
true,true
Float64Array[2,3,4,5,6,7,8]@16/7
Float64Array[6,7,8]@48/3
Float64Array[5,6,7,8,9,10,11]@40/7
Float64Array[0,1,2]@0/3
Float64Array[]@56/0
Float64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float64Array[0,0,0,0,0]@0/5
Float64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float64Array[2,3,4,5]@16/4
Float64Array[1,2,3,4,5,6,7,8,9,10,11]@8/11
true,true
Float16Array[2,3,4,5,6,7,8]@4/7
Float16Array[6,7,8]@12/3
Float16Array[5,6,7,8,9,10,11]@10/7
Float16Array[0,1,2]@0/3
Float16Array[]@14/0
Float16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float16Array[0,0,0,0,0]@0/5
Float16Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
Float16Array[2,3,4,5]@4/4
Float16Array[1,2,3,4,5,6,7,8,9,10,11]@2/11
true,true
BigInt64Array[2,3,4,5,6,7,8]@16/7
BigInt64Array[6,7,8]@48/3
BigInt64Array[5,6,7,8,9,10,11]@40/7
BigInt64Array[0,1,2]@0/3
BigInt64Array[]@56/0
BigInt64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
BigInt64Array[0,0,0,0,0]@0/5
BigInt64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
BigInt64Array[2,3,4,5]@16/4
BigInt64Array[1,2,3,4,5,6,7,8,9,10,11]@8/11
true,true
BigUint64Array[2,3,4,5,6,7,8]@16/7
BigUint64Array[6,7,8]@48/3
BigUint64Array[5,6,7,8,9,10,11]@40/7
BigUint64Array[0,1,2]@0/3
BigUint64Array[]@56/0
BigUint64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
BigUint64Array[0,0,0,0,0]@0/5
BigUint64Array[0,1,2,3,4,5,6,7,8,9,10,11]@0/12
BigUint64Array[2,3,4,5]@16/4
BigUint64Array[1,2,3,4,5,6,7,8,9,10,11]@8/11
true,true
14160
Int8Array[1,-2,0,44,-1,112,0]@0/7
Uint8Array[1,254,0,44,255,112,0]@0/7
Uint8ClampedArray[2,0,0,255,0,255,255]@0/7
Int16Array[1,-2,0,300,-1,4464,0]@0/7
Uint16Array[1,65534,0,300,65535,4464,0]@0/7
Int32Array[1,-2,0,300,-1,70000,0]@0/7
Uint32Array[1,4294967294,0,300,4294967295,70000,0]@0/7
Float32Array[1.5,-2.5,NaN,300,-1,70000.703125,Infinity]@0/7
Float64Array[1.5,-2.5,NaN,300,-1,70000.7,1e+300]@0/7
Float16Array[1.5,-2.5,NaN,300,-1,Infinity,Infinity]@0/7
Int8Array[-128,-1,127]@0/3
Uint8ClampedArray[255,0,2,2,254]@0/5
TypeError
TypeError
BigInt64Array[-1]@0/1
BigUint64Array[18446744073709551615]@0/1
Constructor Int8Array requires 'new'
Constructor Uint8Array requires 'new'
Constructor Uint8ClampedArray requires 'new'
Constructor Int16Array requires 'new'
Constructor Uint16Array requires 'new'
Constructor Int32Array requires 'new'
Constructor Uint32Array requires 'new'
Constructor Float32Array requires 'new'
Constructor Float64Array requires 'new'
Constructor Float16Array requires 'new'
Constructor BigInt64Array requires 'new'
Constructor BigUint64Array requires 'new'
RangeError:Invalid typed array length: -1
Int16Array[0]@0/1
Int16Array[0,0,0,0]@0/4
Int16Array[]@0/0
Int16Array[]@0/0
Int16Array[]@0/0
RangeError:Invalid typed array length: Infinity
Int16Array[]@0/0
TypeError:Cannot convert a BigInt value to a number
RangeError:start offset of Int32Array should be a multiple of 4
Int32Array[0,0]@4/2
Int32Array[]@16/0
RangeError:Start offset 20 is outside the bounds of the buffer
RangeError:Invalid typed array length: 17
RangeError:start offset of Int32Array should be a multiple of 4
RangeError:start offset of Int32Array should be a multiple of 4
RangeError:Start offset -1 is outside the bounds of the buffer
RangeError:start offset of Int32Array should be a multiple of 4
Int32Array[]@8/0
Int32Array[]@4/0
byte length of Int16Array should be a multiple of 2
Uint8Array[0,0,0,0,0,0,0,0,0,0,0,0]@3/12
8
1
9
0
0
0
Uint8Array[0]@0/1
TypeError:Cannot perform Construct on a detached ArrayBuffer
TypeError:Cannot perform Construct on a detached ArrayBuffer
TypeError:Cannot perform Construct on a detached ArrayBuffer
TypeError:Cannot perform Construct on a detached or out-of-bounds ArrayBuffer
TypeError:Cannot perform Construct on a detached or out-of-bounds ArrayBuffer
Sub
Sub[0,0,0]@2/3
Sub
true
Int8Array
true
Int8Array[1,2,44,127,5]@0/5
Float32Array[1.5,NaN]@0/2
BigInt64Array[1,-1,3]@0/3
Uint8ClampedArray[]@0/0
Float16Array[1.5,Infinity]@0/2
TypeError
TypeError
TypeError
Sub[1,2]@0/2
Sub
1048581
524289
1048581
Float64Array[0,7,0]@0/3
Int32Array[0,7,0]@0/3`}})
}

// A typed array made from a length is zero-filled over memory that was written before: the kernel
// clears the bytes of the buffer it allocates.
func TestTypedArrayNewClearsRecycledMemory(t *testing.T) {
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if err := vm.mem.Room(1 << 16); err != nil {
		t.Fatal(err)
	}
	next := int(vm.mem.ReadUint64(mem.HdrHeapNext))
	b := vm.mem.Bytes()
	for i := next; i < next+1<<16; i++ {
		b[i] = 0xaa
	}
	v, err := vm.EvalScript(`var s = 0; for (const C of [Int8Array, Uint16Array, Float64Array, BigInt64Array]) { const t = new C(300); for (let i = 0; i < t.length; i++) s += Number(t[i]); } s`)
	if err != nil {
		t.Fatal(err)
	}
	if v.Number() != 0 {
		t.Fatalf("new typed arrays held %v, want zeros", v.Number())
	}
}

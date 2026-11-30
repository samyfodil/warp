package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestTypedArrayNewKernels: slice, toReversed and with, whose kernels make a typed array and its
// buffer, warmed so machine code calls them: every element type, views at an offset and over a
// resizable buffer, BigInts and NaN, the range and type errors, and slice's species constructor while
// the protector stands and after each way of tripping it (an own or a replaced prototype constructor,
// %TypedArray%'s or a kind's own @@species, a reparented constructor). The want is what node v26.0.0
// prints.
func TestTypedArrayNewKernels(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"new typed arrays", `(function(){
var out = [];
function show(t) { return t.constructor.name + ":" + Array.prototype.join.call(t, ","); }
var a = new Uint8Array(16); for (var k = 0; k < 16; k++) a[k] = k;
var s = 0; for (var i = 0; i < 300; i++) { var v = a.slice(i % 8, (i % 8) + 4); s += v[0] + v.length + v.byteOffset + v.buffer.byteLength; v[0] = 200; }
out.push(s, a[0]);
var f = new Float64Array([1.5, -0, NaN, 3]); for (var i = 0; i < 300; i++) s += f.slice(1).length + f.toReversed()[0] + f.with(0, 7)[0];
out.push(s, show(f.slice(1)), show(f.toReversed()), show(f.with(-1, 9)), Object.is(f.toReversed()[2], -0));
var b = new BigInt64Array([1n, -2n, 3n]); out.push(show(b.slice(-2)), show(b.toReversed()), show(b.with(1, 5n)));
try { b.with(0, 1); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { a.with(16, 1); out.push("no"); } catch (e) { out.push(e.constructor.name); }
try { Uint8Array.prototype.slice.call([1, 2]); out.push("no"); } catch (e) { out.push(e.constructor.name); }
var r = a.slice(1); out.push(Object.getPrototypeOf(r) === Uint8Array.prototype, Object.getPrototypeOf(r.buffer) === ArrayBuffer.prototype, r.buffer !== a.buffer, r.buffer.byteLength, r.byteOffset, Object.keys(r).length, r.buffer.resizable, r.buffer.maxByteLength);
var off = new Int16Array(new ArrayBuffer(16), 4, 5); for (var k = 0; k < 5; k++) off[k] = k - 2; out.push(show(off.slice(1, 3)), show(off.toReversed()), show(off.with(2, 70000)));
var rab = new ArrayBuffer(8, {maxByteLength: 16}); var rt = new Uint8Array(rab); rt.set([1, 2, 3, 4]); rab.resize(6); out.push(show(rt.slice(2)), show(rt.toReversed()), rt.slice(2).buffer.resizable);
class U extends Uint8Array {} var u = new U(8); out.push(u.slice(2).constructor.name, u.toReversed().constructor.name, u.with(0, 1).constructor.name);
var c = new Uint8Array(8); c.constructor = Int8Array; out.push(c.slice(1).constructor.name);
var saved = Uint8Array.prototype.constructor; Uint8Array.prototype.constructor = Int16Array;
for (var i = 0; i < 300; i++) s += a.slice(1).length;
out.push(show(new Uint8Array([1, 2, 255]).slice(1)), Object.getPrototypeOf(new Uint8Array(8).toReversed()) === Uint8Array.prototype, s);
Uint8Array.prototype.constructor = saved; out.push(show(new Uint8Array([4, 5]).slice()));
var i8 = new Int8Array([1, 2, 3]); var TA = Object.getPrototypeOf(Uint8Array), tg = Object.getOwnPropertyDescriptor(TA, Symbol.species);
Object.defineProperty(TA, Symbol.species, {get: function () { return Uint8ClampedArray; }, configurable: true});
for (var i = 0; i < 300; i++) s += i8.slice(1).length;
out.push(show(i8.slice(1)), s); Object.defineProperty(TA, Symbol.species, tg); out.push(show(i8.slice(1)));
var f32 = new Float32Array([1, 2]); Object.defineProperty(Float32Array, Symbol.species, {value: Float64Array, configurable: true}); out.push(show(f32.slice(0))); delete Float32Array[Symbol.species]; out.push(show(f32.slice(0)));
Object.setPrototypeOf(Uint16Array, Object.create(TA)); out.push(new Uint16Array([7]).slice().constructor.name);
var big = new Uint8Array(2 << 20); big[5] = 9; out.push(big.slice(4).length, big.slice(4)[1], big.toReversed()[big.length - 6], big.with(0, 3)[5]);
return out.join("\n");
})()`,
		`3442
0
7342
Float64Array:0,NaN,3
Float64Array:3,NaN,0,1.5
Float64Array:1.5,0,NaN,9
true
BigInt64Array:-2,3
BigInt64Array:3,-2,1
BigInt64Array:1,5,3
TypeError
RangeError
TypeError
true
true
true
15
0
15
false
15
Int16Array:-1,0
Int16Array:2,1,0,-1,-2
Int16Array:-2,-1,4464,1,2
Uint8Array:3,4,0,0
Uint8Array:0,0,4,3,2,1
false
U
Uint8Array
Uint8Array
Int8Array
Int16Array:2,255
true
11842
Uint8Array:4,5
Uint8ClampedArray:2,3
12442
Int8Array:2,3
Float64Array:1,2
Float32Array:1,2
Uint16Array
2097148
9
9
9`}})
}

// TestTypedArrayJoinASCII: join's string is classified as it is made (the cell's own state, not
// stringAsciiState, which would classify an unknown one), ASCII for a comma or an ASCII separator and
// not for another, so nothing scans it again to learn which.
func TestTypedArrayJoinASCII(t *testing.T) {
	vm := kbuildVM(t)
	ta, err := vm.EvalScript("new Uint16Array([7, 300, 65535])")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		sep   string
		want  string
		state uint16
	}{{"", "7,300,65535", value.StrAsciiYes}, {"-", "7-300-65535", value.StrAsciiYes}, {"é", "7é300é65535", value.StrAsciiNo}} {
		var args []value.Value
		if c.sep != "" {
			s, err := vm.AllocString(c.sep)
			if err != nil {
				t.Fatal(err)
			}
			args = []value.Value{s}
		}
		v, err := typedArrayPrototypeJoinFn(vm, ta, args)
		if err != nil {
			t.Fatal(err)
		}
		if got := vm.toString(v); got != c.want {
			t.Errorf("join(%q) = %q, want %q", c.sep, got, c.want)
		}
		if got := vm.mem.Cell(mem.Ref(v.Ref())).Aux & value.StrAsciiMask; got != c.state {
			t.Errorf("join(%q) classified %d, want %d", c.sep, got, c.state)
		}
	}
}

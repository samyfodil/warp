package runtime

// TypedArray / ArrayBuffer conformance. runClass drives parse, compile and run with builtins
// installed and returns the program's completion value.

import (
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestTypedArray(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"length form", `var a=new Uint8Array(3); a.length===3 && a[0]===0 && a[2]===0`},
		{"from array", `var a=new Int16Array([1,2,3]); a.length===3 && a[1]===2`},
		{"from typed array", `var a=new Int8Array([1,2,3]); var b=new Float64Array(a); b[2]===3 && b.length===3`},
		{"from iterable", `var a=new Uint8Array(new Set([5,6,7])); a.length===3 && a[0]===5 && a[2]===7`},
		{"empty", `new Uint8Array().length===0 && new Uint8Array(0).length===0`},
		{"requires new", `var threw=false; try{Uint8Array(3)}catch(e){threw=e instanceof TypeError} threw`},
		{"abstract not constructable", `var t=false; try{new (Object.getPrototypeOf(Uint8Array))()}catch(e){t=e instanceof TypeError} t`},

		{"index write/read", `var a=new Uint8Array(2); a[0]=42; a[0]===42`},
		{"oob read undefined", `var a=new Uint8Array(2); a[5]===undefined && a[-1]===undefined`},
		{"oob write noop", `var a=new Uint8Array(2); a[5]=9; a[5]===undefined && a.length===2`},
		{"fractional key undefined", `var a=new Uint8Array(2); a[1.5]===undefined`},
		{"numeric string not own prop", `var a=new Uint8Array(2); a["1.5"]=9; !a.hasOwnProperty("1.5") && a["1.5"]===undefined`},
		{"in operator", `var a=new Uint8Array(2); (0 in a) && (1 in a) && !(2 in a)`},
		{"hasOwnProperty index", `var a=new Uint8Array(2); a.hasOwnProperty(0) && !a.hasOwnProperty(2) && !a.hasOwnProperty("length")`},
		{"Object.keys", `JSON.stringify(Object.keys(new Uint8Array(3)))==='["0","1","2"]'`},
		{"spread", `var a=new Uint8Array([1,2,3]); var b=[...a]; b.length===3 && b[1]===2`},

		{"uint8 wrap", `var a=new Uint8Array(1); a[0]=256; a[0]===0`},
		{"uint8 wrap 257", `var a=new Uint8Array(1); a[0]=257; a[0]===1`},
		{"int8 wrap", `var a=new Int8Array(1); a[0]=128; a[0]===-128`},
		{"uint8 truncates", `var a=new Uint8Array(1); a[0]=3.9; a[0]===3`},
		{"uint8 NaN->0", `var a=new Uint8Array(1); a[0]=5; a[0]=NaN; a[0]===0`},
		{"clamped over", `var a=new Uint8ClampedArray(1); a[0]=300; a[0]===255`},
		{"clamped under", `var a=new Uint8ClampedArray(1); a[0]=-5; a[0]===0`},
		{"clamped round half even", `var a=new Uint8ClampedArray(2); a[0]=2.5; a[1]=3.5; a[0]===2 && a[1]===4`},
		{"int32 wrap", `var a=new Int32Array(1); a[0]=0x80000000; a[0]===-2147483648`},
		{"float32 precision", `var a=new Float32Array(1); a[0]=0.1; a[0]!==0.1 && Math.abs(a[0]-0.1)<1e-7`},
		{"float64 exact", `var a=new Float64Array(1); a[0]=0.1; a[0]===0.1`},
		{"float16 rounds", `var a=new Float16Array(1); a[0]=1.337; a[0]===1.3369140625`},
		{"float16 exact one", `var a=new Float16Array(2); a[0]=1; a[1]=-2; a[0]===1 && a[1]===-2 && a.BYTES_PER_ELEMENT===2`},
		{"float16 overflow inf", `var a=new Float16Array(1); a[0]=70000; a[0]===Infinity`},
		{"float16 buffer", `var b=new ArrayBuffer(4); var a=new Float16Array(b); a.length===2 && a.buffer===b`},
		{"bigint64", `var a=new BigInt64Array(1); a[0]=-1n; a[0]===-1n`},
		{"biguint64 wrap", `var a=new BigUint64Array(1); a[0]=-1n; a[0]===18446744073709551615n`},
		{"bigint rejects number", `var a=new BigInt64Array(1); var t=false; try{a[0]=1}catch(e){t=e instanceof TypeError} t`},

		{"buffer length", `var b=new ArrayBuffer(8); b.byteLength===8`},
		{"view over buffer", `var b=new ArrayBuffer(8); var a=new Float64Array(b); a.length===1 && a.buffer===b`},
		{"aliasing", `var b=new ArrayBuffer(4); var u8=new Uint8Array(b); var u32=new Uint32Array(b); u32[0]=0x01020304; u8[0]===4 && u8[3]===1`},
		{"byteOffset/byteLength", `var b=new ArrayBuffer(16); var a=new Int32Array(b,4,2); a.byteOffset===4 && a.byteLength===8 && a.length===2`},
		{"offset alignment throws", `var t=false; try{new Int32Array(new ArrayBuffer(8),2)}catch(e){t=e instanceof RangeError} t`},
		{"length out of bounds throws", `var t=false; try{new Int32Array(new ArrayBuffer(8),0,5)}catch(e){t=e instanceof RangeError} t`},
		{"BYTES_PER_ELEMENT", `Uint8Array.BYTES_PER_ELEMENT===1 && Float64Array.BYTES_PER_ELEMENT===8 && (new Int16Array(0)).BYTES_PER_ELEMENT===2`},
		{"buffer slice", `var b=new ArrayBuffer(8); var u=new Uint8Array(b); u[0]=7; u[1]=8; var s=new Uint8Array(b.slice(0,2)); s.length===2 && s[0]===7 && s[1]===8`},
		{"ArrayBuffer.isView", `ArrayBuffer.isView(new Uint8Array(1))===true && ArrayBuffer.isView([])===false && ArrayBuffer.isView(new ArrayBuffer(1))===false`},

		{"set from array", `var a=new Uint8Array(4); a.set([1,2],1); a[0]===0 && a[1]===1 && a[2]===2 && a[3]===0`},
		{"set from typed array", `var a=new Uint8Array(3); var s=new Uint8Array([9,8]); a.set(s); a[0]===9 && a[1]===8`},
		{"set overflow throws", `var a=new Uint8Array(2); var t=false; try{a.set([1,2,3])}catch(e){t=e instanceof RangeError} t`},
		{"subarray shares buffer", `var a=new Uint8Array([1,2,3,4]); var s=a.subarray(1,3); s.length===2 && s[0]===2; s[0]=99; a[1]===99`},
		{"slice copies", `var a=new Uint8Array([1,2,3,4]); var s=a.slice(1,3); s.length===2 && s[0]===2; s[0]=99; a[1]===2`},
		{"slice is same type", `var a=new Int16Array([1,2,3]); a.slice(0,1) instanceof Int16Array`},
		{"fill", `var a=new Uint8Array(4); a.fill(7,1,3); a[0]===0 && a[1]===7 && a[2]===7 && a[3]===0`},
		{"reverse", `var a=new Uint8Array([1,2,3]); a.reverse(); a[0]===3 && a[1]===2 && a[2]===1`},
		{"forEach", `var a=new Uint8Array([1,2,3]); var s=0; a.forEach(function(x){s+=x}); s===6`},
		{"reduce", `new Uint8Array([1,2,3,4]).reduce(function(p,c){return p+c},0)===10`},
		{"indexOf/includes", `var a=new Uint8Array([5,6,7]); a.indexOf(6)===1 && a.includes(7) && !a.includes(9)`},
		{"join", `new Uint8Array([1,2,3]).join("-")==="1-2-3"`},
		{"at", `var a=new Int8Array([1,2,3]); a.at(-1)===3 && a.at(0)===1`},
		{"iteration", `var s=0; for(var x of new Uint8Array([1,2,3])) s+=x; s===6`},
		{"iterator is values", `Object.getPrototypeOf(Int8Array.prototype)[Symbol.iterator]===Object.getPrototypeOf(Int8Array.prototype).values`},
		{"entries", `var e=[...new Uint8Array([9]).entries()][0]; e[0]===0 && e[1]===9`},

		{"toStringTag", `Object.prototype.toString.call(new Uint8Array(1))==='[object Uint8Array]'`},
		{"proto chain", `Object.getPrototypeOf(Uint8Array.prototype)===Object.getPrototypeOf(Int8Array.prototype) && Object.getPrototypeOf(Uint8Array)===Object.getPrototypeOf(Int8Array)`},
		{"constructor", `(new Uint8Array(1)).constructor===Uint8Array`},
		{"species returns this", `Uint8Array[Symbol.species]===Uint8Array`},
		{"distinct method identity", `Uint8Array.prototype.forEach!==Array.prototype.forEach`},

		{"map same type", `var a=new Int8Array([1,2,3]).map(function(x){return x*2}); a instanceof Int8Array && a[0]===2 && a[2]===6`},
		{"filter", `var a=new Uint8Array([1,2,3,4]).filter(function(x){return x%2===0}); a instanceof Uint8Array && a.length===2 && a[0]===2 && a[1]===4`},
		{"sort default numeric", `var a=new Uint8Array([3,1,2]); a.sort(); a[0]===1 && a[1]===2 && a[2]===3`},
		{"sort numeric not lexicographic", `var a=new Uint8Array([10,9,1]); a.sort(); a[0]===1 && a[1]===9 && a[2]===10`},
		{"sort comparator", `var a=new Uint8Array([1,2,3]); a.sort(function(x,y){return y-x}); a[0]===3 && a[2]===1`},
		{"toSorted", `var a=new Uint8Array([3,1,2]); var b=a.toSorted(); b[0]===1 && a[0]===3 && b instanceof Uint8Array`},
		{"copyWithin", `var a=new Uint8Array([1,2,3,4,5]); a.copyWithin(0,3); a[0]===4 && a[1]===5 && a[2]===3`},
		{"toReversed", `var a=new Int8Array([1,2,3]); var b=a.toReversed(); b[0]===3 && b[2]===1 && a[0]===1 && b instanceof Int8Array`},
		{"with", `var a=new Uint8Array([1,2,3]); var b=a.with(1,9); b[1]===9 && a[1]===2 && b instanceof Uint8Array`},
		{"with oob throws", `var t=false; try{new Uint8Array([1]).with(5,0)}catch(e){t=e instanceof RangeError} t`},
		{"of", `var a=Uint8Array.of(1,2,3); a instanceof Uint8Array && a.length===3 && a[1]===2`},
		{"from array-like", `var a=Int16Array.from({length:2,0:7,1:8}); a instanceof Int16Array && a[0]===7 && a[1]===8`},
		{"from iterable + mapFn", `var a=Uint8Array.from([1,2,3],function(x){return x*10}); a[0]===10 && a[2]===30`},
		{"from typed array", `var a=Float64Array.from(new Int8Array([1,2])); a instanceof Float64Array && a[1]===2`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}

// TestDetachArrayBuffer wires a `detach` global to vm.DetachArrayBuffer (the $262.detachArrayBuffer
// hook) and checks the read paths honor it.
func TestDetachArrayBuffer(t *testing.T) {
	cases := []struct{ name, src string }{
		{"buffer byteLength 0", `var b=new ArrayBuffer(8); detach(b); b.byteLength===0`},
		{"view length 0", `var b=new ArrayBuffer(8); var a=new Uint8Array(b); detach(b); a.length===0 && a.byteLength===0`},
		{"element read undefined", `var b=new ArrayBuffer(8); var a=new Uint8Array(b); a[0]=42; detach(b); a[0]===undefined`},
		{"write is noop", `var b=new ArrayBuffer(8); var a=new Uint8Array(b); detach(b); a[0]=9; a[0]===undefined && a.length===0`},
		{"dataview read throws", `var b=new ArrayBuffer(8); var v=new DataView(b); detach(b); var t=false; try{v.getInt8(0)}catch(e){t=e instanceof TypeError} t`},
		{"detach non-buffer throws", `var t=false; try{detach({})}catch(e){t=e instanceof TypeError} t`},
		{"returns null", `var b=new ArrayBuffer(8); detach(b)===null`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := loadVM(t, mem.New(1<<20, 1<<16), c.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			detachFn, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
				if len(args) == 0 {
					return vm.DetachArrayBuffer(value.Undefined)
				}
				return vm.DetachArrayBuffer(args[0])
			})
			if err != nil {
				t.Fatalf("DefineHostFunc: %v", err)
			}
			if err := v.DefineGlobal("detach", detachFn); err != nil {
				t.Fatalf("DefineGlobal: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run(%q): %v", c.src, err)
			}
			if got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}

// TestFloat16Codec verifies the binary16 codec: known encodings and a round-trip over every non-NaN
// bit pattern.
func TestFloat16Codec(t *testing.T) {
	known := []struct {
		bits uint16
		f    float64
	}{
		{0x0000, 0}, {0x8000, math.Copysign(0, -1)}, {0x3c00, 1}, {0xbc00, -1},
		{0x4000, 2}, {0x3555, 0.333251953125}, {0x7bff, 65504}, // max finite
		{0x0400, 5.9604644775390625e-08 * 1024}, // smallest normal 2^-14
		{0x0001, 5.9604644775390625e-08},        // smallest subnormal 2^-24
		{0x7c00, math.Inf(1)}, {0xfc00, math.Inf(-1)},
	}
	for _, k := range known {
		if got := float16ToFloat64(k.bits); got != k.f {
			t.Errorf("decode 0x%04x = %v, want %v", k.bits, got, k.f)
		}
		if got := float64ToFloat16(k.f); got != k.bits {
			t.Errorf("encode %v = 0x%04x, want 0x%04x", k.f, got, k.bits)
		}
	}
	for h := 0; h < 1<<16; h++ {
		if uint16(h)&0x7c00 == 0x7c00 && uint16(h)&0x3ff != 0 {
			continue // NaN
		}
		if got := float64ToFloat16(float16ToFloat64(uint16(h))); got != uint16(h) {
			t.Fatalf("round-trip 0x%04x -> %v -> 0x%04x", h, float16ToFloat64(uint16(h)), got)
		}
	}
	// Overflow and tie-to-even rounding.
	if got := float64ToFloat16(65520); got != 0x7c00 { // halfway 65504..65536 → inf (even)
		t.Errorf("65520 -> 0x%04x, want 0x7c00", got)
	}
	if got := float64ToFloat16(math.NaN()); got != 0x7e00 {
		t.Errorf("NaN -> 0x%04x, want 0x7e00", got)
	}
}

// TestResizableArrayBuffer covers resizable ArrayBuffers, length-tracking views, out-of-bounds on
// shrink, and transfer.
func TestResizableArrayBuffer(t *testing.T) {
	cases := []struct{ name, src string }{
		{"resizable flag", `new ArrayBuffer(4,{maxByteLength:8}).resizable===true && new ArrayBuffer(4).resizable===false`},
		{"maxByteLength resizable", `new ArrayBuffer(4,{maxByteLength:8}).maxByteLength===8`},
		{"maxByteLength fixed", `new ArrayBuffer(4).maxByteLength===4`},
		{"maxByteLength too small throws", `var t=false; try{new ArrayBuffer(8,{maxByteLength:4})}catch(e){t=e instanceof RangeError} t`},
		{"detached getter", `var b=new ArrayBuffer(4); b.detached===false`},

		{"grow", `var b=new ArrayBuffer(2,{maxByteLength:8}); b.resize(6); b.byteLength===6`},
		{"shrink", `var b=new ArrayBuffer(6,{maxByteLength:8}); b.resize(2); b.byteLength===2`},
		{"grow zeroes new bytes", `var b=new ArrayBuffer(2,{maxByteLength:4}); var a=new Uint8Array(b); a[0]=9; a[1]=9; b.resize(4); a[2]===0 && a[3]===0`},
		{"shrink then grow re-zeroes", `var b=new ArrayBuffer(4,{maxByteLength:4}); var a=new Uint8Array(b); a[3]=9; b.resize(1); b.resize(4); a[3]===0`},
		{"resize past max throws", `var b=new ArrayBuffer(2,{maxByteLength:4}); var t=false; try{b.resize(5)}catch(e){t=e instanceof RangeError} t`},
		{"resize non-resizable throws", `var b=new ArrayBuffer(4); var t=false; try{b.resize(2)}catch(e){t=e instanceof TypeError} t`},

		{"tracking view grows", `var b=new ArrayBuffer(2,{maxByteLength:8}); var a=new Uint8Array(b); a.length===2; b.resize(6); a.length===6`},
		{"tracking view shrinks", `var b=new ArrayBuffer(6,{maxByteLength:8}); var a=new Uint8Array(b); b.resize(2); a.length===2`},
		{"tracking view with offset", `var b=new ArrayBuffer(8,{maxByteLength:8}); var a=new Uint8Array(b,4); a.length===4; b.resize(6); a.length===2`},
		{"tracking int32 view", `var b=new ArrayBuffer(8,{maxByteLength:16}); var a=new Int32Array(b); a.length===2; b.resize(16); a.length===4`},
		{"tracking read after grow", `var b=new ArrayBuffer(2,{maxByteLength:4}); var a=new Uint8Array(b); b.resize(4); a[3]=7; a[3]===7 && a.length===4`},

		{"fixed view oob on shrink", `var b=new ArrayBuffer(8,{maxByteLength:8}); var a=new Uint8Array(b,0,4); a.length===4; b.resize(2); a.length===0 && a[0]===undefined`},
		{"fixed view restored on grow", `var b=new ArrayBuffer(8,{maxByteLength:8}); var a=new Uint8Array(b,0,4); b.resize(2); b.resize(8); a.length===4`},
		{"fixed view oob byteOffset 0", `var b=new ArrayBuffer(8,{maxByteLength:8}); var a=new Uint8Array(b,4,1); b.resize(2); a.byteOffset===0 && a.byteLength===0`},

		{"transfer detaches source", `var b=new ArrayBuffer(4); var c=b.transfer(); b.detached===true && c.byteLength===4`},
		{"transfer copies bytes", `var b=new ArrayBuffer(4); new Uint8Array(b)[1]=42; var c=b.transfer(); new Uint8Array(c)[1]===42`},
		{"transfer to larger zero-fills", `var b=new ArrayBuffer(2); var c=b.transfer(4); c.byteLength===4 && new Uint8Array(c)[3]===0`},
		{"transfer keeps resizability", `var b=new ArrayBuffer(4,{maxByteLength:8}); var c=b.transfer(); c.resizable===true && c.maxByteLength===8`},
		{"transferToFixedLength drops resizability", `var b=new ArrayBuffer(4,{maxByteLength:8}); var c=b.transferToFixedLength(); c.resizable===false`},
		{"transfer detached throws", `var b=new ArrayBuffer(4); b.transfer(); var t=false; try{b.transfer()}catch(e){t=e instanceof TypeError} t`},

		{"dataview tracking byteLength", `var b=new ArrayBuffer(4,{maxByteLength:8}); var d=new DataView(b); d.byteLength===4; b.resize(8); d.byteLength===8`},
		{"dataview fixed oob throws", `var b=new ArrayBuffer(8,{maxByteLength:8}); var d=new DataView(b,0,8); b.resize(2); var t=false; try{d.getInt8(0)}catch(e){t=e instanceof TypeError} t`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}

// TestSharedArrayBuffer covers construction, the growable variant, backing views, and the
// brand checks between ArrayBuffer and SharedArrayBuffer prototype accessors.
func TestSharedArrayBuffer(t *testing.T) {
	cases := []struct{ name, src string }{
		{"basic", `var b=new SharedArrayBuffer(8); b.byteLength===8`},
		{"instanceof", `var b=new SharedArrayBuffer(4); b instanceof SharedArrayBuffer && !(b instanceof ArrayBuffer)`},
		{"toStringTag", `Object.prototype.toString.call(new SharedArrayBuffer(1))==='[object SharedArrayBuffer]'`},
		{"requires new", `var t=false; try{SharedArrayBuffer(4)}catch(e){t=e instanceof TypeError} t`},
		{"not detachable", `var b=new SharedArrayBuffer(4); b.transfer===undefined && b.resize===undefined`},
		{"species", `SharedArrayBuffer[Symbol.species]===SharedArrayBuffer`},

		{"growable flag", `new SharedArrayBuffer(4,{maxByteLength:8}).growable===true && new SharedArrayBuffer(4).growable===false`},
		{"maxByteLength", `new SharedArrayBuffer(4,{maxByteLength:8}).maxByteLength===8 && new SharedArrayBuffer(4).maxByteLength===4`},
		{"grow", `var b=new SharedArrayBuffer(2,{maxByteLength:8}); b.grow(6); b.byteLength===6`},
		{"grow cannot shrink", `var b=new SharedArrayBuffer(6,{maxByteLength:8}); var t=false; try{b.grow(2)}catch(e){t=e instanceof RangeError} t`},
		{"grow past max throws", `var b=new SharedArrayBuffer(2,{maxByteLength:4}); var t=false; try{b.grow(8)}catch(e){t=e instanceof RangeError} t`},
		{"grow non-growable throws", `var b=new SharedArrayBuffer(4); var t=false; try{b.grow(8)}catch(e){t=e instanceof TypeError} t`},

		{"slice", `var b=new SharedArrayBuffer(4); new Uint8Array(b)[1]=42; var c=b.slice(0,2); c instanceof SharedArrayBuffer && c.byteLength===2 && new Uint8Array(c)[1]===42`},

		{"typed array over SAB", `var b=new SharedArrayBuffer(8); var a=new Float64Array(b); a.buffer===b && a.length===1; a[0]=3.5; a[0]===3.5`},
		{"isView over SAB", `ArrayBuffer.isView(new Uint8Array(new SharedArrayBuffer(4)))===true`},
		{"length-tracking grows", `var b=new SharedArrayBuffer(2,{maxByteLength:8}); var a=new Uint8Array(b); a.length===2; b.grow(6); a.length===6`},
		{"dataview over SAB", `var b=new SharedArrayBuffer(2); var d=new DataView(b); d.setInt16(0,0x0102); d.getInt16(0)===0x0102`},

		// Cross-brand checks (the accessor of one prototype, applied to the other kind, throws).
		{"AB byteLength getter rejects SAB", `var g=Object.getOwnPropertyDescriptor(ArrayBuffer.prototype,'byteLength').get; var t=false; try{g.call(new SharedArrayBuffer(4))}catch(e){t=e instanceof TypeError} t`},
		{"SAB byteLength getter rejects AB", `var g=Object.getOwnPropertyDescriptor(SharedArrayBuffer.prototype,'byteLength').get; var t=false; try{g.call(new ArrayBuffer(4))}catch(e){t=e instanceof TypeError} t`},
		{"AB resize rejects SAB", `var t=false; try{ArrayBuffer.prototype.resize.call(new SharedArrayBuffer(4,{maxByteLength:8}),2)}catch(e){t=e instanceof TypeError} t`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}

// indexOf and includes on a typed array read its elements, never naming each index as a string key:
// a search of a thousand elements allocates nothing. Called generically (Array.prototype.indexOf.call)
// the answers are the same, and past a shrink of the buffer the elements read undefined.
//
// Ablate: drop the typed-array arms of idxGet and idxHas; the search formats and interns each index.
func TestTypedArraySearchReadsElements(t *testing.T) {
	v := loadVM(t, mem.New(1<<22, 1<<16), `var a = new Uint8Array(1000); a[999] = 7; a`)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	a, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	args := []value.Value{value.Number(9)}
	if n := testing.AllocsPerRun(20, func() {
		r, err := taGuard(hostArrayIndexOf)(v, a, args)
		if err != nil || r != value.Number(-1) {
			t.Fatalf("indexOf(9) = %v, %v", r, err)
		}
	}); n != 0 {
		t.Fatalf("indexOf over 1000 elements: %v allocations, want 0", n)
	}
	for _, src := range []string{
		`var a = new Uint8Array([5, 6, 7]); Array.prototype.indexOf.call(a, 7) === 2 && Array.prototype.includes.call(a, 6) && a.lastIndexOf(5) === 0`,
		`var b = new ArrayBuffer(4, {maxByteLength: 8}); var a = new Uint8Array(b); a[3] = 1; b.resize(2); a.indexOf(1) === -1 && Array.prototype.indexOf.call(a, 0) === 0`,
	} {
		if got := runClass(t, src); got != value.True {
			t.Fatalf("%s: %v", src, got)
		}
	}
}

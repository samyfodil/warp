package runtime

// DataView conformance: construction + bounds, the get/set<Type> codec across endianness, value
// wrapping, bigint elements, buffer aliasing with TypedArrays, and the getters/branding. runClass
// drives parse→compile→run with builtins installed and returns the program's completion value.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestDataView(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		// Construction.
		{"basic", `var d=new DataView(new ArrayBuffer(8)); d.byteLength===8 && d.byteOffset===0`},
		{"offset+length", `var d=new DataView(new ArrayBuffer(16),4,8); d.byteOffset===4 && d.byteLength===8`},
		{"default length", `var d=new DataView(new ArrayBuffer(16),4); d.byteLength===12`},
		{"buffer getter", `var b=new ArrayBuffer(8); new DataView(b).buffer===b`},
		{"requires new", `var t=false; try{DataView(new ArrayBuffer(8))}catch(e){t=e instanceof TypeError} t`},
		{"non-buffer throws", `var t=false; try{new DataView([])}catch(e){t=e instanceof TypeError} t`},
		{"offset oob throws", `var t=false; try{new DataView(new ArrayBuffer(8),9)}catch(e){t=e instanceof RangeError} t`},
		{"length oob throws", `var t=false; try{new DataView(new ArrayBuffer(8),4,8)}catch(e){t=e instanceof RangeError} t`},

		// get/set round-trips + endianness.
		{"uint8", `var d=new DataView(new ArrayBuffer(4)); d.setUint8(0,200); d.getUint8(0)===200`},
		{"int8 wrap", `var d=new DataView(new ArrayBuffer(4)); d.setInt8(0,200); d.getInt8(0)===-56`},
		{"uint16 LE/BE", `var d=new DataView(new ArrayBuffer(4)); d.setUint16(0,0x0102,true); d.getUint16(0,true)===0x0102 && d.getUint16(0,false)===0x0201`},
		{"default big endian", `var d=new DataView(new ArrayBuffer(4)); d.setUint16(0,0x0102); d.getUint8(0)===0x01 && d.getUint8(1)===0x02`},
		{"int32", `var d=new DataView(new ArrayBuffer(4)); d.setInt32(0,-1,true); d.getInt32(0,true)===-1 && d.getUint32(0,true)===4294967295`},
		{"float32", `var d=new DataView(new ArrayBuffer(4)); d.setFloat32(0,1.5,true); d.getFloat32(0,true)===1.5`},
		{"float16", `var d=new DataView(new ArrayBuffer(2)); d.setFloat16(0,1.5,true); d.getFloat16(0,true)===1.5`},
		{"float16 default BE", `var d=new DataView(new ArrayBuffer(2)); d.setFloat16(0,1.5); d.getUint8(0)===0x3e && d.getUint8(1)===0x00`},
		{"float64", `var d=new DataView(new ArrayBuffer(8)); d.setFloat64(0,3.14159,true); d.getFloat64(0,true)===3.14159`},
		{"bigint64", `var d=new DataView(new ArrayBuffer(8)); d.setBigInt64(0,-1n,true); d.getBigInt64(0,true)===-1n && d.getBigUint64(0,true)===18446744073709551615n`},
		{"offset within view", `var d=new DataView(new ArrayBuffer(8)); d.setUint8(3,42); d.getUint8(3)===42`},

		// Bounds + detach-style errors.
		{"get oob throws", `var d=new DataView(new ArrayBuffer(2)); var t=false; try{d.getUint32(0)}catch(e){t=e instanceof RangeError} t`},
		{"set oob throws", `var d=new DataView(new ArrayBuffer(2)); var t=false; try{d.setUint32(0,1)}catch(e){t=e instanceof RangeError} t`},
		{"get on non-dataview throws", `var t=false; try{DataView.prototype.getUint8.call({},0)}catch(e){t=e instanceof TypeError} t`},
		{"bigint set rejects number", `var d=new DataView(new ArrayBuffer(8)); var t=false; try{d.setBigInt64(0,1)}catch(e){t=e instanceof TypeError} t`},

		// Aliasing with a typed array over the same buffer.
		{"aliasing with typed array", `var b=new ArrayBuffer(4); var d=new DataView(b); var u=new Uint8Array(b); d.setUint32(0,0x01020304,false); u[0]===1 && u[3]===4`},

		// Branding + identity.
		{"toStringTag", `Object.prototype.toString.call(new DataView(new ArrayBuffer(1)))==='[object DataView]'`},
		{"isView", `ArrayBuffer.isView(new DataView(new ArrayBuffer(1)))===true`},
		{"method length", `DataView.prototype.getUint8.length===1 && DataView.prototype.setUint8.length===2`},
		{"constructor", `(new DataView(new ArrayBuffer(1))).constructor===DataView`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}

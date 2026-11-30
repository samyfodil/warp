package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestArrayElemAttributes covers per-element attributes on dense arrays (slot promotion): a defined
// attribute is honored by reads, writes, deletes, enumeration, and introspection, while ordinary
// elements stay on the fast path. Each case evaluates to 1 on success.
func TestArrayElemAttributes(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		// plain arrays are unaffected
		{"plain keys", `Object.keys([1,2,3]).join(",") === "0,1,2" ? 1 : 0`},
		{"plain descriptor", `var d=Object.getOwnPropertyDescriptor([9],"0"); d.value===9 && d.writable && d.enumerable && d.configurable ? 1 : 0`},
		// value survives + descriptor reports real flags
		{"define value", `var a=[1]; Object.defineProperty(a,"0",{value:42}); a[0]===42 ? 1 : 0`},
		{"configurable false", `var a=[1]; Object.defineProperty(a,"0",{configurable:false}); Object.getOwnPropertyDescriptor(a,"0").configurable===false ? 1 : 0`},
		// non-writable rejects assignment (sloppy: silent no-op)
		{"non-writable blocks set", `var a=[1]; Object.defineProperty(a,"0",{writable:false}); a[0]=99; a[0]===1 ? 1 : 0`},
		// still-writable promoted slot accepts assignment
		{"writable promoted set", `var a=[1]; Object.defineProperty(a,"0",{enumerable:false}); a[0]=7; a[0]===7 ? 1 : 0`},
		// non-enumerable hidden from keys/for-in/spread, but present in getOwnPropertyNames + hasOwnProperty
		{"non-enumerable hidden", `var a=[1,2]; Object.defineProperty(a,"0",{enumerable:false}); Object.keys(a).join(",")==="1" ? 1 : 0`},
		{"non-enumerable in getOwnPropertyNames", `var a=[1,2]; Object.defineProperty(a,"0",{enumerable:false}); Object.getOwnPropertyNames(a).indexOf("0")>=0 ? 1 : 0`},
		{"non-enumerable own", `var a=[1]; Object.defineProperty(a,"0",{enumerable:false}); a.hasOwnProperty("0") ? 1 : 0`},
		{"propertyIsEnumerable", `var a=[1]; Object.defineProperty(a,"0",{enumerable:false}); a.propertyIsEnumerable("0")===false ? 1 : 0`},
		{"for-in skips non-enumerable", `var a=[1,2]; Object.defineProperty(a,"0",{enumerable:false}); var s=""; for(var k in a) s+=k; s==="1" ? 1 : 0`},
		// non-configurable index can't be deleted (sloppy: false, value kept)
		{"delete non-configurable", `var a=[1]; Object.defineProperty(a,"0",{configurable:false}); (delete a[0])===false && a[0]===1 ? 1 : 0`},
		// incompatible redefine of a non-configurable index is rejected (Object.defineProperty throws)
		{"redefine non-configurable throws", `var a=[1]; Object.defineProperty(a,"0",{configurable:false}); var r=0; try{ Object.defineProperty(a,"0",{configurable:true}); }catch(e){ r = e instanceof TypeError?1:0; } r`},
		// value-change on a still-writable non-configurable index is allowed
		{"writable non-configurable value change", `var a=[1]; Object.defineProperty(a,"0",{configurable:false}); Object.defineProperty(a,"0",{value:5}); a[0]===5 ? 1 : 0`},
		// grow preserves promotion
		{"grow preserves attrs", `var a=[1]; Object.defineProperty(a,"0",{enumerable:false}); a.push(2,3,4,5,6); a.propertyIsEnumerable("0")===false && a[0]===1 ? 1 : 0`},
		// JSON.stringify of an ARRAY reads by index (Get), ignoring enumerability — all indices serialize
		{"stringify array ignores enumerable", `var a=[1,2,3]; Object.defineProperty(a,"1",{enumerable:false}); JSON.stringify(a)==="[1,2,3]" ? 1 : 0`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, 1)
		})
	}
}

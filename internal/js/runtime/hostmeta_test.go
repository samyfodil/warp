package runtime

// Builtin-function metadata: name, length (formal-parameter count), and constructability. A plain
// method/static/global function is not a constructor (`new` throws); a real constructor still works.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestHostFuncMeta(t *testing.T) {
	cases := []struct{ name, src string }{
		// .name (universal across builtins).
		{"method name", `Map.prototype.set.name==='set'`},
		{"static name", `Object.keys.name==='keys'`},
		{"global fn name", `parseInt.name==='parseInt'`},
		{"ctor name", `Map.name==='Map' && Set.name==='Set'`},
		{"size getter name", `Object.getOwnPropertyDescriptor(Map.prototype,'size').get.name==='get size'`},
		{"set values===keys name", `Set.prototype.values.name==='values'`},

		// .length (Map/Set).
		{"set length 2", `Map.prototype.set.length===2`},
		{"get length 1", `Map.prototype.get.length===1`},
		{"forEach length 1", `Map.prototype.forEach.length===1 && Set.prototype.forEach.length===1`},
		{"clear length 0", `Map.prototype.clear.length===0`},
		{"union length 1", `Set.prototype.union.length===1`},
		{"ctor length 0", `Map.length===0 && Set.length===0`},

		// name/length attribute shape: non-writable, non-enumerable, configurable.
		{"name attrs", `var d=Object.getOwnPropertyDescriptor(Map.prototype.set,'name'); d.writable===false&&d.enumerable===false&&d.configurable===true`},
		{"length attrs", `var d=Object.getOwnPropertyDescriptor(Map.prototype.set,'length'); d.writable===false&&d.enumerable===false&&d.configurable===true`},

		// Not constructors: `new` throws.
		{"new method throws", `var t=false; try{ new Map.prototype.set() }catch(e){t=e instanceof TypeError} t`},
		{"new static throws", `var t=false; try{ new Object.keys() }catch(e){t=e instanceof TypeError} t`},
		{"new global fn throws", `var t=false; try{ new parseInt() }catch(e){t=e instanceof TypeError} t`},
		{"new set-method throws", `var t=false; try{ new Set.prototype.union() }catch(e){t=e instanceof TypeError} t`},

		// Real constructors still construct.
		{"new Map works", `new Map() instanceof Map && new Map([[1,2]]).get(1)===2`},
		{"new Set works", `new Set([1,2,2]).size===2`},
		{"new Error works", `new Error('x').message==='x'`},
		{"new Object works", `typeof new Object() === 'object'`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(true) {
				t.Errorf("run(%q) = %v, want true", tc.src, got)
			}
		})
	}
}

func TestHostFuncLengths(t *testing.T) {
	cases := []struct{ name, src string }{
		{"Object.keys", `Object.keys.length===1`},
		{"Object.defineProperty", `Object.defineProperty.length===3`},
		{"Object.create", `Object.create.length===2`},
		{"Object ctor", `Object.length===1`},
		{"obj proto toString", `Object.prototype.toString.length===0`},
		{"Array.prototype.slice", `Array.prototype.slice.length===2`},
		{"Array.prototype.push", `Array.prototype.push.length===1`},
		{"Array.isArray", `Array.isArray.length===1`},
		{"Function.prototype.apply", `Function.prototype.apply.length===2`},
		{"Function.prototype.bind", `Function.prototype.bind.length===1`},
		{"Number.prototype.toString radix", `Number.prototype.toString.length===1`},
		{"Number.isInteger", `Number.isInteger.length===1`},
		{"String.prototype.slice", `String.prototype.slice.length===2`},
		{"String.prototype.charAt", `String.prototype.charAt.length===1`},
		{"Math.max", `Math.max.length===2`},
		{"Math.abs", `Math.abs.length===1`},
		{"parseInt", `parseInt.length===2`},
		{"Reflect.set", `Reflect.set.length===3`},
		{"Reflect.apply", `Reflect.apply.length===3`},
		{"Promise.prototype.then", `Promise.prototype.then.length===2`},
		{"Symbol ctor length 0", `Symbol.length===0`},
		{"BigInt.prototype.toString", `BigInt.prototype.toString.length===0`},
		// names on the broader set too
		{"Math.max name", `Math.max.name==='max'`},
		{"Reflect.ownKeys name", `Reflect.ownKeys.name==='ownKeys'`},
		// non-constructable across the board
		{"new Math.max throws", `var t=false; try{ new Math.max() }catch(e){t=e instanceof TypeError} t`},
		{"new Array.prototype.push throws", `var t=false; try{ new Array.prototype.push() }catch(e){t=e instanceof TypeError} t`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runClass(t, tc.src); got != value.Bool(true) {
				t.Errorf("run(%q) = %v, want true", tc.src, got)
			}
		})
	}
}

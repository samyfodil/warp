package runtime

import "testing"

// TestTypedArrayCtorCoercesLengthBeforeProtoAccess: step 6.c coerces a non-object first argument with
// ToIndex (6.c.ii) before AllocateTypedArray (6.c.iii) reads newTarget.prototype; an object argument
// allocates first (6.b.i). Ablate by dropping the early-coercion block in taConstruct.
func TestTypedArrayCtorCoercesLengthBeforeProtoAccess(t *testing.T) {
	const nt = `var order=[]; var nt=function(){}.bind(null);
		Object.defineProperty(nt,'prototype',{get:function(){ order.push('proto'); return {}; }});
		function t(f){ try { f(); return 'no-throw'; } catch(e){ return e.constructor.name; } } `
	for _, c := range []struct{ name, src, want string }{
		{"symbol_length_is_type_error",
			nt + `t(function(){ Reflect.construct(Uint8Array,[Symbol()],nt); }) + ':' + order.join(',')`, "TypeError:"},
		{"negative_length_is_range_error",
			nt + `t(function(){ Reflect.construct(Uint8Array,[-1],nt); }) + ':' + order.join(',')`, "RangeError:"},
		{"good_length_runs_both_in_order",
			nt + `t(function(){ Reflect.construct(Uint8Array,[2],nt); }) + ':' + order.join(',')`, "no-throw:proto"},
		{"object_arg_reads_proto_first",
			nt + `t(function(){ Reflect.construct(Uint8Array,[{length:{valueOf:function(){ order.push('valueOf'); return 1; }}}],nt); }) + ':' + order.join(',')`, "no-throw:proto,valueOf"},
		{"plain_construction", `new Uint8Array(3).length + ',' + new Uint8Array([1,2]).length`, "3,2"},
		{"subclass_proto", `class S extends Uint8Array {}; var s=new S(2); "" + (s instanceof S) + (s.length)`, "true2"},
		{"from_buffer", `var b=new ArrayBuffer(8); "" + new Uint8Array(b,4,2).length`, "2"},
		{"requires_new", `function t(f){ try { f(); return 'no-throw'; } catch(e){ return e.constructor.name; } } t(function(){ Uint8Array(2); })`, "TypeError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestTypedArrayCtorClonesSameTypeBytes: a typed array made from one of its own element type clones the
// source's bytes (InitializeTypedArrayFromTypedArray step 9), so NaN encodings survive; of another
// type each element converts. Ablate by dropping the same-kind copy in taFromTypedArray.
func TestTypedArrayCtorClonesSameTypeBytes(t *testing.T) {
	const hex = `function hex(ta) { return Array.from(new Uint32Array(ta.buffer, ta.byteOffset, ta.byteLength >> 2)).map(function (x) { return x.toString(16); }).join(","); } `
	for _, c := range []struct{ name, src, want string }{
		{"f64_nan_payloads", hex + `var u = new Uint32Array([1, 0x7ff00000, 0xdeadbeef, 0xfff80000]); hex(new Float64Array(new Float64Array(u.buffer)))`,
			"1,7ff00000,deadbeef,fff80000"},
		{"f32_nan_payloads", hex + `var u = new Uint32Array([0x7f800001, 0xffc00123]); hex(new Float32Array(new Float32Array(u.buffer)))`,
			"7f800001,ffc00123"},
		{"offset_view", hex + `var u = new Uint32Array([0, 0, 0x7f800001, 5]); hex(new Float32Array(new Float32Array(u.buffer, 8, 2)))`,
			"7f800001,5"},
		{"other_type_converts", `Array.from(new Int8Array(new Float64Array([1.9, -1.9, 300, NaN]))).join(",")`, "1,-1,44,0"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

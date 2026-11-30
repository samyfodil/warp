package runtime

// Tier battery for the BUILTIN FOLD TABLE (internal/bytecode/builtinfold.go). Every row runs on all
// three tiers — bytecode VM (the ORACLE, which keeps calling the Go builtin on a guard miss), the
// emulator and native — and every `want` below is what node v23.11.1 prints for the same source.
//
// THE WARM CASES ARE LOAD-BEARING. A short loop is served by the bytecode tier and proves nothing about the inline arm; the >=400-trip cases are what make the LOWERED tier answer.
//
// The battery deliberately covers, per row, the whole refusal surface as well as the accept set:
// a method patched MID-LOOP (so a residency that already took the inline arm must stop), an OWN
// property shadowing the prototype's, a frozen and a sealed receiver, a subclass receiver and a
// Proxy receiver — plus, for pop, the mutation-specific ones (a hole, an attributed/getter element,
// a non-writable length, a named own property, length past cap, a sparse array, `arguments`, an
// array-like) and a case whose popped REF escapes the loop and is summed afterwards (the exit-map /
// rooting check for the value read out of the arena).

import "testing"

// TestBuiltinFoldArrayPopTiers pins the `arr.pop()` row.
func TestBuiltinFoldArrayPopTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"pop_basic", `(function(){var a=[1,2,3];var r=a.pop();return r+"|"+a.length+"|"+a.join(",");})()`, "3|2|1,2"},
		{"pop_all", `(function(){var a=[1,2,3];var s="";while(a.length){s+=a.pop()+",";}return s+"|"+a.length;})()`, "3,2,1,|0"},
		{"pop_empty", `(function(){var a=[];var r=a.pop();return r+"|"+a.length;})()`, "undefined|0"},
		{"pop_strings", `(function(){var a=["x","y","z"];var r=a.pop();return r+"|"+a.length+"|"+a.join("");})()`, "z|2|xy"},
		{"pop_mixed", `(function(){var a=[1,"b",{t:3},null,undefined];var s="";for(var i=0;i<5;i++){var v=a.pop();s+=(v&&v.t?"T":String(v))+",";}return s+"|"+a.length;})()`, "undefined,null,T,b,1,|0"},
		{"pop_warm_num", `(function(){var s=0;for(var i=0;i<600;i++){var a=[1,2,3,4,5,6,7,8];s+=a.pop()+a.pop()+a.length;}return s;})()`, "12600"},
		{"pop_warm_refill", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var i=0;i<600;i++){s+=a.pop();a.push(9);}return s+"|"+a.length+"|"+a.join(",");})()`, "5399|8|1,2,3,4,5,6,7,9"},
		{"pop_warm_str", `(function(){var s="";for(var i=0;i<600;i++){var a=["p","q"];s=a.pop();}return s;})()`, "q"},
		{"pop_warm_shared", `(function(){var a=[];for(var i=0;i<600;i++)a.push(i);var s=0;for(var i=0;i<600;i++)s+=a.pop();return s+"|"+a.length;})()`, "179700|0"},
		{"pop_hole_trailing", `(function(){var a=[1,2,3];delete a[2];var r=a.pop();return r+"|"+a.length;})()`, "undefined|2"},
		{"pop_hole_literal", `(function(){var a=[1,,3,,];var r=a.pop();return r+"|"+a.length+"|"+a.pop();})()`, "undefined|3|3"},
		{"pop_len_past_cap", `(function(){var a=[1,2,3];a.length=10;var r=a.pop();return r+"|"+a.length;})()`, "undefined|9"},
		{"pop_named_prop", `(function(){var a=[1,2,3];a.foo=7;var r=a.pop();return r+"|"+a.length+"|"+a.foo;})()`, "3|2|7"},
		{"pop_index_prop", `(function(){var a=[1,2,3];Object.defineProperty(a,"1",{value:9,configurable:false,writable:true,enumerable:true});try{var r=a.pop();var q=a.pop();return r+"|"+q+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|2"},
		{"pop_frozen", `(function(){var a=[1,2,3];Object.freeze(a);try{var r=a.pop();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"pop_sealed", `(function(){var a=[1,2,3];Object.seal(a);try{var r=a.pop();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"pop_nonwritable_len", `(function(){var a=[1,2,3];Object.defineProperty(a,"length",{writable:false});try{var r=a.pop();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"pop_nonextensible", `(function(){var a=[1,2,3];Object.preventExtensions(a);var r=a.pop();return r+"|"+a.length;})()`, "3|2"},
		{"pop_own_shadow", `(function(){var a=[1,2,3];a.pop=function(){return "S";};var s="";for(var i=0;i<600;i++)s=a.pop();return s+"|"+a.length;})()`, "S|3"},
		{"pop_patched_midloop", `(function(){var a=[];for(var i=0;i<1200;i++)a.push(i);var orig=Array.prototype.pop;var s="";for(var i=0;i<600;i++){if(i===500)Array.prototype.pop=function(){return "P";};s=String(a.pop());}Array.prototype.pop=orig;return s+"|"+a.length;})()`, "P|700"},
		{"pop_subclass", `(function(){class L extends Array{};var a=new L();a.push(1,2,3);var r=a.pop();return r+"|"+a.length+"|"+(a instanceof L);})()`, "3|2|true"},
		{"pop_subclass_override", `(function(){class L extends Array{pop(){return "O";}};var a=new L();a.push(1,2,3);var s="";for(var i=0;i<600;i++)s=a.pop();return s+"|"+a.length;})()`, "O|3"},
		{"pop_proxy", `(function(){var p=new Proxy([1,2,3],{});var s="";for(var i=0;i<600;i++){}var r=p.pop();return r+"|"+p.length;})()`, "3|2"},
		{"pop_arraylike", `(function(){var o={length:3,0:"a",1:"b",2:"c"};o.pop=Array.prototype.pop;var r=o.pop();return r+"|"+o.length+"|"+(2 in o);})()`, "c|2|false"},
		{"pop_sparse", `(function(){var a=[];a[0]=1;a[100000]=2;var r=a.pop();return r+"|"+a.length;})()`, "2|100000"},
		{"pop_arguments", `(function(){function f(){var g=Array.prototype.pop;return g.call(arguments)+"|"+arguments.length;}return f(1,2,3);})()`, "3|2"},
		{"pop_getter_elem", `(function(){var a=[1,2,3];var hit=0;Object.defineProperty(a,"2",{get:function(){hit++;return 9;},configurable:true});var r=a.pop();return r+"|"+hit+"|"+a.length;})()`, "9|1|2"},
		{"pop_proto_index", `(function(){var a=[1,2,3];Array.prototype[9]="P";var r=a.pop();var q=a.pop();delete Array.prototype[9];return r+"|"+q+"|"+a.length;})()`, "3|2|1"},
		{"pop_result_escapes", `(function(){var keep=[];for(var i=0;i<600;i++){var a=[{n:i},{n:i+1}];keep.push(a.pop());}var s=0;for(var i=0;i<keep.length;i++)s+=keep[i].n;return s+"|"+keep.length;})()`, "180300|600"},
		{"pop_nested_this", `(function(){var a=[1,2,3];var f=a.pop;return String(typeof f)+"|"+f.call([7,8])+"|"+a.length;})()`, "function|8|3"},

		// ── INV-READ: after a pop the vacated slot must not read back. The fold abandons it
		// by stamping a HOLE rather than by shrinking cap the way vm.arrayShrinkTo does, so these are the
		// cases that hold that substitution to account — a lowered GetIndex emits NO length check, and a
		// live-looking slot inside cap would hand back the popped element. The warm rows are the real
		// teeth: the SHORT ones are answered by the bytecode tier's own dense read.
		{"pop_read_past_len", `(function(){var a=[1,2,3];a.pop();return a[2]+"|"+(2 in a)+"|"+a.length+"|"+a.join(",");})()`, "undefined|false|2|1,2"},
		{"pop_relen_after", `(function(){var a=[1,2,3];a.pop();a.length=3;return a[2]+"|"+a.length+"|"+(2 in a);})()`, "undefined|3|false"},
		{"pop_warm_read_past", `(function(){var n=0;for(var i=0;i<600;i++){var a=[1,2,3];a.pop();if(a[2]!==undefined)n++;}return n;})()`, "0"},
		{"pop_warm_readback_shared", `(function(){var a=[1,2,3,4,5,6,7,8];var n=0;for(var i=0;i<600;i++){a.push(i);a.pop();if(a[a.length]!==undefined)n++;}return n+"|"+a.length;})()`, "0|8"},
		{"pop_packed_readback", `(function(){var n=0;for(var i=0;i<600;i++){var a=[1.5,2.5,3.5];a.pop();if(a[2]!==undefined)n++;n+=a.length;}return n;})()`, "1200"},
		{"pop_forin_after", `(function(){var a=[1,2,3];a.pop();var k="";for(var x in a)k+=x;return k+"|"+Object.keys(a).join("");})()`, "01|01"},
		{"pop_hasown_after", `(function(){var a=[1,2,3];a.pop();return a.hasOwnProperty(2)+","+a.hasOwnProperty(1)+","+a.join(",");})()`, "false,true,1,2"},
		{"pop_stringify_after", `(function(){var a=[1,2,3];a.pop();return JSON.stringify(a)+"|"+a.join("-")+"|"+a.indexOf(3);})()`, "[1,2]|1-2|-1"},
		{"pop_push_readback", `(function(){var a=[1,2,3];a.pop();a.push(9);return a[2]+"|"+a.length+"|"+a.join(",");})()`, "9|3|1,2,9"},
		{"pop_slice_after", `(function(){var a=[1,2,3];a.pop();return a.slice().join(",")+"|"+a.concat([7]).join(",")+"|"+JSON.stringify(Object.getOwnPropertyNames(a));})()`, "1,2|1,2,7|[\"0\",\"1\",\"length\"]"},

		// THE HOLE STAMP IS A 16-BYTE-ONLY WRITE, so it can only be held to account by a TAGGED array.
		// A numeric literal is born PACKED (8-byte doubles), whose presence rule is `idx < length` with no
		// kind lane at all — the stamp is not emitted on that arm and nothing above it can go red. The
		// rows below are the ones the ablation needs.
		{"pop_tagged_read_past", `(function(){var a=["x","y","z"];a.pop();return String(a[2])+"|"+(2 in a)+"|"+a.length+"|"+a.join(",");})()`, "undefined|false|2|x,y"},
		{"pop_tagged_warm_read", `(function(){var n=0;for(var i=0;i<600;i++){var a=["x","y","z"];a.pop();if(a[2]!==undefined)n++;}return n;})()`, "0"},
		{"pop_tagged_shared_warm", `(function(){var a=["x","y","z","w"];var n=0;for(var i=0;i<600;i++){a.push("q");a.pop();if(a[4]!==undefined)n++;}return n+"|"+a.length+"|"+a.join("");})()`, "0|4|xyzw"},
		{"pop_tagged_hasown_after", `(function(){var a=["x","y","z"];a.pop();return a.hasOwnProperty(2)+","+(2 in a)+","+JSON.stringify(a)+","+Object.keys(a).join("");})()`, "false,false,[\"x\",\"y\"],01"},
		{"pop_tagged_mixed", `(function(){var a=[{v:1},{v:2},{v:3}];var r=a.pop();return r.v+"|"+String(a[2])+"|"+a.length;})()`, "3|undefined|2"},
		{"pop_tagged_relen", `(function(){var a=["x","y","z"];a.pop();a.length=3;return String(a[2])+"|"+a.length+"|"+(2 in a);})()`, "undefined|3|false"},
		{"pop_tagged_forin", `(function(){var a=["x","y","z"];a.pop();var k="";for(var p in a)k+=p;return k;})()`, "01"},

		// THE PACKED-COLLAPSE CANARY. The fold drops the length and, on the 16-byte arm, stamps the vacated slot Hole; it never routes through vm.setElemAt(Hole), so it does not UNPACK the cell or set value.ElemFmtHoleyBit. The bit means "may hold a non-plain-number in [0, length)", which is false after a fold-pop, so the clear is accurate, but these rows are the teeth: a hot `for(i<a.length) s+=a[i]` loop over a POPPED array, then over one a non-number entered AFTER the pop by each of the three writers (in-range store, push, delete), then one grown past its capacity. If the collapse fired wrongly, the string cases would read a heap ref's bits as an f64 and concatenation would become arithmetic.
		{"pop_then_hot_loop", `(function(){var a=[1,2,3,4,5,6,7,8];a.pop();var s=0;for(var k=0;k<200;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "5600"},
		{"pop_then_str_then_hot", `(function(){var a=[1,2,3,4];a.pop();a[1]="x";var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "1x3"},
		{"pop_then_push_str_hot", `(function(){var a=[1,2,3,4];a.pop();a.push("z");var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "123z"},
		{"pop_then_hole_then_hot", `(function(){var a=[1,2,3,4];a.pop();delete a[1];var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "1undefined3"},
		{"pop_then_grow_hot", `(function(){var a=[1,2,3,4];a.pop();for(var i=3;i<40;i++)a[i]=i;var s=0;for(var k=0;k<200;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s+"|"+a.length;})()`, "156600|40"},
		{"pop_tagged_then_hot", `(function(){var a=["a","b","c","d"];a.pop();var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<a.length;i++){s+=a[i];}}return s+"|"+a.length;})()`, "abc|3"},
	})
}

// TestBuiltinFoldHasOwnTiers pins the `o.hasOwnProperty(k)` row.
func TestBuiltinFoldHasOwnTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"hasown_basic", `(function(){var o={a:1};return o.hasOwnProperty("a")+","+o.hasOwnProperty("b");})()`, "true,false"},
		{"hasown_warm", `(function(){var o={a:1,b:2};var n=0;for(var i=0;i<600;i++){if(o.hasOwnProperty("a"))n++;if(o.hasOwnProperty("z"))n+=100;}return n;})()`, "600"},
		{"hasown_warm_fresh", `(function(){var n=0;for(var i=0;i<600;i++){var o={k:i};if(o.hasOwnProperty("k"))n++;}return n;})()`, "600"},
		{"hasown_proto_key", `(function(){var o={a:1};return o.hasOwnProperty("toString")+","+o.hasOwnProperty("hasOwnProperty");})()`, "false,false"},
		{"hasown_accessor", `(function(){var hit=0;var o={get a(){hit++;return 1;}};var r=o.hasOwnProperty("a");return r+"|"+hit;})()`, "true|0"},
		{"hasown_deleted", `(function(){var o={a:1,b:2};delete o.a;return o.hasOwnProperty("a")+","+o.hasOwnProperty("b");})()`, "false,true"},
		{"hasown_undefined_val", `(function(){var o={a:undefined};return o.hasOwnProperty("a")+","+(o.a===undefined);})()`, "true,true"},
		{"hasown_dynamic_key", `(function(){var o={a1:1};var n=0;for(var i=1;i<3;i++){if(o.hasOwnProperty("a"+i))n++;}return n;})()`, "1"},
		{"hasown_number_key", `(function(){var o={1:"x"};return o.hasOwnProperty(1)+","+o.hasOwnProperty("1")+","+o.hasOwnProperty(2);})()`, "true,true,false"},
		{"hasown_symbol_key", `(function(){var s=Symbol("s");var o={};o[s]=1;return o.hasOwnProperty(s)+","+o.hasOwnProperty(Symbol.iterator);})()`, "true,false"},
		{"hasown_many_props", `(function(){var o={};for(var i=0;i<20;i++)o["k"+i]=i;var n=0;for(var i=0;i<20;i++){if(o.hasOwnProperty("k"+i))n++;}return n+"|"+o.hasOwnProperty("k0")+"|"+o.hasOwnProperty("k19");})()`, "20|true|true"},
		{"hasown_array_recv", `(function(){var a=[1,2,3];return a.hasOwnProperty(0)+","+a.hasOwnProperty("length")+","+a.hasOwnProperty(5);})()`, "true,true,false"},
		{"hasown_string_recv", `(function(){return "ab".hasOwnProperty("0")+","+"ab".hasOwnProperty("length")+","+"ab".hasOwnProperty("2");})()`, "true,true,false"},
		{"hasown_number_recv", `(function(){return (5).hasOwnProperty("toFixed")+","+(5).hasOwnProperty("x");})()`, "false,false"},
		{"hasown_fn_recv", `(function(){function f(x){};return f.hasOwnProperty("length")+","+f.hasOwnProperty("name")+","+f.hasOwnProperty("prototype")+","+f.hasOwnProperty("call");})()`, "true,true,true,false"},
		{"hasown_frozen", `(function(){var o=Object.freeze({a:1});var n=0;for(var i=0;i<600;i++){if(o.hasOwnProperty("a"))n++;}return n;})()`, "600"},
		{"hasown_sealed", `(function(){var o=Object.seal({a:1});return o.hasOwnProperty("a")+","+o.hasOwnProperty("b");})()`, "true,false"},
		{"hasown_own_shadow", `(function(){var o={a:1,hasOwnProperty:function(){return "S";}};var s="";for(var i=0;i<600;i++)s=o.hasOwnProperty("a");return s;})()`, "S"},
		{"hasown_patched_midloop", `(function(){var o={a:1};var orig=Object.prototype.hasOwnProperty;var s="";for(var i=0;i<600;i++){if(i===500)Object.prototype.hasOwnProperty=function(){return "P";};s=String(o.hasOwnProperty("a"));}Object.prototype.hasOwnProperty=orig;return s;})()`, "P"},
		{"hasown_proxy", `(function(){var log=[];var p=new Proxy({a:1},{getOwnPropertyDescriptor:function(t,k){log.push(k);return Object.getOwnPropertyDescriptor(t,k);}});var r=p.hasOwnProperty("a");return r+"|"+log.join(",");})()`, "true|a"},
		{"hasown_nullproto", `(function(){var o=Object.create(null);o.a=1;return Object.prototype.hasOwnProperty.call(o,"a")+","+Object.prototype.hasOwnProperty.call(o,"b");})()`, "true,false"},
		{"hasown_subclass_recv", `(function(){class A{constructor(){this.x=1;}};var a=new A();return a.hasOwnProperty("x")+","+a.hasOwnProperty("constructor");})()`, "true,false"},
		{"hasown_private", `(function(){class A{#p=1;constructor(){this.p=2;}get(){return this.#p;}};var a=new A();return a.hasOwnProperty("p")+","+a.get();})()`, "true,1"},
		{"hasown_proto_chain", `(function(){function P(){};P.prototype.a=1;var o=new P();return o.hasOwnProperty("a")+","+(o.a===1);})()`, "false,true"},
		{"hasown_call_form", `(function(){var o={a:1};var f=o.hasOwnProperty;return f.call(o,"a")+","+f.call({},"a");})()`, "true,false"},
		{"hasown_wrapper_obj", `(function(){var o=new String("ab");return o.hasOwnProperty("0")+","+o.hasOwnProperty("length")+","+o.hasOwnProperty("5");})()`, "true,true,false"},
		{"hasown_added_late", `(function(){var o={a:1};var n=0;for(var i=0;i<600;i++){if(i===300)o.b=2;if(o.hasOwnProperty("b"))n++;}return n;})()`, "300"},
		{"hasown_deleted_midloop", `(function(){var o={a:1,b:2};var n=0;for(var i=0;i<600;i++){if(i===300)delete o.a;if(o.hasOwnProperty("a"))n++;}return n;})()`, "300"},
		{"hasown_missing_many", `(function(){var o={};for(var i=0;i<12;i++)o["k"+i]=i;var n=0;for(var i=0;i<600;i++){if(o.hasOwnProperty("k11"))n++;if(o.hasOwnProperty("zz"))n+=1000;}return n;})()`, "600"},
		{"hasown_dynkey_warm", `(function(){var o={ab:1};var n=0;for(var i=0;i<600;i++){if(o.hasOwnProperty("a"+"b"))n++;if(o.hasOwnProperty("a"+"c"))n+=1000;}return n;})()`, "600"},

		// A TOMBSTONE only exists on an INDEXED object: vm.deleteProp compacts a small object's entries,
		// so the PropDeleted flag never appears in a <8-property direct block. These rows are what make
		// the entry-flags guard testable.
		{"hasown_tombstone", `(function(){var o={};for(var i=0;i<40;i++)o["k"+i]=i;delete o.k0;delete o.k1;return o.hasOwnProperty("k0")+","+o.hasOwnProperty("k1")+","+o.hasOwnProperty("k2");})()`, "false,false,true"},
		{"hasown_tombstone_warm", `(function(){var o={};for(var i=0;i<40;i++)o["k"+i]=i;delete o.k0;var n=0;for(var i=0;i<600;i++){if(o.hasOwnProperty("k0"))n++;}return n;})()`, "0"},
		{"hasown_readd_after_delete", `(function(){var o={};for(var i=0;i<40;i++)o["k"+i]=i;delete o.k0;o.k0=99;return o.hasOwnProperty("k0")+","+o.k0;})()`, "true,99"},
	})
}

// TestBuiltinFoldStringSliceTiers pins the `s.slice(a,b)` row.
//
// THE ROW ACCEPTS ONLY THE UNCLAMPED, ALL-ASCII, FLAT CASE — a canonical u32 start <= a canonical
// u32 end <= the length, over a flat value.TagString cell whose Aux says value.StrAsciiYes. Every
// other spelling of `slice` in JS is a CLAMP (negative counts from the end, +-Infinity and NaN
// saturate, a fractional index truncates, an end past the length is capped, start > end collapses),
// and each of those rows below is therefore a REFUSAL that must still print node's answer. The warm
// (>=400-trip) rows are the ones that reach the lowered tier at all; the short ones are answered by
// the bytecode arm, which is the oracle.
//
// The non-ASCII, surrogate and rope rows are the row's index-space guards: for anything but an
// all-ASCII flat cell a WTF-8 byte offset is NOT a UTF-16 code-unit offset, and the fold must not
// pretend otherwise. `slice_rope_warm` additionally pins the ARMING contract — the first refusal
// flattens and classifies the receiver (vm.armStringFold), so the loop folds from then on.
func TestBuiltinFoldStringSliceTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"slice_basic", `(function(){var s="hello world";return s.slice(2,5);})()`, "llo"},
		{"slice_empty_range", `(function(){var s="hello";return "["+s.slice(2,2)+"]";})()`, "[]"},
		{"slice_full", `(function(){var s="hello";return s.slice(0,5);})()`, "hello"},
		{"slice_neg_start", `(function(){var s="hello";return s.slice(-3,5);})()`, "llo"},
		{"slice_neg_both", `(function(){var s="hello";return s.slice(-3,-1);})()`, "ll"},
		{"slice_start_gt_end", `(function(){var s="hello";return "["+s.slice(4,2)+"]";})()`, "[]"},
		{"slice_oob_end", `(function(){var s="hello";return s.slice(1,100);})()`, "ello"},
		{"slice_nan", `(function(){var s="hello";return "["+s.slice(NaN,NaN)+"]"+s.slice(NaN,3);})()`, "[]hel"},
		{"slice_frac", `(function(){var s="hello";return s.slice(1.5,3.9);})()`, "el"},
		{"slice_undef_end", `(function(){var s="hello";return s.slice(1,undefined);})()`, "ello"},
		{"slice_inf", `(function(){var s="hello";return s.slice(-Infinity,Infinity);})()`, "hello"},
		{"slice_huge_idx", `(function(){var s="hello";return "["+s.slice(1e10,1e11)+"]|"+s.slice(0,1e10);})()`, "[]|hello"},
		{"slice_warm_len", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(2,7).length;}return n;})()`, "3000"},
		{"slice_warm_val", `(function(){var s="abcdefghij";var r="";for(var i=0;i<600;i++){r=s.slice(3,6);}return r;})()`, "def"},
		{"slice_warm_varidx", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){var k=i%5;n+=s.slice(k,k+3).length;}return n;})()`, "1800"},
		{"slice_warm_concat", `(function(){var s="abcdefghij";var r="";for(var i=0;i<600;i++){r=s.slice(0,3)+s.slice(5,8);}return r;})()`, "abcfgh"},
		{"slice_warm_charcode", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(2,7).charCodeAt(0);}return n;})()`, "59400"},
		{"slice_warm_neg", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(-4,-1).length;}return n;})()`, "1800"},
		{"slice_warm_oob", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(5,99).length;}return n;})()`, "3000"},
		{"slice_warm_empty", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(4,4).length+1;}return n;})()`, "600"},
		{"slice_result_escapes", `(function(){var keep=[];for(var i=0;i<600;i++){keep.push("abcdefghij".slice(i%5,i%5+4));}var n=0;for(var i=0;i<keep.length;i++)n+=keep[i].length+keep[i].charCodeAt(0);return n+"|"+keep[599];})()`, "61800|efgh"},
		{"slice_gc_pressure", `(function(){var last="";for(var i=0;i<4000;i++){var s="abcdefghijklmnopqrstuvwxyz";last=s.slice(i%10,i%10+12);var junk=[i,i+1,i+2];}return last+"|"+last.length;})()`, "jklmnopqrstu|12"},
		{"slice_nonascii", `(function(){var s="héllo";return s.slice(1,3)+"|"+s.length;})()`, "él|5"},
		{"slice_nonascii_warm", `(function(){var s="héllo wörld";var r="";for(var i=0;i<600;i++){r=s.slice(1,4);}return r+"|"+s.slice(0,2);})()`, "éll|hé"},
		{"slice_surrogate", `(function(){var s="a😀b";return s.length+"|"+s.slice(1,3).length+"|"+(s.slice(1,3)===s.substring(1,3));})()`, "4|2|true"},
		{"slice_rope", `(function(){var s="";for(var i=0;i<10;i++)s+="abcdefgh";return s.slice(4,12)+"|"+s.length;})()`, "efghabcd|80"},
		{"slice_rope_warm", `(function(){var s="";for(var i=0;i<10;i++)s+="abcdefgh";var r="";for(var i=0;i<600;i++){r=s.slice(4,12);}return r;})()`, "efghabcd"},
		{"slice_boxed", `(function(){var s=new String("hello");return s.slice(1,3)+"|"+(typeof s);})()`, "el|object"},
		{"slice_boxed_warm", `(function(){var s=new String("hello");var r="";for(var i=0;i<600;i++){r=s.slice(1,3);}return r;})()`, "el"},
		{"slice_own_shadow", `(function(){var o={slice:function(a,b){return "S";}};var r="";for(var i=0;i<600;i++)r=o.slice(1,3);return r;})()`, "S"},
		{"slice_patched_midloop", `(function(){var s="hello";var orig=String.prototype.slice;var r="";for(var i=0;i<600;i++){if(i===500)String.prototype.slice=function(){return "P";};r=s.slice(1,3);}String.prototype.slice=orig;return r;})()`, "P"},
		{"slice_array_recv", `(function(){var a=[1,2,3,4,5];return a.slice(1,3).join(",")+"|"+a.length;})()`, "2,3|5"},
		{"slice_array_warm", `(function(){var a=[1,2,3,4,5];var n=0;for(var i=0;i<600;i++){n+=a.slice(1,3).length;}return n;})()`, "1200"},
		{"slice_frozen", `(function(){var o=Object.freeze(new String("hello"));return o.slice(1,3);})()`, "el"},
		{"slice_sealed", `(function(){var o=Object.seal(new String("hello"));return o.slice(1,3);})()`, "el"},
		{"slice_subclass", `(function(){class S extends String{};var s=new S("hello");var r="";for(var i=0;i<600;i++)r=s.slice(1,3);return r+"|"+(s instanceof S);})()`, "el|true"},
		{"slice_subclass_override", `(function(){class S extends String{slice(){return "O";}};var s=new S("hello");var r="";for(var i=0;i<600;i++)r=s.slice(1,3);return r;})()`, "O"},
		{"slice_proxy_recv", `(function(){var p=new Proxy({slice:String.prototype.slice},{});var r="";for(var i=0;i<600;i++){try{r=String(p.slice(1,2));}catch(e){r="throw:"+e.constructor.name;}}return r;})()`, "o"},
		{"slice_call_form", `(function(){var f=String.prototype.slice;return f.call("hello",1,3)+"|"+f.call(12345,1,3);})()`, "el|23"},
		{"slice_number_recv", `(function(){var n=0;var r="";for(var i=0;i<600;i++){r=String.prototype.slice.call(123456,1,3);}return r;})()`, "23"},
		{"slice_identity", `(function(){var s="hello";return (s.slice(0,5)===s)+","+(s.slice(1,3)==="el")+","+(s.slice(2,2)==="");})()`, "true,true,true"},
		{"slice_key_use", `(function(){var o={el:7};var s="hello";var n=0;for(var i=0;i<600;i++){n+=o[s.slice(1,3)];}return n;})()`, "4200"},
		{"slice_json", `(function(){var s="hello";return JSON.stringify(s.slice(1,3))+"|"+s.slice(1,3).length;})()`, "\"el\"|2"},
		{"slice_coercing_arg", `(function(){var log=[];var a={valueOf:function(){log.push("a");return 1;}};var b={valueOf:function(){log.push("b");return 3;}};var s="hello";var r=s.slice(a,b);return r+"|"+log.join(",");})()`, "el|a,b"},
		{"slice_of_slice_warm", `(function(){var s="abcdefghij";var r="";for(var i=0;i<600;i++){r=s.slice(1,8).slice(2,5);}return r;})()`, "def"},
		{"slice_string_arg", `(function(){var s="hello";return s.slice("1","3")+"|"+s.slice(true,3);})()`, "el|el"},
		{"slice_neg_zero", `(function(){var s="hello";return s.slice(-0,3)+"|"+s.slice(0,-0).length;})()`, "hel|0"},
	})
}

// TestBuiltinFoldStringIndexOfTiers pins the `s.indexOf(n)` row.
//
// The accept set is narrow and the battery is mostly REFUSALS that still have to print node's
// answer: a non-ASCII haystack or needle (byte offsets stop being code-unit offsets), an unflattened
// rope on either side, an empty needle (whose answer is a clamp, not a scan), a needle longer than
// the receiver, a non-string needle (a Number, `undefined`, `null`, an object whose toString is
// OBSERVABLE), and an array receiver — `a.indexOf(x)` matches the row's name and arity at the call
// site and must reach %Array.prototype.indexOf% unchanged.
//
// The overlap rows (`idx_warm_overlap`, `idx_repeated_prefix`) are the scan's own teeth: a naive
// two-loop search that forgets to RESET the needle pointer, or that advances the outer cursor by the
// matched length instead of by one, gets them wrong and gets everything else right.
func TestBuiltinFoldStringIndexOfTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"idx_basic", `(function(){var s="hello world";return s.indexOf("o")+"|"+s.indexOf("world")+"|"+s.indexOf("z");})()`, "4|6|-1"},
		{"idx_first_pos", `(function(){var s="abcabc";return s.indexOf("a")+"|"+s.indexOf("bc")+"|"+s.indexOf("cab");})()`, "0|1|2"},
		{"idx_empty_needle", `(function(){var s="hello";return s.indexOf("")+"|"+"".indexOf("");})()`, "0|0"},
		{"idx_needle_longer", `(function(){var s="ab";return s.indexOf("abc")+"|"+s.indexOf("ab");})()`, "-1|0"},
		{"idx_whole", `(function(){var s="hello";return s.indexOf("hello")+"|"+s.indexOf("hellox");})()`, "0|-1"},
		{"idx_at_end", `(function(){var s="abcdef";return s.indexOf("f")+"|"+s.indexOf("ef")+"|"+s.indexOf("fg");})()`, "5|4|-1"},
		{"idx_empty_hay", `(function(){return "".indexOf("a")+"|"+"".indexOf("");})()`, "-1|0"},
		{"idx_warm_hit", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("de");}return n;})()`, "1800"},
		{"idx_warm_miss", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("zz");}return n;})()`, "-600"},
		{"idx_warm_first", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("a")+s.indexOf("j");}return n;})()`, "5400"},
		{"idx_warm_dynneedle", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("a"+"b");}return n;})()`, "0"},
		{"idx_warm_overlap", `(function(){var s="aaaab";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("aab")+s.indexOf("aaab");}return n;})()`, "1800"},
		{"idx_warm_empty_needle", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("")+1;}return n;})()`, "600"},
		{"idx_warm_longer_needle", `(function(){var s="abc";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("abcdef");}return n;})()`, "-600"},
		{"idx_nonascii_hay", `(function(){var s="héllo";return s.indexOf("llo")+"|"+s.indexOf("é")+"|"+s.indexOf("z");})()`, "2|1|-1"},
		{"idx_nonascii_hay_warm", `(function(){var s="héllo wörld";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("llo");}return n;})()`, "1200"},
		{"idx_nonascii_needle", `(function(){var s="hello";return s.indexOf("é")+"|"+s.indexOf("ll");})()`, "-1|2"},
		{"idx_nonascii_needle_warm", `(function(){var s="hello world";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("ö");}return n;})()`, "-600"},
		{"idx_surrogate", `(function(){var s="a😀b";return s.indexOf("b")+"|"+s.length+"|"+s.indexOf("😀");})()`, "3|4|1"},
		{"idx_rope", `(function(){var s="";for(var i=0;i<10;i++)s+="abcdefgh";return s.indexOf("habc")+"|"+s.length;})()`, "7|80"},
		{"idx_rope_warm", `(function(){var s="";for(var i=0;i<10;i++)s+="abcdefgh";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("habc");}return n;})()`, "4200"},
		{"idx_rope_needle_warm", `(function(){var t="";for(var i=0;i<10;i++)t+="ab";var s="zzzababababababababababz";var n=0;for(var i=0;i<600;i++){n+=s.indexOf(t);}return n;})()`, "1800"},
		{"idx_number_needle", `(function(){var s="a1b2c3";return s.indexOf(1)+"|"+s.indexOf(2)+"|"+s.indexOf(9);})()`, "1|3|-1"},
		{"idx_number_needle_warm", `(function(){var s="a1b2c3";var n=0;for(var i=0;i<600;i++){n+=s.indexOf(2);}return n;})()`, "1800"},
		{"idx_undefined_needle", `(function(){var s="xundefinedy";return s.indexOf(undefined)+"|"+"abc".indexOf(undefined);})()`, "1|-1"},
		{"idx_null_needle", `(function(){var s="xnully";return s.indexOf(null)+"|"+"abc".indexOf(null);})()`, "1|-1"},
		{"idx_obj_needle", `(function(){var log=[];var o={toString:function(){log.push("t");return "ll";}};var s="hello";var r=s.indexOf(o);return r+"|"+log.join(",");})()`, "2|t"},
		{"idx_boxed_recv", `(function(){var s=new String("hello");var n=0;for(var i=0;i<600;i++){n+=s.indexOf("ll");}return n;})()`, "1200"},
		{"idx_own_shadow", `(function(){var o={indexOf:function(x){return "S";}};var r="";for(var i=0;i<600;i++)r=o.indexOf("a");return r;})()`, "S"},
		{"idx_patched_midloop", `(function(){var s="hello";var orig=String.prototype.indexOf;var r="";for(var i=0;i<600;i++){if(i===500)String.prototype.indexOf=function(){return "P";};r=String(s.indexOf("ll"));}String.prototype.indexOf=orig;return r;})()`, "P"},
		{"idx_array_recv", `(function(){var a=[1,2,3];var n=0;for(var i=0;i<600;i++){n+=a.indexOf(2);}return n+"|"+a.indexOf(9);})()`, "600|-1"},
		{"idx_proxy_recv", `(function(){var p=new Proxy({indexOf:String.prototype.indexOf,toString:function(){return "hello";}},{});var r="";for(var i=0;i<600;i++){r=String(p.indexOf("ll"));}return r;})()`, "2"},
		{"idx_subclass", `(function(){class S extends String{};var s=new S("hello");var n=0;for(var i=0;i<600;i++)n+=s.indexOf("ll");return n;})()`, "1200"},
		{"idx_subclass_override", `(function(){class S extends String{indexOf(){return "O";}};var s=new S("hello");var r="";for(var i=0;i<600;i++)r=s.indexOf("ll");return r;})()`, "O"},
		{"idx_call_form", `(function(){var f=String.prototype.indexOf;return f.call("hello","ll")+"|"+f.call(12345,"34");})()`, "2|2"},
		{"idx_frozen", `(function(){var o=Object.freeze(new String("hello"));return o.indexOf("ll");})()`, "2"},
		{"idx_of_slice_warm", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.slice(2,9).indexOf("ef");}return n;})()`, "1200"},
		{"idx_selfindex_warm", `(function(){var s="abcdefghij";var n=0;for(var i=0;i<600;i++){n+=s.indexOf(s);}return n;})()`, "0"},
		{"idx_repeated_prefix", `(function(){var s="aaaaaaaaab";var n=0;for(var i=0;i<600;i++){n+=s.indexOf("aaab")+s.indexOf("ab")+s.indexOf("ba");}return n;})()`, "7800"},
	})
}

// TestBuiltinFoldArrayShiftTiers pins the `arr.shift()` row — pop's sibling at the other end, and the
// table's first BULK mutation.
//
// HALF THIS BATTERY IS ABOUT THE ONE THING A BULK MOVE CANNOT DO. hostArrayShift is a LOOP of
// observable steps over every index, so a memory move is only equivalent when each of those steps is
// provably trivial for EVERY slot — which is why the row demands value.ElemFmtPacked or
// value.ElemFmtDouble EXACTLY (holey bit clear) rather than pop's stride-only gate. The rows that
// hold that to account are `shift_proto_index` (a hole whose HasProperty is answered by
// %Array.prototype%, so the shifted-down value is "P" and NOT a hole), `shift_getter_elem` /
// `shift_getter_mid` (an accessor slot whose Get runs user code and whose Delete throws),
// `shift_sealed` / `shift_frozen`, and the three `shift_hole_*` rows. Every one of them is a
// REFUSAL that must still print node's answer.
//
// A STRING or OBJECT array is also a refusal here, for the same reason: it carries the holey code.
// `shift_strings`, `shift_mixed` and `shift_warm_str` are the rows that say so — they are correct
// via the real builtin, and they are what would go red if the gate were ever relaxed to the stride
// mask without adding the pre-scan the doc describes.
//
// The INV-READ rows (`shift_read_past_len`, `shift_warm_readback`, `shift_then_hot_loop`) are pop's
// teeth applied to the vacated TOP slot, which the move leaves holding a duplicate of the last
// element until it is stamped.
func TestBuiltinFoldArrayShiftTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"shift_basic", `(function(){var a=[1,2,3];var r=a.shift();return r+"|"+a.length+"|"+a.join(",");})()`, "1|2|2,3"},
		{"shift_all", `(function(){var a=[1,2,3];var s="";while(a.length){s+=a.shift()+",";}return s+"|"+a.length;})()`, "1,2,3,|0"},
		{"shift_empty", `(function(){var a=[];var r=a.shift();return r+"|"+a.length;})()`, "undefined|0"},
		{"shift_single", `(function(){var a=[7];var r=a.shift();return r+"|"+a.length+"|"+a.join(",");})()`, "7|0|"},
		{"shift_strings", `(function(){var a=["x","y","z"];var r=a.shift();return r+"|"+a.length+"|"+a.join("");})()`, "x|2|yz"},
		{"shift_mixed", `(function(){var a=[1,"b",{t:3},null,undefined];var s="";for(var i=0;i<5;i++){var v=a.shift();s+=(v&&v.t?"T":String(v))+",";}return s+"|"+a.length;})()`, "1,b,T,null,undefined,|0"},
		{"shift_doubles", `(function(){var a=[1.5,2.5,3.5];var r=a.shift();return r+"|"+a.length+"|"+a.join(",");})()`, "1.5|2|2.5,3.5"},
		{"shift_warm_num", `(function(){var s=0;for(var i=0;i<600;i++){var a=[1,2,3,4,5,6,7,8];s+=a.shift()+a.shift()+a.length;}return s;})()`, "5400"},
		{"shift_warm_refill", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var i=0;i<600;i++){s+=a.shift();a.push(9);}return s+"|"+a.length+"|"+a.join(",");})()`, "5364|8|9,9,9,9,9,9,9,9"},
		{"shift_warm_str", `(function(){var r="";for(var i=0;i<600;i++){var a=["p","q","r"];r=a.shift()+a.shift();}return r;})()`, "pq"},
		{"shift_warm_double", `(function(){var s=0;for(var i=0;i<600;i++){var a=[1.5,2.5,3.5,4.5];s+=a.shift()+a.length;}return s;})()`, "2700"},
		{"shift_warm_drain", `(function(){var a=[];for(var i=0;i<600;i++)a.push(i);var s=0;for(var i=0;i<600;i++)s+=a.shift();return s+"|"+a.length;})()`, "179700|0"},
		{"shift_warm_readback", `(function(){var n=0;for(var i=0;i<600;i++){var a=[1,2,3];a.shift();if(a[2]!==undefined)n++;n+=a.length;}return n;})()`, "1200"},
		{"shift_warm_tagged_readback", `(function(){var n=0;for(var i=0;i<600;i++){var a=["x","y","z"];a.shift();if(a[2]!==undefined)n++;n+=a.length;}return n;})()`, "1200"},
		{"shift_read_past_len", `(function(){var a=[1,2,3];a.shift();return a[2]+"|"+(2 in a)+"|"+a.length+"|"+a.join(",");})()`, "undefined|false|2|2,3"},
		{"shift_tagged_read_past", `(function(){var a=["x","y","z"];a.shift();return String(a[2])+"|"+(2 in a)+"|"+a.length+"|"+a.join(",");})()`, "undefined|false|2|y,z"},
		{"shift_relen_after", `(function(){var a=[1,2,3];a.shift();a.length=3;return a[2]+"|"+a.length+"|"+(2 in a);})()`, "undefined|3|false"},
		{"shift_forin_after", `(function(){var a=[1,2,3];a.shift();var k="";for(var x in a)k+=x;return k+"|"+Object.keys(a).join("");})()`, "01|01"},
		{"shift_hasown_after", `(function(){var a=[1,2,3];a.shift();return a.hasOwnProperty(2)+","+a.hasOwnProperty(1)+","+a.join(",");})()`, "false,true,2,3"},
		{"shift_stringify_after", `(function(){var a=[1,2,3];a.shift();return JSON.stringify(a)+"|"+a.join("-")+"|"+a.indexOf(1);})()`, "[2,3]|2-3|-1"},
		{"shift_push_readback", `(function(){var a=[1,2,3];a.shift();a.push(9);return a[2]+"|"+a.length+"|"+a.join(",");})()`, "9|3|2,3,9"},
		{"shift_then_hot_loop", `(function(){var a=[1,2,3,4,5,6,7,8];a.shift();var s=0;for(var k=0;k<200;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "7000"},
		{"shift_then_str_then_hot", `(function(){var a=[1,2,3,4];a.shift();a[1]="x";var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`, "2x4"},
		{"shift_hole_leading", `(function(){var a=[1,2,3];delete a[0];var r=a.shift();return String(r)+"|"+a.length+"|"+a.join(",");})()`, "undefined|2|2,3"},
		{"shift_hole_middle", `(function(){var a=[1,2,3,4];delete a[2];var r=a.shift();return r+"|"+a.length+"|"+(1 in a)+"|"+a.join(",");})()`, "1|3|false|2,,4"},
		{"shift_hole_literal", `(function(){var a=[1,,3,,];var r=a.shift();return r+"|"+a.length+"|"+(0 in a)+"|"+a.join(",");})()`, "1|3|false|,3,"},
		{"shift_len_past_cap", `(function(){var a=[1,2,3];a.length=10;var r=a.shift();return r+"|"+a.length+"|"+a.join(",");})()`, "1|9|2,3,,,,,,,"},
		{"shift_named_prop", `(function(){var a=[1,2,3];a.foo=7;var r=a.shift();return r+"|"+a.length+"|"+a.foo+"|"+a.join(",");})()`, "1|2|7|2,3"},
		{"shift_index_prop", `(function(){var a=[1,2,3];Object.defineProperty(a,"1",{value:9,configurable:false,writable:true,enumerable:true});try{var r=a.shift();return r+"|"+a.length+"|"+a.join(",");}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "1|2|9,3"},
		{"shift_frozen", `(function(){var a=[1,2,3];Object.freeze(a);try{var r=a.shift();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"shift_sealed", `(function(){var a=[1,2,3];Object.seal(a);try{var r=a.shift();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"shift_nonwritable_len", `(function(){var a=[1,2,3];Object.defineProperty(a,"length",{writable:false});try{var r=a.shift();return "ok:"+r+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "throw:TypeError|3"},
		{"shift_nonextensible", `(function(){var a=[1,2,3];Object.preventExtensions(a);try{var r=a.shift();return r+"|"+a.length+"|"+a.join(",");}catch(e){return "throw:"+e.constructor.name+"|"+a.length;}})()`, "1|2|2,3"},
		{"shift_getter_elem", `(function(){var a=[1,2,3];var hit=0;Object.defineProperty(a,"0",{get:function(){hit++;return 9;},configurable:true});try{var r=a.shift();return r+"|"+hit+"|"+a.length;}catch(e){return "throw:"+e.constructor.name+"|"+hit+"|"+a.length;}})()`, "throw:TypeError|1|3"},
		{"shift_getter_mid", `(function(){var a=[1,2,3];var hit=0;Object.defineProperty(a,"1",{get:function(){hit++;return 9;},configurable:true});try{var r=a.shift();return r+"|"+hit+"|"+a.length+"|"+a.join(",");}catch(e){return "throw:"+e.constructor.name+"|"+hit;}})()`, "throw:TypeError|1"},
		{"shift_proto_index", `(function(){var a=[1,2,3];delete a[1];Array.prototype[1]="P";var r=a.shift();var q=a.join(",");delete Array.prototype[1];return r+"|"+q+"|"+a.length;})()`, "1|P,3|2"},
		{"shift_own_shadow", `(function(){var a=[1,2,3];a.shift=function(){return "S";};var s="";for(var i=0;i<600;i++)s=a.shift();return s+"|"+a.length;})()`, "S|3"},
		{"shift_patched_midloop", `(function(){var a=[];for(var i=0;i<1200;i++)a.push(i);var orig=Array.prototype.shift;var s="";for(var i=0;i<600;i++){if(i===500)Array.prototype.shift=function(){return "P";};s=String(a.shift());}Array.prototype.shift=orig;return s+"|"+a.length;})()`, "P|700"},
		{"shift_subclass", `(function(){class L extends Array{};var a=new L();a.push(1,2,3);var r=a.shift();return r+"|"+a.length+"|"+(a instanceof L)+"|"+a.join(",");})()`, "1|2|true|2,3"},
		{"shift_subclass_override", `(function(){class L extends Array{shift(){return "O";}};var a=new L();a.push(1,2,3);var s="";for(var i=0;i<600;i++)s=a.shift();return s+"|"+a.length;})()`, "O|3"},
		{"shift_proxy", `(function(){var p=new Proxy([1,2,3],{});var r=p.shift();return r+"|"+p.length+"|"+p.join(",");})()`, "1|2|2,3"},
		{"shift_arraylike", `(function(){var o={length:3,0:"a",1:"b",2:"c"};o.shift=Array.prototype.shift;var r=o.shift();return r+"|"+o.length+"|"+o[0]+"|"+(2 in o);})()`, "a|2|b|false"},
		{"shift_sparse", `(function(){var a=[];a[0]=1;a[5]=2;var r=a.shift();return r+"|"+a.length+"|"+(4 in a)+"|"+a[4];})()`, "1|5|true|2"},
		{"shift_arguments", `(function(){function f(){var g=Array.prototype.shift;return g.call(arguments)+"|"+arguments.length+"|"+arguments[0];}return f(1,2,3);})()`, "1|2|2"},
		{"shift_result_escapes", `(function(){var keep=[];for(var i=0;i<600;i++){var a=[{n:i},{n:i+1}];keep.push(a.shift());}var s=0;for(var i=0;i<keep.length;i++)s+=keep[i].n;return s+"|"+keep.length;})()`, "179700|600"},
		{"shift_nested_this", `(function(){var a=[1,2,3];var f=a.shift;return String(typeof f)+"|"+f.call([7,8])+"|"+a.length;})()`, "function|7|3"},
		{"shift_unshift_cycle", `(function(){var a=[1,2,3,4];var s=0;for(var i=0;i<600;i++){s+=a.shift();a.push(i);}return s+"|"+a.length+"|"+a.join(",");})()`, "177320|4|596,597,598,599"},
		{"shift_pop_mixed", `(function(){var a=[1,2,3,4,5,6];var s=0;for(var i=0;i<600;i++){s+=a.shift()+a.pop();a.push(1);a.push(2);}return s+"|"+a.length;})()`, "1814|6"},
	})
}

// TestBuiltinFoldMapGetTiers pins the `m.get(k)` row — NUMBER KEYS ONLY.
//
// THE ROW REUSES THE TABLE'S OWN HASH AND CHAIN WALK, not a re-derived one — see the emitter's
// doc. The battery is organised around the two places that reuse can still go wrong: hashing (NaN
// collapses to one bucket, -0/+0 hash and compare equal) and the RECEIVER brand (a genuine Map's own
// [[internal]] tag, distinct from a plain object's absence-of-one, a Set's, and a Proxy's absence of
// any [[MapData]] at all — the one refusal that THROWS rather than falling back to a plain answer).
// String/boolean/object keys are out of this row's scope and are exercised as refusals that must
// still produce the real mapPrototypeGetFn's answer, exactly like a mistyped receiver at an array row.
func TestBuiltinFoldMapGetTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"mapget_basic", `(function(){var m=new Map();m.set(1,"a");m.set(2,"b");return m.get(1)+"|"+m.get(2)+"|"+m.get(3);})()`, "a|b|undefined"},
		{"mapget_empty", `(function(){var m=new Map();return ""+m.get(1);})()`, "undefined"},
		{"mapget_zero_both_ways", `(function(){var m=new Map();m.set(-0,"a");var r1=m.get(0);m.set(0,"b");var r2=m.get(-0);return r1+"|"+r2;})()`, "a|b"},
		{"mapget_nan_key", `(function(){var m=new Map();m.set(NaN,"n");return m.get(NaN)+"|"+m.get(0/0)+"|"+m.get(1);})()`, "n|n|undefined"},
		{"mapget_frac_neg_keys", `(function(){var m=new Map();m.set(-5.5,"neg");m.set(3.25,"frac");m.set(1e20,"huge");return m.get(-5.5)+"|"+m.get(3.25)+"|"+m.get(1e20)+"|"+m.get(-5.5001);})()`, "neg|frac|huge|undefined"},
		{"mapget_infinity_keys", `(function(){var m=new Map();m.set(Infinity,"inf");m.set(-Infinity,"ninf");return m.get(Infinity)+"|"+m.get(-Infinity)+"|"+m.get(1/0)+"|"+m.get(-1/0);})()`, "inf|ninf|inf|ninf"},
		{"mapget_after_delete", `(function(){var m=new Map();m.set(1,"a");m.set(2,"b");m.delete(1);return m.get(1)+"|"+m.get(2)+"|"+m.size;})()`, "undefined|b|1"},
		{"mapget_readd_after_delete", `(function(){var m=new Map();m.set(1,"a");m.delete(1);m.set(1,"c");return m.get(1)+"|"+m.size;})()`, "c|1"},
		{"mapget_mixed_key_types", `(function(){var m=new Map();m.set("1","str1");m.set(1,"num1");m.set(true,"bool");return m.get(1)+"|"+m.get("1")+"|"+m.get(true)+"|"+m.size;})()`, "num1|str1|bool|3"},
		{"mapget_warm", `(function(){var m=new Map();for(var i=0;i<8;i++)m.set(i,i*2);var s=0;for(var k=0;k<600;k++){for(var i=0;i<8;i++){s+=m.get(i);}}return s;})()`, "33600"},
		{"mapget_growth", `(function(){var m=new Map();for(var i=0;i<1000;i++)m.set(i,i*i);var s=0;for(var i=0;i<1000;i++)s+=m.get(i);return s+"|"+m.size;})()`, "332833500|1000"},
		{"mapget_dynamic_key_kind", `(function(){var m=new Map();m.set(1,"nv");m.set("1","sv");var n=0;for(var i=0;i<600;i++){var k=(i%2===0)?1:"1";var want=(i%2===0)?"nv":"sv";if(m.get(k)===want)n++;}return n;})()`, "600"},
		{"mapget_subclass", `(function(){class M extends Map{};var m=new M();m.set(1,"x");var r="";for(var i=0;i<600;i++)r=m.get(1);return r+"|"+(m instanceof M);})()`, "x|true"},
		{"mapget_subclass_override", `(function(){class M extends Map{get(k){return "O";}};var m=new M();m.set(1,"x");var s="";for(var i=0;i<600;i++)s=m.get(1);return s;})()`, "O"},
		{"mapget_own_shadow", `(function(){var m=new Map();m.set(1,"x");m.get=function(){return "S";};var r="";for(var i=0;i<600;i++)r=m.get(1);return r;})()`, "S"},
		{"mapget_patched_midloop", `(function(){var m=new Map();m.set(1,"x");var orig=Map.prototype.get;var s="";for(var i=0;i<600;i++){if(i===300)Map.prototype.get=function(){return "P";};s=String(m.get(1));}Map.prototype.get=orig;return s;})()`, "P"},
		{"mapget_proxy_throws", `(function(){var m=new Map();m.set(1,"x");var p=new Proxy(m,{});var r="";for(var i=0;i<600;i++){try{r=p.get(1);}catch(e){r="throw:"+e.constructor.name;}}return r;})()`, "throw:TypeError"},
		{"mapget_call_nonmap_throws", `(function(){var f=Map.prototype.get;var r="";try{r=f.call({},1);}catch(e){r="throw:"+e.constructor.name;}return r;})()`, "throw:TypeError"},
		{"mapget_call_set_recv_throws", `(function(){var s=new Set([1,2,3]);var f=Map.prototype.get;var r="";try{r=f.call(s,1);}catch(e){r="throw:"+e.constructor.name;}return r;})()`, "throw:TypeError"},
		{"mapget_frozen_recv", `(function(){var m=new Map();m.set(1,"x");Object.freeze(m);var n=0;for(var i=0;i<600;i++){if(m.get(1)==="x")n++;}return n;})()`, "600"},
		{"mapget_named_own_prop", `(function(){var m=new Map();m.set(1,"x");m.tag="hi";var r="";for(var i=0;i<600;i++)r=m.get(1);return r+"|"+m.tag;})()`, "x|hi"},
		{"mapget_result_escapes", `(function(){var keep=[];var m=new Map();for(var i=0;i<600;i++){m.set(0,{n:i});keep.push(m.get(0));}var s=0;for(var i=0;i<keep.length;i++)s+=keep[i].n;return s+"|"+keep.length;})()`, "179700|600"},
	})
}

// TestBuiltinFoldMapHasTiers pins the `m.has(k)` row — presence's own answer, not get's: absence is
// `false`, never `undefined`, and every accept/refuse set below is has's twin of the get battery
// above (same guard chain, same hash, same brand check).
func TestBuiltinFoldMapHasTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"maphas_basic", `(function(){var m=new Map();m.set(1,"a");return m.has(1)+","+m.has(2);})()`, "true,false"},
		{"maphas_empty", `(function(){var m=new Map();return ""+m.has(1);})()`, "false"},
		{"maphas_zero_both_ways", `(function(){var m=new Map();m.set(-0,1);return m.has(0)+","+m.has(-0);})()`, "true,true"},
		{"maphas_nan_key", `(function(){var m=new Map();m.set(NaN,1);return m.has(NaN)+","+m.has(0/0)+","+m.has(1);})()`, "true,true,false"},
		{"maphas_after_delete", `(function(){var m=new Map();m.set(1,1);m.set(2,2);m.delete(1);return m.has(1)+","+m.has(2);})()`, "false,true"},
		{"maphas_readd_after_delete", `(function(){var m=new Map();m.set(1,1);m.delete(1);m.set(1,2);return m.has(1)+","+m.get(1);})()`, "true,2"},
		{"maphas_mixed_key_types", `(function(){var m=new Map();m.set("1","s");m.set(1,"n");return m.has(1)+","+m.has("1")+","+m.has(true);})()`, "true,true,false"},
		{"maphas_warm", `(function(){var m=new Map();for(var i=0;i<8;i++)m.set(i,1);var n=0;for(var k=0;k<600;k++){for(var i=0;i<8;i++){if(m.has(i))n++;if(m.has(i+100))n+=1000;}}return n;})()`, "4800"},
		{"maphas_growth", `(function(){var m=new Map();for(var i=0;i<1000;i++)m.set(i,1);var n=0;for(var i=0;i<1000;i++)if(m.has(i))n++;return n+"|"+m.has(1000)+"|"+m.size;})()`, "1000|false|1000"},
		{"maphas_dynamic_key_kind", `(function(){var m=new Map();m.set(1,1);m.set("1",1);var n=0;for(var i=0;i<600;i++){var k=(i%2===0)?1:"2";var want=(i%2===0)?true:false;if(m.has(k)===want)n++;}return n;})()`, "600"},
		{"maphas_subclass", `(function(){class M extends Map{};var m=new M();m.set(1,"x");var n=0;for(var i=0;i<600;i++){if(m.has(1))n++;}return n+"|"+(m instanceof M);})()`, "600|true"},
		{"maphas_subclass_override", `(function(){class M extends Map{has(k){return "O";}};var m=new M();m.set(1,"x");var s="";for(var i=0;i<600;i++)s=m.has(1);return s;})()`, "O"},
		{"maphas_own_shadow", `(function(){var m=new Map();m.set(1,"x");m.has=function(){return "S";};var r="";for(var i=0;i<600;i++)r=m.has(1);return r;})()`, "S"},
		{"maphas_patched_midloop", `(function(){var m=new Map();m.set(1,"x");var orig=Map.prototype.has;var s="";for(var i=0;i<600;i++){if(i===300)Map.prototype.has=function(){return "P";};s=String(m.has(1));}Map.prototype.has=orig;return s;})()`, "P"},
		{"maphas_proxy_throws", `(function(){var m=new Map();m.set(1,"x");var p=new Proxy(m,{});var r="";for(var i=0;i<600;i++){try{r=String(p.has(1));}catch(e){r="throw:"+e.constructor.name;}}return r;})()`, "throw:TypeError"},
		{"maphas_call_nonmap_throws", `(function(){var f=Map.prototype.has;var r="";try{r=String(f.call({},1));}catch(e){r="throw:"+e.constructor.name;}return r;})()`, "throw:TypeError"},
		{"maphas_call_set_recv_throws", `(function(){var s=new Set([1,2,3]);var f=Map.prototype.has;var r="";try{r=String(f.call(s,1));}catch(e){r="throw:"+e.constructor.name;}return r;})()`, "throw:TypeError"},
		{"maphas_named_own_prop", `(function(){var m=new Map();m.set(1,"x");m.tag="hi";var n=0;for(var i=0;i<600;i++){if(m.has(1))n++;}return n+"|"+m.tag;})()`, "600|hi"},
		{"maphas_frozen_recv", `(function(){var m=new Map();m.set(1,"x");Object.freeze(m);var n=0;for(var i=0;i<600;i++){if(m.has(1))n++;}return n;})()`, "600"},
	})
}

// TestBuiltinFoldArraySliceTiers pins the `arr.slice(a,b)` arm (FoldArraySlice, the Array arm of the
// `x.slice(a,b)` site). Every want is node v23.11.1's. Beyond the accept set (each format, empty,
// full, mixed kinds, past the initial capacity, results that escape and are read after the loop —
// the arena-exhausting GC loops are TestBuiltinFoldSliceSurvivesGC's), it walks every observable
// step spec slice has and the fold elides: a hole showing an inherited index through, an accessor
// element's getter, a patched or getter-valued Array.prototype.constructor, an own `constructor`, a
// patched/data/undefined/deleted Array[Symbol.species], a subclass whose constructor must RUN per
// call, a patched and an own-shadowed slice — plus every clamping argument, the real call's job.
func TestBuiltinFoldArraySliceTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"slice_basic", `(function(){var a=[1,2,3,4,5];var r=a.slice(1,3);return r.join(",")+"|"+r.length+"|"+Array.isArray(r)+"|"+(r!==a);})()`, "2,3|2|true|true"},
		{"slice_empty", `(function(){var a=[1,2,3];var r=a.slice(2,2);return r.length+"|"+JSON.stringify(r)+"|"+Array.isArray(r);})()`, "0|[]|true"},
		{"slice_empty_end", `(function(){var a=[1,2,3];var r=a.slice(3,3);r.push(7);return r.length+"|"+r.join(",")+"|"+a.length;})()`, "1|7|3"},
		{"slice_full", `(function(){var a=["x",2,{k:3}];var r=a.slice(0,3);return r.length+"|"+r[0]+r[1]+r[2].k+"|"+(r[2]===a[2]);})()`, "3|x23|true"},
		{"slice_warm_num", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var i=0;i<600;i++){var r=a.slice(i&3,8);s+=r[0]+r.length;}return s;})()`, "5400"},
		{"slice_warm_full", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var i=0;i<600;i++){s+=a.slice(0,8)[7];}return s;})()`, "4800"},
		{"slice_warm_empty", `(function(){var a=[1,2,3,4];var n=0;for(var i=0;i<600;i++){var r=a.slice(i&3,i&3);n+=r.length+(r[0]===undefined?1:0);}return n;})()`, "600"},
		{"slice_independent", `(function(){var a=[1,2,3,4];var r=a.slice(0,4);r[0]=9;a[1]=8;r.push(5);a.pop();return a.join(",")+"|"+r.join(",");})()`, "1,8,3|9,2,3,4,5"},
		{"slice_independent_warm", `(function(){var a=[1,2,3,4];var ok=0;for(var i=0;i<600;i++){var r=a.slice(1,3);r[0]=i;r.push(i);if(a[1]===2&&a.length===4&&r.length===3&&r[1]===3)ok++;}return ok;})()`, "600"},
		{"slice_independent_str_warm", `(function(){var a=["a","b","c"];var ok=0;for(var i=0;i<600;i++){var r=a.slice(0,3);r[1]="z";if(a[1]==="b")ok++;a[0]="w"+i;if(r[0]!==a[0])ok++;}return ok;})()`, "1200"},
		{"slice_ctor_species_midloop", `(function(){var a=[1,2,3];function F(n){this.len=n;};F[Symbol.species]=F;var orig=Array.prototype.constructor;var n=0;var s="";for(var i=0;i<600;i++){if(i===300)Array.prototype.constructor=F;var r=a.slice(0,2);if(r instanceof F)n++;s=r.len+"|"+r.length+"|"+r[1];}Array.prototype.constructor=orig;return n+"|"+s+"|"+Array.isArray(a.slice(0,1));})()`, "300|2|2|2|true"},
		{"slice_source_mut_after_warm", `(function(){var a=[1,2,3];var keep=[];for(var i=0;i<600;i++){keep.push(a.slice(0,3));a[0]=i;}var s=0;for(var i=0;i<keep.length;i++)s+=keep[i][0];return s;})()`, "179102"},
		{"slice_mixed", `(function(){var o={v:5};var a=[1,"s",o,null,undefined,true,2.5];var r=a.slice(0,7);return r.map(function(x){return x===o?"O":String(x);}).join(",")+"|"+(r[2]===o);})()`, "1,s,O,null,undefined,true,2.5|true"},
		{"slice_mixed_warm", `(function(){var o={v:5};var a=[1,"s",o,null,undefined,true,2.5];var s="";for(var i=0;i<600;i++){var r=a.slice(1,5);s=r[0]+(r[1]===o)+r[2]+r[3]+r.length;}return s;})()`, "struenullundefined4"},
		{"slice_objects_escape_warm", `(function(){var keep=[];for(var i=0;i<600;i++){var a=[{n:i},{n:i+1},{n:i+2}];keep.push(a.slice(1,3));}var s=0;for(var i=0;i<keep.length;i++)s+=keep[i][0].n+keep[i][1].n;return s;})()`, "361200"},
		{"slice_holey", `(function(){var a=[1,,3,4];var r=a.slice(0,4);return r.length+"|"+(1 in r)+"|"+String(r[1])+"|"+Object.keys(r).join("");})()`, "4|false|undefined|023"},
		{"slice_holey_warm", `(function(){var a=[1,,3,4];var n=0;for(var i=0;i<600;i++){var r=a.slice(0,3);if(!(1 in r))n++;n+=r.length;}return n;})()`, "2400"},
		{"slice_holey_outside_warm", `(function(){var a=[1,2,3,,5];var n=0;for(var i=0;i<600;i++){var r=a.slice(0,3);n+=r[2]+r.length;}return n;})()`, "3600"},
		{"slice_hole_proto_warm", `(function(){var a=[1,,3];var s="";Array.prototype[1]="P";for(var i=0;i<600;i++){var r=a.slice(0,3);s=r[1]+"|"+r.hasOwnProperty(1);}delete Array.prototype[1];return s;})()`, "P|true"},
		{"slice_deleted_warm", `(function(){var a=["a","b","c","d"];var s="";for(var i=0;i<600;i++){if(i===300)delete a[1];var r=a.slice(0,3);s=String(r[1])+(1 in r);}return s;})()`, "undefinedfalse"},
		{"slice_frozen", `(function(){var a=Object.freeze([1,2,3]);var r=a.slice(0,2);r.push(9);return r.join(",")+"|"+Object.isFrozen(r)+"|"+Object.isFrozen(a);})()`, "1,2,9|false|true"},
		{"slice_frozen_warm", `(function(){var a=Object.freeze(["a","b","c"]);var s="";for(var i=0;i<600;i++){var r=a.slice(1,3);r[0]=i;s=r.join(",")+Object.isFrozen(r);}return s;})()`, "599,cfalse"},
		{"slice_sealed_warm", `(function(){var a=Object.seal([1,2,3]);var s=0;for(var i=0;i<600;i++){var r=a.slice(0,3);r.pop();s+=r.length;}return s;})()`, "1200"},
		{"slice_getter_elem", `(function(){var a=[1,2,3];var hit=0;Object.defineProperty(a,"1",{get:function(){hit++;return 7;},configurable:true});var s=0;for(var i=0;i<600;i++){s+=a.slice(0,3)[1];}return s+"|"+hit;})()`, "4200|600"},
		{"slice_named_prop_warm", `(function(){var a=[1,2,3];a.foo=1;var s=0;for(var i=0;i<600;i++){var r=a.slice(0,2);s+=r.length+(r.foo===undefined?1:0);}return s;})()`, "1800"},
		{"slice_subclass", `(function(){class A extends Array{};var a=new A();a.push(1,2,3);var r=a.slice(0,2);return (r instanceof A)+"|"+r.constructor.name+"|"+r.join(",");})()`, "true|A|1,2"},
		{"slice_subclass_warm", `(function(){class A extends Array{};var a=A.from([1,2,3,4]);var n=0;for(var i=0;i<600;i++){var r=a.slice(1,3);if(r instanceof A)n++;n+=r.length;}return n;})()`, "1800"},
		{"slice_subclass_ctor_runs", `(function(){var calls=0;class A extends Array{constructor(...x){super(...x);calls++;}};var a=A.from([1,2,3]);calls=0;for(var i=0;i<600;i++)a.slice(0,2);return calls;})()`, "600"},
		{"slice_ctor_patched_midloop", `(function(){var a=[1,2,3];function F(n){this.len=n;};var orig=Array.prototype.constructor;var s="";var n=0;for(var i=0;i<600;i++){if(i===300)Array.prototype.constructor=F;var r=a.slice(0,2);if(r instanceof F)n++;s=String(r.len)+"|"+r.length+"|"+r[1];}Array.prototype.constructor=orig;return n+"|"+s;})()`, "0|undefined|2|2"},
		{"slice_ctor_to_object", `(function(){var a=[1,2,3];var orig=Array.prototype.constructor;Array.prototype.constructor=Object;var n=0;for(var i=0;i<600;i++){var r=a.slice(0,2);if(Array.isArray(r))n++;}Array.prototype.constructor=orig;return n;})()`, "600"},
		{"slice_own_ctor", `(function(){function F(n){this.len=n;};var a=[1,2,3];a.constructor=F;F[Symbol.species]=F;var n=0;for(var i=0;i<600;i++){var r=a.slice(0,2);if(r instanceof F)n++;}return n;})()`, "600"},
		{"slice_species_patched_midloop", `(function(){var a=[1,2,3];function F(n){this.len=n;};var d=Object.getOwnPropertyDescriptor(Array,Symbol.species);var n=0;var g=0;for(var i=0;i<600;i++){if(i===300)Object.defineProperty(Array,Symbol.species,{get:function(){g++;return F;},configurable:true});var r=a.slice(0,2);if(r instanceof F)n++;}Object.defineProperty(Array,Symbol.species,d);var r2=a.slice(0,2);return n+"|"+g+"|"+Array.isArray(r2)+"|"+(r2 instanceof F);})()`, "300|300|true|false"},
		{"slice_species_data", `(function(){var a=[1,2,3];function F(n){this.len=n;};var d=Object.getOwnPropertyDescriptor(Array,Symbol.species);Object.defineProperty(Array,Symbol.species,{value:F,configurable:true});var n=0;for(var i=0;i<600;i++){if(a.slice(0,2) instanceof F)n++;}Object.defineProperty(Array,Symbol.species,d);return n+"|"+Array.isArray(a.slice(0,1));})()`, "600|true"},
		{"slice_species_undefined", `(function(){var a=[1,2,3];var d=Object.getOwnPropertyDescriptor(Array,Symbol.species);Object.defineProperty(Array,Symbol.species,{get:function(){return undefined;},configurable:true});var n=0;for(var i=0;i<600;i++){if(Array.isArray(a.slice(0,2)))n++;}Object.defineProperty(Array,Symbol.species,d);return n;})()`, "600"},
		{"slice_species_deleted", `(function(){var a=[1,2,3];var d=Object.getOwnPropertyDescriptor(Array,Symbol.species);delete Array[Symbol.species];var n=0;for(var i=0;i<600;i++){if(Array.isArray(a.slice(0,2)))n++;}Object.defineProperty(Array,Symbol.species,d);return n+"|"+a.slice(1,3).join(",");})()`, "600|2,3"},
		{"slice_ctor_getter", `(function(){var a=[1,2,3];var hits=0;var d=Object.getOwnPropertyDescriptor(Array.prototype,"constructor");Object.defineProperty(Array.prototype,"constructor",{get:function(){hits++;return Array;},configurable:true});for(var i=0;i<600;i++)a.slice(0,2);Object.defineProperty(Array.prototype,"constructor",d);return hits;})()`, "600"},
		{"slice_patched_midloop", `(function(){var a=[1,2,3];var orig=Array.prototype.slice;var s="";for(var i=0;i<600;i++){if(i===500)Array.prototype.slice=function(x,y){return "P"+x+y;};s=String(a.slice(0,2));}Array.prototype.slice=orig;return s;})()`, "P02"},
		{"slice_own_shadow", `(function(){var a=[1,2,3];a.slice=function(){return "S";};var s="";for(var i=0;i<600;i++)s=a.slice(0,1);return s;})()`, "S"},
		{"slice_args_negative", `(function(){var a=[1,2,3,4,5];var s="";for(var i=0;i<600;i++){s=a.slice(-2,5).join(",")+"/"+a.slice(1,-1).join(",");}return s;})()`, "4,5/2,3,4"},
		{"slice_args_fraction", `(function(){var a=[1,2,3,4,5];var s="";for(var i=0;i<600;i++){s=a.slice(1.5,3.9).join(",")+"/"+a.slice(0.5,1).join(",");}return s;})()`, "2,3/1"},
		{"slice_args_nan", `(function(){var a=[1,2,3,4,5];var s="";for(var i=0;i<600;i++){s=a.slice(NaN,2).join(",")+"/"+a.slice(1,NaN).length;}return s;})()`, "1,2/0"},
		{"slice_args_oob", `(function(){var a=[1,2,3,4,5];var s="";for(var i=0;i<600;i++){s=a.slice(0,100).join(",")+"/"+a.slice(9,12).length+"/"+a.slice(3,1).length+"/"+a.slice(4294967296,1).length+"/"+a.slice(0,Infinity).length;}return s;})()`, "1,2,3,4,5/0/0/0/5"},
		{"slice_args_nonnum", `(function(){var a=[1,2,3,4,5];var s="";var o={valueOf:function(){return 2;}};for(var i=0;i<600;i++){s=a.slice("1",3).join(",")+"/"+a.slice(undefined,2).join(",")+"/"+a.slice(o,4).join(",")+"/"+a.slice(null,1).join(",");}return s;})()`, "2,3/1,2/3,4/1"},
		{"slice_args_neg_zero", `(function(){var a=[1,2,3];var s="";for(var i=0;i<600;i++){s=a.slice(-0,2).join(",");}return s;})()`, "1,2"},
		{"slice_past_capacity", `(function(){var a=[];for(var i=0;i<100;i++)a.push(i);var s=0;for(var i=0;i<600;i++){var r=a.slice(10,90);s+=r[0]+r[79]+r.length;}return s;})()`, "107400"},
		{"slice_grown_holey", `(function(){var a=[1,2];a[50]=3;var r=a.slice(0,51);return r.length+"|"+(10 in r)+"|"+r[50];})()`, "51|false|3"},
		{"slice_len_past_cap", `(function(){var a=[1,2,3];a.length=10;var s="";for(var i=0;i<600;i++){var r=a.slice(0,10);s=r.length+"|"+(5 in r);}return s;})()`, "10|false"},
		{"slice_sparse", `(function(){var a=[];a[0]=1;a[100000]=2;var r=a.slice(0,2);var r2=a.slice(99999,100001);return r.length+"|"+r[0]+"|"+r2.length+"|"+r2[1];})()`, "2|1|2|2"},
		{"slice_proxy", `(function(){var log=[];var p=new Proxy([1,2,3],{get:function(t,k){log.push(String(k));return t[k];}});var r=Array.prototype.slice.call(p,0,2);return r.join(",")+"|"+log.join(",");})()`, "1,2|length,constructor,0,1"},
		{"slice_arraylike", `(function(){var o={length:3,0:"a",1:"b",2:"c",slice:Array.prototype.slice};var s="";for(var i=0;i<600;i++)s=o.slice(1,3).join("");return s;})()`, "bc"},
		{"slice_arguments", `(function(){function f(){return Array.prototype.slice.call(arguments,1,3).join(",");}var s="";for(var i=0;i<600;i++)s=f(1,2,3,4);return s;})()`, "2,3"},
		{"slice_string_arm", `(function(){var xs=["abcdef",[1,2,3,4]];var s="";for(var i=0;i<600;i++){var r=xs[i&1].slice(1,3);s=(typeof r)+r.length+String(r[0]);}return s;})()`, "object22"},
		{"slice_typed_array", `(function(){var t=new Int8Array([1,2,3]);var s="";for(var i=0;i<600;i++){var r=t.slice(0,2);s=r.constructor.name+r.length;}return s;})()`, "Int8Array2"},
		{"slice_result_is_array", `(function(){var a=[1,2,3];var r;for(var i=0;i<600;i++)r=a.slice(0,2);return Object.getPrototypeOf(r)===Array.prototype;})()`, "true"},
		{"slice_result_props", `(function(){var a=[1,2,3];var r;for(var i=0;i<600;i++)r=a.slice(1,3);var d=Object.getOwnPropertyDescriptor(r,"length");return JSON.stringify(Object.getOwnPropertyNames(r))+"|"+d.writable+d.enumerable+d.configurable+"|"+Object.isExtensible(r)+"|"+JSON.stringify(r);})()`, "[\"0\",\"1\",\"length\"]|truefalsefalse|true|[2,3]"},
		{"slice_result_grow", `(function(){var a=[1,2,3,4];var s=0;for(var i=0;i<600;i++){var r=a.slice(0,2);r.push(5);r[10]=1;s+=r.length+r[2];}return s;})()`, "9600"},
		{"slice_result_str_into_double", `(function(){var a=[1.5,2.5,3.5];var s="";for(var i=0;i<600;i++){var r=a.slice(0,3);r[1]="x";s=r.join(",");}return s;})()`, "1.5,x,3.5"},
		{"slice_result_hot_sum", `(function(){var a=[1,2,3,4,5,6,7,8];var r=a.slice(0,8);var s=0;for(var k=0;k<200;k++){for(var i=0;i<r.length;i++){s+=r[i];}}return s;})()`, "7200"},
		{"slice_result_strs_hot", `(function(){var a=["a","b","c","d"];var r;for(var i=0;i<600;i++)r=a.slice(1,4);var s="";for(var k=0;k<200;k++){s="";for(var i=0;i<r.length;i++){s+=r[i];}}return s;})()`, "bcd"},
		// Many results, some kept and read after the loop. Sized to FIT the 16 MiB arena: a loop whose
		// only allocation is a call exhausts it on the EMULATOR tier with or without the fold (the
		// emulator does not collect at call exits — pre-existing, fold-independent), so the collecting
		// versions of these two rows live in TestBuiltinFoldSliceSurvivesGC, native only.
		{"slice_many_loop", `(function(){var a=[1,2,3,4,5,6,7,8];var keep=[];var s=0;for(var i=0;i<20000;i++){var r=a.slice(i&7,8);s+=r[0];if(i%97===0)keep.push(r);}var t=0;for(var i=0;i<keep.length;i++)t+=keep[i][keep[i].length-1]+keep[i].length;return s+"|"+keep.length+"|"+t;})()`, "90000|207|2591"},
		{"slice_gc_loop_objs", `(function(){var a=[{v:1},{v:2},"x",{v:4}];var keep=[];for(var i=0;i<40000;i++){var r=a.slice(0,4);if(i%101===0){r[2]={v:i};keep.push(r);}}var t=0;for(var i=0;i<keep.length;i++)t+=keep[i][0].v+keep[i][2].v+keep[i][3].v;return keep.length+"|"+t;})()`, "397|7941191"},
	})
}

package runtime

import "testing"

// TestBuiltinCtorReadsNewTargetNotReceiver: Date/String/Number/Boolean/RegExp decide "was I called
// with `new`?" from NewTarget (vm.hostNewTarget, staged by construct()) — never from whether the
// receiver happens to be an object.
//
// MECHANISM. These constructors must not test `this.IsObjectLike()`: it is true for a plain call with an object receiver (`Date.call([1,2,3])`, the pre-ES6 subclass idiom `Date.apply(this, arguments)`), which took the CONSTRUCT path and wrote the constructed internal cell into the receiver's ObjInternalOff slot. That slot is singular and untyped (function code cell, array elements, Map/Set data, ...), so the receiver's identity was destroyed: `Date.call(f)` then made `f(1,2)` panic the engine, and `Date.call(globalThis)` turned the global object into a Date.
//
// ABLATION. Restore `this.IsObjectLike()` in place of `vm.hostNewTarget.IsFunction()` in
// hostDateCtor (date.go), hostNumberCtor/hostBooleanCtor/hostStringCtor (stdlib_methods.go) and
// hostRegExpCtor (regexp.go); date_call_on_function then dies inside the engine and every other
// receiver-clobber row below reports the destroyed receiver.
//
// Every row's `want` is the value node 23.11 and bun 1.3.13 both produce. The `new_*`, subclass_*,
// reflect_construct_* and plain_call_* rows are the NEGATIVE half: they pin that reading NewTarget
// did not break construction, subclassing, Reflect.construct's newTarget, RegExp's plain-call
// identity rule, or String(symbol)-vs-new-String(symbol).
func TestBuiltinCtorReadsNewTargetNotReceiver(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// A plain call with an object receiver returns the primitive and leaves the receiver alone.
		{"date_call_on_array",
			`var a=[1,2,3]; var r=Date.call(a); typeof r+'|'+a.length+'|'+a.join(',')`, "string|3|1,2,3"},
		{"date_call_on_function", // the engine panic
			`function f(a,b){return a+b;} Date.call(f); ''+f(1,2)`, "3"},
		{"date_call_on_map",
			`var m=new Map([[1,'a']]); Date.call(m); ''+m.size+'|'+m.get(1)`, "1|a"},
		{"date_call_on_regexp",
			`var re=/ab/g; Date.call(re); re.source+'|'+re.test('xaby')`, "ab|true"},
		{"date_call_on_typedarray",
			`var u=new Uint8Array([1,2,3]); Date.call(u); ''+u.length+'|'+u[0]`, "3|1"},
		{"date_call_on_global", // the global object must not become a Date
			`Date.call(globalThis); var r=''; try{ r+=Date.prototype.getTime.call(globalThis); }
			 catch(e){ r+=e.constructor.name; } r`, "TypeError"},
		{"string_call_on_array",
			`var a=[1,2,3]; var r=String.call(a,'z'); typeof r+'|'+r+'|'+a.length`, "string|z|3"},
		{"number_call_on_array",
			`var a=[1,2,3]; var r=Number.call(a,7); typeof r+'|'+r+'|'+a.length`, "number|7|3"},
		{"boolean_call_on_array",
			`var a=[1,2,3]; var r=Boolean.call(a,1); typeof r+'|'+r+'|'+a.length`, "boolean|true|3"},
		{"regexp_call_on_array",
			`var a=[1,2,3]; var r=RegExp.call(a,'x'); (r instanceof RegExp)+'|'+r.source+'|'+a.length`, "true|x|3"},
		{"legacy_subclass_idiom", // Date.apply(this,...) leaves `this` an ordinary object
			`function MyDate(){ Date.apply(this, arguments); }
			 var o=new MyDate(0); var r=typeof o+'|';
			 try{ r+=Date.prototype.getTime.call(o); }catch(e){ r+=e.constructor.name; } r`, "object|TypeError"},

		// NEGATIVE: `new` must be unchanged on every one of them.
		{"new_still_boxes",
			`''+new Date(0).getTime()+'|'+new String('ab').length+'|'+(new Number(7)+0)+'|'+
			 (new Boolean(false)?'t':'f')+'|'+new RegExp('a','g').flags`, "0|2|7|t|g"},
		{"subclass_keeps_slot",
			`class D extends Date {} var d=new D(0); class S extends String {} var s=new S('ab');
			 ''+d.getTime()+'|'+(d instanceof D)+'|'+s.length+'|'+(s instanceof S)`, "0|true|2|true"},
		{"reflect_construct_newtarget",
			`function NT(){} NT.prototype={tag:'nt'};
			 var d=Reflect.construct(Date,[0],NT); var n=Reflect.construct(Number,[5],NT);
			 ''+d.tag+'|'+Date.prototype.getTime.call(d)+'|'+n.tag+'|'+Number.prototype.valueOf.call(n)`,
			"nt|0|nt|5"},
		{"string_of_symbol_only_without_new", // 22.1.1.1 step 2 applies only to a plain call
			`var s=Symbol('s'); var r=String(s); var r2='';
			 try{ new String(s); r2='no-throw'; }catch(e){ r2=e.constructor.name; } r+'|'+r2`,
			"Symbol(s)|TypeError"},
		{"regexp_plain_call_identity", // 22.2.4.1 step 5: same object back, but only without `new`
			`var re=/ab/g; ''+(RegExp(re)===re)+'|'+(new RegExp(re)===re)+'|'+
			 (RegExp(re,'i')===re)+'|'+RegExp(re,'i').flags`, "true|false|false|i"},
		{"plain_call_result_types",
			`typeof Date()+'|'+typeof String(1)+'|'+typeof Number('2')+'|'+typeof Boolean(0)+'|'+
			 typeof RegExp('a')`, "string|string|number|boolean|object"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

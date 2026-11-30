package runtime

import "testing"

// TestHostNewTargetDoesNotLeakIntoCallbacks: construct() stages a newTarget for the host constructor
// it is about to invoke, and host builtins read it to tell `new Foo()` from `Foo()`. It must be
// consumed, not stay set for the whole constructor call: a Promise executor runs synchronously
// inside `new Promise`, and a plain Symbol() there must not look like `new Symbol()`. Ablate by
// having takeNewTarget return hostNewTarget without consuming pendingNewTarget.
func TestHostNewTargetDoesNotLeakIntoCallbacks(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// The leak, and the same shape one level deeper.
		{"symbol_in_executor",
			`var r=''; new Promise(function(){ try { Symbol(); r='ok'; } catch(e){ r='THREW:'+e.message; } }); r`, "ok"},
		{"symbol_in_nested_executor",
			`var r=''; new Promise(function(){ new Promise(function(){ try { Symbol(); r='ok'; } catch(e){ r='THREW:'+e.message; } }); }); r`, "ok"},
		{"symbol_in_ctor_getter",
			`var r=''; var nt=function(){}.bind(null);
			 Object.defineProperty(nt,'prototype',{get:function(){ try { Symbol(); r='ok'; } catch(e){ r='THREW:'+e.message; } return {}; }});
			 Reflect.construct(Map,[],nt); r`, "ok"},
		// …without losing the detection it exists for.
		{"new_symbol_still_throws",
			`var r=''; try { new Symbol(); r='no-throw'; } catch(e){ r='TypeError'===e.constructor.name ? 'ok':'wrong'; } r`, "ok"},
		{"arraybuffer_needs_new",
			`var r=''; try { ArrayBuffer(8); r='no-throw'; } catch(e){ r='TypeError'===e.constructor.name ? 'ok':'wrong'; } r`, "ok"},
		{"arraybuffer_needs_new_in_executor",
			`var r=''; new Promise(function(){ try { ArrayBuffer(8); r='no-throw'; } catch(e){ r='TypeError'===e.constructor.name ? 'ok':'wrong'; } }); r`, "ok"},
		// Subclassing still reads the real newTarget through the host constructor.
		{"subclass_proto_kept",
			`class B extends ArrayBuffer {}; "" + (new B(8) instanceof B)`, "true"},
		{"reflect_construct_newtarget",
			`function NT(){}; NT.prototype = {tag:'nt'}; "" + Reflect.construct(ArrayBuffer,[8],NT).tag`, "nt"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

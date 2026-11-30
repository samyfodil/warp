package runtime

import "testing"

// TestObjectRestExcludesBeforeAccess: RestBindingInitialization runs
// CopyDataProperties(rest, src, excludedNames) AFTER the listed properties are bound, and
// CopyDataProperties tests the exclusion BEFORE [[GetOwnProperty]] / [[Get]]. Copying everything and
// deleting the listed keys afterwards is observably wrong: an excluded key's getter runs a second time,
// a Proxy source sees getOwnPropertyDescriptor for keys it must never see, and a computed key is
// re-evaluated. Ablate by restoring the copy-then-delete order in bindPattern's ObjectPat arm.
func TestObjectRestExcludesBeforeAccess(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"excluded_getter_runs_once",
			`var log=[]; var o={get a(){log.push('A'); return 1;}, get b(){log.push('B'); return 2;}};
			 var {a, ...r} = o; log.join(',')`, "A,B"},
		{"computed_key_evaluated_once",
			`var log=[]; function k(){ log.push('k'); return 'a'; }
			 var {[k()]:v, ...r} = {a:1,b:2}; log.length + '|' + JSON.stringify(r)`, "1|{\"b\":2}"},
		{"proxy_gopd_not_called_for_excluded",
			`var seen=[]; var p=new Proxy({}, {
			   ownKeys: function(){ return ['a','b']; },
			   getOwnPropertyDescriptor: function(t,k){ seen.push(k); return {value:1,enumerable:true,configurable:true}; },
			   get: function(t,k){ return 1; } });
			 var {a, ...r} = p; seen.join(',')`, "b"},
		{"basic", `var {a, ...r} = {a:1,b:2,c:3}; JSON.stringify(r)`, `{"b":2,"c":3}`},
		{"computed", `var k='a'; var {[k]:v, ...r} = {a:1,b:2}; JSON.stringify(r)`, `{"b":2}`},
		{"symbol_key", `var s=Symbol('s'); var o={b:2}; o[s]=1; var {[s]:v, ...r} = o; JSON.stringify(r)`, `{"b":2}`},
		{"nested", `var {a, ...r} = {a:1,b:2}; var {b, ...r2} = r; JSON.stringify(r)+'|'+JSON.stringify(r2)`, `{"b":2}|{}`},
		{"param_pattern", `function f({a, ...r}){ return JSON.stringify(r); } f({a:1,b:2})`, `{"b":2}`},
		{"assignment_form", `var a,r; ({a, ...r} = {a:1,b:2}); JSON.stringify(r)`, `{"b":2}`},
		{"array_source", `var {0:z, ...r} = ['x','y']; JSON.stringify(r)`, `{"1":"y"}`},
		{"string_source", `var {0:z, ...r} = 'xy'; JSON.stringify(r)`, `{"1":"y"}`},
		// A plain object spread has no exclusions and must be untouched.
		{"spread_literal_unaffected", `JSON.stringify({...{a:1,b:2}})`, `{"a":1,"b":2}`},
		{"rest_only", `var {...r} = {a:1}; JSON.stringify(r)`, `{"a":1}`},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

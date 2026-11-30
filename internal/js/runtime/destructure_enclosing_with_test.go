//go:build amd64

package runtime

import "testing"

// A destructuring leaf resolves its binding BEFORE the read that feeds it (KeyedBindingInitialization,
// IteratorBindingInitialization, AssignmentElement step 1), and that resolution is where a with-object
// is consulted, including one in an ENCLOSING function. The leaf must capture the Reference first
// (OpGetEnvRef) and store through it (OpSetEnvRef); envLeafRef gives each of the four leaf sites (object
// property, object rest, array element, array rest) that pair. Failures show on all three tiers at once,
// invisible to the conformance corpus, which diffs tiers against each other:
//
//   - a with-object that does NOT have the name must see its Proxy `has` trap called for the leaf
//     (node "has:arr,has:x");
//   - a with-object that DOES have the name must receive the write, not the OUTER variable.
//
// ONE EXPECTATION IS FROM THE SPEC, NOT FROM NODE. With the with-object HAVING the name, the spec
// calls `has` TWICE: HasBinding step 2, then SetMutableBinding step 2 ("stillExists"). test262 asserts
// exactly that (test/language/statements/with/set-mutable-binding-idref-with-proxy-env.js), and warp
// passes it on every tier. node calls `has` once there -- V8 is non-conforming on this point -- so the
// "proxy says yes" row uses the spec's value. Every other row matches node and the spec alike.
func TestDestructureInEnclosingWith(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"array element", `(function(){ var log=[]; var x; var arr=[1,2]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ [x] = arr; })(); } return log.join(",")+"|"+x; })()`, "has:arr,has:x|1"},
		{"array two", `(function(){ var log=[]; var x, y; var arr=[1,2]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ [x, y] = arr; })(); } return log.join(",")+"|"+x+y; })()`, "has:arr,has:x,has:y|12"},
		{"array rest", `(function(){ var log=[]; var r; var arr=[1,2,3]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ [...r] = arr; })(); } return log.join(",")+"|"+r.length; })()`, "has:arr,has:r|3"},
		{"object prop", `(function(){ var log=[]; var x; var src={x:5}; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ ({x} = src); })(); } return log.join(",")+"|"+x; })()`, "has:src,has:x|5"},
		{"object renamed", `(function(){ var log=[]; var y; var src={a:6}; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ ({a: y} = src); })(); } return log.join(",")+"|"+y; })()`, "has:src,has:y|6"},
		{"object rest", `(function(){ var log=[]; var r; var src={a:1,b:2}; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ ({...r} = src); })(); } return log.join(",")+"|"+Object.keys(r).length; })()`, "has:src,has:r|2"},
		{"nested pattern", `(function(){ var log=[]; var x; var arr=[[7]]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ [[x]] = arr; })(); } return log.join(",")+"|"+x; })()`, "has:arr,has:x|7"},
		{"with default", `(function(){ var log=[]; var x; var arr=[]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ [x = 9] = arr; })(); } return log.join(",")+"|"+x; })()`, "has:arr,has:x|9"},
		{"proxy says yes", `(function(){ var log=[]; var x = "outer"; var t={x:"inner"}; var o = new Proxy(t, { has(t,k){ log.push("has:"+String(k)); return k==="x"; } }); with (o) { (function(){ [x] = ["set"]; })(); } return log.join(",")+"|"+x+"|"+t.x; })()`, "has:x,has:x|outer|set"},
		{"CONTROL plain assign", `(function(){ var log=[]; var x; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { (function(){ x = 1; })(); } return log.join(",")+"|"+x; })()`, "has:x|1"},
		{"CONTROL no with", `(function(){ var x; var arr=[3,4]; (function(){ [x] = arr; })(); return x; })()`, "3"},
		{"CONTROL local with", `(function(){ var log=[]; var x; var arr=[1,2]; var o = new Proxy({}, { has(t,k){ log.push("has:"+String(k)); return false; } }); with (o) { [x] = arr; } return log.join(",")+"|"+x; })()`, "has:arr,has:x|1"},
		{"eval introduces var", `(function(){ var x = "outer"; var r; (function(){ eval("var x"); [x] = ["inner"]; r = x; })(); return x+"|"+r; })()`, "outer|inner"},
	})
}

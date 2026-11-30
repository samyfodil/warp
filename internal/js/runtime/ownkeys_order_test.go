package runtime

import "testing"

// TestOwnKeysOrder: Object.keys and Object.getOwnPropertyNames list interned keys in
// OrdinaryOwnPropertyKeys order over every owner of integer keys: an array's elements (holes, an
// index-named entry, a sparse array), a String object's units, a typed array's indexes, an object's
// index-named entries (2**32-1 is not one), private elements left out, and an array past the
// interned index-key cache. The `want` is what node v26.0.0 prints.
func TestOwnKeysOrder(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"order", "(function(){\nvar out = [];\nvar a = [1, , 3]; a.x = 1; a[10] = 5; Object.defineProperty(a, \"1e3\", {value: 1, enumerable: false}); a[7] = 0;\nout.push(Object.keys(a).join(), Object.getOwnPropertyNames(a).join());\nvar s = new String(\"ab\"); s.z = 1; s[5] = 2;\nout.push(Object.keys(s).join(), Object.getOwnPropertyNames(s).join());\nvar t = new Uint8Array(3); t.q = 1;\nout.push(Object.keys(t).join(), Object.getOwnPropertyNames(t).join());\nvar o = {b: 1, 2: 1, a: 1, 0: 1, \"01\": 1, 4294967294: 1, 4294967295: 1};\nObject.defineProperty(o, \"h\", {value: 1, enumerable: false});\nout.push(Object.keys(o).join(), Object.getOwnPropertyNames(o).join());\nvar sp = []; sp[100000] = 1; sp[5] = 2; sp.k = 3;\nout.push(Object.keys(sp).join(), Object.getOwnPropertyNames(sp).join());\nvar big = []; for (var i = 0; i < 1500; i++) big.push(i);\nout.push(Object.keys(big).slice(-3).join() + \"|\" + Object.getOwnPropertyNames(big).slice(-3).join());\nclass C { #p = 1; constructor() { this.y = 1; this[3] = 1; } }\nout.push(Object.keys(new C()).join(), Object.getOwnPropertyNames(new C()).join(), Reflect.ownKeys(new C()).join());\nvar sf = (function () { \"use strict\"; return function f(a, b) {}; })();\nout.push(Object.keys(sf).join(), Object.getOwnPropertyNames(sf).join());\nout.push(Reflect.ownKeys(new Proxy([1, 2], {})).join(), Object.keys(new Proxy({x: 1, 1: 2}, {})).join());\nout.push(Object.keys(\"xyz\").join(), Object.getOwnPropertyNames(\"xy\").join());\nreturn out.join(\"\\n\");\n})()",
		"0,2,7,10,x\n0,2,7,10,length,x,1e3\n0,1,5,z\n0,1,5,length,z\n0,1,2,q\n0,1,2,q\n0,2,4294967294,b,a,01,4294967295\n0,2,4294967294,b,a,01,4294967295,h\n5,100000,k\n5,100000,length,k\n1497,1498,1499|1498,1499,length\n3,y\n3,y\n3,y\n\nlength,name,prototype\n0,1,length\n1,x\n0,1,2\n0,1,length"}})
}

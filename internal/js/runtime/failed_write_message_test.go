package runtime

import (
	"strconv"
	"testing"
)

// A failed [[Set]], [[DefineOwnProperty]] or [[Delete]] in strict code throws V8's TypeError for why
// it failed. Each row is node 23.11's message.
func TestFailedWriteMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`class Url {} Object.freeze(new Url()).x = 1;`, "Cannot add property x, object is not extensible"},
		{`const o = Object.freeze({x: 1}); o.x = 2;`, "Cannot assign to read only property 'x' of object '#<Object>'"},
		{`const o = Object.preventExtensions({}); o.y = 2;`, "Cannot add property y, object is not extensible"},
		{`const o = { get g() { return 1; } }; o.g = 2;`, "Cannot set property g of #<Object> which has only a getter"},
		{`const o = Object.create(Object.freeze({x: 1})); o.x = 2;`, "Cannot assign to read only property 'x' of object '#<Object>'"},
		{`const a = Object.freeze([1]); a[0] = 2;`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`const a = [1]; Object.defineProperty(a, 'length', {writable: false}); a.push(2);`, "Cannot assign to read only property 'length' of object '[object Array]'"},
		{`function f() {} Object.freeze(f); f.x = 1;`, "Cannot add property x, object is not extensible"},
		{`function f() {} f.name = 'q';`, "Cannot assign to read only property 'name' of function 'function f() {}'"},
		{`const o = Object.freeze(Object.create(null)); o.x = 1;`, "Cannot add property x, object is not extensible"},
		{`const o = Object.freeze({[Symbol.iterator]: 1}); o[Symbol.iterator] = 2;`, "Cannot assign to read only property 'Symbol(Symbol.iterator)' of object '#<Object>'"},
		{`const o = Object.freeze({0: 1}); o[0] = 2;`, "Cannot assign to read only property '0' of object '#<Object>'"},
		{`const s = new String('ab'); s[0] = 'x';`, "Cannot assign to read only property '0' of object '[object String]'"},
		{`'abc'.length = 1;`, "Cannot assign to read only property 'length' of string 'abc'"},
		{`'abc'.x = 1;`, "Cannot create property 'x' on string 'abc'"},
		{`Math.PI = 1;`, "Cannot assign to read only property 'PI' of object '#<Object>'"},
		{`undefined = 1;`, "Cannot assign to read only property 'undefined' of object '#<Object>'"},
		{`globalThis.NaN = 1;`, "Cannot assign to read only property 'NaN' of object '#<Object>'"},
		{`Object.assign(Object.freeze({a: 1}), {a: 2});`, "Cannot assign to read only property 'a' of object '#<Object>'"},
		{`const r = /a/g; Object.defineProperty(r, 'lastIndex', {writable: false}); r.exec('a');`, "Cannot assign to read only property 'lastIndex' of object '[object RegExp]'"},
		{`Object.freeze(new Date(0)).x = 1;`, "Cannot add property x, object is not extensible"},
		{`Object.freeze(new Map()).x = 1;`, "Cannot add property x, object is not extensible"},
		{`Object.freeze(new Error('m')).x = 1;`, "Cannot add property x, object is not extensible"},
		{`(function () { Object.freeze(arguments).x = 1; })();`, "Cannot add property x, object is not extensible"},
		{`new Proxy({}, { set: () => false }).x = 1;`, "'set' on proxy: trap returned falsish for property 'x'"},
		{`Object.freeze(new Uint8Array(0)).x = 1;`, "Cannot add property x, object is not extensible"},
		{`const a = [1]; Object.defineProperty(a, 'length', {writable: false}); a[1] = 2;`, "Cannot assign to read only property 'length' of object '[object Array]'"},
		{`const a = [1]; Object.defineProperty(a, 'length', {writable: false}); a.length = 0;`, "Cannot assign to read only property 'length' of object '[object Array]'"},
		{`Object.defineProperty(String.prototype, 'gq', { get() { return 1; }, configurable: true }); 'abc'.gq = 2;`, "Cannot set property gq of [object String] which has only a getter"},
		{`Object.defineProperty(Number.prototype, 'rq', { value: 1, configurable: true }); (5).rq = 2;`, "Cannot assign to read only property 'rq' of number '5'"},
		{`const o = { get [Symbol('s')]() { return 1; } }; o[Object.getOwnPropertySymbols(o)[0]] = 2;`, "Cannot set property Symbol(s) of #<Object> which has only a getter"},
		{`const o = Object.preventExtensions({}); o[Symbol('q')] = 1;`, "Cannot add property Symbol(q), object is not extensible"},
		{`'abc'[Symbol('q')] = 1;`, "Cannot create property 'Symbol(q)' on string 'abc'"},
		{`(5).x = 1;`, "Cannot create property 'x' on number '5'"},
		{`true.x = 1;`, "Cannot create property 'x' on boolean 'true'"},
		{`(5n).x = 1;`, "Cannot create property 'x' on bigint '5'"},
		{`Symbol('a').x = 1;`, "Cannot create property 'x' on symbol 'Symbol(a)'"},
		{`const o = Object.create(new Proxy({}, { set: () => false })); o.x = 1;`, "'set' on proxy: trap returned falsish for property 'x'"},
		{`const o = Object.freeze(Object.create(null, { [Symbol.toStringTag]: { value: 'Module' } })); o.x = 1;`, "Cannot add property x, object is not extensible"},
		{`const f = () => {}; Object.defineProperty(f, 'q', {value: 1}); f.q = 2;`, "Cannot assign to read only property 'q' of function '() => {}'"},
		{`class A { static m() {} } Object.defineProperty(A, 'q', {value: 1}); A.q = 2;`, "Cannot assign to read only property 'q' of function 'class A { static m() {} }'"},
		{`const f = function g() {}.bind(null); Object.defineProperty(f, 'q', {value: 1}); f.q = 2;`, "Cannot assign to read only property 'q' of function 'function () { [native code] }'"},
		{`const a = []; Object.defineProperty(a, 'q', {value: 1}); a.q = 2;`, "Cannot assign to read only property 'q' of object '[object Array]'"},
		{`const a = new Uint8Array(2); Object.defineProperty(a, 'q', {value: 1}); a.q = 3;`, "Cannot assign to read only property 'q' of object '[object Uint8Array]'"},
		{`globalThis.Infinity = 3;`, "Cannot assign to read only property 'Infinity' of object '#<Object>'"},
		{`(function () { Object.defineProperty(arguments, 'length', {writable: false}); arguments.length = 3; })();`, "Cannot assign to read only property 'length' of object '#<Object>'"},
		{`Object.freeze([1]).push(2);`, "Cannot add property 1, object is not extensible"},
		{`Object.defineProperty(Object.preventExtensions({}), "x", {value: 1});`, "Cannot define property x, object is not extensible"},
		{`Object.defineProperty(Object.freeze({x: 1}), "x", {value: 2});`, "Cannot redefine property: x"},
		{`Object.defineProperty(Object.freeze({}), Symbol("s"), {value: 1});`, "Cannot define property Symbol(s), object is not extensible"},
		{`const s = Symbol("t"); Object.defineProperty(Object.freeze({[s]: 1}), s, {value: 2});`, "Cannot redefine property: Symbol(t)"},
		{`Object.defineProperties(Object.preventExtensions({}), {y: {value: 1}});`, "Cannot define property y, object is not extensible"},
		{`Object.defineProperties(Object.freeze({y: 1}), {y: {value: 2}});`, "Cannot redefine property: y"},
		{`Object.defineProperty(new Proxy({}, {defineProperty: () => false}), Symbol("q"), {value: 1});`, "'defineProperty' on proxy: trap returned falsish for property 'Symbol(q)'"},
		{`Object.defineProperties(new Proxy({}, {defineProperty: () => false}), {y: {value: 1}});`, "'defineProperty' on proxy: trap returned falsish for property 'y'"},
		{`Object.setPrototypeOf(Object.preventExtensions({}), {});`, "#<Object> is not extensible"},
		{`Object.setPrototypeOf(Object.prototype, {});`, "Immutable prototype object 'Object.prototype' cannot have their prototype set"},
		{`const a = {}; Object.setPrototypeOf(a, Object.create(a));`, "Cyclic __proto__ value"},
		{`Object.setPrototypeOf(new Proxy({}, {setPrototypeOf: () => false}), {});`, "'setPrototypeOf' on proxy: trap returned falsish for property 'undefined'"},
		{`Object.setPrototypeOf(Object.preventExtensions([]), {});`, "[object Array] is not extensible"},
		{`Object.setPrototypeOf(Object.preventExtensions(function f(){}), {});`, "function f(){} is not extensible"},
		{`Object.setPrototypeOf(Object.preventExtensions(Object.create(null)), {});`, "[object Object] is not extensible"},
		{`Object.prototype.__proto__ = {};`, "Immutable prototype object 'Object.prototype' cannot have their prototype set"},
		{`Object.preventExtensions({}).__proto__ = {};`, "#<Object> is not extensible"},
		{`const a = {}; a.__proto__ = Object.create(a);`, "Cyclic __proto__ value"},
		{`new Proxy({}, {setPrototypeOf: () => false}).__proto__ = {};`, "'setPrototypeOf' on proxy: trap returned falsish"},
		{`Object.freeze([1]).pop();`, "Cannot delete property '0' of [object Array]"},
		{`Object.freeze([1]).unshift(0);`, "Cannot add property 1, object is not extensible"},
		{`Object.freeze([1, 2]).splice(0, 1);`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`Object.freeze([1]).fill(0);`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`Object.freeze([2, 1]).sort();`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`Object.freeze([2, 1]).reverse();`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`Object.freeze([1, 2]).copyWithin(0, 1);`, "Cannot assign to read only property '0' of object '[object Array]'"},
		{`Error.captureStackTrace(Object.freeze({}));`, "Cannot define property stack, object is not extensible"},
		{`const o = {}; Object.defineProperty(o, 'stack', {value: 1}); Error.captureStackTrace(o);`, "Cannot redefine property: stack"},
		{`const o = {}; Object.defineProperty(o, 'stack', {get() { return 1; }}); Error.captureStackTrace(o);`, "Cannot redefine property: stack"},
		{`Error.captureStackTrace(Object.freeze(new Error('x')));`, "Cannot define property stack, object is not extensible"},
		{`Error.captureStackTrace(Object.preventExtensions(new Error('x')));`, "Cannot define property stack, object is not extensible"},
		{`const o = {}; Error.captureStackTrace(o); Error.captureStackTrace(Object.preventExtensions(o));`, "Cannot define property stack, object is not extensible"},
		{`const o = {}; Object.defineProperty(o, 'stack', {value: 1}); Error.captureStackTrace(Object.preventExtensions(o));`, "Cannot define property stack, object is not extensible"},
		{`Error.captureStackTrace(Object.freeze(function f() {}.bind(null)));`, "Cannot define property stack, object is not extensible"},
		{`Error.captureStackTrace(new Proxy({}, {defineProperty() { throw new Error('trap'); }}));`, "invalid_argument"},
		{`Error.captureStackTrace(new Proxy(function () {}, {}));`, "invalid_argument"},
		{`const r = Proxy.revocable({}, {}); r.revoke(); Error.captureStackTrace(r.proxy);`, "invalid_argument"},
		{`Iterator.prototype[Symbol.toStringTag] = 'x';`, "Cannot assign to read only property 'Symbol(Symbol.toStringTag)' of object '[object Object]'"},
		{`Iterator.prototype.constructor = 1;`, "Cannot assign to read only property 'constructor' of object '[object Object]'"},
		{`delete Object.freeze({a: 1}).a;`, "Cannot delete property 'a' of #<Object>"},
		{`delete Object.freeze([1])[0];`, "Cannot delete property '0' of [object Array]"},
		{`delete (function f() {}).prototype;`, "Cannot delete property 'prototype' of function f() {}"},
		{`delete 'abc'.length;`, "Cannot delete property 'length' of [object String]"},
		{`const s = Symbol('d'); delete Object.freeze({[s]: 1})[s];`, "Cannot delete property 'Symbol(d)' of #<Object>"},
		{`class B {} Object.defineProperty(B.prototype, 'x', {value: 1}); class A extends B { m() { super.x = 1; } } new A().m();`, "Cannot assign to read only property 'x' of object '#<A>'"},
		{`class B { get x() { return 1; } } class A extends B { m() { super.x = 1; } } new A().m();`, "Cannot set property x of #<B> which has only a getter"},
		{`class A { m() { super.y = 1; } } Object.freeze(new A()).m();`, "Cannot add property y, object is not extensible"},
		{`class A { m() { super.y = 1; } } const a = new A(); Object.defineProperty(a, 'y', {value: 1}); a.m();`, "Cannot assign to read only property 'y' of object '#<A>'"},
		{`const o = { m() { super.z = 1; } }; o.m.call(5);`, "Cannot assign to read only property 'z' of number '5'"},
		{`const a = Object.freeze([1, 2]); a.length = 0;`, "Cannot assign to read only property 'length' of object '[object Array]'"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, `'use strict'; var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`, tr.opts...)
			if want := "TypeError: " + c.want; got != want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, want)
			}
		}
	}
}

// A super property write is the super base's [[Set]] with this as the receiver: a read-only property
// on this's own prototype chain does not block it, and a setter found on the base runs on this. delete on a primitive coerces its key, and only a String refuses, for its length and indices.
func TestSuperSetAndPrimitiveDelete(t *testing.T) {
	cases := []struct{ src, want string }{
		{`'use strict'; class A { m() { super.x = 1; return this.x } } Object.defineProperty(A.prototype, 'x', {value: 5}); new A().m()`, "1"},
		{`class A { m() { super.x = 1; return this.x } } Object.defineProperty(A.prototype, 'x', {value: 5}); new A().m()`, "1"},
		{`var o = { m() { super.z = 1; return typeof this } }; o.m.call(5)`, "object"},
		{`var seen; var p = { set z(v) { seen = typeof this + v } }; var o = { __proto__: p, m() { 'use strict'; super.z = 2; return seen } }; o.m.call(5)`, "object2"},
		{`var n = 0; delete (5)[{ toString() { n++; return 'x' } }]; n`, "1"},
		{`delete 'abc'.length`, "false"},
		{`delete 'abc'[1]`, "false"},
		{`delete 'abc'[3]`, "true"},
		{`delete 'abc'.x`, "true"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, `var r; try { r = String((0, eval)(`+strconv.Quote(c.src)+`)) } catch (e) { r = e.constructor.name + ": " + e.message } r`, tr.opts...)
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}

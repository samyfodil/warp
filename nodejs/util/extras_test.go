package util_test

import (
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/require"
	_ "github.com/samyfodil/warp/nodejs/util"
)

// inherits, promisify, callbackify, deprecate and types, checked against Node's behavior.
func TestUtilExtras(t *testing.T) {
	vm, err := js.New(js.WithHost(hostos.Real()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := process.Enable(vm); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.RunString(`
	const util = require("node:util");
	function eq(a, b, m) { if (a !== b) throw new Error(m + ": got " + a + ", want " + b); }

	function Animal(n) { this.n = n; }
	Animal.prototype.speak = function () { return this.n + " speaks"; };
	function Dog(n) { Animal.call(this, n); }
	util.inherits(Dog, Animal);
	eq(new Dog("rex").speak(), "rex speaks", "inherits: method");
	eq(Dog.super_, Animal, "inherits: super_");
	eq(new Dog("x") instanceof Animal, true, "inherits: instanceof");

	var results = [];
	util.promisify(function (a, b, cb) { cb(null, a + b); })(1, 2).then((v) => results.push("ok:" + v));
	util.promisify(function (cb) { cb(new Error("bad")); })().catch((e) => results.push("err:" + e.message));
	function custom() {}
	custom[util.promisify.custom] = () => Promise.resolve("custom");
	eq(util.promisify(custom), custom[util.promisify.custom], "promisify.custom");
	util.callbackify(async (x) => x * 2)(21, (err, v) => results.push("cb:" + err + ":" + v));
	util.callbackify(async () => { throw new Error("no"); })((err) => results.push("cberr:" + err.message));

	eq(util.deprecate(function (a) { return a + 1; }, "old api")(1), 2, "deprecate calls through");

	const ty = util.types;
	eq(ty.isDate(new Date()), true, "isDate");
	eq(ty.isDate({}), false, "isDate({})");
	eq(ty.isRegExp(/x/), true, "isRegExp");
	eq(ty.isRegExp({ [Symbol.toStringTag]: "RegExp" }), false, "isRegExp is a brand check");
	eq(ty.isRegExp(RegExp.prototype), false, "isRegExp(RegExp.prototype)");
	eq(ty.isMap(new Map()), true, "isMap");
	eq(ty.isMap(new Set()), false, "isMap(Set)");
	eq(ty.isSet(new Set()), true, "isSet");
	eq(ty.isWeakMap(new WeakMap()), true, "isWeakMap");
	eq(ty.isWeakSet(new WeakSet()), true, "isWeakSet");
	eq(ty.isTypedArray(new Float64Array(1)), true, "isTypedArray");
	eq(ty.isTypedArray(new DataView(new ArrayBuffer(1))), false, "isTypedArray(DataView)");
	eq(ty.isUint8Array(new Uint8Array(1)), true, "isUint8Array");
	eq(ty.isUint8Array(new Int8Array(1)), false, "isUint8Array(Int8Array)");
	eq(ty.isDataView(new DataView(new ArrayBuffer(1))), true, "isDataView");
	eq(ty.isArrayBuffer(new ArrayBuffer(1)), true, "isArrayBuffer");
	eq(ty.isAnyArrayBuffer(new ArrayBuffer(1)), true, "isAnyArrayBuffer");
	eq(ty.isArrayBufferView(new Uint8Array(1)), true, "isArrayBufferView");
	eq(ty.isPromise(Promise.resolve()), true, "isPromise");
	eq(ty.isNativeError(new TypeError("x")), true, "isNativeError");
	eq(ty.isNativeError({ name: "Error", message: "" }), false, "isNativeError({})");
	eq(ty.isGeneratorFunction(function* () {}), true, "isGeneratorFunction");
	eq(ty.isGeneratorFunction(function () {}), false, "isGeneratorFunction(plain)");
	eq(ty.isAsyncFunction(async () => {}), true, "isAsyncFunction");
	eq(ty.isBoxedPrimitive(new Number(1)), true, "isBoxedPrimitive");
	eq(ty.isBoxedPrimitive(1), false, "isBoxedPrimitive(1)");
	eq(ty.isStringObject(new String("s")), true, "isStringObject");
	`); err != nil {
		t.Fatal(err)
	}
	v, err := vm.RunString(`results.sort().join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "cb:null:42,cberr:no,err:bad,ok:3"; v.String() != want {
		t.Fatalf("async results: got %q, want %q", v.String(), want)
	}
}

package runtime

import "testing"

// TestStringExoticIndexDefine covers [[DefineOwnProperty]] on a String exotic object's indexed own
// property. StringGetOwnProperty reports each in-range index as { [[Writable]]: false, [[Enumerable]]:
// true, [[Configurable]]: false }, but it lives in [[StringData]] and never in the entry chain, so
// ValidateAndApplyPropertyDescriptor's reject rules must run against it and a compatible redefine
// must not append a duplicate ordinary entry.
func TestStringExoticIndexDefine(t *testing.T) {
	got := runWithBuiltins(t, `var s = new String("str");
		function t(f) { try { f(); return "ok"; } catch (e) { return e.constructor.name; } }
		var out = [
			"same:"      + t(function(){ Object.defineProperty(s, "0", {value: "s"}); }),
			"diff:"      + t(function(){ Object.defineProperty(s, "0", {value: "x"}); }),
			"conf:"      + t(function(){ Object.defineProperty(s, "0", {configurable: true}); }),
			"nonenum:"   + t(function(){ Object.defineProperty(s, "0", {enumerable: false}); }),
			"accessor:"  + t(function(){ Object.defineProperty(s, "0", {get: function(){ return 1; }}); }),
			"writable:"  + t(function(){ Object.defineProperty(s, "0", {writable: true}); }),
			"pastEnd:"   + t(function(){ Object.defineProperty(s, "9", {value: 9}); }),
			"reflectDiff:" + Reflect.defineProperty(s, "1", {value: "z"}),
			"names=" + Object.getOwnPropertyNames(s).join("+"),
			"pie=" + Object.prototype.propertyIsEnumerable.call(s, "0"),
			"chars=" + s[0] + s[1] + s[2] + "," + s[9],
		].join(",");`, "out")
	want := "same:ok,diff:TypeError,conf:TypeError,nonenum:TypeError,accessor:TypeError," +
		"writable:TypeError,pastEnd:ok,reflectDiff:false,names=0+1+2+9+length,pie=true,chars=str,9"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

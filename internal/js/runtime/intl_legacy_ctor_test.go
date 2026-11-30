package runtime

import "testing"

// ECMA-402's normative-optional legacy constructor mode: calling Intl.NumberFormat /
// Intl.DateTimeFormat WITHOUT new, on a this that already inherits from them, must hide the new
// formatter on this under %Intl%.[[FallbackSymbol]] and return this; the format getter and
// resolvedOptions unwrap back through that symbol.
func TestIntlLegacyConstructedSymbol(t *testing.T) {
	cases := []struct{ src, want string }{
		// Calling on an instance returns the SAME object, carrying the symbol.
		{`(function(){var o=Object.create(Intl.NumberFormat.prototype);return String(Intl.NumberFormat.call(o)===o)})()`, "true"},
		{`(function(){var o=Object.create(Intl.DateTimeFormat.prototype);return String(Intl.DateTimeFormat.call(o)===o)})()`, "true"},
		{`(function(){var o=Intl.NumberFormat.call(Object.create(Intl.NumberFormat.prototype));
		   return Object.getOwnPropertySymbols(o).map(s=>s.description).join("|")})()`, "IntlLegacyConstructedSymbol"},
		// The property is non-writable, non-enumerable, non-configurable, and holds a real formatter.
		{`(function(){var o=Intl.NumberFormat.call(Object.create(Intl.NumberFormat.prototype));
		   var s=Object.getOwnPropertySymbols(o)[0];var d=Object.getOwnPropertyDescriptor(o,s);
		   return [d.writable,d.enumerable,d.configurable,d.value instanceof Intl.NumberFormat].join(",")})()`,
			"false,false,false,true"},
		// The unwrap makes the inherited members work on the wrapper.
		{`(function(){var o=Intl.NumberFormat.call(Object.create(Intl.NumberFormat.prototype));
		   return o.resolvedOptions().locale})()`, "en-US"},
		{`(function(){var o=Intl.NumberFormat.call(Object.create(Intl.NumberFormat.prototype));
		   return o.format(1234)})()`, "1,234"},
		{`(function(){var o=Intl.DateTimeFormat.call(Object.create(Intl.DateTimeFormat.prototype));
		   return typeof o.resolvedOptions().locale})()`, "string"},
		// The unwrap is a [[Get]], so a Proxy in the way sees the symbol come through its trap.
		{`(function(){var o=Intl.DateTimeFormat.call(new Intl.DateTimeFormat());var seen=null;
		   var p=new Proxy(o,{get(t,k){seen=k;return t[k]}});
		   Intl.DateTimeFormat.prototype.resolvedOptions.call(p);
		   return typeof seen + ":" + seen.description})()`, "symbol:IntlLegacyConstructedSymbol"},
		// `new` never chains, and a this that is not an instance never chains either.
		{`String(Object.getOwnPropertySymbols(new Intl.NumberFormat()).length)`, "0"},
		{`String(Object.getOwnPropertySymbols(Intl.NumberFormat.call({})).length)`, "0"},
		{`(function(){var r=Intl.NumberFormat.call({});return String(r instanceof Intl.NumberFormat)})()`, "true"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s\n = %q, want %q", c.src, got, c.want)
		}
	}
}

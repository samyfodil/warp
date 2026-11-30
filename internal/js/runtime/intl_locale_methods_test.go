package runtime

import "testing"

// The legacy locale-sensitive methods are specified as thin wrappers over the Intl constructors:
// Number/BigInt.prototype.toLocaleString over %NumberFormat%, String.prototype.localeCompare over
// %Collator%.
func TestLocaleSensitiveMethodsDelegateToIntl(t *testing.T) {
	cases := []struct{ src, want string }{
		{`(88776655).toLocaleString("en-US")`, "88,776,655"},
		{`(88776655).toLocaleString("en-US",{maximumSignificantDigits:4})`, "88,780,000"},
		// The BigInt reaches the formatter exact: a float64 would print …409,920.
		{`(90071992547409910n).toLocaleString("en-US")`, "90,071,992,547,409,910"},
		{`(0n).toLocaleString("en-US")`, "0"},
		// localeCompare must ToString its argument with the user's toString, like the spec's ToString.
		{`"good bye".localeCompare({toString(){return "good bye"}}) + ""`, "0"},
		{`"5".localeCompare(5) + ""`, "0"},
		{`String(["x"].toLocaleString())`, "x"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	// They must also throw exactly what the Intl constructor throws — locales null is ToObject(null).
	throws := []string{
		`(function(){try{(1).toLocaleString(null)}catch(e){return e.constructor.name}return "none"})()`,
		`(function(){try{(1n).toLocaleString(null)}catch(e){return e.constructor.name}return "none"})()`,
		`(function(){try{"a".localeCompare("b",null)}catch(e){return e.constructor.name}return "none"})()`,
		`(function(){try{(1).toLocaleString(["i"])}catch(e){return e.constructor.name}return "none"})()`,
	}
	want := []string{"TypeError", "TypeError", "TypeError", "RangeError"}
	for i, src := range throws {
		if got := evalString(t, src); got != want[i] {
			t.Errorf("%s = %q, want %q", src, got, want[i])
		}
	}
	// Array.prototype.toLocaleString invokes each element's with EXACTLY « locales, options ».
	got := evalString(t, `[{toLocaleString(...a){return a.length + ":" + String(a[0]) + "," + String(a[1])}}].toLocaleString()`)
	if got != "2:undefined,undefined" {
		t.Errorf("element toLocaleString args = %q, want %q", got, "2:undefined,undefined")
	}
	got = evalString(t, `[{toLocaleString(...a){return a.length + ""}}].toLocaleString("en","x","y")`)
	if got != "2" {
		t.Errorf("element toLocaleString arg count with extras = %q, want 2", got)
	}
}

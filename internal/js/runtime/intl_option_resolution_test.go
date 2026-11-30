package runtime

import (
	"strings"
	"testing"
)

// The bound function a format/compare getter hands back is a built-in FUNCTION, not a constructor:
// no [[Construct]], no own "prototype", and its own properties are created in CreateBuiltinFunction's
// order — "length" then "name".
func TestIntlBoundFunctionIsNotAConstructor(t *testing.T) {
	for _, expr := range []string{
		`new Intl.Collator().compare`,
		`new Intl.DateTimeFormat().format`,
		`new Intl.NumberFormat().format`,
	} {
		src := `(function(){var f=` + expr + `;` +
			`var ctor="no";try{new f()}catch(e){ctor=e instanceof TypeError?"no":"yes"}if(Reflect.construct){try{Reflect.construct(function(){},[],f);ctor="yes"}catch(e){}}` +
			`return ctor+"/"+f.hasOwnProperty("prototype")+"/"+Object.getOwnPropertyNames(f).join(",")})()`
		if got := evalString(t, src); got != "no/false/length,name" {
			t.Errorf("%s => %q, want %q", expr, got, "no/false/length,name")
		}
	}
}

// Intl.NumberFormat and Intl.DateTimeFormat take their options through CoerceOptionsToObject, which
// BOXES a primitive (an options bag of 42 is a Number wrapper with no own option properties, i.e. the
// defaults) instead of rejecting it. Only undefined (skipped) and null (ToObject throws) are special.
func TestNumberAndDateTimeFormatCoerceOptionsToObject(t *testing.T) {
	for _, ctor := range []string{"NumberFormat", "DateTimeFormat"} {
		for _, prim := range []string{`true`, `42`, `"foo"`, `Symbol()`} {
			src := `(function(){var a=JSON.stringify(new Intl.` + ctor + `(["en-US"],` + prim + `).resolvedOptions());` +
				`var b=JSON.stringify(new Intl.` + ctor + `(["en-US"],Object(` + prim + `)).resolvedOptions());` +
				`return String(a===b)})()`
			if got := evalString(t, src); got != "true" {
				t.Errorf("Intl.%s options %s: boxed and primitive disagree", ctor, prim)
			}
		}
		src := `(function(){try{new Intl.` + ctor + `(["en-US"],null)}catch(e){return e.constructor.name}return "none"})()`
		if got := evalString(t, src); got != "TypeError" {
			t.Errorf("Intl.%s options null = %q, want TypeError", ctor, got)
		}
	}
}

// SetNumberFormatUnitOptions raises the "style is currency but no currency was given" TypeError at
// step 7 — BEFORE "unit" is read at step 10. So a bad unit alongside a currency-less currency style
// never gets to produce its RangeError.
func TestNumberFormatUnitOptionOrder(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.NumberFormat([], {style:"currency", unit:"test"})`, "TypeError"},
		{`new Intl.NumberFormat([], {style:"currency", unit:"test", currency:"USD"})`, "RangeError"},
		{`new Intl.NumberFormat([], {style:"unit", currency:"test"})`, "RangeError"},
		{`new Intl.NumberFormat([], {style:"unit"})`, "TypeError"},
		{`new Intl.NumberFormat([], {style:"decimal", unit:"test"})`, "RangeError"},
	}
	for _, c := range cases {
		src := `(function(){try{` + c.src + `}catch(e){return e.constructor.name}return "none"})()`
		if got := evalString(t, src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// SetNumberFormatDigitOptions: an unset fraction-digit bound is derived FROM the one that was given,
// never taken from the default in a way that can contradict it. And a currency's own digit count is
// the default only in "standard" notation.
func TestNumberFormatDigitOptionDefaults(t *testing.T) {
	ro := func(opts string) string {
		return `(function(){var o=new Intl.NumberFormat("en",` + opts + `).resolvedOptions();` +
			`return [o.minimumFractionDigits,o.maximumFractionDigits,o.minimumSignificantDigits,o.maximumSignificantDigits,o.roundingPriority].join("/")})()`
	}
	cases := []struct{ opts, want string }{
		// KWD has 3 fraction digits; capping the maximum at 1 pulls the minimum DOWN to 1 rather
		// than leaving 3 > 1 and throwing.
		{`{style:"currency",currency:"KWD",maximumFractionDigits:1}`, "1/1///auto"},
		{`{style:"currency",currency:"USD",maximumFractionDigits:1}`, "1/1///auto"},
		{`{style:"currency",currency:"KWD",maximumFractionDigits:2}`, "2/2///auto"},
		// …and a maximum ABOVE the currency's own digits keeps that as the minimum.
		{`{style:"currency",currency:"KWD",maximumFractionDigits:5}`, "3/5///auto"},
		// …and an unset MAXIMUM is widened by the minimum that was given.
		{`{maximumFractionDigits:undefined,minimumFractionDigits:5}`, "5/5///auto"},
		{`{style:"currency",currency:"USD"}`, "2/2///auto"},
		// A currency's digits do not survive a notation that reshapes the number.
		{`{style:"currency",currency:"KWD",notation:"scientific"}`, "0/3///auto"},
		{`{style:"currency",currency:"JPY",notation:"engineering"}`, "0/3///auto"},
		// compact with NO digit options at all rounds to 2 significant digits instead.
		{`{style:"currency",currency:"KWD",notation:"compact"}`, "0/0/1/2/morePrecision"},
		{`{notation:"compact"}`, "0/0/1/2/morePrecision"},
		// …but any digit option at all takes it back off that path.
		{`{notation:"compact",minimumFractionDigits:1}`, "1/3///auto"},
	}
	for _, c := range cases {
		if got := evalString(t, ro(c.opts)); got != c.want {
			t.Errorf("NumberFormat(%s) digits = %q, want %q", c.opts, got, c.want)
		}
	}
	// Two fraction bounds that were BOTH given and are out of order is still a RangeError.
	src := `(function(){try{new Intl.NumberFormat("en",{minimumFractionDigits:3,maximumFractionDigits:1})}catch(e){return e.constructor.name}return "none"})()`
	if got := evalString(t, src); got != "RangeError" {
		t.Errorf("mnfd > mxfd = %q, want RangeError", got)
	}
}

// %TypedArray%.prototype.toLocaleString formats each element with the caller's « locales, options »,
// exactly like Array.prototype.toLocaleString — .
func TestTypedArrayToLocaleStringForwardsLocalesAndOptions(t *testing.T) {
	src := `(function(){var l="th-u-nu-thai",o={minimumFractionDigits:3};` +
		`return String(new Float64Array([0]).toLocaleString(l,o)===(0).toLocaleString(l,o))})()`
	if got := evalString(t, src); got != "true" {
		t.Errorf("TypedArray toLocaleString ignored locales/options")
	}
	// « locales, options » is exactly TWO arguments, even when the caller passed none or extras.
	if got := evalString(t, `new Int8Array(1).toLocaleString()`); got == "" {
		t.Errorf("unexpected empty result")
	}
	got := evalString(t, `(function(){var seen;Number.prototype.toLocaleString=function(...a){seen=a.length+":"+String(a[0])+","+String(a[1])};`+
		`new Int8Array(1).toLocaleString();return seen})()`)
	if got != "2:undefined,undefined" {
		t.Errorf("element toLocaleString args = %q, want %q", got, "2:undefined,undefined")
	}
}

// Date.prototype.toLocale{,Date,Time}String are ECMA-402 wrappers over Intl.DateTimeFormat, so they
// agree with it exactly — including which components each one defaults to and which errors it throws.
func TestDateToLocaleStringDelegatesToDateTimeFormat(t *testing.T) {
	cases := []struct{ method, dtfOptions string }{
		{"toLocaleString", `{year:"numeric",month:"numeric",day:"numeric",hour:"numeric",minute:"numeric",second:"numeric"}`},
		{"toLocaleDateString", `{year:"numeric",month:"numeric",day:"numeric"}`},
		{"toLocaleTimeString", `{hour:"numeric",minute:"numeric",second:"numeric"}`},
	}
	for _, c := range cases {
		src := `(function(){var d=new Date(Date.parse("1989-11-09T17:57:00Z"));` +
			`return String(d.` + c.method + `("en-US")===new Intl.DateTimeFormat("en-US",` + c.dtfOptions + `).format(d))})()`
		if got := evalString(t, src); got != "true" {
			t.Errorf("Date.prototype.%s does not match DateTimeFormat with %s", c.method, c.dtfOptions)
		}
	}
	// An explicitly requested component suppresses the defaults of the SAME kind only: hour+minute must
	// NOT pull in the second default.
	//
	// en-US resolves to h12 ("5:57 PM"); asserted by substring because CLDR >= 42 separates the
	// meridiem with U+202F. timeZone is explicit because [[TimeZone]] defaults to
	// SystemTimeZoneIdentifier() (CreateDateTimeFormat step 29), so the host zone would leak in.
	src := `new Date(Date.parse("1989-11-09T17:57:00Z")).toLocaleTimeString("en-US",{timeZone:"UTC",hour:"numeric",minute:"numeric"})`
	if got := evalString(t, src); !strings.Contains(got, "5:57") || !strings.Contains(got, "PM") || strings.Contains(got, ":00") {
		t.Errorf("toLocaleTimeString with hour+minute = %q, want h12 5:57 with a meridiem and no defaulted second", got)
	}
	// It throws exactly what Intl.DateTimeFormat throws.
	for _, bad := range []string{`null`, `[NaN]`, `["i"]`, `["de_DE"]`} {
		want := evalString(t, `(function(){try{new Intl.DateTimeFormat(`+bad+`)}catch(e){return e.constructor.name}return "none"})()`)
		for _, m := range []string{"toLocaleString", "toLocaleDateString", "toLocaleTimeString"} {
			src := `(function(){try{new Date().` + m + `(` + bad + `)}catch(e){return e.constructor.name}return "none"})()`
			if got := evalString(t, src); got != want {
				t.Errorf("Date.prototype.%s(%s) threw %q, DateTimeFormat threw %q", m, bad, got, want)
			}
		}
	}
	// An invalid date never reaches the formatter.
	if got := evalString(t, `new Date(NaN).toLocaleString("en")`); got != "Invalid Date" {
		t.Errorf("new Date(NaN).toLocaleString() = %q, want %q", got, "Invalid Date")
	}
}

// An OFFSET time-zone identifier is a sign, an hour 00-23 and an optional minute 00-59. The ranges
// are part of the grammar: "+24" names no offset, so it is as invalid as "+3".
func TestOffsetTimeZoneIdentifierRanges(t *testing.T) {
	valid := []string{"+00", "-00", "+23", "-23", "+05:30", "-0530", "+2359", "-23:59"}
	for _, tz := range valid {
		src := `(function(){try{return new Intl.DateTimeFormat(undefined,{timeZone:"` + tz + `"}).resolvedOptions().timeZone}catch(e){return "THREW "+e.constructor.name}})()`
		if got := evalString(t, src); got[:1] != "+" && got[:1] != "-" {
			t.Errorf("timeZone %q = %q, want an accepted offset", tz, got)
		}
	}
	invalid := []string{"+3", "+24", "+23:0", "+130", "+13234", "+135678", "-7", "-10.50", "-10,50",
		"-24", "-014", "-210", "-2400", "-1:10", "-21:0", "+0:003", "+15:59:00", "+15:59.50",
		"+15:59,50", "+222700", "-02:3200", "-170100", "-22230", "+00:60", "+0060"}
	for _, tz := range invalid {
		src := `(function(){try{new Intl.DateTimeFormat(undefined,{timeZone:"` + tz + `"})}catch(e){return e.constructor.name}return "none"})()`
		if got := evalString(t, src); got != "RangeError" {
			t.Errorf("timeZone %q = %q, want RangeError", tz, got)
		}
	}
}

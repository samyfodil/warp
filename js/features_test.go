package js

import (
	"strings"
	"testing"
)

const allFeatures = FeatureTemporal | FeatureShadowRealm | FeatureExplicitResourceManagement | FeatureFloat16Array |
	FeatureErrorIsError | FeatureAtomicsPause | FeatureIteratorSequencing | FeatureJointIteration | FeatureMathSumPrecise |
	FeaturePromiseAllKeyed | FeatureRegExpEscape | FeatureUint8ArrayBase64 | FeatureImmutableArrayBuffer | FeatureUpsert |
	FeatureIntlLocaleInfoFunctions | FeatureIntlLocaleVariants | FeatureErrorStackAccessor | FeatureStdMathPow |
	FeatureSourcePhaseImports | FeatureImportDefer

// Without the std pow, Math.pow and ** are V8's own (node 23's 2 ** 33.5, an ulp from glibc's), on
// either tier and in every form, a constant ** among them; with it they are glibc's.
func TestStdMathPow(t *testing.T) {
	const probe = `(() => { const two = 2; let loop = 0; for (let i = 0; i < 3000; i++) loop = Math.pow(two, 33.5) + two ** 33.5;
		let x = 2; x **= 33.5;
		return [Math.pow(2, 33.5), 2 ** 33.5, two ** 33.5, x, loop / 2, Math.pow(0.5, 1023.7), 2 ** 0.5, (-8) ** (1 / 3)].join(); })()`
	for _, c := range []struct {
		opts []Option
		want string
	}{
		{nil, "12148001999.9042,12148001999.9042,12148001999.9042,12148001999.9042,12148001999.9042,6.84846812545218e-309,1.4142135623730951,NaN"},
		{[]Option{WithoutFeatures(FeatureStdMathPow)}, "12148001999.904198,12148001999.904198,12148001999.904198,12148001999.904198,12148001999.904198,6.848468125452176e-309,1.4142135623730951,NaN"},
	} {
		for _, interp := range []bool{false, true} {
			opts := c.opts
			if interp {
				opts = append(opts[:len(opts):len(opts)], WithInterpreterOnly())
			}
			if got := must(t)(newRT(t, opts...).RunString(probe)).String(); got != c.want {
				t.Errorf("%d options, interpreter %v:\n got %s\nwant %s", len(c.opts), interp, got, c.want)
			}
		}
	}
}

// probe lists, in one string, whether each feature's builtins are there.
const featureProbe = `[typeof Temporal, typeof Date.prototype.toTemporalInstant, typeof ShadowRealm, typeof DisposableStack,
	typeof AsyncDisposableStack, typeof SuppressedError, typeof Iterator.prototype[Symbol.dispose],
	typeof Object.getPrototypeOf(Object.getPrototypeOf(async function* () {}).prototype)[Symbol.asyncDispose],
	typeof Float16Array, typeof Math.f16round, typeof DataView.prototype.getFloat16, typeof Error.isError,
	typeof Atomics.pause, typeof Iterator.concat, typeof Iterator.zip, typeof Math.sumPrecise, typeof Promise.allKeyed,
	typeof RegExp.escape, typeof Uint8Array.fromBase64, typeof Uint8Array.prototype.toHex,
	typeof ArrayBuffer.prototype.transferToImmutable, typeof Map.prototype.getOrInsert, typeof WeakMap.prototype.getOrInsert,
	typeof Intl.Locale.prototype.getCalendars, "variants" in Intl.Locale.prototype,
	typeof Object.getOwnPropertyDescriptor(Intl.Locale.prototype, "calendars")].join()`

// A Runtime without features has none of their builtins, in its own realm and in a context it makes,
// and none of their syntax; one with them has all of them; the two never share a parse.
func TestWithoutFeatures(t *testing.T) {
	full := newRT(t)
	old := newRT(t, WithoutFeatures(allFeatures))
	if got, want := must(t)(full.RunString(featureProbe)).String(), "object,"+strings.Repeat("function,", 23)+"true,undefined"; got != want {
		t.Errorf("full:\n got %s\nwant %s", got, want)
	}
	want := strings.TrimSuffix(strings.Repeat("undefined,", 24), ",") + ",false,object"
	if got := must(t)(old.RunString(featureProbe)).String(); got != want {
		t.Errorf("without:\n got %s\nwant %s", got, want)
	}
	ctx := must(t)(old.NewContext(nil))
	if got := must(t)(old.RunScriptInContext(ctx, "c.js", featureProbe, Value{})).String(); got != want {
		t.Errorf("context:\n got %s", got)
	}
	if got := must(t)(old.RunString(`const l = new Intl.Locale("en-US"); const d = Object.getOwnPropertyDescriptor(Intl.Locale.prototype, "calendars");
		[JSON.stringify(l.calendars), JSON.stringify(l.hourCycles), d.get.name, d.enumerable, d.configurable, d.set].join()`)).String(); got != `["gregory"],["h12"],get calendars,false,true,` {
		t.Errorf("locale getters: %s", got)
	}
	using := "{ using x = null; }"
	if _, err := full.RunString(using); err != nil {
		t.Errorf("full: %v", err)
	}
	for _, src := range []string{using, `eval("{ using x = null; }")`, `new Function("{ using x = null; }")`,
		`(async () => { await using y = null; })`, `for (using z of []) {}`} {
		if _, err := old.RunString(src); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("without: %s: %v", src, err)
		}
	}
	if _, err := old.NewSourceModule("m.mjs", using); err == nil {
		t.Error("without: a module with using compiled")
	}
	if err := old.CheckSyntax(using, false); err == nil {
		t.Error("without: CheckSyntax accepted using")
	}
	if err := CheckSyntax(using, false); err != nil {
		t.Errorf("CheckSyntax: %v", err)
	}
	if got := must(t)(old.RunString(`var using = 1; using + 1`)).String(); got != "2" {
		t.Errorf("using as a name: %s", got)
	}
	for _, c := range []struct {
		src, err string
		module   bool
	}{
		{src: `import.source("x")`, err: "Unexpected identifier 'source'"},
		{src: `import.defer("x")`, err: "Unexpected identifier 'defer'"},
		{src: `import source x from "y"`, err: "Unexpected identifier 'x'", module: true},
		{src: `import defer * as x from "y"`, err: "Unexpected token '*'", module: true},
	} {
		if err := full.CheckSyntax(c.src, c.module); err != nil {
			t.Errorf("full: %s: %v", c.src, err)
		}
		if err := old.CheckSyntax(c.src, c.module); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("without: %s: %v, want %s", c.src, err, c.err)
		}
	}
	if err := old.CheckSyntax(`import source from "y"; import defer from "z"`, true); err != nil {
		t.Errorf("without: source and defer as names: %v", err)
	}
	const stackProbe = `(() => { const e = new Error("x", { cause: 1 }); const d = Object.getOwnPropertyDescriptor(e, "stack");
		const o = {}; Error.captureStackTrace(o);
		return [Reflect.ownKeys(e).join(), "stack" in Error.prototype, d && d.get.name === "", d && d.get === Object.getOwnPropertyDescriptor(o, "stack").get,
		 e.stack.split("\n")[0], (e.stack = "s", e.stack), typeof Object.create(new TypeError("p")).stack].join("|"); })()`
	if got := must(t)(old.RunString(stackProbe)).String(); got != "stack,message,cause|false|true|true|Error: x|s|string" {
		t.Errorf("without the stack accessor: %s", got)
	}
	if got := must(t)(full.RunString(stackProbe)).String(); !strings.HasPrefix(got, "message,cause|true|") {
		t.Errorf("with the stack accessor: %s", got)
	}
}

// The features V8 12.9 ships, each of which a flag turns off: without them their builtins are gone,
// their syntax is V8's syntax error, in a literal and in the RegExp constructor, and a RegExp made
// after they went off is checked without them though the same pattern passed before.
func TestWithoutShippedFeatures(t *testing.T) {
	const shipped = FeatureIteratorHelpers | FeatureSetMethods | FeaturePromiseTry | FeatureIntlDurationFormat |
		FeatureImportAttributes | FeatureRegExpModifiers | FeatureRegExpDuplicateNamedGroups
	const probe = `(() => { const ip = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
		return [typeof Iterator, ...["map", "filter", "take", "drop", "flatMap", "reduce", "toArray", "forEach", "some", "every",
		"find", "constructor"].map(k => Object.hasOwn(ip, k)), Object.hasOwn(ip, Symbol.toStringTag),
		...["union", "intersection", "difference", "symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom"].map(k =>
		Object.hasOwn(Set.prototype, k)), typeof Promise.try, typeof Intl.DurationFormat, typeof ip[Symbol.iterator]].join(); })()`
	full, old := newRT(t), newRT(t, WithoutFeatures(shipped))
	if got, want := must(t)(full.RunString(probe)).String(), "function,"+strings.Repeat("true,", 20)+"function,function,function"; got != want {
		t.Errorf("full:\n got %s\nwant %s", got, want)
	}
	if got, want := must(t)(old.RunString(probe)).String(), "undefined,"+strings.Repeat("false,", 20)+"undefined,undefined,function"; got != want {
		t.Errorf("without:\n got %s\nwant %s", got, want)
	}
	for _, c := range []struct {
		src, err string
		module   bool
	}{
		{src: `/(?i:a)/`, err: "Invalid regular expression: /(?i:a)/: Invalid group"},
		{src: `/(?-s:a)/`, err: "Invalid regular expression: /(?-s:a)/: Invalid group"},
		{src: `/(?<n>a)|(?<n>b)/`, err: "Invalid regular expression: /(?<n>a)|(?<n>b)/: Duplicate capture group name"},
		{src: `import("x", {})`, err: "Unexpected token ','"},
		{src: `import a from "./a.json" with { type: "json" }`, err: "Unexpected token 'with'", module: true},
		{src: `export * from "./a.json" with { type: "json" }`, err: "Unexpected token 'with'", module: true},
	} {
		if err := full.CheckSyntax(c.src, c.module); err != nil {
			t.Errorf("full: %s: %v", c.src, err)
		}
		if err := old.CheckSyntax(c.src, c.module); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("without: %s: %v, want %s", c.src, err, c.err)
		}
	}
	if got := must(t)(old.RunString(`/(?<n>a)|(?<m>b)/.exec("b").groups.m`)).String(); got != "b" {
		t.Errorf("distinct names: %s", got)
	}
	ctor := `(() => { try { return new RegExp("(?i:a)|(?<n>b)|(?<n>c)").source; } catch (e) { return String(e); } })()`
	if got := must(t)(full.RunString(ctor)).String(); got != "(?i:a)|(?<n>b)|(?<n>c)" {
		t.Errorf("full: RegExp: %s", got)
	}
	full.SetWithoutFeatures(FeatureRegExpModifiers)
	if got := must(t)(full.RunString(ctor)).String(); got != "SyntaxError: Invalid regular expression: /(?i:a)|(?<n>b)|(?<n>c)/: Invalid group" {
		t.Errorf("after modifiers went off: RegExp: %s", got)
	}
	full.SetWithoutFeatures(FeatureRegExpDuplicateNamedGroups)
	if got := must(t)(full.RunString(ctor)).String(); got != "SyntaxError: Invalid regular expression: /(?i:a)|(?<n>b)|(?<n>c)/: Duplicate capture group name" {
		t.Errorf("after duplicate names went off: RegExp: %s", got)
	}
}

// TestStackTraceLimit: WithStackTraceLimit is the Error.stackTraceLimit of the main realm and of a
// context, and the frames an Error captures; without it V8's 10.
func TestStackTraceLimit(t *testing.T) {
	const probe = `function f(n) { return n ? f(n - 1) : new Error().stack.split("\n").length - 1 }
		[Error.stackTraceLimit, f(20)].join()`
	if got := must(t)(newRT(t).RunString(probe)).String(); got != "10,10" {
		t.Errorf("default: %s", got)
	}
	r := newRT(t, WithStackTraceLimit(3))
	if got := must(t)(r.RunString(probe)).String(); got != "3,3" {
		t.Errorf("3: %s", got)
	}
	ctx := must(t)(r.NewContext(nil))
	if got := must(t)(r.RunScriptInContext(ctx, "c.js", probe, Value{})).String(); got != "3,3" {
		t.Errorf("context: %s", got)
	}
}

package js

import (
	"strings"
	"testing"
)

const allFeatures = FeatureTemporal | FeatureShadowRealm | FeatureExplicitResourceManagement | FeatureFloat16Array |
	FeatureErrorIsError | FeatureAtomicsPause | FeatureIteratorSequencing | FeatureJointIteration | FeatureMathSumPrecise |
	FeaturePromiseAllKeyed | FeatureRegExpEscape | FeatureUint8ArrayBase64 | FeatureImmutableArrayBuffer | FeatureUpsert |
	FeatureIntlLocaleInfoFunctions | FeatureIntlLocaleVariants | FeatureErrorStackAccessor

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

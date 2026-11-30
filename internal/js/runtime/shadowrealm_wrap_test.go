package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// TestWrappedFunctionCreate covers WrappedFunctionCreate / CopyNameAndLength (internal/js/runtime/shadowrealm.go):
//
//   - step 5 sets obj.[[Prototype]] to callerRealm's %Function.prototype%, the realm the wrapper lives
//     in, which differs from the running realm's vm.funcProto exactly when callWrapped wraps an
//     argument inward.
//   - CopyNameAndLength steps 3/4/6 are ? HasOwnProperty and ? Get, both observable: a Proxy target
//     must answer them through its traps (so a revoked proxy makes the wrap throw).
//   - step 4.b.i keeps a +Inf length as +Inf; truncating through int64 is undefined in Go.
func TestWrappedFunctionCreate(t *testing.T) {
	t.Run("length is copied per CopyNameAndLength", func(t *testing.T) {
		for _, c := range []struct{ src, want string }{
			{"function fn(foo, bar) {}; fn;", "2"},
			{"function fn() {}; delete fn.length; fn;", "0"},
			{"function fn() {}; Object.defineProperty(fn,'length',{get:()=>Infinity,configurable:true}); fn;", "Infinity"},
			{"function fn() {}; Object.defineProperty(fn,'length',{get:()=>-Infinity,configurable:true}); fn;", "0"},
			{"function fn() {}; Object.defineProperty(fn,'length',{get:()=>-1,configurable:true}); fn;", "0"},
			{"function fn() {}; Object.defineProperty(fn,'length',{get:()=>2.7,configurable:true}); fn;", "2"},
		} {
			got := runWithBuiltins(t,
				"var r = new ShadowRealm(); var w = r.evaluate("+jsQuote(c.src)+");", "String(w.length)")
			if got != c.want {
				t.Errorf("evaluate(%q).length = %s, want %s", c.src, got, c.want)
			}
		}
		got := runWithBuiltins(t,
			"var r = new ShadowRealm(); var w = r.evaluate('(function(a,b){})');"+
				"var d = Object.getOwnPropertyDescriptor(w, 'length');", `[d.writable,d.enumerable,d.configurable].join("|")`)
		if want := "false|false|true"; got != want {
			t.Errorf("length descriptor = %q, want %q", got, want)
		}
	})

	t.Run("a target whose traps throw makes the wrap a TypeError", func(t *testing.T) {
		for _, src := range []string{
			"const rv = Proxy.revocable(() => {}, {}); rv.revoke(); rv.proxy;",
			"const fn = () => {}; Object.defineProperty(fn,'name',{get(){throw new Error()}}); fn;",
			"const fn = () => {}; Object.defineProperty(fn,'length',{get(){throw new Error()}}); fn;",
			"const p = new Proxy(() => {}, {getOwnPropertyDescriptor(){throw new Error()}}); p;",
		} {
			got := runWithBuiltins(t,
				"var caught = 'NONE'; var r = new ShadowRealm();"+
					"try { r.evaluate("+jsQuote(src)+"); } catch (e) { caught = e.constructor.name; }", "caught")
			if got != "TypeError" {
				t.Errorf("evaluate(%q) → %s, want TypeError", src, got)
			}
		}
	})

	t.Run("an inward-wrapped argument gets the TARGET realm's Function.prototype", func(t *testing.T) {
		got := runWithBuiltins(t,
			"var r = new ShadowRealm();"+
				"var check = r.evaluate('(x) => Object.getPrototypeOf(x) === Function.prototype');"+
				"var inner = check(() => {});"+
				"var mk = r.evaluate('() => () => 1');"+
				"var outer = Object.getPrototypeOf(mk()) === Function.prototype;",
			`inner + "|" + outer`)
		if want := "true|true"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

// TestWrappedFunctionCallRealm regresses callWrapped's realm switch: a wrapped function's [[Realm]] is
// the realm it LIVES in (WrappedFunctionCreate sets it to callerRealm), so 10.3.1 makes its whole
// [[Call]] run there — every boundary TypeError (non-wrappable argument or return, throwing target)
// must come from that realm, not from whichever realm invoked the wrapper.
func TestWrappedFunctionCallRealm(t *testing.T) {
	v, other := newRealmVM(t)
	if err := v.DefineGlobal("OTHER", other); err != nil {
		t.Fatal(err)
	}
	// The wrapper is produced by the OTHER realm's ShadowRealm.prototype.evaluate, so it lives there.
	w := evalHere(t, v, "OTHER.ShadowRealm.prototype.evaluate.call(Reflect.construct(OTHER.ShadowRealm, []), '() => globalThis')")
	if !w.IsFunction() {
		t.Fatalf("expected a wrapped function, got %v", w)
	}
	otherTE := evalThere(t, v, other.Ref(), "TypeError.prototype")
	hereTE := evalHere(t, v, "TypeError.prototype")
	if otherTE == hereTE {
		t.Fatal("the two realms share a TypeError.prototype — the test cannot discriminate")
	}
	_, err := v.Call(w, value.Undefined, nil)
	te, ok := err.(*ThrownError)
	if !ok {
		t.Fatalf("returning a non-wrappable value must throw, got %v", err)
	}
	if proto := v.readU32(te.Value.Ref(), value.ObjProtoOff); proto != otherTE.Ref() {
		t.Errorf("boundary TypeError proto=%d, want the WRAPPER's realm %d (invoking realm's is %d)",
			proto, otherTE.Ref(), hereTE.Ref())
	}
}

// jsQuote wraps s as a JS single-quoted string literal for embedding in test sources.
func jsQuote(s string) string {
	out := []byte{'\''}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'', '\\':
			out = append(out, '\\', s[i])
		case '\n':
			out = append(out, '\\', 'n')
		default:
			out = append(out, s[i])
		}
	}
	return string(append(out, '\''))
}

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// GetPrototypeFromConstructor (10.1.14) step 3.a: when Get(constructor, "prototype") is not an Object,
// the fallback intrinsic comes from GetFunctionRealm(constructor)'s realm, not the running one.
//
// Three constructions take the intrinsic from the realm of newTarget or the function:
//
//	CreateDynamicFunction step 18 — `Reflect.construct(AsyncFunction, [], newTargetFromOtherRealm)`
//	                                with newTarget.prototype = undefined
//	                                (built-ins/{Async,AsyncGenerator,Generator}Function/proto-from-ctor-realm.js)
//	EvaluateGeneratorBody         — `otherRealm.eval('(0,function*(){})')` with .prototype = null
//	EvaluateAsyncGeneratorBody      (language/expressions/{generators,async-generator}/eval-body-proto-realm.js)
func TestIntrinsicDefaultProtoComesFromConstructorRealm(t *testing.T) {
	// A generator/async-generator function object built in the OTHER realm, with its .prototype nulled,
	// must yield instances whose [[Prototype]] is THAT realm's %GeneratorPrototype%.
	for _, c := range []struct{ name, mk, intrinsic string }{
		{"generator", "(0, function*(){})", "Object.getPrototypeOf(Object.getPrototypeOf((function*(){})()))"},
		{"async generator", "(0, async function*(){})", "Object.getPrototypeOf(Object.getPrototypeOf((async function*(){})()))"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, other := newRealmVM(t)
			wantThere := evalThere(t, v, other.Ref(), c.intrinsic)
			hereProto := evalHere(t, v, c.intrinsic)
			if wantThere == hereProto {
				t.Fatal("the two realms share the intrinsic — the test cannot discriminate")
			}
			g := evalThere(t, v, other.Ref(), c.mk)
			if err := v.SetProperty(g, "prototype", value.Null); err != nil {
				t.Fatalf("null the .prototype: %v", err)
			}
			inst, err := v.Call(g, value.Undefined, nil)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			got := v.readU32(inst.Ref(), value.ObjProtoOff)
			if got != wantThere.Ref() {
				t.Errorf("instance proto = %d, want the CONSTRUCTOR realm's intrinsic %d (running realm's is %d)",
					got, wantThere.Ref(), hereProto.Ref())
			}
		})
	}
}

// The same step, reached through CreateDynamicFunction: the dynamic-function constructors fall back to
// their kind's fallbackProto (%Function.prototype%, %GeneratorFunction.prototype%,
// %AsyncFunction.prototype%, %AsyncGeneratorFunction.prototype%) IN NEWTARGET'S REALM.
func TestDynamicFunctionProtoFromNewTargetRealm(t *testing.T) {
	for _, c := range []struct{ name, ctor, intrinsic string }{
		{"Function", "Function", "Function.prototype"},
		{"GeneratorFunction", "Object.getPrototypeOf(function*(){}).constructor", "Object.getPrototypeOf(function*(){})"},
		{"AsyncFunction", "Object.getPrototypeOf(async function(){}).constructor", "Object.getPrototypeOf(async function(){})"},
		{"AsyncGeneratorFunction", "Object.getPrototypeOf(async function*(){}).constructor", "Object.getPrototypeOf(async function*(){})"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, other := newRealmVM(t)
			wantThere := evalThere(t, v, other.Ref(), c.intrinsic)
			hereProto := evalHere(t, v, c.intrinsic)
			if wantThere == hereProto {
				t.Fatal("the two realms share the intrinsic — the test cannot discriminate")
			}
			// newTarget is an ordinary function of the OTHER realm whose .prototype is not an Object.
			evalThere(t, v, other.Ref(), "globalThis.nt = new Function(); nt.prototype = undefined;")
			nt := evalThere(t, v, other.Ref(), "nt")
			ctor := evalHere(t, v, "("+c.ctor+")")
			fn, err := v.construct(ctor, nil, nt)
			if err != nil {
				t.Fatalf("Reflect.construct: %v", err)
			}
			got := v.readU32(fn.Ref(), value.ObjProtoOff)
			if got != wantThere.Ref() {
				t.Errorf("dynamic function proto = %d, want NEWTARGET realm's %d (running realm's is %d)",
					got, wantThere.Ref(), hereProto.Ref())
			}
		})
	}
}

// getFunctionRealm approximates a function's [[Realm]] by "whose %...Function.prototype% is my
// [[Prototype]]". Only the ordinary kind lands on %Function.prototype%: generator, async and async
// generator functions have their own kind prototypes, all of which must be indexed.
func TestFunctionRealmRecognisesAllFourKinds(t *testing.T) {
	v, other := newRealmVM(t)
	for _, src := range []string{"(0,function(){})", "(0,function*(){})", "(0,async function(){})", "(0,async function*(){})"} {
		fn := evalThere(t, v, other.Ref(), src)
		g, err := v.getFunctionRealm(fn)
		if err != nil {
			t.Fatalf("getFunctionRealm(%s): %v", src, err)
		}
		if g != other.Ref() {
			t.Errorf("getFunctionRealm(%s) = %d, want the OTHER realm %d (running realm is %d)", src, g, other.Ref(), v.globalObj)
		}
	}
}

package runtime

import "testing"

// TestWeakRefIsWeak: a WeakRef holds its target weakly (docs/56 §7.45). The job that creates or
// dereferences a WeakRef keeps its target alive until the job ends (AddToKeptObjects); after that a
// collection clears a target the program dropped, and deref returns undefined, while a live target
// stays. WeakRef and FinalizationRegistry share a cell layout but not a brand.
//
// Ablate: drop the weakRefHead pass from finRegWeakPass — every dropped target survives and the
// first probe reads "object".
func TestWeakRefIsWeak(t *testing.T) {
	v := finRegVM(t, finRegChurn+`
		var live = { k: 1 };
		var wrLive = new WeakRef(live);
		var wrDead = new WeakRef({ k: 2 });
		churn();
		var sameJob = typeof wrDead.deref();
	`)
	// A full collection: one by generations leaves the target old, as a minor one marked it while the
	// creating job kept it.
	forceCollect(v)
	if got := finRegProbe(t, v, finRegChurn+`typeof wrDead.deref() + "," + (wrLive.deref() === live) + "," + sameJob`); got != "undefined,true,object" {
		t.Fatalf("after the creating job: got %q, want undefined,true,object", got)
	}
	if got := finRegProbe(t, v, finRegChurn+`var w = new WeakRef({ k: 3 }); churn(); typeof w.deref()`); got != "object" {
		t.Fatalf("within the creating job: got %q, want object", got)
	}
	brands := `
		var out = [];
		try { FinalizationRegistry.prototype.register.call(wrLive, {}, 1); out.push("registered") } catch (e) { out.push(e.constructor.name) }
		try { WeakRef.prototype.deref.call(new FinalizationRegistry(function () {})); out.push("dereffed") } catch (e) { out.push(e.constructor.name) }
		out.join(",")`
	if got := finRegProbe(t, v, brands); got != "TypeError,TypeError" {
		t.Fatalf("brands: got %q", got)
	}
}

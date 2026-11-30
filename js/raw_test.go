package js

import (
	"errors"
	"testing"
)

// A raw host function reads its arguments where the engine holds them: the count, an argument
// passed back unchanged, undefined past the ones passed, a value kept past the call (made a Value)
// and returned by a later call, ToBoolean, the receiver, IsFunction, and a thrown error. The
// continuation-preserved data reads and writes as a Raw.
func TestRawFunction(t *testing.T) {
	r := newRT(t)
	var kept Value
	num := func(n int) Raw {
		v, err := r.ToValue(n)
		if err != nil {
			t.Fatal(err)
		}
		return v.Raw()
	}
	raw := must(t)(r.NewRawFunction("raw", func(c RawCall) (Raw, error) {
		mode, _ := c.Arg(0).Number()
		switch mode {
		case 0:
			return num(c.Len()), nil
		case 1:
			return c.Arg(1), nil
		case 2:
			return c.Arg(5), nil
		case 3:
			var err error
			kept, err = c.Value(c.Arg(1))
			return Raw{}, err
		case 4:
			return kept.Raw(), nil
		case 5:
			if c.ToBoolean(c.Arg(1)) {
				return num(1), nil
			}
			return num(0), nil
		case 6:
			return Raw{}, r.ThrowTypeError("raw no")
		case 7:
			return c.This(), nil
		default:
			if c.Arg(1).IsFunction() {
				return num(1), nil
			}
			return num(0), nil
		}
	}))
	setc := must(t)(r.NewRawFunction("setc", func(c RawCall) (Raw, error) {
		r.SetContinuationRaw(c.Arg(0))
		return Raw{}, nil
	}))
	getc := must(t)(r.NewRawFunction("getc", func(RawCall) (Raw, error) { return r.ContinuationRaw(), nil }))
	for name, f := range map[string]Value{"raw": raw, "setc": setc, "getc": getc} {
		if err := r.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	got := must(t)(r.RunString(`const o = {}, out = [];
		out.push(raw(0, 1, 2), raw(1, o) === o, raw(2) === undefined);
		raw(3, o); out.push(raw(4) === o);
		out.push(raw(5, ""), raw(5, "x"));
		try { raw(6) } catch (e) { out.push(e instanceof TypeError, e.message) }
		const holder = { raw }; out.push(holder.raw(7) === holder);
		out.push(raw(8, () => 1), raw(8, 1));
		const ctx = { c: 1 }; setc(ctx); out.push(getc() === ctx);
		out.join("|")`)).String()
	if want := "3|true|true|true|0|1|true|raw no|true|1|0|true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A raw constructor's instance lives while its body runs: the construct that made it holds it only
// in Go, so a collection the body lets run (a call into JS that churns) must find it rooted.
func TestRawConstructorThisSurvivesCollection(t *testing.T) {
	r := newRT(t, WithMemoryLimit(8<<20))
	gcs := 0
	r.OnGC(func(start bool) {
		if start {
			gcs++
		}
	})
	tag, err := r.PropKey("tag")
	if err != nil {
		t.Fatal(err)
	}
	ctor := must(t)(r.NewRawConstructor("C", func(c RawCall) (Raw, error) {
		before := gcs
		if _, err := c.Call(c.Arg(0), Raw{}); err != nil {
			return Raw{}, err
		}
		if gcs == before {
			return Raw{}, errors.New("no collection ran")
		}
		made, err := c.String("made")
		if err != nil {
			return Raw{}, err
		}
		return Raw{}, c.Set(c.This(), tag, made)
	}))
	if err := r.Set("C", ctor); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(localChurn + `const out = [];
		for (let i = 0; i < 3; i++) { const o = new C(churn); out.push(o instanceof C, Object.keys(o).join(), o.tag) }
		out.join("|")`)).String()
	if want := "true|tag|made|true|tag|made|true|tag|made"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

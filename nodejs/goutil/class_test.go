package goutil_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

func TestClass(t *testing.T) {
	r, err := js.New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	thing, err := goutil.ClassWithNewTarget(r, "Thing", 2, r.NewFunction, func(c js.FunctionCall) (js.Value, error) {
		nt, err := c.NewTarget.Get("name")
		if err != nil {
			return js.Value{}, err
		}
		if err := c.This.Set("target", nt); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, c.This.Set("n", c.Argument(0))
	})
	if err != nil {
		t.Fatal(err)
	}
	base, err := goutil.Class(r, "Base", 0, r.NewScopedFunction, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := goutil.Extends(thing, base); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("Thing", thing); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("Base", base); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunScript("class.js", `(() => {
		const out = [];
		const src = Function.prototype.toString.call(Thing);
		out.push(src.startsWith('class') && src.endsWith('}'));
		try { Thing(); } catch (e) { out.push(e.message); }
		const d = Object.getOwnPropertyDescriptor(Thing, 'prototype');
		out.push(d.writable, d.enumerable, d.configurable);
		out.push(Thing.name, Thing.length, Object.getOwnPropertyNames(Thing).join('+'));
		const o = new Thing(7);
		out.push(o.n, o.target, o instanceof Thing, o instanceof Base, Object.getPrototypeOf(Thing) === Base);
		class Sub extends Thing {}
		const s = new Sub(8);
		out.push(s.n, s.target, s instanceof Sub);
		return out.join();
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	want := "true,Class constructor Thing cannot be invoked without 'new',false,false,false,Thing,2,length+name+prototype,7,Thing,true,true,true,8,Sub,true"
	if got := v.String(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestClassNameMustBeIdentifier(t *testing.T) {
	r, err := js.New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := goutil.Class(r, "a b", 0, r.NewFunction, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }); err == nil {
		t.Fatal("want an error for a name that is not an identifier")
	}
}

func TestRawClass(t *testing.T) {
	r, err := js.New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctor, err := goutil.RawClass(r, "RawThing", 1, func(c js.RawCall) (js.Raw, error) { return js.Raw{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("RawThing", ctor); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunScript("raw.js", `(() => {
		const out = [Function.prototype.toString.call(RawThing).startsWith('class')];
		try { RawThing(); } catch (e) { out.push(e.message); }
		out.push(new RawThing(1) instanceof RawThing, RawThing.length);
		return out.join();
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "true,Class constructor RawThing cannot be invoked without 'new',true,1"; v.String() != want {
		t.Fatalf("got  %s\nwant %s", v.String(), want)
	}
}

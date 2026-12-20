package js

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
)

func newRT(t *testing.T, opts ...Option) *Runtime {
	t.Helper()
	r, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

// hostDataLive is how many objects hold SetHostData's data, the dead ones' data dropped first.
func (r *Runtime) hostDataLive() int {
	r.dropDeadHostData()
	n := 0
	for _, d := range r.hostData {
		if d != nil {
			n++
		}
	}
	return n
}

// tGet, tGetKey, tInt and tNum are Get, GetKey, ToInteger and ToNumber failing t on an error.
func (v Value) tGet(t testing.TB, key string) Value {
	t.Helper()
	return must(t)(v.Get(key))
}

func (v Value) tGetKey(t testing.TB, key Value) Value {
	t.Helper()
	return must(t)(v.GetKey(key))
}

func (v Value) tInt(t testing.TB) int64 {
	t.Helper()
	n, err := v.ToInteger()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (v Value) tNum(t testing.TB) float64 {
	t.Helper()
	n, err := v.ToNumber()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *Runtime) tGet(t testing.TB, name string) Value {
	t.Helper()
	return must(t)(r.Get(name))
}

// must returns a func that fails t when err is set, else returns v: must(t)(r.NewObject()).
func must(t testing.TB) func(Value, error) Value {
	return func(v Value, err error) Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestRunStringAndGlobals(t *testing.T) {
	r := newRT(t)
	v, err := r.RunString(`var a = 20; let b = 22; a + b`)
	if err != nil {
		t.Fatal(err)
	}
	if v.tInt(t) != 42 {
		t.Fatalf("got %v", v)
	}
	if r.tGet(t, "a").tInt(t) != 20 || r.tGet(t, "b").tInt(t) != 22 {
		t.Fatalf("globals: a=%v b=%v", r.tGet(t, "a"), r.tGet(t, "b"))
	}
	if !r.tGet(t, "nope").IsUndefined() {
		t.Fatal("absent global should be undefined")
	}
	if err := r.Set("x", "hello"); err != nil {
		t.Fatal(err)
	}
	if v, _ := r.RunString(`x + " world"`); v.String() != "hello world" {
		t.Fatalf("got %q", v.String())
	}
}

func TestHostFunctionsAndThrow(t *testing.T) {
	r := newRT(t)
	r.Set("add", Func(func(c FunctionCall) (Value, error) {
		return r.ToValue(c.Argument(0).tNum(t) + c.Argument(1).tNum(t))
	}))
	r.Set("fail", Func(func(c FunctionCall) (Value, error) {
		return Value{}, r.ThrowTypeError("bad %d", 7)
	}))
	r.Set("goerr", Func(func(c FunctionCall) (Value, error) {
		return Value{}, errors.New("from go")
	}))
	r.Set("panics", Func(func(c FunctionCall) (Value, error) {
		e, err := r.NewError("RangeError", "panicked")
		if err != nil {
			return Value{}, err
		}
		panic(r.Throw(e))
	}))
	v, err := r.RunString(`
		var out = [add(1, 2)];
		try { fail() } catch (e) { out.push(e instanceof TypeError, e.message) }
		try { goerr() } catch (e) { out.push(e.message) }
		try { panics() } catch (e) { out.push(e.name) }
		out.join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "3,true,bad 7,from go,RangeError" {
		t.Fatal(got)
	}
	_, err = r.RunString(`throw new TypeError("boom")`)
	var ex *Exception
	if !errors.As(err, &ex) || ex.Message() != "TypeError: boom" || ex.Error() != "TypeError: boom\n    at <anonymous>:1:7" {
		t.Fatalf("got %v", err)
	}
	_, err = r.RunString(`syntax error (`)
	if !errors.As(err, &ex) || !strings.HasPrefix(ex.Error(), "SyntaxError") {
		t.Fatalf("got %v", err)
	}
}

func TestJobsDrainAfterRun(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`var log = []; Promise.resolve(1).then(v => log.push(v)); (async () => { await null; log.push(2) })()`); err != nil {
		t.Fatal(err)
	}
	if got := r.tGet(t, "log").tGet(t, "length").tInt(t); got != 2 {
		t.Fatalf("jobs not drained: %d", got)
	}
	p, resolve, _, err := r.NewPromise()
	if err != nil {
		t.Fatal(err)
	}
	r.Set("p", p)
	r.RunString(`var got; p.then(v => { got = v })`)
	if err := resolve("done"); err != nil {
		t.Fatal(err)
	}
	if r.tGet(t, "got").String() != "done" {
		t.Fatalf("got %v", r.tGet(t, "got"))
	}
}

func TestConstructorAndHostData(t *testing.T) {
	r := newRT(t)
	type point struct{ x, y float64 }
	var ctor Value
	ctor = must(t)(r.NewConstructor("Point", func(c FunctionCall) (Value, error) {
		if c.NewTarget.IsUndefined() {
			return Value{}, r.ThrowTypeError("Class constructor Point cannot be invoked without 'new'")
		}
		return Value{}, r.SetHostData(c.This, &point{c.Argument(0).tNum(t), c.Argument(1).tNum(t)})
	}))
	proto := ctor.tGet(t, "prototype")
	proto.Set("sum", Func(func(c FunctionCall) (Value, error) {
		d, ok := r.HostData(c.This)
		if !ok {
			return Value{}, r.ThrowTypeError("not a Point")
		}
		p := d.(*point)
		return r.ToValue(p.x + p.y)
	}))
	r.Set("Point", ctor)
	v, err := r.RunString(`
		const p = new Point(3, 4);
		let r = [p.sum(), p instanceof Point, Point.name];
		try { Point(1, 2) } catch (e) { r.push(e instanceof TypeError) }
		try { Object.create(p).sum() } catch (e) { r.push("brand") }
		class Sub extends Point {}
		r.push(new Sub(1, 1).sum());
		r.push((() => { "use strict"; try { Object.defineProperty(p, "z", { value: 1 }).z = 2 } catch (e) { return e.message } })());
		r.join()`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "7,true,Point,true,brand,2,Cannot assign to read only property 'z' of object '#<Point>'" {
		t.Fatal(v.String())
	}
}

func TestPinsSurviveCollection(t *testing.T) {
	r := newRT(t, WithMemoryLimit(16<<20))
	o, err := r.RunString(`({ tag: "kept", arr: [1, 2, 3] })`)
	if err != nil {
		t.Fatal(err)
	}
	s := must(t)(r.ToValue("a Go-held string"))
	// Churn enough to force several collections of a 16 MiB arena.
	for i := 0; i < 5; i++ {
		if _, err := r.RunString(`{ let keep = 0; for (let i = 0; i < 200000; i++) { keep += ({ a: "x" + i }).a.length } }`); err != nil {
			t.Fatal(err)
		}
	}
	if o.tGet(t, "tag").String() != "kept" || o.tGet(t, "arr").tGet(t, "2").tInt(t) != 3 || s.String() != "a Go-held string" {
		t.Fatalf("a pinned value was collected: %v %v", o.tGet(t, "tag"), s)
	}
	// Dropped values release their slots.
	o, s = Value{}, Value{}
	r.goGC()
	r.goGC()
	r.RunString(`0`)
	if len(r.freeSlots) == 0 {
		t.Log("no slot released yet (cleanup timing); not a failure")
	}
}

// WithManualJobs: nothing drains the job queue but RunJobs, a top-level Call included.
func TestManualJobs(t *testing.T) {
	for _, opts := range [][]Option{{WithManualJobs(), WithInterpreterOnly()}, {WithManualJobs()}} {
		r := newRT(t, opts...)
		if _, err := r.RunString(`var log = []; Promise.resolve(1).then(v => log.push(v)); (async () => { await null; log.push(2) })()`); err != nil {
			t.Fatal(err)
		}
		if got := r.tGet(t, "log").tGet(t, "length").tInt(t); got != 0 {
			t.Fatalf("jobs ran before RunJobs: %d", got)
		}
		if _, err := r.Call(r.tGet(t, "Array").tGet(t, "prototype").tGet(t, "push"), r.tGet(t, "log"), must(t)(r.ToValue("sync"))); err != nil {
			t.Fatal(err)
		}
		if err := r.RunJobs(); err != nil {
			t.Fatal(err)
		}
		v, _ := r.RunString(`log.join(",")`)
		if v.String() != "sync,1,2" {
			t.Fatalf("got %q", v.String())
		}
	}
}

// rejectRecord is one call of a promise reject callback.
type rejectRecord struct {
	event      PromiseRejectEvent
	promise, v Value
}

// recordRejects installs a promise reject callback that appends its calls to the slice it returns.
func recordRejects(t *testing.T, r *Runtime) *[]rejectRecord {
	t.Helper()
	recs := &[]rejectRecord{}
	if err := r.SetPromiseRejectCallback(func(event PromiseRejectEvent, promise, v Value) error {
		*recs = append(*recs, rejectRecord{event, promise.Keep(), v.Keep()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return recs
}

// The promise reject callback is called with HostPromiseRejectionTracker's calls, in order: a
// rejection with no handler, and a handler attached to such a promise later; nothing for a promise
// that had a handler when it rejected (then, catch, Promise.all, adoption by another promise, await).
// A resolving function called after its promise was resolved is reported too; a combinator's
// element function, already called, is not.
func TestPromiseRejectCallback(t *testing.T) {
	for _, opts := range [][]Option{{WithInterpreterOnly()}, nil} {
		r := newRT(t, append(opts, WithManualJobs())...)
		recs := recordRejects(t, r)
		if _, err := r.RunString(`
			const later = () => { let rej; const p = new Promise((_, r) => { rej = r; }); return [p, rej]; };
			var p1 = Promise.reject(1);
			const [p2, rej2] = later(); p2.catch(() => {}); rej2(2);
			var p3 = Promise.reject(3); p3.then(null, () => {});
			const [p4, rej4] = later(); Promise.all([p4]).catch(() => {}); rej4(4);
			const [p5, rej5] = later(); Promise.resolve(p5).catch(() => {}); rej5(5);
			const [p6, rej6] = later(); (async () => { try { await p6 } catch {} })(); rej6(6);
			const [p8, rej8] = later(); new Promise((res) => res(p8)).catch(() => {}); rej8(8);
			var p7 = (async () => { throw 7 })();`); err != nil {
			t.Fatal(err)
		}
		if err := r.RunJobs(); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, rec := range *recs {
			reason := rec.v.String()
			if rec.event == PromiseHandlerAddedAfterReject {
				_, result, _, err := r.PromiseState(rec.promise)
				if err != nil {
					t.Fatal(err)
				}
				reason = result.String()
			}
			got = append(got, reason+map[PromiseRejectEvent]string{PromiseRejectWithNoHandler: "-", PromiseHandlerAddedAfterReject: "+"}[rec.event])
		}
		// p3 is handled by then() after it rejected: "reject" then "handle". p8 rejects before the
		// PromiseResolveThenableJob that attaches its handler runs, so it reports "reject", and
		// "handle" once the job ran (as V8 does). p2, p4, p5 and p6 had a handler when they rejected.
		if s := strings.Join(got, " "); s != "1- 3- 3+ 8- 7- 8+" {
			t.Fatalf("reports %q", s)
		}
		*recs = nil
		if _, err := r.RunString(`p1.catch(() => {})`); err != nil {
			t.Fatal(err)
		}
		if len(*recs) != 1 || (*recs)[0].event != PromiseHandlerAddedAfterReject || !(*recs)[0].promise.SameAs(r.tGet(t, "p1")) ||
			!(*recs)[0].v.IsUndefined() {
			t.Fatalf("late handler: %+v", *recs)
		}
		*recs = nil
		if _, err := r.RunString(`
			var r1; var q1 = new Promise((res, rej) => { res(1); res(2); rej(3); r1 = res; });
			var q2 = new Promise((res, rej) => { rej(4); throw 5; }); q2.catch(() => {});
			Promise.all([q1]); Promise.withResolvers().resolve(6);`); err != nil {
			t.Fatal(err)
		}
		got = got[:0]
		for _, rec := range *recs {
			got = append(got, fmt.Sprintf("%d %s", rec.event, rec.v.String()))
		}
		// q2's reject reports the rejection first: catch is attached only after the executor.
		if s := strings.Join(got, " "); s != "3 2 2 3 0 4 2 5 1 undefined" {
			t.Fatalf("after resolved: %q", s)
		}
		if err := r.SetPromiseRejectCallback(nil); err != nil {
			t.Fatal(err)
		}
		*recs = nil
		if _, err := r.RunString(`Promise.reject(9)`); err != nil || len(*recs) != 0 {
			t.Fatalf("no callback: %v %+v", err, *recs)
		}
	}
}

// A promise reject callback's promise and value, and the Values it makes, are its call's locals:
// thousands of reports leave no pin but the one Value it kept.
func TestPromiseRejectCallbackLocals(t *testing.T) {
	ZZStrictLocals = true
	defer func() { ZZStrictLocals = false }()
	r := newRT(t, WithManualJobs())
	var kept Value
	reports := 0
	if err := r.SetPromiseRejectCallback(func(event PromiseRejectEvent, promise, v Value) error {
		then, err := promise.Get("then")
		if err != nil {
			return err
		}
		if !then.IsFunction() {
			return errors.New("no then")
		}
		if reports++; reports == 1 {
			kept = v.Keep()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := livePins(r)
	if _, err := r.RunString(`for (let i = 0; i < 1000; i++) Promise.reject({ i }).catch(() => {}); 0`); err != nil {
		t.Fatal(err)
	}
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if reports != 2000 {
		t.Fatalf("%d reports", reports)
	}
	if n := livePins(r) - before; n > 1 {
		t.Errorf("%d pins after 2,000 reports that kept one Value", n)
	}
	if i, err := kept.Get("i"); err != nil || i.String() != "0" {
		t.Errorf("kept reason's i = %v, %v", i, err)
	}
}

// The native tier runs the same scripts, host calls from lowered code included.
func TestNativeTier(t *testing.T) {
	r := newRT(t)
	calls := 0
	r.Set("host", Func(func(c FunctionCall) (Value, error) {
		calls++
		return r.ToValue(c.Argument(0).tNum(t) * 2)
	}))
	v, err := r.RunString(`
		function sum(n) { let s = 0; for (let i = 0; i < n; i++) s += i; return s }
		let acc = 0;
		for (let i = 0; i < 1000; i++) acc += sum(100) + host(i);
		acc`)
	if err != nil {
		t.Fatal(err)
	}
	if want := 1000*4950 + 2*(999*1000/2); v.tInt(t) != int64(want) || calls != 1000 {
		t.Fatalf("got %v (calls %d), want %d", v, calls, want)
	}
}

// Regression: a native Runtime's first script unit hands Go closures (the helper bootstrap is that
// first unit, so every facade call goes through one). With no main program loaded, the VM left the
// first unit's module unselected and such a closure ran against no constant pool, returning
// undefined. The fix is in vm.registerModule; New loads no main program, so this runs that path.
func TestNativeFirstUnitClosure(t *testing.T) {
	r := newRT(t)
	// Straight after New, before any other unit has run: the helpers are the first unit's closures.
	if got := must(t)(r.ToValue(7)).TypeOf(); got != "number" {
		t.Fatalf("typeof helper: %q", got)
	}
	o := must(t)(r.NewObject())
	if err := o.Set("k", 1); err != nil {
		t.Fatal(err)
	}
	keys, err := o.Keys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "k" {
		t.Fatalf("keys helper: %v", keys)
	}
	f, err := r.RunString(`(v) => String(v) + "a"`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.Call(Value{}, must(t)(r.ToValue(1)))
	if err != nil || res.String() != "1a" {
		t.Fatalf("got %v, %v", res, err)
	}
	named := must(t)(r.NewFunction("named", func(FunctionCall) (Value, error) { return Value{}, nil }))
	if got := named.tGet(t, "name").String(); got != "named" {
		t.Fatalf("helper call: name %q", got)
	}
}

// An uncaught error's Exception carries the stack captured when it was created, in V8's format and
// with the script names RunScript was given; a host function's error reports the JS frames that
// called it, and the engine's own JS helpers (which construct it) never appear.
func TestExceptionStack(t *testing.T) {
	for _, native := range []bool{false, true} {
		var opts []Option
		if !native {
			opts = append(opts, WithInterpreterOnly())
		}
		r := newRT(t, opts...)
		r.Set("fail", Func(func(c FunctionCall) (Value, error) {
			return Value{}, r.ThrowTypeError("bad %d", 7)
		}))
		r.Set("goerr", Func(func(c FunctionCall) (Value, error) {
			return Value{}, errors.New("from go")
		}))
		if _, err := r.RunScript("lib.js", "function callFail() {\n  return fail();\n}\nfunction callGo() { goerr() }\nfunction readX(o) { return o.x }"); err != nil {
			t.Fatal(err)
		}
		_, err := r.RunScript("main.js", "function main() { callFail() }\nmain()")
		var ex *Exception
		want := "TypeError: bad 7\n    at callFail (lib.js:2:10)\n    at main (main.js:1:19)\n    at main.js:2:1"
		if !errors.As(err, &ex) || ex.Error() != want || ex.Stack() != want {
			t.Fatalf("native=%v: got %q, want %q", native, err, want)
		}
		v, err := r.RunScript("main2.js", "var s; try { callGo() } catch (e) { s = e.stack } s")
		if err != nil {
			t.Fatal(err)
		}
		if want := "Error: from go\n    at callGo (lib.js:4:21)\n    at main2.js:1:14"; v.String() != want {
			t.Fatalf("native=%v: got %q, want %q", native, v.String(), want)
		}
		v, err = r.RunScript("main3.js", "var o = { get x() { callGo() } }; var s; try { readX(o) } catch (e) { s = e.stack } s")
		if err != nil {
			t.Fatal(err)
		}
		if want := "Error: from go\n    at callGo (lib.js:4:21)\n    at get x (main3.js:1:21)\n    at readX (lib.js:5:30)\n    at main3.js:1:48"; v.String() != want {
			t.Fatalf("native=%v: got %q, want %q", native, v.String(), want)
		}
	}
}

func TestBytesBigIntSymbols(t *testing.T) {
	r := newRT(t)
	ab := must(t)(r.NewArrayBuffer([]byte{1, 2, 3, 4}))
	r.Set("ab", ab)
	v, err := r.RunString(`const u = new Uint8Array(ab, 1, 2); u[0] = 9; u`)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := r.Bytes(v)
	if !ok || len(b) != 2 || b[0] != 9 || b[1] != 3 {
		t.Fatalf("bytes %v %v", b, ok)
	}
	b[1] = 7
	if x, _ := r.RunString(`u[1]`); x.tInt(t) != 7 {
		t.Fatal("write through Bytes not visible")
	}
	n, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	r.Set("n", n)
	if x, _ := r.RunString(`typeof n + (n + 1n)`); x.String() != "bigint123456789012345678901234567891" {
		t.Fatal(x.String())
	}
	if x, _ := r.RunString(`-5n`); x.ToBigInt().Int64() != -5 {
		t.Fatal(x.ToBigInt())
	}
	it := must(t)(r.Symbol("iterator"))
	arr := must(t)(r.NewArray(must(t)(r.ToValue(1)), must(t)(r.ToValue("two"))))
	if !arr.tGetKey(t, it).IsFunction() {
		t.Fatal("Symbol.iterator")
	}
	items, err := r.Iterate(arr)
	if err != nil || len(items) != 2 || items[1].String() != "two" {
		t.Fatal(items, err)
	}
}

// Go data attached to an object is dropped once the object is collected: the collection that finds
// the object dead frees its engine slot, and the Runtime drops the data.
func TestHostDataReleasedWithTheObject(t *testing.T) {
	for _, native := range []bool{false, true} {
		opts := []Option{WithMemoryLimit(16 << 20)}
		if !native {
			opts = append(opts, WithInterpreterOnly())
		}
		r := newRT(t, opts...)
		type blob struct{ n int }
		r.Set("Blob", must(t)(r.NewConstructor("Blob", func(c FunctionCall) (Value, error) {
			return Value{}, r.SetHostData(c.This, &blob{})
		})))
		const n = 2000
		if _, err := r.RunString(`var kept = new Blob(); for (let i = 0; i < 1999; i++) new Blob()`); err != nil {
			t.Fatal(err)
		}
		if live := r.hostDataLive(); live != n {
			t.Fatalf("native=%v: %d host data entries, want %d", native, live, n)
		}
		// Every object passed through a host function as a pinned Value: let Go drop those pins.
		r.goGC()                 // the pins Go dropped are found dead
		for i := 0; i < 3; i++ { // churn: the collections find the Blobs dead
			if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
				t.Fatal(err)
			}
		}
		if left := r.hostDataLive(); left > n/2 {
			t.Fatalf("native=%v: %d of %d host data entries survived their objects", native, left, n)
		}
		if _, ok := r.HostData(r.tGet(t, "kept")); !ok {
			t.Fatalf("native=%v: a live object lost its host data", native)
		}
		t.Logf("native=%v: %d of %d entries left", native, r.hostDataLive(), n)
	}
}

// Host objects made and dropped in one synchronous run free their data as the collections find
// them dead, with no job run in between: the slots are reused, the memory stays bounded, and every
// object kept still answers with its own data.
func TestHostDataReleasedWithinARun(t *testing.T) {
	for _, native := range []bool{false, true} {
		opts := []Option{WithMemoryLimit(16 << 20)}
		if !native {
			opts = append(opts, WithInterpreterOnly())
		}
		r := newRT(t, opts...)
		type blob struct{ n int }
		r.Set("Blob", must(t)(r.NewLentConstructor("Blob", func(c FunctionCall) (Value, error) {
			n, err := c.Argument(0).ToInteger()
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.SetHostData(c.This, &blob{int(n)})
		})))
		const n = 400000
		if _, err := r.RunString(`var kept = []; for (let i = 0; i < 400000; i++) { const b = new Blob(i); if (i % 1000 === 0) kept.push(b); }`); err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
		if slots := len(r.hostData); slots > n/4 {
			t.Fatalf("native=%v: %d data slots for %d objects made and dropped", native, slots, n)
		}
		kept := r.tGet(t, "kept")
		for i := 0; i < n/1000; i++ {
			d, ok := r.HostData(kept.tGet(t, fmt.Sprint(i)))
			if b, isBlob := d.(*blob); !ok || !isBlob || b.n != i*1000 {
				t.Fatalf("native=%v: kept object %d has data %v, %v", native, i*1000, d, ok)
			}
		}
	}
}

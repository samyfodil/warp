package js

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestCallbackQueue: a function with FastQueueCallback queues its one function argument in machine
// code (its Go function running for few of the hot calls), QueueCallback the calls with arguments,
// and RunCallbacks makes them in order, the ones they queue included, each under the continuation-
// preserved data current when it was queued; a throw leaves the rest queued for the next run. With
// the fast path cleared, the Go function answers every call.
func TestCallbackQueue(t *testing.T) {
	r := newRT(t)
	q, err := r.NewCallbackQueue()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	tick, err := r.NewMethod("tick", 1, func(call FunctionCall) (Value, error) {
		calls++
		if !call.Argument(0).IsFunction() {
			return Value{}, r.ThrowTypeError("not a function")
		}
		return Value{}, r.QueueCallback(q, call.Argument(0), call.Arguments[1:]...)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetFastPath(tick, FastQueueCallback, FastPathData{Values: []Value{q}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("tick", tick); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"getData", "setData"} {
		f, err := r.NewContinuationFunction(name, name == "setData")
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	run := func(src string) string {
		t.Helper()
		if _, err := r.RunScript("q.js", "(function () {"+src+"})()"); err != nil {
			t.Fatal(err)
		}
		var out []string
		for i := 0; i < 4 && r.CallbacksQueued(q); i++ {
			if err := r.RunCallbacks(q); err != nil {
				out = append(out, "threw "+err.Error())
			}
		}
		v, err := r.RunScript("out.js", `log.splice(0).join()`)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(append(out, v.String()), "|")
	}
	if _, err := r.RunScript("log.js", `var log = []; function f(n) { return function () { log.push(n + ":" + getData() + ":" + arguments.length); }; } function quiet() {}`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ src, want string }{
		{`for (var i = 0; i < 200; i++) { setData("d" + i % 3); tick(i < 197 ? quiet : f(i)); } setData(undefined);`,
			"197:d2:0,198:d0:0,199:d1:0"},
		{`tick(f("a"), 1, 2); tick(function () { log.push("b:" + [].slice.call(arguments)); tick(f("c")); }, "x");`,
			"a:undefined:2,b:x,c:undefined:0"},
		{`tick(f(1)); tick(function () { throw new Error("boom"); }); tick(f(2)); tick(f(3));`, ""},
		{`try { tick(1); } catch (e) { log.push(e.constructor.name); } try { tick(); } catch (e) { log.push(e.constructor.name); }`,
			"TypeError,TypeError"},
		{`var objs = []; for (var i = 0; i < 2000; i++) { var o = {k: i}; objs.push(o); tick(function (o) { return function () { if (o.k % 500 == 0) log.push(o.k); }; }(o)); }`,
			"0,500,1000,1500"},
	} {
		got := run(c.src)
		if c.want == "" {
			if !strings.Contains(got, "boom") || !strings.HasSuffix(got, "1:undefined:0,2:undefined:0,3:undefined:0") {
				t.Fatalf("throw: got %s", got)
			}
			continue
		}
		if got != c.want {
			t.Fatalf("%s: got %s, want %s", c.src, got, c.want)
		}
	}
	t.Logf("the Go function ran %d times", calls)
	if calls > 100 {
		t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
	}
	if err := r.ClearFastPath(tick); err != nil {
		t.Fatal(err)
	}
	calls = 0
	if got := run(`for (var i = 0; i < 50; i++) tick(quiet); tick(f("z"));`); got != "z:undefined:0" {
		t.Fatalf("cleared: got %s", got)
	}
	if calls != 51 {
		t.Fatalf("cleared: the Go function ran %d times, want 51", calls)
	}
}

// TestCallbackQueueObserved: RunCallbacksObserved calls enter before each call and exit after it with
// the call's index, CallbackAt reading the call there and CallbackCount counting the calls made and
// not yet removed; exit hears of a throw, which leaves the rest queued; an error from enter removes
// its call unmade.
func TestCallbackQueueObserved(t *testing.T) {
	r := newRT(t)
	q, err := r.NewCallbackQueue()
	if err != nil {
		t.Fatal(err)
	}
	tick, err := r.NewMethod("tick", 1, func(call FunctionCall) (Value, error) {
		return Value{}, r.QueueCallback(q, call.Argument(0), call.Arguments[1:]...)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetFastPath(tick, FastQueueCallback, FastPathData{Values: []Value{q}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("tick", tick); err != nil {
		t.Fatal(err)
	}
	var log []string
	refuse := ""
	enter := func(i int) error {
		fn, args, data, err := r.CallbackAt(q, i)
		if err != nil {
			return err
		}
		if !data.IsUndefined() {
			return fmt.Errorf("call %d was queued under %s", i, data.String())
		}
		name, err := fn.Get("name")
		if err != nil {
			return err
		}
		n := "none"
		if args.IsObject() {
			n = "[" + args.String() + "]"
		}
		log = append(log, fmt.Sprintf("enter %d %s %s of %d", i, name.String(), n, r.CallbackCount(q)))
		if name.String() == refuse {
			return errors.New("refused")
		}
		return nil
	}
	exit := func(i int, failed bool) error {
		log = append(log, fmt.Sprintf("exit %d %v", i, failed))
		return nil
	}
	if _, err := r.RunScript("q.js", `function a() { tick(function c() {}); } function b() { throw new Error("boom"); } function d() {}
		tick(a, 1, 2); tick(b); tick(d);`); err != nil {
		t.Fatal(err)
	}
	if err := r.RunCallbacksObserved(q, nil, enter, exit); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("run: %v", err)
	}
	if got := r.CallbackCount(q); got != 2 {
		t.Fatalf("after the throw %d calls are queued, want 2 (d and c)", got)
	}
	refuse = "d"
	if err := r.RunCallbacksObserved(q, nil, enter, exit); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("refused run: %v", err)
	}
	refuse = ""
	if err := r.RunCallbacksObserved(q, nil, enter, exit); err != nil {
		t.Fatal(err)
	}
	if got := r.CallbackCount(q); got != 0 {
		t.Fatalf("%d calls left", got)
	}
	want := "enter 0 a [1,2] of 3|exit 0 false|enter 1 b none of 4|exit 1 true|enter 0 d none of 2|enter 0 c none of 1|exit 0 false"
	if got := strings.Join(log, "|"); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

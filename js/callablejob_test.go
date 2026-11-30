package js

import (
	"errors"
	"strings"
	"testing"
)

// TestQueueJob: a function with FastQueueJob queues its one function argument as a callable job in
// machine code (its Go function running for few of the hot calls); the jobs run in order with the
// promise jobs, with no arguments and this undefined, each under the continuation-preserved data
// current when it was queued; a throw goes to the job error handler and the queue runs on, unless
// the handler returns an error.
func TestQueueJob(t *testing.T) {
	r := newRT(t, WithManualJobs())
	calls := 0
	qm, err := r.NewMethod("qm", 1, func(call FunctionCall) (Value, error) {
		calls++
		if !call.Argument(0).IsFunction() {
			return Value{}, r.ThrowTypeError("not a function")
		}
		return Value{}, r.QueueJob(call.Argument(0))
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetFastPath(qm, FastQueueJob, FastPathData{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("qm", qm); err != nil {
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
	var thrown []string
	stop := errors.New("stop")
	r.SetJobErrorHandler(func(ex Value) error {
		s := ex.String()
		thrown = append(thrown, s)
		if s == "stop" {
			return stop
		}
		return nil
	})
	run := func(src string) string {
		t.Helper()
		if _, err := r.RunScript("q.js", `(function () { "use strict"; `+src+"})()"); err != nil {
			t.Fatal(err)
		}
		var out []string
		if err := r.PerformMicrotaskCheckpoint(); errors.Is(err, stop) {
			out = append(out, "stopped")
		} else if err != nil {
			t.Fatal(err)
		}
		v, err := r.RunScript("out.js", `log.splice(0).join()`)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, thrown...)
		thrown = nil
		return strings.Join(append(out, v.String()), "|")
	}
	if _, err := r.RunScript("log.js", `"use strict"; var log = [];
function f(n) { return function () { log.push(n + ":" + getData() + ":" + arguments.length); }; }
function g(n) { return function (x) { log.push(n + ":" + x + ":" + (this === undefined)); }; }
function quiet() {}`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ src, want string }{
		{`qm(g("a")); Promise.resolve(1).then(function (v) { log.push("p" + v); }); qm(f("b")); Promise.reject(2).catch(function (v) { log.push("r" + v); });`,
			"a:undefined:true,p1,b:undefined:0,r2"},
		{`qm(function () { log.push("x"); qm(g("y")); Promise.resolve().then(function () { log.push("z"); }); }); qm(g("w"));`,
			"x,w:undefined:true,y:undefined:true,z"},
		{`setData("d1"); qm(f(1)); setData("d2"); qm(f(2)); setData(undefined); qm(f(3));`,
			"1:d1:0,2:d2:0,3:undefined:0"},
		{`qm(g(1)); qm(function () { throw new Error("boom"); }); qm(g(2)); qm(function () { throw 7; }); qm(g(3));`,
			"Error: boom|7|1:undefined:true,2:undefined:true,3:undefined:true"},
		{`qm(g(1)); qm(function () { throw "stop"; }); qm(g(2));`, "stopped|stop|1:undefined:true"},
		{``, "2:undefined:true"},
		{`try { qm(1); } catch (e) { log.push(e.constructor.name); } try { qm(); } catch (e) { log.push(e.constructor.name); }`,
			"TypeError,TypeError"},
		{`qm(function () { return Promise.resolve(5); }); qm(async function () { log.push("async"); });`, "async"},
		{`for (var i = 0; i < 3000; i++) { var o = {k: i}; qm(function (o) { return function () { if (o.k % 1000 == 0) log.push(o.k); }; }(o)); }`,
			"0,1000,2000"},
	} {
		if got := run(c.src); got != c.want {
			t.Fatalf("%s: got %s, want %s", c.src, got, c.want)
		}
	}
	t.Logf("the Go function ran %d times", calls)
	if calls > 100 {
		t.Fatalf("the Go function ran %d times: the fast path did not answer", calls)
	}
}

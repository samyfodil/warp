package js

import (
	"strings"
	"testing"
)

type recordConsole struct {
	calls []string
}

func (c *recordConsole) ConsoleCall(method string, args []Value, ctx ConsoleContext) error {
	parts := []string{method}
	for _, a := range args {
		parts = append(parts, a.String())
	}
	if ctx.ID != 0 {
		parts = append(parts, "@"+ctx.Name)
	}
	c.calls = append(c.calls, strings.Join(parts, " "))
	return nil
}

func TestConsoleShape(t *testing.T) {
	r := newRT(t)
	got := must(t)(r.RunString(`[
		Object.keys(console).join(),
		Object.prototype.toString.call(console),
		Object.getOwnPropertyNames(Object.getPrototypeOf(console)).length,
		Object.getPrototypeOf(Object.getPrototypeOf(console)) === Object.prototype,
		JSON.stringify(Object.getOwnPropertyDescriptor(globalThis, "console")),
		console.log.length + "/" + console.context.length + "/" + console.log.name,
		Object.getOwnPropertyNames(console.log).join(),
		(() => { try { new console.log(); return "constructed" } catch (e) { return e.constructor.name } })(),
		console.log("ignored") === undefined,
	].join(" | ")`)).String()
	want := "debug,error,info,log,warn,dir,dirxml,table,trace,group,groupCollapsed,groupEnd,clear,count,countReset,assert,profile,profileEnd,time,timeLog,timeEnd,timeStamp,context,createTask | [object console] | 0 | true | " +
		`{"writable":true,"enumerable":false,"configurable":true}` + " | 0/1/log | length,name | TypeError | true"
	got = strings.Replace(got, `{"value":{},`, "{", 1)
	if got != want {
		t.Errorf("console:\n got %s\nwant %s", got, want)
	}
}

func TestConsoleDelegate(t *testing.T) {
	r := newRT(t)
	rec := &recordConsole{}
	r.SetConsoleDelegate(rec)
	if _, err := r.RunString(`
		console.log("a", 1); console.timeEnd("t");
		const c = console.context("ctx"); c.warn("w"); c.dirXml("x");
		Object.keys(c).join();
	`); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(rec.calls, "; "), "log a 1; timeEnd t; warn w @ctx; dirXml x @ctx"; got != want {
		t.Errorf("calls %q, want %q", got, want)
	}
	got := must(t)(r.RunString(`const t1 = console.createTask("a"), t2 = console.createTask("b");
		[t1.run === t2.run, t1.run(() => 42), t1.run.name, t1.run.length, Object.keys(t1).join(),
		 (() => { try { console.createTask("") } catch (e) { return e.constructor.name + ": " + e.message } })(),
		 (() => { try { t1.run(1) } catch (e) { return e.message } })(),
		 (() => { try { t1.run.call({}, () => 1) } catch (e) { return e.message } })(),
		 Object.keys(console.context()).length, console.context().log === console.context().log].join(" | ")`)).String()
	want := "true | 42 | run | 0 | run | Error: First argument must be a non-empty string. | First argument must be a function. | 'run' called with illegal receiver. | 22 | false"
	if got != want {
		t.Errorf("tasks and contexts:\n got %s\nwant %s", got, want)
	}
	r.SetConsoleDelegate(nil)
	if _, err := r.RunString(`console.log("dropped")`); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 4 {
		t.Errorf("a call reached a removed delegate: %q", rec.calls)
	}
}

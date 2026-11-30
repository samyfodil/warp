package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"strings"
	"testing"
)

// finRegVM runs main in a VM whose arena is small enough that the churn forces collections, and
// returns the VM for follow-up EvalScript probes.
func finRegVM(t *testing.T, main string, opts ...Option) *VM {
	t.Helper()
	prog, err := parser.Parse("test.js", main)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(6<<20, 1<<17), opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return v
}

func finRegProbe(t *testing.T, v *VM, src string) string {
	t.Helper()
	res, err := v.EvalScript(src)
	if err != nil {
		t.Fatalf("probe %q: %v", src, err)
	}
	return v.ToString(res)
}

// finRegChurn allocates enough short-lived garbage to force several collections of finRegVM's arena.
const finRegChurn = `
	function churn() { var s = 0; for (var j = 0; j < 150000; j++) { var o = { a: [j, j + 1], b: "x" + j }; s += o.a.length } return s }
	churn();
`

// TestFinalizationRegistryCleanup: a FinalizationRegistry holds its targets weakly. Once the program
// drops a registered object, a collection finds its target dead and queues the cleanup job, and the
// job drain (after main, as HostEnqueueFinalizationRegistryCleanupJob asks) calls the callback with
// the held value — never synchronously inside the collection. Live targets, unregistered records and
// a token that is the target itself (the common `register(obj, held, obj)` idiom) behave per spec.
//
// Ablate: drop vm.finRegWeakPass() from collect() — nothing is ever found collected and every
// "cleaned" count reads 0.
func TestFinalizationRegistryCleanup(t *testing.T) {
	main := `
		var log = [], during = -1;
		var reg = new FinalizationRegistry(function (held) { log.push(held) });
		(function () { for (var i = 0; i < 200; i++) { var o = {}; reg.register(o, "h" + i, o) } })();
		var keep = {}; reg.register(keep, "kept", keep);
		var tok = {}; (function () { reg.register({}, "unregistered", tok) })();
		var unreg = reg.unregister(tok);
	` + finRegChurn + `
		during = log.length;
	`
	for _, tr := range stackTiers {
		v := finRegVM(t, main, tr.opts...)
		if got := finRegProbe(t, v, `String(during)`); got != "0" {
			t.Errorf("[%s] %s callbacks ran during main, before the job drain", tr.name, got)
		}
		if got := finRegProbe(t, v, `String(unreg)`); got != "true" {
			t.Errorf("[%s] unregister: %s", tr.name, got)
		}
		cleaned := finRegProbe(t, v, `String(log.length)`)
		if cleaned == "0" {
			t.Errorf("[%s] no cleanup callback ran after the churn", tr.name)
		}
		if got := finRegProbe(t, v, `String(log.indexOf("kept") < 0 && log.indexOf("unregistered") < 0 && log.every(function (h) { return /^h\d+$/.test(h) }))`); got != "true" {
			t.Errorf("[%s] wrong records cleaned: %s", tr.name, finRegProbe(t, v, `log.join()`))
		}
		// Each collected record is cleaned exactly once: a second churn adds none of the same.
		finRegProbe(t, v, finRegChurn)
		if got := finRegProbe(t, v, `var seen = {}, dup = false; log.forEach(function (h) { if (seen[h]) dup = true; seen[h] = true }); String(dup)`); got != "false" {
			t.Errorf("[%s] a record was cleaned twice", tr.name)
		}
		if got := finRegProbe(t, v, `String(typeof keep)`); got != "object" {
			t.Errorf("[%s] keep: %s", tr.name, got)
		}
		t.Logf("[%s] cleaned %s of 200", tr.name, finRegProbe(t, v, `String(log.length)`))
	}
}

// TestFinalizationRegistryCallbackThrows: a throwing cleanup callback ends the job with its error, and
// the job drain reports it (Run returns it); the records still due are cleaned by a later drain.
func TestFinalizationRegistryCallbackThrows(t *testing.T) {
	prog, err := parser.Parse("test.js", `
		var calls = 0;
		var reg = new FinalizationRegistry(function (held) { calls++; throw new Error("cb " + held) });
		(function () { for (var i = 0; i < 50; i++) reg.register({}, i) })();
	`+finRegChurn)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(6<<20, 1<<17))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	_, err = v.Run()
	te, ok := err.(*ThrownError)
	if !ok {
		t.Fatalf("Run: got %v, want the callback's throw", err)
	}
	if msg, _ := v.GetProperty(te.Value, "message"); !strings.HasPrefix(v.ToString(msg), "cb ") {
		t.Fatalf("thrown %q", v.ToString(msg))
	}
	if got := finRegProbe(t, v, `String(calls)`); got != "1" {
		t.Fatalf("calls after the first drain: %s", got)
	}
	if err := v.RunJobs(); err == nil {
		t.Fatal("the next drain should run the next due record, which throws too")
	}
	if got := finRegProbe(t, v, `String(calls)`); got != "2" {
		t.Fatalf("calls after the second drain: %s", got)
	}
}

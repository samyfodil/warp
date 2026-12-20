package runtime

import (
	"path"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// recordRejects installs on v a promise reject callback that renders each of its calls as
// "rej(reason,handled)" for the HostPromiseRejectionTracker's ("reject": false, "handle": true) into
// the slice it returns.
func recordRejects(t *testing.T, v *VM) *[]string {
	t.Helper()
	recs := &[]string{}
	fn, err := v.DefineHostFunc(func(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
		reason, handled := arg(args, 2), vm.toNumber(arg(args, 0)) == PromiseHandlerAddedAfterReject
		if handled {
			reason = vm.PromiseResult(arg(args, 1))
		}
		*recs = append(*recs, "rej("+vm.ToString(reason)+","+strconv.FormatBool(handled)+")")
		return value.Undefined, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v.SetPromiseRejectCallback(fn)
	return recs
}

// hostVM is a VM whose import resolver serves files by absolute path, a specifier resolving against
// the directory of its referrer; "throw-me" makes the resolver throw a value of its own.
func hostVM(t *testing.T, files map[string]string) *VM {
	t.Helper()
	v := New(mem.New(1<<22, 1<<16))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.SetImportResolver(func(referrer, spec string) (*bytecode.Artifact, string, error) {
		if spec == "throw-me" {
			e, err := v.newError("RangeError", "from the host")
			if err != nil {
				return nil, "", err
			}
			return nil, "", &ThrownError{Value: e}
		}
		key := spec
		if !strings.HasPrefix(key, "/") {
			key = path.Join(path.Dir(referrer), spec)
		}
		src, ok := files[key]
		if !ok {
			return nil, "", &notFound{key}
		}
		p, err := parser.ParseModule(key, src)
		if err != nil {
			return nil, "", err
		}
		a, err := compiler.CompileModule(p)
		return a, key, err
	})
	return v
}

type notFound struct{ key string }

func (e *notFound) Error() string { return "no module " + e.key }

// TestModuleHostEntries covers the host's side of the module loader: import() from Go against a
// referrer, import() in a named script (resolved against the script, even from a function run later),
// the import.meta hook, a resolver's own thrown value, synchronous evaluation, and module states.
func TestModuleHostEntries(t *testing.T) {
	v := hostVM(t, map[string]string{
		"/app/main.mjs":    `import { x } from "./lib/x.mjs"; export const seen = x + ":" + import.meta.where;`,
		"/app/lib/x.mjs":   `export const x = "x";`,
		"/app/lib/bad.mjs": `import "./missing.mjs"; export const never = 1;`,
		"/app/tla.mjs":     `export const later = await Promise.resolve("t");`,
	})
	v.SetImportMetaHook(func(p string, meta value.Value) error {
		s, err := v.AllocString(path.Base(p))
		if err != nil {
			return err
		}
		return v.SetProperty(meta, "where", s)
	})
	settled := func(p value.Value) (value.Value, uint32) {
		t.Helper()
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		c := v.promiseCellOf(p)
		return v.PromiseResult(p), v.readU32(c, value.PromStateOff)
	}

	p, err := v.ImportModule("/app/", "./main.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if ns, st := settled(p); st != value.PromiseFulfilled {
		t.Fatalf("import main: state %d", st)
	} else if s, _ := v.GetProperty(ns, "seen"); v.toString(s) != "x:main.mjs" {
		t.Fatalf("seen = %q", v.toString(s))
	}
	if st := v.ModuleStateOf("/app/main.mjs"); st != ModuleEvaluated {
		t.Fatalf("state %d", st)
	}
	if st := v.ModuleStateOf("/app/nope.mjs"); st != ModuleAbsent {
		t.Fatalf("absent state %d", st)
	}

	// import() in a named script, from a function called after the script returned.
	f, err := v.EvalScriptNamed("/app/lib/script.js", `(function () { return import("./x.mjs"); })`)
	if err != nil {
		t.Fatal(err)
	}
	p, err = v.Call(f, value.Undefined, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ns, st := settled(p); st != value.PromiseFulfilled {
		t.Fatalf("import from a script: state %d (%s)", st, v.toString(ns))
	}

	// The resolver's thrown value is what the importer sees.
	p, err = v.ImportModule("", "throw-me", nil)
	if err != nil {
		t.Fatal(err)
	}
	if reason, st := settled(p); st != value.PromiseRejected {
		t.Fatalf("throw-me: state %d", st)
	} else if n, _ := v.GetProperty(reason, "name"); v.toString(n) != "RangeError" {
		t.Fatalf("throw-me rejected with %s", v.toString(reason))
	}

	// A module whose static dependency cannot be loaded rejects its import(), and nothing else: the
	// module's own evaluation promise is the engine's, no rejection for the host's tracker.
	recs := recordRejects(t, v)
	p, err = v.ImportModule("", "/app/lib/bad.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	v.markHandled(v.promiseCellOf(p)) // the importer handles its import()
	if _, st := settled(p); st != value.PromiseRejected {
		t.Fatalf("bad import: state %d", st)
	}
	for _, r := range *recs {
		if !strings.HasSuffix(r, ",true)") {
			t.Fatalf("an unhandled rejection was reported: %s", r)
		}
	}
	v.SetPromiseRejectCallback(value.Undefined)
	if st := v.ModuleStateOf("/app/lib/bad.mjs"); st != ModuleErrored {
		t.Fatalf("bad state %d", st)
	}

	// Synchronous evaluation: a namespace, or for top-level await the evaluation promise.
	ns, err := v.EvaluateModule("/app/main.mjs", "./lib/x.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := v.GetProperty(ns, "x"); v.toString(x) != "x" {
		t.Fatalf("EvaluateModule x = %s", v.toString(x))
	}
	res, err := v.EvaluateModule("", "/app/tla.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.promiseCellOf(res) == 0 {
		t.Fatalf("EvaluateModule of a top-level-await module gave %s, not its promise", v.toString(res))
	}
}

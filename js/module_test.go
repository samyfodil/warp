package js

import (
	"errors"
	"path"
	"strings"
	"testing"
)

// mapHost is a ModuleHost over an in-memory file tree: keys are absolute paths, and a specifier
// resolves against the directory of its referrer.
func mapHost(t *testing.T, r *Runtime, files map[string]string) ModuleHost {
	return ModuleHost{
		Resolve: func(req ModuleRequest) (string, error) {
			key := req.Specifier
			if !strings.HasPrefix(key, "/") {
				key = path.Join(path.Dir(req.Referrer), key)
			}
			if _, ok := files[key]; !ok {
				if req.Specifier == "throw-me" {
					e, err := r.NewError("Error", "custom failure")
					if err != nil {
						return "", err
					}
					if err := e.Set("code", "E_CUSTOM"); err != nil {
						return "", err
					}
					return "", r.Throw(e)
				}
				return "", errors.New("no module " + key)
			}
			return key, nil
		},
		Load: func(key string) (string, error) { return files[key], nil },
		ImportMeta: func(key string, meta Value) error {
			return meta.Set("url", "file://"+key)
		},
	}
}

func TestModuleHost(t *testing.T) {
	t.Run("bytecode", func(t *testing.T) { testModuleHost(t, newRT(t, WithInterpreterOnly())) })
	t.Run("native", func(t *testing.T) { testModuleHost(t, newRT(t)) })
}

func testModuleHost(t *testing.T, r *Runtime) {
	var log []string
	r.Set("log", must(t)(r.NewFunction("log", func(c FunctionCall) (Value, error) {
		log = append(log, c.Argument(0).String())
		return Value{}, nil
	})))
	r.SetModuleHost(mapHost(t, r, map[string]string{
		"/a/main.mjs":   `import { x } from "./lib/x.mjs"; export * from "./lib/re.mjs"; log("main " + x + " " + import.meta.url);`,
		"/a/lib/x.mjs":  `import { y } from "./y.mjs"; export const x = "x" + y; log("x");`,
		"/a/lib/y.mjs":  `export const y = "y"; log("y");`,
		"/a/lib/re.mjs": `export const re = 1;`,
		"/a/lib/rx.mjs": `export { y as ry } from "./y.mjs"; export * from "./re.mjs";`,
		"/a/nsre.mjs":   `import * as ns from "./lib/rx.mjs"; export const got = ns.ry + ns.re;`,
		"/a/tla.mjs":    `import "./lib/y.mjs"; await 0; export const t = 1;`,
		"/a/dyn.mjs":    `export const p = import("./lib/x.mjs");`,
		"/a/bad.mjs":    `export const = ;`,
	}))
	p, err := r.ImportModule("", "/a/main.mjs", nil)
	if err != nil {
		t.Fatal(err)
	}
	ns := r.vm.PromiseResult(p.v)
	if got := strings.Join(log, "|"); got != "y|x|main xy file:///a/main.mjs" {
		t.Fatalf("log %q", got)
	}
	if v := must(t)(r.wrap(ns)).tGet(t, "re"); v.tInt(t) != 1 {
		t.Fatalf("re = %v", v)
	}

	// A namespace's re-exports resolve against the module that re-exports them, not the importer.
	if ns, _, err := r.EvaluateModule("", "/a/nsre.mjs", nil, nil); err != nil || ns.tGet(t, "got").String() != "y1" {
		t.Fatalf("re-export namespace: %v %v", ns, err)
	}

	// Synchronous evaluation, and its refusals.
	if ns, _, err := r.EvaluateModule("/a/x", "./lib/y.mjs", nil, nil); err != nil || ns.tGet(t, "y").String() != "y" {
		t.Fatalf("EvaluateModule: %v %v", ns, err)
	}
	var ge *ModuleGraphError
	if _, _, err := r.EvaluateModule("", "/a/tla.mjs", nil, nil); !errors.As(err, &ge) || !errors.Is(err, ErrAsyncModule) || ge.Key != "/a/tla.mjs" {
		t.Fatalf("tla graph: %v", err)
	}
	var ex *Exception
	if _, _, err := r.EvaluateModule("", "/a/bad.mjs", nil, nil); !errors.As(err, &ex) || !strings.HasPrefix(ex.Message(), "SyntaxError") {
		t.Fatalf("bad module: %v", err)
	}
	if _, _, err := r.EvaluateModule("", "throw-me", nil, nil); !errors.As(err, &ex) || ex.Value().tGet(t, "code").String() != "E_CUSTOM" {
		t.Fatalf("host error: %v", err)
	}

	// import() in a named script resolves against the script's name, even from a function it made
	// that runs later.
	f, err := r.RunScript("/a/script.js", `(function () { return import("./lib/re.mjs"); })`)
	if err != nil {
		t.Fatal(err)
	}
	p, err = f.Call(Value{})
	if err != nil {
		t.Fatal(err)
	}
	if v := must(t)(r.wrap(r.vm.PromiseResult(p.v))).tGet(t, "re"); v.tInt(t) != 1 {
		t.Fatalf("import() from a script: %v", v)
	}
	// The host's own error is what import() rejects with.
	p, err = r.RunScript("/a/s2.js", `import("throw-me").catch(e => e.code)`)
	if err != nil {
		t.Fatal(err)
	}
	if v := must(t)(r.wrap(r.vm.PromiseResult(p.v))); v.String() != "E_CUSTOM" {
		t.Fatalf("rejection: %v", v)
	}
	// A dynamic import() in a module resolves against that module when its load job runs.
	ns2, _, err := r.EvaluateModule("", "/a/dyn.mjs", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if v := must(t)(r.wrap(r.vm.PromiseResult(ns2.tGet(t, "p").v))).tGet(t, "x"); v.String() != "xy" {
		t.Fatalf("dynamic import in a module: %v", v)
	}
}

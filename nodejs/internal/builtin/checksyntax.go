package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// CheckSyntax is node's internal/main/check_syntax: `node --check file` (-c), or with no file or "-"
// the program stdin gives. It prepares the main thread's execution and compiles the program in its
// module format, running none of it. checkSyntax is an async function: the SyntaxError it throws
// rejects its promise, which nothing handles.
func CheckSyntax(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/check_syntax")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	return m.main.In("", 25, 1, func() error {
		prepare, err := m.l.Get(m.preExec, "prepareMainThreadExecution")
		if err != nil {
			return err
		}
		if _, err := m.l.Call(prepare, js.Value{}, "prepareMainThreadExecution", r.Bool(true)); err != nil {
			return err
		}
		proc, err := r.Get("process")
		if err != nil {
			return err
		}
		argv, err := m.l.Get(proc, "argv")
		if err != nil {
			return err
		}
		first, err := argv.Get("1")
		if err != nil {
			return err
		}
		if !first.ToBoolean() || first.IsString() && first.String() == "-" {
			m.main.At("", 42, 3)
			if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
				return err
			}
			m.main.At("", 44, 3)
			return m.loadESMIfNeeded(func() error { return m.checkStdin() })
		}
		m.main.At("", 30, 26)
		path, err := Require(r, "path")
		if err != nil {
			return err
		}
		resolved, err := m.l.Invoke(path, "resolve", "path.resolve", first)
		if err != nil {
			return err
		}
		if err := argv.Set("1", resolved); err != nil {
			return err
		}
		m.main.At("", 33, 20)
		loader, err := Require(r, "internal/modules/cjs/loader")
		if err != nil {
			return err
		}
		module, err := m.l.Get(loader, "Module")
		if err != nil {
			return err
		}
		resolveFilename, err := m.l.Get(module, "_resolveFilename")
		if err != nil {
			return err
		}
		filename, err := m.l.Call(resolveFilename, js.Value{}, "resolveCJSModuleName", resolved)
		if err != nil {
			return err
		}
		m.main.At("", 36, 21)
		fs, err := Require(r, "fs")
		if err != nil {
			return err
		}
		source, err := m.l.Invoke(fs, "readFileSync", "fs.readFileSync", filename, m.l.Key("utf-8"))
		if err != nil {
			return err
		}
		m.main.At("", 38, 3)
		if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
			return err
		}
		m.main.At("", 40, 3)
		return m.loadESMIfNeeded(func() error {
			_, err := m.checkSyntax(source, filename)
			return err
		})
	})
}

// loadESMIfNeeded is check_syntax's loadESMIfNeeded(cb): cb, the arrow function the main passes,
// through the ESM loader when --import preloads modules.
func (m *mainModule) loadESMIfNeeded(cb func() error) error {
	return m.main.In("loadESMIfNeeded", 50, 30, func() error {
		arrow := func() error { return m.main.In("", 40, 25, cb) }
		if len(OptionList(m.r, "--import")) == 0 {
			m.main.At("loadESMIfNeeded", 56, 3)
			return arrow()
		}
		m.main.At("loadESMIfNeeded", 53, 37)
		runMain, err := Require(m.r, "internal/modules/run_main")
		if err != nil {
			return err
		}
		f, err := m.r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) { return js.Value{}, arrow() })
		if err != nil {
			return err
		}
		return m.call(runMain, "runEntryPointWithESMLoader", f)
	})
}

// checkStdin is the main's `readStdin((code) => { checkSyntax(code, '[stdin]'); })`.
func (m *mainModule) checkStdin() error {
	r := m.r
	execution, err := Require(r, "internal/process/execution")
	if err != nil {
		return err
	}
	onCode, err := r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		code := c.Argument(0)
		return js.Value{}, m.main.In("", 45, 5, func() error {
			_, err := m.checkSyntax(code, m.l.Key("[stdin]"))
			return err
		})
	})
	if err != nil {
		return err
	}
	return m.main.In("", 44, 25, func() error { return m.call(execution, "readStdin", onCode) })
}

// checkSyntax is check_syntax's async checkSyntax(source, filename), its promise: the format is
// --input-type's for stdin and --eval, else what the ESM resolver says of the file, which it awaits.
func (m *mainModule) checkSyntax(source, filename js.Value) (js.Value, error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	err = m.main.In("checkSyntax", 61, 7, func() error {
		if name := filename.String(); name == "[stdin]" || name == "[eval]" {
			m.main.At("checkSyntax", 62, 14)
			format := "commonjs"
			if OptionString(r, "--input-type") == "module" {
				format = "module"
			}
			return m.compileChecked(source, filename, m.l.Key(format))
		}
		m.main.At("checkSyntax", 66, 25)
		resolve, err := Require(r, "internal/modules/esm/resolve")
		if err != nil {
			return err
		}
		url, err := Require(r, "internal/url")
		if err != nil {
			return err
		}
		pathToFileURL, err := m.l.Get(url, "pathToFileURL")
		if err != nil {
			return err
		}
		fileURL, err := m.l.Call(pathToFileURL, js.Value{}, "pathToFileURL", filename)
		if err != nil {
			return err
		}
		href, err := m.l.Invoke(fileURL, "toString", "pathToFileURL(...).toString")
		if err != nil {
			return err
		}
		defaultResolve, err := m.l.Get(resolve, "defaultResolve")
		if err != nil {
			return err
		}
		resolved, err := m.l.Call(defaultResolve, js.Value{}, "defaultResolve", href)
		if err != nil {
			return err
		}
		reject := func(e js.Value) error { return r.RejectPromise(p, e) }
		return goutil.Await(r, resolved, func(v js.Value) error {
			err := m.main.In("checkSyntax", 66, 11, func() error {
				u, err := m.l.Get(v, "url")
				if err != nil {
					return err
				}
				m.main.At("checkSyntax", 67, 18)
				urlCtor, err := m.l.Get(url, "URL")
				if err != nil {
					return err
				}
				parsed, err := r.New(urlCtor, u)
				if err != nil {
					return err
				}
				getFormat, err := Require(r, "internal/modules/esm/get_format")
				if err != nil {
					return err
				}
				defaultGetFormat, err := m.l.Get(getFormat, "defaultGetFormat")
				if err != nil {
					return err
				}
				format, err := m.l.Call(defaultGetFormat, js.Value{}, "defaultGetFormat", parsed)
				if err != nil {
					return err
				}
				return goutil.Await(r, format, func(format js.Value) error {
					err := m.main.In("checkSyntax", 67, 12, func() error { return m.compileChecked(source, filename, format) })
					return goutil.Complete(r, p, js.Value{}, err)
				}, reject)
			})
			if err != nil {
				return goutil.Complete(r, p, js.Value{}, err)
			}
			return nil
		}, reject)
	})
	if err != nil {
		return p, goutil.Complete(r, p, js.Value{}, err)
	}
	if name := filename.String(); name == "[stdin]" || name == "[eval]" {
		return p, r.ResolvePromise(p, js.Value{})
	}
	return p, nil
}

// compileChecked is checkSyntax's compile of source in format: a ModuleWrap for a module, wrapSafe
// for the rest.
func (m *mainModule) compileChecked(source, filename, format js.Value) error {
	r := m.r
	if format.IsString() && format.String() == "module" {
		m.main.At("checkSyntax", 71, 26)
		binding, err := Binding(r, "module_wrap")
		if err != nil {
			return err
		}
		moduleWrap, err := m.l.Get(binding, "ModuleWrap")
		if err != nil {
			return err
		}
		m.main.At("checkSyntax", 72, 5)
		zero := r.Number(0)
		_, err = r.New(moduleWrap, filename, js.Value{}, source, zero, zero)
		return err
	}
	m.main.At("checkSyntax", 76, 3)
	loader, err := Require(r, "internal/modules/cjs/loader")
	if err != nil {
		return err
	}
	wrapSafe, err := m.l.Get(loader, "wrapSafe")
	if err != nil {
		return err
	}
	_, err = m.l.Call(wrapSafe, js.Value{}, "wrapSafe", filename, source, js.Value{}, format)
	return err
}

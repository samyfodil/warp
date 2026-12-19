package builtin

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// RunMainModule is node's internal/main/run_main_module: it prepares the main thread's execution and
// runs process.argv[1] as the main module through Module.runMain, as node does for `node file`.
func RunMainModule(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/run_main_module"),
		pre: goutil.NewFrames(r, "node:internal/process/pre_execution")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	if m.process, err = processObject(r); err != nil {
		return err
	}
	isEntryURL, _ := OptionValue("--entry-url").(bool)
	return m.main.In("", 15, 19, func() error {
		var entry js.Value
		err := m.pre.In("prepareMainThreadExecution", 47, 10, func() error {
			return m.pre.In("prepareExecution", 97, 21, func() (err error) {
				entry, err = m.prepareExecution(!isEntryURL)
				return err
			})
		})
		if err != nil {
			return err
		}
		m.main.At("", 17, 1)
		if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
			return err
		}
		m.main.At("", 20, 1)
		if err := m.resetRegExpStatics(); err != nil {
			return err
		}
		if isEntryURL {
			m.main.At("", 23, 3)
			util, err := Require(r, "internal/util")
			if err != nil {
				return err
			}
			if err := m.call(util, "emitExperimentalWarning", m.l.Key("--entry-url")); err != nil {
				return err
			}
		}
		m.main.At("", 33, 47)
		loader, err := Require(r, "internal/modules/cjs/loader")
		if err != nil {
			return err
		}
		module, err := m.l.Get(loader, "Module")
		if err != nil {
			return err
		}
		_, err = m.l.Invoke(module, "runMain", "require(...).Module.runMain", entry)
		return err
	})
}

type mainModule struct {
	r                *js.Runtime
	l                *goutil.Lib
	main, pre        *goutil.Frames
	preExec, process js.Value
}

// call is the plain call fn(...args) of the function exports.fn.
func (m *mainModule) call(exports js.Value, fn string, args ...js.Value) error {
	f, err := m.l.Get(exports, fn)
	if err != nil {
		return err
	}
	_, err = m.l.Call(f, js.Value{}, fn, args...)
	return err
}

// prepareExecution is what warp runs of node's prepareExecution, at its lines: warp builds the
// process object itself rather than running node's bootstrap, so this is patchProcessObject's
// expansion of process.argv[1] into the main entry's absolute path, initializeDns, the main thread's
// IPC channels (process.send and the channel of a forked child, a cluster worker's link to its
// primary) and setupUserModules (the CommonJS and ES module loaders, --require and --import, frozen
// intrinsics). It returns the main entry: the expanded process.argv[1], or undefined.
func (m *mainModule) prepareExecution(expandArgv1 bool) (js.Value, error) {
	const fn = "prepareExecution"
	var entry js.Value
	if expandArgv1 {
		var err error
		if entry, err = m.expandArgv1(); err != nil {
			return js.Value{}, err
		}
	}
	m.pre.At(fn, 121, 33)
	dns, err := Require(m.r, "internal/dns/utils")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.l.Invoke(dns, "initializeDns", "require(...).initializeDns"); err != nil {
		return js.Value{}, err
	}
	for _, step := range []struct {
		name      string
		line, col int
	}{{"setupChildProcessIpcChannel", 136, 5}, {"initializeClusterIPC", 140, 5}, {"setupUserModules", 151, 5}} {
		m.pre.At(fn, step.line, step.col)
		if err := m.call(m.preExec, step.name); err != nil {
			return js.Value{}, err
		}
	}
	return entry, nil
}

// expandArgv1 is patchProcessObject's process.argv[1] = path.resolve(process.argv[1]) for an
// argument that is no option, an error of which it ignores. It returns the path, or undefined.
func (m *mainModule) expandArgv1() (js.Value, error) {
	argv, err := m.l.Get(m.process, "argv")
	if err != nil {
		return js.Value{}, err
	}
	arg, err := goutil.Get(m.r, argv, m.r.Number(1))
	if err != nil || !arg.ToBoolean() || arg.IsString() && strings.HasPrefix(arg.String(), "-") {
		return js.Value{}, err
	}
	path, err := Require(m.r, "path")
	if err != nil {
		return js.Value{}, err
	}
	entry, err := m.l.Invoke(path, "resolve", "path.resolve", arg)
	if err == nil {
		err = goutil.Set(m.r, argv, m.r.Number(1), entry)
	}
	if _, thrown := goutil.Thrown(err); thrown {
		return entry, nil
	}
	return entry, err
}

// resetRegExpStatics is RegExpPrototypeExec(/^/, "") on the empty string: the RegExp statics
// (RegExp.lastMatch, RegExp.input, ...) reset before user code runs.
func (m *mainModule) resetRegExpStatics() error {
	prim, err := Primordials(m.r)
	if err != nil {
		return err
	}
	exec, err := prim.Get("RegExpPrototypeExec")
	if err != nil {
		return err
	}
	rx, err := m.r.RegExpLiteral("^", "")
	if err != nil {
		return err
	}
	_, err = m.r.Call(exec, js.Value{}, rx, m.l.Key(""))
	return err
}

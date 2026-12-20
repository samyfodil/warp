package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// RunMainModule is node's internal/main/run_main_module: it prepares the main thread's execution and
// runs process.argv[1] as the main module through Module.runMain, as node does for `node file`.
func RunMainModule(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/run_main_module")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	isEntryURL, _ := OptionValue("--entry-url").(bool)
	return m.main.In("", 15, 19, func() error {
		prepare, err := m.l.Get(m.preExec, "prepareMainThreadExecution")
		if err != nil {
			return err
		}
		entry, err := m.l.Call(prepare, js.Value{}, "prepareMainThreadExecution", r.Bool(!isEntryURL))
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
	r       *js.Runtime
	l       *goutil.Lib
	main    *goutil.Frames
	preExec js.Value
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

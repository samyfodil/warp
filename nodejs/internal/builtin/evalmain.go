package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// EvalString is node's internal/main/eval_string: `node -e code` (or -p) without -i. It prepares the
// main thread's execution, puts the builtin modules on the global object, and evaluates the
// --eval code as --input-type and --experimental-strip-types say.
func EvalString(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/eval_string")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	return m.main.In("", 26, 1, func() error {
		if err := m.call(m.preExec, "prepareMainThreadExecution"); err != nil {
			return err
		}
		m.main.At("", 27, 1)
		helpers, err := Require(r, "internal/modules/helpers")
		if err != nil {
			return err
		}
		global, err := r.GlobalObject()
		if err != nil {
			return err
		}
		if err := m.call(helpers, "addBuiltinLibsToObject", global, m.l.Key("<eval>")); err != nil {
			return err
		}
		m.main.At("", 28, 1)
		if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
			return err
		}
		code := OptionString(r, "--eval")
		shouldLoadESM := len(OptionList(r, "--import")) > 0 || len(OptionList(r, "--experimental-loader")) > 0
		return m.evalCode("[eval]", code, shouldLoadESM, evalSites{module: [2]int{37, 3}, moduleTS: [2]int{39, 3},
			script: [2]int{71, 3}, cryptoTest: [2]int{43, 35}, cryptoDefine: [2]int{56, 5}})
	})
}

// EvalStdin is node's internal/main/eval_stdin: `node` with its program on stdin, which is not a
// terminal. It evaluates what stdin gives once it ends, as EvalString evaluates --eval's code.
func EvalStdin(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/eval_stdin")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	return m.main.In("", 21, 1, func() error {
		if err := m.call(m.preExec, "prepareMainThreadExecution"); err != nil {
			return err
		}
		m.main.At("", 22, 1)
		if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
			return err
		}
		execution, err := Require(r, "internal/process/execution")
		if err != nil {
			return err
		}
		onCode, err := r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
			code := c.Argument(0)
			return js.Value{}, m.main.In("", 27, 3, func() error {
				proc, err := r.Get("process")
				if err != nil {
					return err
				}
				if err := proc.Set("_eval", code); err != nil {
					return err
				}
				shouldLoadESM := len(OptionList(r, "--import")) > 0
				return m.evalCode("[stdin]", code.String(), shouldLoadESM, evalSites{module: [2]int{34, 5},
					moduleTS: [2]int{36, 5}, script: [2]int{51, 5}})
			})
		})
		if err != nil {
			return err
		}
		m.main.At("", 24, 1)
		return m.call(execution, "readStdin", onCode)
	})
}

// evalSites are where an eval main makes its calls, as line and column: the module evaluation,
// the TypeScript module one, the script one, and, for --eval, the crypto identifier's test and the
// definition of its setter.
type evalSites struct {
	module, moduleTS, script, cryptoTest, cryptoDefine [2]int
}

// evalCode is the eval mains' evaluation of code as name: an ES module with --input-type=module, a
// TypeScript one with module-typescript and type stripping, else a script (TypeScript with type
// stripping), whose crypto identifier, for --eval, is node:crypto.
func (m *mainModule) evalCode(name, code string, shouldLoadESM bool, at evalSites) error {
	r := m.r
	execution, err := Require(r, "internal/process/execution")
	if err != nil {
		return err
	}
	print, err := OptionJS(r, "--print")
	if err != nil {
		return err
	}
	inputType := OptionString(r, "--input-type")
	tsEnabled := OptionBool(r, "--experimental-strip-types")
	src := m.l.Key(code)
	switch {
	case inputType == "module":
		m.main.At("", at.module[0], at.module[1])
		return m.call(execution, "evalModuleEntryPoint", src, print)
	case inputType == "module-typescript" && tsEnabled:
		m.main.At("", at.moduleTS[0], at.moduleTS[1])
		return m.call(execution, "parseAndEvalModuleTypeScript", src, print)
	}
	if name == "[eval]" {
		usesCrypto, err := m.usesCryptoIdentifier(src, at.cryptoTest)
		if err != nil {
			return err
		}
		// warp is built with OpenSSL's API (internalBinding('config').hasOpenSSL), so the identifier
		// is node:crypto, wrapped around the code below.
		if usesCrypto {
			if print.ToBoolean() {
				code = `let crypto=require("node:crypto");{` + code + `}`
			} else {
				code = `(crypto=>{{` + code + `}})(require('node:crypto'))`
			}
			src = m.l.Key(code)
		}
	}
	evalFunction := "evalScript"
	switch {
	case inputType == "commonjs":
	case inputType == "commonjs-typescript" && tsEnabled:
		evalFunction = "parseAndEvalCommonjsTypeScript"
	case tsEnabled:
		evalFunction = "evalTypeScript"
	}
	brk, err := OptionJS(r, "--inspect-brk")
	if err != nil {
		return err
	}
	m.main.At("", at.script[0], at.script[1])
	return m.call(execution, evalFunction, m.l.Key(name), src, brk, print, r.Bool(shouldLoadESM))
}

// usesCryptoIdentifier is RegExpPrototypeExec(/\bcrypto\b/, code) !== null.
func (m *mainModule) usesCryptoIdentifier(code js.Value, at [2]int) (bool, error) {
	prim, err := Primordials(m.r)
	if err != nil {
		return false, err
	}
	exec, err := prim.Get("RegExpPrototypeExec")
	if err != nil {
		return false, err
	}
	rx, err := m.r.RegExpLiteral(`\bcrypto\b`, "")
	if err != nil {
		return false, err
	}
	m.main.At("", at[0], at[1])
	match, err := m.r.Call(exec, js.Value{}, rx, code)
	return err == nil && !match.IsNull(), err
}

package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// node 23.11.1's lib/readline/promises.js in Go: its Interface, a class extending
// internal/readline/interface's whose question returns a promise, createInterface, and the Readline
// class of internal/readline/promises. Its functions run in node's frames.

func init() {
	builtin.RegisterInternal("readline/promises", loadRLPromises)
	builtin.CoreModule("readline/promises", "readline/promises")
}

const rlPromisesScript = "node:readline/promises"

// rlpMod is readline/promises' state in a Runtime.
type rlpMod struct {
	m *ifaceMod
	f *goutil.Frames

	class, question, createFn, promise js.Value

	execT, onAbortT, cbT *js.FunctionTemplate
}

func loadRLPromises(r *js.Runtime, module js.Value) error {
	internal, err := builtin.Require(r, "internal/readline/promises")
	if err != nil {
		return err
	}
	m, err := ifaceOf(r)
	if err != nil {
		return err
	}
	p := &rlpMod{m: m, f: goutil.NewFrames(r, rlPromisesScript)}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	promise, err := prims.Get("Promise")
	if err := keep(&p.promise, promise, err); err != nil {
		return err
	}
	class, err := goutil.Subclass(r, "Interface", 4, m.class, r.NewScopedFunction, p.constructClass)
	if err := keep(&p.class, class, err); err != nil {
		return err
	}
	proto, err := p.class.Get("prototype")
	if err != nil {
		return err
	}
	question, err := r.NewMethod("question", 1, p.questionFn)
	if err := keep(&p.question, question, err); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("question", p.question, true, false, true); err != nil {
		return err
	}
	createFn, err := goutil.Function(r, "createInterface", 4, p.createInterface)
	if err := keep(&p.createFn, createFn, err); err != nil {
		return err
	}
	readline, err := m.l.Get(internal, "Readline")
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{{"Interface", p.class}, {"Readline", readline}, {"createInterface", p.createFn}} {
		if err := exports.Set(e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// in runs body as the function name of promises.js called on this, at line:col.
func (p *rlpMod) in(name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (js.Value, error) {
	return p.m.inF(p.f, name, line, col, this, callee, body)
}

// constructClass is Interface's constructor: super(input, output, completer, terminal).
func (p *rlpMod) constructClass(c js.FunctionCall) (out js.Value, err error) {
	args := []js.Value{c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)}
	return out, p.f.Construct("Interface", 32, 5, js.Value{}, func() error {
		out, err = p.m.r.Construct(p.m.class, c.NewTarget, args...)
		return err
	})
}

// questionFn is Interface.prototype.question(query, options = kEmptyObject).
func (p *rlpMod) questionFn(c js.FunctionCall) (js.Value, error) {
	this, query, options := c.This, c.Argument(0), c.Argument(1)
	return p.in("question", 35, 12, this, p.question, func(x *run) js.Value {
		if options.IsUndefined() {
			options = p.m.kEmptyObject
		}
		exec := x.Closure(&p.execT, "", 2, p.executor, x.Object("self", this, "query", query, "options", options), false)
		return x.Construct(35, 12, p.promise, exec)
	})
}

// executor is question's promise's executor.
func (p *rlpMod) executor(c js.FunctionCall) (js.Value, error) {
	resolve, reject := c.Argument(0), c.Argument(1)
	self, options := goutil.Scoped(c.Data, "self"), goutil.Scoped(c.Data, "options")
	return p.in("", 38, 20, c.This, js.Value{}, func(x *run) js.Value {
		cb := resolve
		if !options.IsNullish() && x.Get(38, 20, options, "signal").ToBoolean() {
			x.validate(39, 9, util.ValidateAbortSignal, x.Get(39, 37, options, "signal"), x.Str("options.signal"))
			if x.Get(40, 28, x.Get(40, 21, options, "signal"), "aborted").ToBoolean() {
				cause := x.Get(42, 63, x.Get(42, 56, options, "signal"), "reason")
				e := x.Construct(42, 13, p.m.abortError, js.Value{}, x.Object("cause", cause))
				return x.Call(41, 18, reject, js.Value{}, "reject", e)
			}
			onAbort := x.Closure(&p.onAbortT, "onAbort", 0, p.onAbort, x.Object("self", self, "reject", reject, "options", options), false)
			disposable := x.Call(50, 28, p.m.addAbortListener, js.Value{}, "addAbortListener", x.Get(50, 53, options, "signal"), onAbort)
			cb = x.Closure(&p.cbT, "cb", 1, p.answer, x.Object("disposable", disposable, "resolve", resolve), false)
		}
		x.SetK(58, 29, self, p.m.k.questionReject, reject)
		x.self(60, 11, 22, self, p.m.k.question, "kQuestion", goutil.Scoped(c.Data, "query"), cb)
		return js.Value{}
	})
}

// onAbort is question's onAbort: it cancels the question and rejects with an AbortError.
func (p *rlpMod) onAbort(c js.FunctionCall) (js.Value, error) {
	return p.in("onAbort", 46, 15, c.This, js.Value{}, func(x *run) js.Value {
		x.self(46, 15, 32, goutil.Scoped(c.Data, "self"), p.m.k.questionCancel, "kQuestionCancel")
		cause := x.Get(47, 68, x.Get(47, 61, goutil.Scoped(c.Data, "options"), "signal"), "reason")
		e := x.Construct(47, 18, p.m.abortError, js.Value{}, x.Object("cause", cause))
		return x.Call(47, 11, goutil.Scoped(c.Data, "reject"), js.Value{}, "reject", e)
	})
}

// answer is question's cb with a signal: it disposes of the abort listener and resolves.
func (p *rlpMod) answer(c js.FunctionCall) (js.Value, error) {
	return p.in("cb", 53, 21, c.This, js.Value{}, func(x *run) js.Value {
		x.CallK(53, 21, 36, goutil.Scoped(c.Data, "disposable"), p.m.prim.dispose, "disposable[SymbolDispose]")
		x.Call(54, 11, goutil.Scoped(c.Data, "resolve"), js.Value{}, "resolve", c.Argument(0))
		return js.Value{}
	})
}

// createInterface is createInterface(input, output, completer, terminal).
func (p *rlpMod) createInterface(c js.FunctionCall) (js.Value, error) {
	return p.in("createInterface", 66, 10, c.This, p.createFn, func(x *run) js.Value {
		return x.Construct(66, 10, p.class, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	})
}

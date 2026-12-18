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
	readline, err := m.l.get(internal, "Readline")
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
		exec := x.closure(&p.execT, "", 2, p.executor, x.object("self", this, "query", query, "options", options), false)
		return x.construct(35, 12, p.promise, exec)
	})
}

// executor is question's promise's executor.
func (p *rlpMod) executor(c js.FunctionCall) (js.Value, error) {
	resolve, reject := c.Argument(0), c.Argument(1)
	self, options := scoped(c.Data, "self"), scoped(c.Data, "options")
	return p.in("", 38, 20, c.This, js.Value{}, func(x *run) js.Value {
		cb := resolve
		if !options.IsNullish() && x.get(38, 20, options, "signal").ToBoolean() {
			x.validate(39, 9, util.ValidateAbortSignal, x.get(39, 37, options, "signal"), x.str("options.signal"))
			if x.get(40, 28, x.get(40, 21, options, "signal"), "aborted").ToBoolean() {
				cause := x.get(42, 63, x.get(42, 56, options, "signal"), "reason")
				e := x.construct(42, 13, p.m.abortError, js.Value{}, x.object("cause", cause))
				return x.call(41, 18, reject, js.Value{}, "reject", e)
			}
			onAbort := x.closure(&p.onAbortT, "onAbort", 0, p.onAbort, x.object("self", self, "reject", reject, "options", options), false)
			disposable := x.call(50, 28, p.m.addAbortListener, js.Value{}, "addAbortListener", x.get(50, 53, options, "signal"), onAbort)
			cb = x.closure(&p.cbT, "cb", 1, p.answer, x.object("disposable", disposable, "resolve", resolve), false)
		}
		x.setK(58, 29, self, p.m.k.questionReject, reject)
		x.self(60, 11, 22, self, p.m.k.question, "kQuestion", scoped(c.Data, "query"), cb)
		return js.Value{}
	})
}

// onAbort is question's onAbort: it cancels the question and rejects with an AbortError.
func (p *rlpMod) onAbort(c js.FunctionCall) (js.Value, error) {
	return p.in("onAbort", 46, 15, c.This, js.Value{}, func(x *run) js.Value {
		x.self(46, 15, 32, scoped(c.Data, "self"), p.m.k.questionCancel, "kQuestionCancel")
		cause := x.get(47, 68, x.get(47, 61, scoped(c.Data, "options"), "signal"), "reason")
		e := x.construct(47, 18, p.m.abortError, js.Value{}, x.object("cause", cause))
		return x.call(47, 11, scoped(c.Data, "reject"), js.Value{}, "reject", e)
	})
}

// answer is question's cb with a signal: it disposes of the abort listener and resolves.
func (p *rlpMod) answer(c js.FunctionCall) (js.Value, error) {
	return p.in("cb", 53, 21, c.This, js.Value{}, func(x *run) js.Value {
		x.callK(53, 21, 36, scoped(c.Data, "disposable"), p.m.prim.dispose, "disposable[SymbolDispose]")
		x.call(54, 11, scoped(c.Data, "resolve"), js.Value{}, "resolve", c.Argument(0))
		return js.Value{}
	})
}

// createInterface is createInterface(input, output, completer, terminal).
func (p *rlpMod) createInterface(c js.FunctionCall) (js.Value, error) {
	return p.in("createInterface", 66, 10, c.This, p.createFn, func(x *run) js.Value {
		return x.construct(66, 10, p.class, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	})
}

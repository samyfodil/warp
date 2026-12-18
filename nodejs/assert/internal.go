// Package assert is node 23.11.1's assert in Go: lib/assert.js, lib/assert/strict.js,
// lib/internal/assert.js and lib/internal/assert/{assertion_error,utils,calltracker}.js. Each of
// node's functions runs in node's frame wherever it can run user code or throw, at node's line and
// column, so an error's stack, and what a getter, a validation function or a patched builtin sees
// of the stack, are node's.
package assert

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() {
	builtin.RegisterInternal("internal/assert", loadInternalAssert)
	builtin.RegisterInternal("internal/assert/assertion_error", loadAssertionError)
	builtin.RegisterInternal("internal/assert/utils", loadUtils)
	builtin.RegisterInternal("internal/assert/calltracker", loadCallTracker)
	builtin.RegisterInternal("assert", loadAssert)
	builtin.RegisterInternal("assert/strict", loadStrict)
}

// keep stores v, kept, in dst when err is nil.
func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// exported is the export name of the builtin module id.
func exported(r *js.Runtime, id, name string) (js.Value, error) {
	m, err := builtin.Require(r, id)
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}

// loadInternalAssert is internal/assert: assert(value, message) and assert.fail(message), which
// throw ERR_INTERNAL_ASSERTION.
func loadInternalAssert(r *js.Runtime, module js.Value) error {
	f := goutil.NewFrames(r, "node:internal/assert")
	var assertFn, failFn js.Value
	assertFn, err := goutil.ScopedFunction(r, "assert", 2, func(c js.FunctionCall) (js.Value, error) {
		if c.Argument(0).ToBoolean() {
			return js.Value{}, nil
		}
		return js.Value{}, f.Method("assert", 11, 11, c.This, assertFn, func() error {
			return errors.ThrowNew(r, "", "ERR_INTERNAL_ASSERTION", c.Argument(1))
		})
	})
	if err != nil {
		return err
	}
	assertFn = assertFn.Keep()
	failFn, err = goutil.ScopedFunction(r, "fail", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, f.Method("fail", 17, 9, c.This, failFn, func() error {
			return errors.ThrowNew(r, "", "ERR_INTERNAL_ASSERTION", c.Argument(0))
		})
	})
	if err != nil {
		return err
	}
	failFn = failFn.Keep()
	if err := assertFn.Set("fail", failFn); err != nil {
		return err
	}
	return module.Set("exports", assertFn)
}

package builtin_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/bootstrap/realm against node with --expose-internals: the process's loaders, and a realm
// compileFunction made, run over a process and bindings of the test's.
func TestRealm(t *testing.T) {
	nodetest.Check(t, "testdata/realm.js", withTestBinding)
}

// internalBinding('builtins') against node with --expose-internals: its members, config,
// builtinCategories and getCacheUsage.
func TestBuiltinsBinding(t *testing.T) {
	nodetest.Check(t, "testdata/builtins_binding.js", withTestBinding)
}

// internal/per_context/primordials against node with --expose-internals: the object and its keys,
// the members of each kind it copies, the Safe* classes, iterators and promise helpers (when each
// settles), hardenRegExp and SafeStringPrototypeSearch, with what they throw in primordials' frames.
func TestPrimordials(t *testing.T) {
	nodetest.Check(t, "testdata/primordials.js", withTestBinding)
}

func withTestBinding(r *js.Runtime) error {
	m, err := builtin.Require(r, "internal/test/binding")
	if err != nil {
		return err
	}
	return r.Set("testBinding", m)
}

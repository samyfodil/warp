package readline_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/readline"
)

// Interface over plain streams: lines across splits and \r\n, async iteration, question (callback
// and readline/promises, with abort), pause / resume / close, and the cursor escapes.
func TestInterface(t *testing.T) { nodetest.Check(t, "testdata/interface.js", nil) }

// The cursor helpers and readline/promises' Readline: argument checks, null streams, callbacks, the
// escapes written, the pending list, autoCommit, commit and rollback.
func TestHelpersPaths(t *testing.T) { nodetest.Check(t, "testdata/helpers_paths.js", nil) }

// The same helpers' observable semantics: operand conversions (how often, with which hint, BigInt),
// getter reads of options, receivers of absent and borrowed methods, and how writes are scheduled.
func TestHelpersSemantics(t *testing.T) { nodetest.Check(t, "testdata/helpers_semantics.js", nil) }

// Readline's edges: write that is no function or reads as a getter, the shape of the class and of
// the callbacks helpers, structuredClone of an instance, and the autoCommit job's throw.
func TestPromisesEdges(t *testing.T) { nodetest.Check(t, "testdata/promises_edges.js", nil) }

// The helpers take the realm's process object, whatever globalThis.process was when they loaded.
func TestRealmProcess(t *testing.T) { nodetest.Check(t, "testdata/realm_process.js", nil) }

// The helpers on wrapper objects, the arguments they pass to write, and an autoCommit job run twice.
func TestHelpersEdges(t *testing.T) { nodetest.Check(t, "testdata/helpers_edges.js", nil) }

// internal/readline/utils: CSI, charLengthLeft, charLengthAt, commonPrefix and emitKeys on every kind
// of value, each conversion in node's order, the generator's protocol, and each throw's frames.
func TestUtils(t *testing.T) {
	nodetest.Check(t, "testdata/utils.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/readline/utils")
		if err != nil {
			return err
		}
		return vm.Set("rlUtils", m)
	})
}

// emitKeypressEvents: its listeners as keypress listeners come and go, keys from split chunks, the
// escape key's timeout, the interface's flags, the generator restarted after a throw, and the frames.
func TestEmitKeypress(t *testing.T) { nodetest.Check(t, "testdata/emit_keypress.js", nil) }

// ifaceCheck runs a fixture with internal/readline/interface as globalThis.rlIface.
func ifaceCheck(t *testing.T, path string) {
	nodetest.Check(t, path, func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/readline/interface")
		if err != nil {
			return err
		}
		return vm.Set("rlIface", m)
	})
}

// internal/readline/interface's exports, the classes' shapes, an instance's own properties in
// node's order, and the constructor's option handling.
func TestIfaceShape(t *testing.T) { ifaceCheck(t, "testdata/iface_shape.js") }

// Interface as a terminal line editor and over plain streams.
func TestIfaceEdit(t *testing.T) { ifaceCheck(t, "testdata/iface_edit.js") }

// Interface's throws and the frames between the caller and the thrower.
func TestIfaceFrames(t *testing.T) { ifaceCheck(t, "testdata/iface_frames.js") }

// readline and readline/promises: their shapes, the legacy Interface's aliases, accessors, callback
// completer and dumb terminal, question in each form, and their frames.
func TestRLPublic(t *testing.T) {
	nodetest.Check(t, "testdata/rl_public.js", func(vm *js.Runtime) error {
		internal, err := vm.NewObject()
		if err != nil {
			return err
		}
		for _, m := range [][2]string{
			{"iface", "internal/readline/interface"}, {"callbacks", "internal/readline/callbacks"},
			{"keypress", "internal/readline/emitKeypressEvents"}, {"promises", "internal/readline/promises"},
		} {
			v, err := builtin.Require(vm, m[1])
			if err != nil {
				return err
			}
			if err := internal.Set(m[0], v); err != nil {
				return err
			}
		}
		return vm.Set("rlInternals", internal)
	})
}

package buffer_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// The Buffer API against node's lib/buffer.js: making buffers.
func TestCreateAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/create.js", nil) }

// Encodings: toString, write, byteLength and the hidden slice/write methods.
func TestEncodeAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/encode.js", nil) }

// The prototype methods and the shape of Buffer and its prototype.
func TestMethodsAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/methods.js", nil) }

// Numeric reads and writes.
func TestReadWriteAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/readwrite.js", nil) }

// The module's exports.
func TestModuleAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/module.js", nil) }

// The node frames of what the buffer functions throw.
func TestFrames(t *testing.T) { nodetest.Check(t, "testdata/frames.js", nil) }

// Methods read the receiver's length, buffer and byteOffset through [[Get]]: a shadowing property or
// a replaced %TypedArray%.prototype getter answers, not the view's slots.
func TestShadowedViewGettersAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/shadowed.js", nil)
}

// internal/buffer: its exports, addBufferPrototypeMethods, untransferable marks and
// createUnsafeBuffer, against node with --expose-internals.
func TestInternalBufferAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/internal_buffer.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/buffer")
		if err != nil {
			return err
		}
		return vm.Set("internalBuffer", m)
	})
}

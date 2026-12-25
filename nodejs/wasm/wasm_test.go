package wasm_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// Modules, instances, exports, traps, memory growth and detach, globals, tables, linking errors and
// the asynchronous entry points, over modules the case assembles itself.
func TestWebAssemblyAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/wasm.js", nil) }

// A vm context's own WebAssembly.
func TestContextWebAssemblyAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/context.js", nil) }

// A vm context's codeGeneration options.
func TestContextCodeGenerationAgainstNode(t *testing.T) {
	nodetest.Check(t, "testdata/codegen.js", nil)
}

// Clones of WebAssembly objects: modules to the same runtime and through a port; the others throw.
func TestCloneAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/clone.js", nil) }

// Tags and exceptions: WebAssembly.Tag, JSTag and Exception, and exceptions crossing between JS and wasm.
func TestExceptionsAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/exceptions.js", nil) }

// A shared WebAssembly.Memory: its SharedArrayBuffer buffers, growth, clones and Atomics.
func TestSharedMemoryAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/shared.js", nil) }

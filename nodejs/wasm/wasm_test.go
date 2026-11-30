package wasm_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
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

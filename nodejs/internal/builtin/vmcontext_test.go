package builtin_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	_ "github.com/samyfodil/warp/nodejs/node"
)

// vm contexts over a sandbox: declarations and stores landing on it, reads, delete, strict
// undeclared stores, the context's own builtins and functions called from outside.
func TestVMContext(t *testing.T) { nodetest.Check(t, "testdata/vmcontext.js", nil) }

// Global variable reads in vm contexts, repeated so compiled code reads them from its global cache:
// the sandbox's own properties and the context's builtins, against every change that alters what a
// name reads (writes, getters, deletes, shadowing on the sandbox or its prototype chain, prototype
// changes, a script-level let, the context's own global), across Script.runInContext and
// compileFunction with a parsing context. The case has no Windows recording: node 23.11.1's Windows
// build lets a strict store to the read-only global succeed after 14 TypeErrors (and keeps it after
// the delete), where its Linux and macOS builds throw every time.
func TestVMGlobals(t *testing.T) { nodetest.Check(t, "testdata/vmglobals.js", nil) }

// vm's JS as scripts see it: the exports' shapes, Script's and each function's checks with node's
// frames, the order options are read in, the contexts' options, compileFunction, measureMemory's
// checks, and runs that break on SIGINT.
func TestVMFrames(t *testing.T) { nodetest.Check(t, "testdata/vm_frames.js", nil) }

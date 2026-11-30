package buffer

import (
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

// TestBufferSizesAreBounded: a size JS chooses is checked against the Runtime's memory cap before any
// Go allocation, so Buffer.alloc(3e10) is V8's allocation failure, not a Go out-of-memory crash outside
// the cap.
func TestBufferSizesAreBounded(t *testing.T) {
	vm, err := js.New(js.WithHost(hostos.Real()), js.WithMemoryLimit(64<<20))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	_, err = vm.RunString(`
	const Buffer = require("node:buffer").Buffer;
	function rangeError(f, m) {
		try { f(); } catch (e) {
			if (e instanceof RangeError && e.message === "Array buffer allocation failed") return;
			throw new Error(m + ": threw " + e);
		}
		throw new Error(m + ": did not throw");
	}
	rangeError(() => Buffer.alloc(3e10), "alloc");
	rangeError(() => Buffer.from({length: 3e10}), "from(array-like)");
	rangeError(() => Buffer.concat([Buffer.alloc(1)], 3e10), "concat");
	if (Buffer.from({length: -1}).length !== 0) throw new Error("negative length");
	if (Buffer.alloc(16).length !== 16) throw new Error("small alloc");
	`)
	if err != nil {
		t.Fatal(err)
	}
}

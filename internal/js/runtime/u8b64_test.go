package runtime

import (
	"os"
	"strings"
	"testing"
)

// TestUint8ArrayBase64Kernels: fromBase64, fromHex, setFromBase64, setFromHex and toBase64 over every
// lastChunkHandling and alphabet, the partial writes before a SyntaxError, targets of each size, an
// options object whose getter shrinks or detaches the buffer, shared buffers and sizes past what a
// kernel makes itself, warmed so machine code calls the kernels. The want is what node v26.0.0 prints
// for the same script (error names only).
func TestUint8ArrayBase64Kernels(t *testing.T) {
	src, err := os.ReadFile("testdata/u8b64.js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/u8b64_node.txt")
	if err != nil {
		t.Fatal(err)
	}
	runTierStringCases(t, []tierStringCase{{"uint8array base64 and hex", string(src), strings.TrimSpace(string(want))},
		{"fromBase64 past the kernel's size reads the options once", `(function () {
var out = [], log = [];
var u = Uint8Array.fromBase64("QUJD".repeat(400000), {get alphabet() { log.push("a"); return "base64url"; }, get lastChunkHandling() { log.push("l"); return "strict"; }});
out.push(u.length, u[u.length - 1], log.join());
u = null;
log = [];
out.push(Uint8Array.fromBase64("QUJD".repeat(400000) + "Q", {get lastChunkHandling() { log.push("l"); return "stop-before-partial"; }}).length, log.join());
return out.join("\n");
})()`, "1200000\n67\na,l\n1200000\nl"}})
}
